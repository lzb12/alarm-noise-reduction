package controller

import (
	"net/http"
	"sort"
	"strings"

	"github.com/gin-gonic/gin"

	"smart-alert-aggregator/internal/alertrule"
	"smart-alert-aggregator/internal/datasource"
	"smart-alert-aggregator/internal/group"
	"smart-alert-aggregator/internal/tag"
)

type syncDatasourceReq struct {
	LabelKey    string `json:"label_key"`    // empty = auto-pick (team/service/group/job/…)
	GroupID     string `json:"group_id"`     // target business group; empty = datasource's group
	ImportRules *bool  `json:"import_rules"` // default true
	SyncTags    *bool  `json:"sync_tags"`    // default true
	Enabled     *bool  `json:"enabled"`      // imported rules enabled; default true
}

// SyncDatasourceFromPrometheus pulls Prometheus alert rules, imports them, and
// creates 标签分组 tags from a shared label (e.g. team/service), mapping severity → S1/S2/S3.
func (h *Handler) SyncDatasourceFromPrometheus(c *gin.Context) {
	src, ok := h.datasources.GetFull(c.Param("id"))
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "数据源不存在"})
		return
	}
	if !src.Enabled {
		c.JSON(http.StatusBadRequest, gin.H{"error": "数据源已停用"})
		return
	}
	var req syncDatasourceReq
	_ = c.ShouldBindJSON(&req)
	importRules := req.ImportRules == nil || *req.ImportRules
	syncTags := req.SyncTags == nil || *req.SyncTags
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}

	remote, err := datasource.NewClient(src).FetchAlertRules()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "读取 Prometheus 规则失败: " + err.Error()})
		return
	}

	gid := strings.TrimSpace(req.GroupID)
	if gid == "" {
		gid = strings.TrimSpace(src.GroupID)
	}
	if gid == "" {
		gid = group.DefaultGroupID
	}
	resolved, err := h.resolveGroupID(c, gid)
	if err != nil {
		writeAPIError(c, err)
		return
	}
	gid = resolved

	imported := 0
	skipped := 0
	if importRules {
		existing := map[string]struct{}{}
		for _, r := range h.alertRules.List() {
			rg := r.GroupID
			if rg == "" {
				rg = group.DefaultGroupID
			}
			if rg == gid && r.DatasourceID == src.ID {
				existing[r.Name] = struct{}{}
			}
		}
		for _, rr := range remote {
			name := strings.TrimSpace(rr.Name)
			if name == "" {
				continue
			}
			if _, ok := existing[name]; ok {
				skipped++
				continue
			}
			sev := severityFromLabels(rr.Labels)
			_, err := h.alertRules.Create(alertrule.CreateRequest{
				Name: name, GroupID: gid, DatasourceID: src.ID,
				PromQL: rr.Query, Severity: sev, For: datasource.DurationSeconds(rr.Duration),
				Labels: rr.Labels, Annotations: rr.Annotations,
				Enabled: &enabled, Source: "prometheus",
			})
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "导入规则失败: " + err.Error()})
				return
			}
			existing[name] = struct{}{}
			imported++
		}
	}

	labelKey := strings.TrimSpace(req.LabelKey)
	if labelKey == "" {
		labelKey = pickBestLabelKey(remote)
	}

	tagCreated := 0
	tagUpdated := 0
	tagNames := []string{}
	if syncTags && labelKey != "" {
		byValue := map[string]map[string]string{} // labelValue -> ruleName -> level
		for _, rr := range remote {
			name := strings.TrimSpace(rr.Name)
			if name == "" {
				continue
			}
			val := strings.TrimSpace(rr.Labels[labelKey])
			if val == "" {
				continue
			}
			if byValue[val] == nil {
				byValue[val] = map[string]string{}
			}
			byValue[val][name] = severityToLevel(rr.Labels)
		}
		existingTags := h.tags.List(gid)
		byName := map[string]string{}
		for _, t := range existingTags {
			byName[t.Name] = t.ID
		}
		values := make([]string, 0, len(byValue))
		for v := range byValue {
			values = append(values, v)
		}
		sort.Strings(values)
		for _, val := range values {
			levels := byValue[val]
			if id, ok := byName[val]; ok {
				cur, _ := h.tags.Get(id)
				merged := map[string]string{}
				for k, v := range cur.RuleLevels {
					merged[k] = v
				}
				for k, v := range levels {
					merged[k] = v
				}
				if _, err := h.tags.Update(id, tag.Request{
					Name: cur.Name, GroupID: cur.GroupID, Description: cur.Description,
					Targets: cur.Targets, RuleLevels: merged,
				}); err != nil {
					c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
					return
				}
				tagUpdated++
				tagNames = append(tagNames, val)
				continue
			}
			desc := "由 Prometheus 标签 " + labelKey + "=" + val + " 自动创建"
			t, err := h.tags.Create(tag.Request{
				Name: val, GroupID: gid, Description: desc, RuleLevels: levels,
			})
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
			byName[val] = t.ID
			tagCreated++
			tagNames = append(tagNames, val)
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"status":         "ok",
		"group_id":       gid,
		"rules_total":    len(remote),
		"rules_imported": imported,
		"rules_skipped":  skipped,
		"label_key":      labelKey,
		"tags_created":   tagCreated,
		"tags_updated":   tagUpdated,
		"tag_names":      tagNames,
		"suggested_keys": suggestLabelKeys(remote),
	})
}

func severityFromLabels(labels map[string]string) string {
	s := strings.ToLower(strings.TrimSpace(firstLabel(labels, "severity", "level", "priority")))
	switch s {
	case "critical", "disaster", "fatal", "p0", "s1":
		return "critical"
	case "warning", "warn", "p1", "s2":
		return "warning"
	default:
		if s == "" {
			return "warning"
		}
		return "info"
	}
}

func severityToLevel(labels map[string]string) string {
	s := strings.ToLower(strings.TrimSpace(firstLabel(labels, "severity", "level", "priority")))
	switch s {
	case "critical", "disaster", "fatal", "p0", "s1":
		return tag.LevelS1
	case "warning", "warn", "p1", "s2":
		return tag.LevelS2
	case "info", "none", "p2", "s3":
		return tag.LevelS3
	default:
		return tag.LevelS2
	}
}

func firstLabel(labels map[string]string, keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(labels[k]); v != "" {
			return v
		}
	}
	return ""
}

var preferredLabelKeys = []string{"team", "service", "group", "job", "app", "project", "owner", "namespace"}

func pickBestLabelKey(rules []datasource.AlertRuleRemote) string {
	keys := suggestLabelKeys(rules)
	if len(keys) == 0 {
		return ""
	}
	for _, pref := range preferredLabelKeys {
		for _, k := range keys {
			if k == pref {
				return k
			}
		}
	}
	return keys[0]
}

func suggestLabelKeys(rules []datasource.AlertRuleRemote) []string {
	type stat struct{ count, distinct int }
	stats := map[string]*stat{}
	seenVal := map[string]map[string]struct{}{}
	for _, r := range rules {
		for k, v := range r.Labels {
			k = strings.TrimSpace(k)
			v = strings.TrimSpace(v)
			if k == "" || v == "" {
				continue
			}
			lk := strings.ToLower(k)
			if lk == "severity" || lk == "level" || lk == "priority" || lk == "alertname" {
				continue
			}
			if stats[k] == nil {
				stats[k] = &stat{}
				seenVal[k] = map[string]struct{}{}
			}
			stats[k].count++
			if _, ok := seenVal[k][v]; !ok {
				seenVal[k][v] = struct{}{}
				stats[k].distinct++
			}
		}
	}
	type item struct {
		key string
		n   int
		d   int
	}
	items := make([]item, 0, len(stats))
	for k, s := range stats {
		if s.distinct < 1 {
			continue
		}
		items = append(items, item{key: k, n: s.count, d: s.distinct})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].n != items[j].n {
			return items[i].n > items[j].n
		}
		return items[i].d > items[j].d
	})
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, it.key)
	}
	return out
}
