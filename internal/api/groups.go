package api

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"smart-alert-aggregator/internal/auth"
	"smart-alert-aggregator/internal/config"
	"smart-alert-aggregator/internal/group"
)

func (h *Handler) ListGroups(c *gin.Context) {
	list := h.accessibleGroups(c)
	c.JSON(http.StatusOK, gin.H{"count": len(list), "groups": list})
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
	c.JSON(http.StatusOK, gin.H{
		"group_id": g.ID,
		"name":     g.Name,
		"channels": channelsFromConfig(g.Channels),
	})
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
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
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
	g, err := h.groups.Update(id, group.UpdateRequest{Channels: &ch})
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"status":   "ok",
		"group_id": g.ID,
		"channels": channelsFromConfig(g.Channels),
	})
}

func channelsFromConfig(ch config.NotificationChannels) gin.H {
	return gin.H{
		"feishu":   toChannelView(ch.Feishu),
		"dingtalk": toChannelView(ch.Dingtalk),
		"wechat":   toChannelView(ch.Wechat),
	}
}

func (h *Handler) accessibleGroups(c *gin.Context) []group.Group {
	all := h.groups.List()
	u, ok := auth.CurrentUser(c)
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
	out := make([]group.Group, 0, len(ids))
	for _, g := range all {
		if _, ok := set[g.ID]; ok {
			out = append(out, g)
		}
	}
	return out
}

func (h *Handler) canAccessGroup(c *gin.Context, groupID string) bool {
	u, ok := auth.CurrentUser(c)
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
