package controller

import (
	"net/http"
	"smart-alert-aggregator/internal/model"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"smart-alert-aggregator/internal/alertrule"
	"smart-alert-aggregator/internal/datasource"
	"smart-alert-aggregator/internal/group"
	"smart-alert-aggregator/internal/middleware"
)

func (h *Handler) ListAlertRules(c *gin.Context) {
	list := h.alertRules.List()
	u, ok := middleware.CurrentUser(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "未登录"})
		return
	}
	ids, all := h.auth.GroupsForUser(u.ID)
	if !all {
		set := map[string]struct{}{}
		for _, id := range ids {
			set[id] = struct{}{}
		}
		filtered := make([]model.AlertRule, 0, len(list))
		for _, r := range list {
			gid := r.GroupID
			if gid == "" {
				gid = group.DefaultGroupID
			}
			if _, ok := set[gid]; ok {
				filtered = append(filtered, r)
			}
		}
		list = filtered
	}
	c.JSON(http.StatusOK, gin.H{"count": len(list), "rules": list})
}

func (h *Handler) CreateAlertRule(c *gin.Context) {
	var req alertrule.CreateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if _, ok := h.datasources.Get(strings.TrimSpace(req.DatasourceID)); !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "数据源不存在"})
		return
	}
	gid, err := h.resolveGroupID(c, req.GroupID)
	if err != nil {
		writeAPIError(c, err)
		return
	}
	req.GroupID = gid
	rule, err := h.alertRules.Create(req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"rule": rule})
}

func (h *Handler) UpdateAlertRule(c *gin.Context) {
	existing, ok := h.alertRules.Get(c.Param("id"))
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "规则不存在"})
		return
	}
	if !h.canAccessGroup(c, existing.GroupID) {
		c.JSON(http.StatusForbidden, gin.H{"error": "无权访问该规则所属分组"})
		return
	}
	var req alertrule.UpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if req.DatasourceID != nil {
		if _, ok := h.datasources.Get(strings.TrimSpace(*req.DatasourceID)); !ok {
			c.JSON(http.StatusBadRequest, gin.H{"error": "数据源不存在"})
			return
		}
	}
	if req.GroupID != nil {
		gid, err := h.resolveGroupID(c, *req.GroupID)
		if err != nil {
			writeAPIError(c, err)
			return
		}
		req.GroupID = &gid
	}
	rule, err := h.alertRules.Update(c.Param("id"), req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"rule": rule})
}

func (h *Handler) DeleteAlertRule(c *gin.Context) {
	existing, ok := h.alertRules.Get(c.Param("id"))
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "规则不存在"})
		return
	}
	if !h.canAccessGroup(c, existing.GroupID) {
		c.JSON(http.StatusForbidden, gin.H{"error": "无权访问该规则所属分组"})
		return
	}
	if err := h.alertRules.Delete(c.Param("id")); err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "deleted", "id": c.Param("id")})
}

type enableReq struct {
	Enabled bool `json:"enabled"`
}

func (h *Handler) SetAlertRuleEnabled(c *gin.Context) {
	existing, ok := h.alertRules.Get(c.Param("id"))
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "规则不存在"})
		return
	}
	if !h.canAccessGroup(c, existing.GroupID) {
		c.JSON(http.StatusForbidden, gin.H{"error": "无权访问该规则所属分组"})
		return
	}
	var req enableReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	rule, err := h.alertRules.SetEnabled(c.Param("id"), req.Enabled)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"rule": rule})
}

type batchAlertRulesReq struct {
	Action  string   `json:"action"` // delete | enable | disable
	IDs     []string `json:"ids"`
	GroupID string   `json:"group_id"` // optional: operate all rules in group (when ids empty)
}

func (h *Handler) BatchAlertRules(c *gin.Context) {
	var req batchAlertRulesReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	action := strings.ToLower(strings.TrimSpace(req.Action))
	switch action {
	case "delete", "enable", "disable":
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "action 仅支持 delete / enable / disable"})
		return
	}

	ids := make([]string, 0)
	seen := map[string]struct{}{}
	for _, id := range req.IDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}

	if len(ids) == 0 && strings.TrimSpace(req.GroupID) != "" {
		gid, err := h.resolveGroupID(c, req.GroupID)
		if err != nil {
			writeAPIError(c, err)
			return
		}
		for _, r := range h.alertRules.List() {
			rg := r.GroupID
			if rg == "" {
				rg = group.DefaultGroupID
			}
			if rg == gid {
				ids = append(ids, r.ID)
			}
		}
	}
	if len(ids) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请选择要操作的规则，或指定分组"})
		return
	}

	allowed := make([]string, 0, len(ids))
	skipped := 0
	for _, id := range ids {
		r, ok := h.alertRules.Get(id)
		if !ok {
			skipped++
			continue
		}
		if !h.canAccessGroup(c, r.GroupID) {
			skipped++
			continue
		}
		allowed = append(allowed, id)
	}
	if len(allowed) == 0 {
		c.JSON(http.StatusForbidden, gin.H{"error": "没有可操作的规则"})
		return
	}

	var (
		affected int
		err      error
	)
	switch action {
	case "delete":
		affected, err = h.alertRules.DeleteMany(allowed)
	case "enable":
		affected, err = h.alertRules.SetEnabledMany(allowed, true)
	case "disable":
		affected, err = h.alertRules.SetEnabledMany(allowed, false)
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"status":   "ok",
		"action":   action,
		"affected": affected,
		"skipped":  skipped,
	})
}

type queryReq struct {
	DatasourceID string `json:"datasource_id"`
	PromQL       string `json:"prom_ql"`
	Mode         string `json:"mode"`  // instant | range
	Range        string `json:"range"` // e.g. 15m / 1h / 24h
	Time         string `json:"time"`  // RFC3339 evaluation time for instant
	Start        string `json:"start"` // RFC3339 optional
	End          string `json:"end"`   // RFC3339 optional
	Step         string `json:"step"`  // e.g. 30s
}

func (h *Handler) QueryPromQL(c *gin.Context) {
	var req queryReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" || mode == "instant" {
		var at *time.Time
		if strings.TrimSpace(req.Time) != "" {
			t, err := time.Parse(time.RFC3339, req.Time)
			if err != nil {
				// also accept datetime-local style without timezone
				t, err = time.ParseInLocation("2006-01-02T15:04:05", req.Time, time.Local)
			}
			if err != nil {
				t, err = time.ParseInLocation("2006-01-02 15:04:05", req.Time, time.Local)
			}
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "无效 time，请使用 RFC3339"})
				return
			}
			at = &t
		}
		samples, err := alertrule.PreviewQuery(h.datasources, req.DatasourceID, req.PromQL, at)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		resp := gin.H{"mode": "instant", "count": len(samples), "samples": samples}
		if at != nil {
			resp["time"] = at.UTC().Format(time.RFC3339)
		}
		c.JSON(http.StatusOK, resp)
		return
	}
	if mode != "range" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "mode 仅支持 instant 或 range"})
		return
	}

	end := time.Now()
	start := end.Add(-time.Hour)
	if strings.TrimSpace(req.End) != "" {
		t, err := time.Parse(time.RFC3339, req.End)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "无效 end 时间"})
			return
		}
		end = t
	}
	if strings.TrimSpace(req.Start) != "" {
		t, err := time.Parse(time.RFC3339, req.Start)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "无效 start 时间"})
			return
		}
		start = t
	} else if r := strings.TrimSpace(req.Range); r != "" {
		d, err := time.ParseDuration(r)
		if err != nil || d <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "无效 range，例如 15m / 1h / 24h"})
			return
		}
		start = end.Add(-d)
	}

	step := pickStep(end.Sub(start), req.Step)
	series, err := alertrule.PreviewRangeQuery(h.datasources, req.DatasourceID, req.PromQL, start, end, step)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"mode":   "range",
		"count":  len(series),
		"start":  start.UTC().Format(time.RFC3339),
		"end":    end.UTC().Format(time.RFC3339),
		"step":   step.String(),
		"series": series,
	})
}

func pickStep(span time.Duration, raw string) time.Duration {
	if strings.TrimSpace(raw) != "" {
		if d, err := time.ParseDuration(raw); err == nil && d > 0 {
			return d
		}
	}
	switch {
	case span <= 30*time.Minute:
		return 15 * time.Second
	case span <= 3*time.Hour:
		return 30 * time.Second
	case span <= 12*time.Hour:
		return 2 * time.Minute
	case span <= 48*time.Hour:
		return 5 * time.Minute
	default:
		return time.Hour
	}
}

func (h *Handler) ListPrometheusRules(c *gin.Context) {
	src, ok := h.datasources.GetFull(c.Param("id"))
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "数据源不存在"})
		return
	}
	if !src.Enabled {
		c.JSON(http.StatusBadRequest, gin.H{"error": "数据源已停用"})
		return
	}
	rules, err := datasource.NewClient(src).FetchAlertRules()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"count": len(rules), "rules": rules})
}

type importReq struct {
	DatasourceID string   `json:"datasource_id"`
	GroupID      string   `json:"group_id"`
	Names        []string `json:"names"` // empty = import all
	Enabled      *bool    `json:"enabled"`
}

func (h *Handler) ImportPrometheusRules(c *gin.Context) {
	var req importReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	src, ok := h.datasources.GetFull(strings.TrimSpace(req.DatasourceID))
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "数据源不存在"})
		return
	}
	gid, err := h.resolveGroupID(c, req.GroupID)
	if err != nil {
		writeAPIError(c, err)
		return
	}
	remote, err := datasource.NewClient(src).FetchAlertRules()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	want := map[string]struct{}{}
	for _, n := range req.Names {
		n = strings.TrimSpace(n)
		if n != "" {
			want[n] = struct{}{}
		}
	}
	enabled := false
	if req.Enabled != nil {
		enabled = *req.Enabled
	}

	created := make([]model.AlertRule, 0)
	skipped := 0
	for _, r := range remote {
		if len(want) > 0 {
			if _, ok := want[r.Name]; !ok {
				continue
			}
		}
		sev := "warning"
		if r.Labels != nil {
			if s := r.Labels["severity"]; s != "" {
				sev = s
			}
		}
		ann := map[string]string{}
		for k, v := range r.Annotations {
			ann[k] = v
		}
		labels := map[string]string{}
		for k, v := range r.Labels {
			if k == "alertname" || k == "severity" {
				continue
			}
			labels[k] = v
		}
		note := ""
		if r.Group != "" {
			note = "imported from " + r.Group
		}
		rule, err := h.alertRules.Create(alertrule.CreateRequest{
			Name: r.Name, Note: note, GroupID: gid, DatasourceID: src.ID,
			PromQL: r.Query, Severity: sev,
			For:    datasource.DurationSeconds(r.Duration),
			Labels: labels, Annotations: ann,
			Enabled: &enabled, Source: "prometheus",
		})
		if err != nil {
			skipped++
			continue
		}
		created = append(created, rule)
	}
	c.JSON(http.StatusOK, gin.H{
		"imported": len(created),
		"skipped":  skipped,
		"rules":    created,
	})
}
