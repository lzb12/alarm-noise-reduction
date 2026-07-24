package controller

import (
	"net/http"
	"smart-alert-aggregator/internal/model"
	"sort"
	"strings"

	"github.com/gin-gonic/gin"

	"smart-alert-aggregator/internal/group"
	"smart-alert-aggregator/internal/tag"
)

// ListTags returns tags, optionally filtered by group and scoped to the
// caller's accessible groups.
func (h *Handler) ListTags(c *gin.Context) {
	groupID := strings.TrimSpace(c.Query("group_id"))
	list := h.tags.List(groupID)
	filtered := make([]model.Tag, 0, len(list))
	for _, t := range list {
		if h.canAccessGroup(c, t.GroupID) {
			filtered = append(filtered, t)
		}
	}
	c.JSON(http.StatusOK, gin.H{"count": len(filtered), "tags": filtered})
}

func (h *Handler) CreateTag(c *gin.Context) {
	var req tag.Request
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	gid, err := h.resolveGroupID(c, req.GroupID)
	if err != nil {
		writeAPIError(c, err)
		return
	}
	req.GroupID = gid
	t, err := h.tags.Create(req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"tag": t})
}

func (h *Handler) UpdateTag(c *gin.Context) {
	id := c.Param("id")
	existing, ok := h.tags.Get(id)
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "标签不存在"})
		return
	}
	if !h.canAccessGroup(c, existing.GroupID) {
		c.JSON(http.StatusForbidden, gin.H{"error": "无权操作该标签"})
		return
	}
	var req tag.Request
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if strings.TrimSpace(req.GroupID) != "" {
		gid, err := h.resolveGroupID(c, req.GroupID)
		if err != nil {
			writeAPIError(c, err)
			return
		}
		req.GroupID = gid
	} else {
		req.GroupID = existing.GroupID
	}
	t, err := h.tags.Update(id, req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"tag": t})
}

func (h *Handler) DeleteTag(c *gin.Context) {
	id := c.Param("id")
	existing, ok := h.tags.Get(id)
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "标签不存在"})
		return
	}
	if !h.canAccessGroup(c, existing.GroupID) {
		c.JSON(http.StatusForbidden, gin.H{"error": "无权操作该标签"})
		return
	}
	if err := h.tags.Delete(id); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "deleted", "id": id})
}

// ListTagRules returns alert rules within a business group (name + severity),
// used by the tag levels page. suggested_level maps severity → S1/S2/S3.
func (h *Handler) ListTagRules(c *gin.Context) {
	groupID := strings.TrimSpace(c.Query("group_id"))
	if groupID == "" {
		groupID = group.DefaultGroupID
	}
	if !h.canAccessGroup(c, groupID) {
		c.JSON(http.StatusForbidden, gin.H{"error": "无权访问该分组"})
		return
	}
	type ruleRow struct {
		Name           string `json:"name"`
		Severity       string `json:"severity"`
		SuggestedLevel string `json:"suggested_level"`
	}
	seen := map[string]struct{}{}
	rows := make([]ruleRow, 0)
	for _, r := range h.alertRules.List() {
		gid := r.GroupID
		if gid == "" {
			gid = group.DefaultGroupID
		}
		if gid != groupID {
			continue
		}
		name := strings.TrimSpace(r.Name)
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		sev := strings.ToLower(strings.TrimSpace(r.Severity))
		if sev == "" {
			sev = "warning"
		}
		rows = append(rows, ruleRow{
			Name:           name,
			Severity:       sev,
			SuggestedLevel: severityToTagLevel(sev),
		})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Name < rows[j].Name })
	// Backward-compatible flat names list.
	names := make([]string, 0, len(rows))
	for _, r := range rows {
		names = append(names, r.Name)
	}
	c.JSON(http.StatusOK, gin.H{"count": len(rows), "rules": names, "items": rows})
}

func severityToTagLevel(sev string) string {
	switch strings.ToLower(strings.TrimSpace(sev)) {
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

// DiscoverTargets pulls hosts + blackbox domains from the group's datasources.
func (h *Handler) DiscoverTargets(c *gin.Context) {
	groupID := strings.TrimSpace(c.Query("group_id"))
	if groupID == "" {
		groupID = group.DefaultGroupID
	}
	if !h.canAccessGroup(c, groupID) {
		c.JSON(http.StatusForbidden, gin.H{"error": "无权访问该分组"})
		return
	}
	if h.discoverer == nil {
		c.JSON(http.StatusOK, gin.H{"count": 0, "targets": []interface{}{}})
		return
	}
	targets, err := h.discoverer.Discover(groupID)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"count": len(targets), "targets": targets})
}
