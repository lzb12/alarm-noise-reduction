package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"smart-alert-aggregator/internal/alertrule"
	"smart-alert-aggregator/internal/auth"
	"smart-alert-aggregator/internal/config"
	"smart-alert-aggregator/internal/datasource"
	"smart-alert-aggregator/internal/engine"
	"smart-alert-aggregator/internal/group"
	"smart-alert-aggregator/internal/mute"
)

// Handler serves dashboard APIs and mute management.
type Handler struct {
	cfg         *config.Config
	configPath  string
	overlayPath string
	aggregator  *engine.Aggregator
	mutes       *mute.Store
	auth        *auth.Store
	datasources *datasource.Store
	alertRules  *alertrule.Store
	evaluator   *alertrule.Evaluator
	groups      *group.Store
}

func New(
	cfg *config.Config,
	configPath, overlayPath string,
	aggregator *engine.Aggregator,
	mutes *mute.Store,
	authStore *auth.Store,
	dsStore *datasource.Store,
	ruleStore *alertrule.Store,
	evaluator *alertrule.Evaluator,
	groupStore *group.Store,
) *Handler {
	return &Handler{
		cfg:         cfg,
		configPath:  configPath,
		overlayPath: overlayPath,
		aggregator:  aggregator,
		mutes:       mutes,
		auth:        authStore,
		datasources: dsStore,
		alertRules:  ruleStore,
		evaluator:   evaluator,
		groups:      groupStore,
	}
}

func (h *Handler) Register(router *gin.Engine) {
	api := router.Group("/api/v1")

	api.POST("/auth/login", h.Login)

	authed := api.Group("")
	authed.Use(h.auth.Middleware())
	{
		authed.POST("/auth/logout", h.Logout)
		authed.GET("/auth/me", h.Me)
		authed.POST("/auth/password", h.ChangePassword)
		authed.GET("/permissions", auth.RequirePerm(auth.PermPageUsers, auth.PermPageRoles), h.ListPermissions)

		authed.GET("/dashboard", auth.RequirePerm(auth.PermPageAlerts), h.Dashboard)
		authed.GET("/alerts/active", auth.RequirePerm(auth.PermPageAlerts), h.ActiveAlerts)
		authed.GET("/alerts/history", auth.RequirePerm(auth.PermPageHistory), h.History)

		authed.GET("/mutes", auth.RequirePerm(auth.PermPageMutes), h.ListMutes)
		authed.POST("/mutes", auth.RequirePerm(auth.PermPageMutes), h.CreateMute)
		authed.DELETE("/mutes/:id", auth.RequirePerm(auth.PermPageMutes), h.DeleteMute)

		authed.GET("/settings/notification", auth.RequirePerm(auth.PermPageChannels), h.GetNotification)
		authed.PUT("/settings/notification", auth.RequirePerm(auth.PermPageChannels), h.UpdateNotification)

		authed.POST("/aggregator/flush", auth.RequirePerm(auth.PermAggFlush), h.Flush)

		authed.GET("/datasources", auth.RequirePerm(auth.PermPageDatasources, auth.PermPageRules, auth.PermPageQuery), h.ListDatasources)
		authed.POST("/datasources", auth.RequirePerm(auth.PermPageDatasources), h.CreateDatasource)
		authed.POST("/datasources/test", auth.RequirePerm(auth.PermPageDatasources), h.ProbeDatasource)
		authed.PUT("/datasources/:id", auth.RequirePerm(auth.PermPageDatasources), h.UpdateDatasource)
		authed.DELETE("/datasources/:id", auth.RequirePerm(auth.PermPageDatasources), h.DeleteDatasource)
		authed.POST("/datasources/:id/test", auth.RequirePerm(auth.PermPageDatasources), h.TestDatasource)
		authed.GET("/datasources/:id/rules", auth.RequirePerm(auth.PermPageRules), h.ListPrometheusRules)

		authed.POST("/query", auth.RequirePerm(auth.PermPageQuery), h.QueryPromQL)

		authed.GET("/alert-rules", auth.RequirePerm(auth.PermPageRules), h.ListAlertRules)
		authed.POST("/alert-rules", auth.RequirePerm(auth.PermPageRules), h.CreateAlertRule)
		authed.POST("/alert-rules/batch", auth.RequirePerm(auth.PermPageRules), h.BatchAlertRules)
		authed.POST("/alert-rules/import", auth.RequirePerm(auth.PermPageRules), h.ImportPrometheusRules)
		authed.PUT("/alert-rules/:id", auth.RequirePerm(auth.PermPageRules), h.UpdateAlertRule)
		authed.DELETE("/alert-rules/:id", auth.RequirePerm(auth.PermPageRules), h.DeleteAlertRule)
		authed.POST("/alert-rules/:id/enabled", auth.RequirePerm(auth.PermPageRules), h.SetAlertRuleEnabled)

		authed.GET("/groups", auth.RequirePerm(auth.PermPageGroups, auth.PermPageRules, auth.PermPageChannels, auth.PermPageUsers, auth.PermPageRoles), h.ListGroups)
		authed.POST("/groups", auth.RequirePerm(auth.PermPageGroups), h.CreateGroup)
		authed.PUT("/groups/:id", auth.RequirePerm(auth.PermPageGroups), h.UpdateGroup)
		authed.DELETE("/groups/:id", auth.RequirePerm(auth.PermPageGroups), h.DeleteGroup)
		authed.GET("/groups/:id/channels", auth.RequirePerm(auth.PermPageChannels, auth.PermPageGroups), h.GetGroupChannels)
		authed.PUT("/groups/:id/channels", auth.RequirePerm(auth.PermPageChannels, auth.PermPageGroups), h.UpdateGroupChannels)

		authed.GET("/users", auth.RequirePerm(auth.PermPageUsers), h.ListUsers)
		authed.POST("/users", auth.RequirePerm(auth.PermPageUsers), h.CreateUser)
		authed.PUT("/users/:id", auth.RequirePerm(auth.PermPageUsers), h.UpdateUser)
		authed.DELETE("/users/:id", auth.RequirePerm(auth.PermPageUsers), h.DeleteUser)

		authed.GET("/roles", auth.RequirePerm(auth.PermPageRoles, auth.PermPageUsers), h.ListRoles)
		authed.POST("/roles", auth.RequirePerm(auth.PermPageRoles), h.CreateRole)
		authed.PUT("/roles/:id", auth.RequirePerm(auth.PermPageRoles), h.UpdateRole)
		authed.DELETE("/roles/:id", auth.RequirePerm(auth.PermPageRoles), h.DeleteRole)
	}
}

func (h *Handler) Dashboard(c *gin.Context) {
	snap := h.aggregator.Snapshot()
	c.JSON(http.StatusOK, snap)
}

func (h *Handler) ActiveAlerts(c *gin.Context) {
	snap := h.aggregator.Snapshot()
	c.JSON(http.StatusOK, gin.H{
		"count":  len(snap.ActiveAlerts),
		"alerts": snap.ActiveAlerts,
	})
}

func (h *Handler) History(c *gin.Context) {
	limit := 100
	offset := 0
	if v := c.Query("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			limit = n
		}
	}
	if v := c.Query("offset"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			offset = n
		}
	}
	events, total := h.aggregator.HistoryPage(limit, offset)
	c.JSON(http.StatusOK, gin.H{
		"count":  len(events),
		"total":  total,
		"limit":  limit,
		"offset": offset,
		"events": events,
	})
}

type muteView struct {
	mute.Rule
	Status string `json:"status"`
}

func (h *Handler) ListMutes(c *gin.Context) {
	now := time.Now()
	rules := h.mutes.List()
	out := make([]muteView, 0, len(rules))
	for _, r := range rules {
		out = append(out, muteView{Rule: r, Status: r.StatusAt(now)})
	}
	c.JSON(http.StatusOK, gin.H{
		"count": len(out),
		"mutes": out,
	})
}

func (h *Handler) CreateMute(c *gin.Context) {
	var req mute.CreateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	rule, err := h.mutes.Add(req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, gin.H{
		"mute":   rule,
		"status": rule.StatusAt(time.Now()),
	})
}

func (h *Handler) DeleteMute(c *gin.Context) {
	id := c.Param("id")
	if !h.mutes.Delete(id) {
		c.JSON(http.StatusNotFound, gin.H{"error": "mute not found"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "deleted", "id": id})
}

func (h *Handler) Flush(c *gin.Context) {
	go h.aggregator.FlushNow()
	c.JSON(http.StatusOK, gin.H{"status": "flushing"})
}

type channelView struct {
	Enabled    bool   `json:"enabled"`
	WebhookURL string `json:"webhook_url"`
	Active     bool   `json:"active"`
}

type notificationView struct {
	Cluster      string `json:"cluster"`
	Cooldown     string `json:"cooldown"`
	SendResolved bool   `json:"send_resolved"`
	MaxItems     int    `json:"max_items"`
	Channels     struct {
		Feishu   channelView `json:"feishu"`
		Dingtalk channelView `json:"dingtalk"`
		Wechat   channelView `json:"wechat"`
	} `json:"channels"`
	ActiveNotifiers []string `json:"active_notifiers"`
	ConfigPath      string   `json:"config_path"`
}

type notificationUpdate struct {
	Cluster      string `json:"cluster"`
	Cooldown     string `json:"cooldown"`
	SendResolved bool   `json:"send_resolved"`
	MaxItems     int    `json:"max_items"`
	Channels     struct {
		Feishu   channelUpdate `json:"feishu"`
		Dingtalk channelUpdate `json:"dingtalk"`
		Wechat   channelUpdate `json:"wechat"`
	} `json:"channels"`
}

type channelUpdate struct {
	Enabled    bool   `json:"enabled"`
	WebhookURL string `json:"webhook_url"`
}

func (h *Handler) GetNotification(c *gin.Context) {
	c.JSON(http.StatusOK, h.notificationView())
}

func (h *Handler) UpdateNotification(c *gin.Context) {
	var req notificationUpdate
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	cooldown := h.cfg.Notification.Cooldown
	if strings.TrimSpace(req.Cooldown) != "" {
		d, err := time.ParseDuration(req.Cooldown)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "无效 cooldown，例如 1h / 30m / 8h"})
			return
		}
		if d <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "cooldown 必须为正数"})
			return
		}
		cooldown = config.Duration{Duration: d}
	}

	n := h.cfg.Notification
	if strings.TrimSpace(req.Cluster) != "" {
		n.Cluster = strings.TrimSpace(req.Cluster)
	}
	n.Cooldown = cooldown
	n.SendResolved = req.SendResolved
	if req.MaxItems > 0 {
		n.MaxItems = req.MaxItems
	}
	n.Channels.Feishu = config.ChannelConfig{
		Enabled:    req.Channels.Feishu.Enabled,
		WebhookURL: strings.TrimSpace(req.Channels.Feishu.WebhookURL),
	}
	n.Channels.Dingtalk = config.ChannelConfig{
		Enabled:    req.Channels.Dingtalk.Enabled,
		WebhookURL: strings.TrimSpace(req.Channels.Dingtalk.WebhookURL),
	}
	n.Channels.Wechat = config.ChannelConfig{
		Enabled:    req.Channels.Wechat.Enabled,
		WebhookURL: strings.TrimSpace(req.Channels.Wechat.WebhookURL),
	}

	active := h.aggregator.ApplyNotification(n)
	if err := config.SaveNotificationOverlay(h.overlayPath, n); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "保存配置失败: " + err.Error()})
		return
	}

	view := h.notificationView()
	c.JSON(http.StatusOK, gin.H{
		"status":           "ok",
		"active_notifiers": active,
		"notification":     view,
	})
}

func (h *Handler) notificationView() notificationView {
	n := h.cfg.Notification
	view := notificationView{
		Cluster:         n.Cluster,
		Cooldown:        n.Cooldown.Duration.String(),
		SendResolved:    n.SendResolved,
		MaxItems:        n.MaxItems,
		ActiveNotifiers: h.aggregator.Snapshot().Notifiers,
		ConfigPath:      h.overlayPath,
	}
	view.Channels.Feishu = toChannelView(n.Channels.Feishu)
	view.Channels.Dingtalk = toChannelView(n.Channels.Dingtalk)
	view.Channels.Wechat = toChannelView(n.Channels.Wechat)
	return view
}

func toChannelView(ch config.ChannelConfig) channelView {
	return channelView{
		Enabled:    ch.Enabled,
		WebhookURL: ch.WebhookURL,
		Active:     ch.Enabled && ch.WebhookURL != "" && !strings.Contains(ch.WebhookURL, "xxxx"),
	}
}
