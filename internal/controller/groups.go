package controller

import (
	"net/http"
	"smart-alert-aggregator/internal/model"
	"strings"

	"github.com/gin-gonic/gin"

	"smart-alert-aggregator/internal/config"
	"smart-alert-aggregator/internal/group"
	"smart-alert-aggregator/internal/middleware"
	"smart-alert-aggregator/internal/service"
)

func (h *Handler) ListGroups(c *gin.Context) {
	list := h.accessibleGroups(c)
	global := h.cfg.Notification.Channels
	out := make([]gin.H, 0, len(list))
	for _, g := range list {
		out = append(out, h.groupListItem(g, global))
	}
	c.JSON(http.StatusOK, gin.H{"count": len(out), "groups": out})
}

func (h *Handler) groupListItem(g model.Group, global config.NotificationChannels) gin.H {
	eff, inherited := effectiveChannels(g, global)
	return gin.H{
		"id":                 g.ID,
		"name":               g.Name,
		"description":        g.Description,
		"channels":           channelsFromConfig(g.Channels),
		"effective_channels": channelsFromConfig(eff),
		"channels_inherited": inherited,
		"channels_custom":    g.ChannelsCustom,
		"cooldown":           g.Cooldown,
		"wait_time":          g.WaitTime,
		"max_items":          g.MaxItems,
		"send_resolved":      g.SendResolved,
		"created_at":         g.CreatedAt,
		"updated_at":         g.UpdatedAt,
	}
}

func effectiveChannels(g model.Group, global config.NotificationChannels) (config.NotificationChannels, bool) {
	if service.HasOwnChannels(g) {
		return g.Channels, false
	}
	return global, true
}

func (h *Handler) CreateGroup(c *gin.Context) {
	var req group.CreateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	g, err := h.groups.Create(req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	// 新建分组默认沿用全局通道（不标记为自定义）
	ch := h.cfg.Notification.Channels
	_, _ = h.groups.SyncChannelsToInheriting(ch)
	if g2, ok := h.groups.Get(g.ID); ok {
		g = g2
	}
	c.JSON(http.StatusCreated, gin.H{"group": g})
}

func (h *Handler) UpdateGroup(c *gin.Context) {
	id := c.Param("id")
	if !h.canAccessGroup(c, id) {
		c.JSON(http.StatusForbidden, gin.H{"error": "无权访问该分组"})
		return
	}
	var req group.UpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	// channels are updated via dedicated endpoint; strip if sent without channels perm
	g, err := h.groups.Update(id, req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"group": g})
}

func (h *Handler) DeleteGroup(c *gin.Context) {
	id := c.Param("id")
	if id == group.DefaultGroupID {
		c.JSON(http.StatusBadRequest, gin.H{"error": "默认分组不能删除"})
		return
	}
	if !h.canAccessGroup(c, id) {
		c.JSON(http.StatusForbidden, gin.H{"error": "无权访问该分组"})
		return
	}
	// refuse delete if rules still reference the group
	for _, r := range h.alertRules.List() {
		if r.GroupID == id {
			c.JSON(http.StatusBadRequest, gin.H{"error": "该分组下仍有告警规则，请先迁移或删除规则"})
			return
		}
	}
	if err := h.groups.Delete(id); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "deleted", "id": id})
}

func (h *Handler) GetGroupChannels(c *gin.Context) {
	id := c.Param("id")
	if !h.canAccessGroup(c, id) {
		c.JSON(http.StatusForbidden, gin.H{"error": "无权访问该分组"})
		return
	}
	g, ok := h.groups.Get(id)
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "分组不存在"})
		return
	}
	view := groupNotifyView(g)
	eff, inherited := effectiveChannels(g, h.cfg.Notification.Channels)
	view["channels"] = channelsFromConfig(eff)
	view["inherited"] = inherited
	c.JSON(http.StatusOK, view)
}

func (h *Handler) UpdateGroupChannels(c *gin.Context) {
	id := c.Param("id")
	if !h.canAccessGroup(c, id) {
		c.JSON(http.StatusForbidden, gin.H{"error": "无权访问该分组"})
		return
	}
	var req struct {
		Channels struct {
			Feishu   channelUpdate `json:"feishu"`
			Dingtalk channelUpdate `json:"dingtalk"`
			Wechat   channelUpdate `json:"wechat"`
		} `json:"channels"`
		Cooldown     *string `json:"cooldown"`
		WaitTime     *string `json:"wait_time"`
		MaxItems     *int    `json:"max_items"`
		SendResolved *bool   `json:"send_resolved"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if req.Cooldown != nil {
		if _, err := parseOptionalDuration(*req.Cooldown, "cooldown", "1h / 30m / 8h"); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
	}
	if req.WaitTime != nil {
		if _, err := parseOptionalDuration(*req.WaitTime, "wait_time", "30s / 60s / 1m"); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
	}
	if req.MaxItems != nil && *req.MaxItems < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "max_items 不能为负数"})
		return
	}
	ch := config.NotificationChannels{
		Feishu: config.ChannelConfig{
			Enabled: req.Channels.Feishu.Enabled, WebhookURL: strings.TrimSpace(req.Channels.Feishu.WebhookURL),
		},
		Dingtalk: config.ChannelConfig{
			Enabled: req.Channels.Dingtalk.Enabled, WebhookURL: strings.TrimSpace(req.Channels.Dingtalk.WebhookURL),
		},
		Wechat: config.ChannelConfig{
			Enabled: req.Channels.Wechat.Enabled, WebhookURL: strings.TrimSpace(req.Channels.Wechat.WebhookURL),
		},
	}
	g, err := h.groups.Update(id, group.UpdateRequest{
		Channels:     &ch,
		Cooldown:     req.Cooldown,
		WaitTime:     req.WaitTime,
		MaxItems:     req.MaxItems,
		SendResolved: req.SendResolved,
	})
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	view := groupNotifyView(g)
	view["status"] = "ok"
	c.JSON(http.StatusOK, view)
}

func groupNotifyView(g model.Group) gin.H {
	var sendResolved any
	if g.SendResolved != nil {
		sendResolved = *g.SendResolved
	}
	return gin.H{
		"group_id":      g.ID,
		"name":          g.Name,
		"channels":      channelsFromConfig(g.Channels),
		"cooldown":      g.Cooldown,
		"wait_time":     g.WaitTime,
		"max_items":     g.MaxItems,
		"send_resolved": sendResolved,
	}
}

func channelsFromConfig(ch config.NotificationChannels) gin.H {
	return gin.H{
		"feishu":   toChannelView(ch.Feishu),
		"dingtalk": toChannelView(ch.Dingtalk),
		"wechat":   toChannelView(ch.Wechat),
	}
}

func (h *Handler) accessibleGroups(c *gin.Context) []model.Group {
	all := h.groups.List()
	u, ok := middleware.CurrentUser(c)
	if !ok {
		return nil
	}
	ids, unrestricted := h.auth.GroupsForUser(u.ID)
	if unrestricted {
		return all
	}
	set := map[string]struct{}{}
	for _, id := range ids {
		set[id] = struct{}{}
	}
	out := make([]model.Group, 0, len(ids))
	for _, g := range all {
		if _, ok := set[g.ID]; ok {
			out = append(out, g)
		}
	}
	return out
}

func (h *Handler) canAccessGroup(c *gin.Context, groupID string) bool {
	u, ok := middleware.CurrentUser(c)
	if !ok {
		return false
	}
	gid := strings.TrimSpace(groupID)
	if gid == "" {
		gid = group.DefaultGroupID
	}
	return h.auth.CanAccessGroup(u.ID, gid)
}

func (h *Handler) resolveGroupID(c *gin.Context, raw string) (string, error) {
	gid := strings.TrimSpace(raw)
	if gid == "" {
		gid = group.DefaultGroupID
	}
	if !h.groups.Exists(gid) {
		return "", errBadRequest("分组不存在")
	}
	if !h.canAccessGroup(c, gid) {
		return "", errForbidden("无权使用该分组")
	}
	return gid, nil
}

type apiError struct {
	code int
	msg  string
}

func (e apiError) Error() string { return e.msg }

func errBadRequest(msg string) error { return apiError{code: http.StatusBadRequest, msg: msg} }
func errForbidden(msg string) error  { return apiError{code: http.StatusForbidden, msg: msg} }

func writeAPIError(c *gin.Context, err error) {
	if ae, ok := err.(apiError); ok {
		c.JSON(ae.code, gin.H{"error": ae.msg})
		return
	}
	c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
}
