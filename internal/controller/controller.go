// Package controller holds the HTTP handlers (the "C" in MVC). Handlers depend
// on the service layer for persistence/business logic and on the middleware
// package for authentication and permission checks.
package controller

import (
	"fmt"
	"net/http"
	"smart-alert-aggregator/internal/model"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"smart-alert-aggregator/internal/alertrule"
	"smart-alert-aggregator/internal/config"
	"smart-alert-aggregator/internal/engine"
	"smart-alert-aggregator/internal/middleware"
	"smart-alert-aggregator/internal/mute"
	"smart-alert-aggregator/internal/notifier"
	"smart-alert-aggregator/internal/service"
	"smart-alert-aggregator/internal/target"
)

// Handler serves dashboard APIs and mute management.
type Handler struct {
	cfg         *config.Config
	configPath  string
	overlayPath string
	aggregator  *engine.Aggregator
	mutes       *service.MuteService
	auth        *service.AuthService
	datasources *service.DatasourceService
	alertRules  *service.RuleService
	evaluator   *alertrule.Evaluator
	groups      *service.GroupService
	tags        *service.TagService
	discoverer  *target.Discoverer
}

func New(
	cfg *config.Config,
	configPath, overlayPath string,
	aggregator *engine.Aggregator,
	mutes *service.MuteService,
	authSvc *service.AuthService,
	dsSvc *service.DatasourceService,
	ruleSvc *service.RuleService,
	evaluator *alertrule.Evaluator,
	groupSvc *service.GroupService,
	tagSvc *service.TagService,
	discoverer *target.Discoverer,
) *Handler {
	return &Handler{
		cfg:         cfg,
		configPath:  configPath,
		overlayPath: overlayPath,
		aggregator:  aggregator,
		mutes:       mutes,
		auth:        authSvc,
		datasources: dsSvc,
		alertRules:  ruleSvc,
		evaluator:   evaluator,
		groups:      groupSvc,
		tags:        tagSvc,
		discoverer:  discoverer,
	}
}

// AuthMiddleware authenticates Bearer tokens (router mounts this; it does not
// expose the auth service to the router layer).
func (h *Handler) AuthMiddleware() gin.HandlerFunc {
	return middleware.Auth(h.auth)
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
	model.MuteRule
	Status string `json:"status"`
}

func (h *Handler) ListMutes(c *gin.Context) {
	now := time.Now()
	rules := h.mutes.List()
	out := make([]muteView, 0, len(rules))
	for _, r := range rules {
		out = append(out, muteView{MuteRule: r, Status: r.StatusAt(now)})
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
	WaitTime     string `json:"wait_time"`
	MaxWait      string `json:"max_wait"`
	ResolveWait  string `json:"resolve_wait"`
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
	WaitTime     string `json:"wait_time"`
	MaxWait      string `json:"max_wait"`
	ResolveWait  string `json:"resolve_wait"`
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

// TestNotification sends a sample alert-template message to one channel.
// Body: { "channel": "feishu|dingtalk|wechat", "webhook_url": "...", "group_id": "" }
// webhook_url 优先用请求体（便于保存前试发）；为空则回落已保存的全局/分组配置。
func (h *Handler) TestNotification(c *gin.Context) {
	var req struct {
		Channel    string `json:"channel"`
		WebhookURL string `json:"webhook_url"`
		GroupID    string `json:"group_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	channel := strings.ToLower(strings.TrimSpace(req.Channel))
	if channel == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请指定 channel（feishu / dingtalk / wechat）"})
		return
	}

	webhook := strings.TrimSpace(req.WebhookURL)
	if webhook == "" {
		ch := h.cfg.Notification.Channels
		if gid := strings.TrimSpace(req.GroupID); gid != "" {
			if !h.canAccessGroup(c, gid) {
				c.JSON(http.StatusForbidden, gin.H{"error": "无权访问该分组"})
				return
			}
			if g, ok := h.groups.Get(gid); ok {
				eff, _ := effectiveChannels(g, h.cfg.Notification.Channels)
				ch = eff
			}
		}
		switch channel {
		case "feishu":
			webhook = ch.Feishu.WebhookURL
		case "dingtalk":
			webhook = ch.Dingtalk.WebhookURL
		case "wechat":
			webhook = ch.Wechat.WebhookURL
		}
	}

	n, err := notifier.BuildOne(channel, webhook, h.cfg.Notification.Retry)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	msg := notifier.SampleAlertMessage(h.cfg.Notification.Cluster, h.cfg.Notification.MaxItems)
	if err := n.Send(msg); err != nil {
		c.JSON(http.StatusBadGateway, gin.H{
			"ok":      false,
			"channel": channel,
			"error":   err.Error(),
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"ok":      true,
		"channel": channel,
		"title":   msg.Title,
	})
}

func parsePositiveDuration(raw, field, example string) (config.Duration, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return config.Duration{}, fmt.Errorf("%s 不能为空，例如 %s", field, example)
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return config.Duration{}, fmt.Errorf("无效 %s，例如 %s", field, example)
	}
	if d <= 0 {
		return config.Duration{}, fmt.Errorf("%s 必须为正数", field)
	}
	return config.Duration{Duration: d}, nil
}

// parseOptionalDuration allows empty (inherit global); non-empty must be a positive duration.
func parseOptionalDuration(raw, field, example string) (config.Duration, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return config.Duration{}, nil
	}
	return parsePositiveDuration(raw, field, example)
}

func (h *Handler) UpdateNotification(c *gin.Context) {
	var req notificationUpdate
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	cooldown := h.cfg.Notification.Cooldown
	if strings.TrimSpace(req.Cooldown) != "" {
		d, err := parsePositiveDuration(req.Cooldown, "cooldown", "1h / 30m / 8h")
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		cooldown = d
	}

	agg := h.cfg.Aggregation
	if strings.TrimSpace(req.WaitTime) != "" {
		d, err := parsePositiveDuration(req.WaitTime, "wait_time", "30s / 60s / 1m")
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		agg.WaitTime = d
	}
	// Single aggregation window: max_wait / resolve_wait always follow wait_time.
	agg.MaxWait = agg.WaitTime
	agg.ResolveWait = agg.WaitTime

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
	h.aggregator.ApplyAggregation(agg)
	if err := config.SaveNotificationOverlay(h.overlayPath, n, agg); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "保存配置失败: " + err.Error()})
		return
	}

	// 将全局通道同步到未单独配置通道的业务分组
	synced, syncErr := h.groups.SyncChannelsToInheriting(n.Channels)
	if syncErr != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "同步分组通道失败: " + syncErr.Error()})
		return
	}

	view := h.notificationView()
	c.JSON(http.StatusOK, gin.H{
		"status":           "ok",
		"active_notifiers": active,
		"notification":     view,
		"groups_synced":    synced,
	})
}

func (h *Handler) notificationView() notificationView {
	n := h.cfg.Notification
	agg := h.cfg.Aggregation
	view := notificationView{
		Cluster:         n.Cluster,
		Cooldown:        n.Cooldown.Duration.String(),
		SendResolved:    n.SendResolved,
		MaxItems:        n.MaxItems,
		WaitTime:        agg.WaitTime.Duration.String(),
		MaxWait:         agg.MaxWait.Duration.String(),
		ResolveWait:     agg.ResolveWait.Duration.String(),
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
