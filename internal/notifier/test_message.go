package notifier

import (
	"fmt"
	"strings"
	"time"

	"smart-alert-aggregator/internal/alert"
	"smart-alert-aggregator/internal/config"
	"smart-alert-aggregator/internal/template"
)

// BuildOne creates a single notifier for the given channel name and webhook.
func BuildOne(channel, webhookURL string, retry config.RetryConfig) (Notifier, error) {
	webhookURL = strings.TrimSpace(webhookURL)
	if webhookURL == "" || looksLikePlaceholder(webhookURL) {
		return nil, fmt.Errorf("webhook 为空或仍为占位符（含 xxxx），请填写真实机器人地址")
	}
	switch channel {
	case "feishu":
		return NewFeishu(webhookURL, retry), nil
	case "dingtalk":
		return NewDingtalk(webhookURL, retry), nil
	case "wechat":
		return NewWechat(webhookURL, retry), nil
	default:
		return nil, fmt.Errorf("未知通道: %s（支持 feishu / dingtalk / wechat）", channel)
	}
}

// SampleAlertMessage renders a default alert-template message for channel testing.
func SampleAlertMessage(cluster string, maxItems int) alert.Message {
	if cluster == "" {
		cluster = "default"
	}
	now := time.Now()
	inc := alert.Incident{
		Type:       alert.IncidentRule,
		Title:      "通道测试",
		Source:     "ChannelTest",
		Severity:   "warning",
		Level:      "S3",
		Hostname:   "test-host",
		Host:       "10.0.0.1:9100",
		Job:        "node",
		Count:      1,
		FiredAt:    now.Add(-3 * time.Minute),
		Suggestion: "这是一条通知通道连通性测试，确认收到后可忽略。",
		Alerts: []alert.Alert{{
			Status: "firing",
			Labels: map[string]string{
				"alertname": "ChannelTest",
				"severity": "warning",
				"instance":  "10.0.0.1:9100",
				"hostname":  "test-host",
				"job":       "node",
			},
			Annotations: map[string]string{
				"summary":     "通知通道测试",
				"description": "验证飞书 / 钉钉 / 企业微信 webhook 是否可用",
				"value":       "1",
			},
			StartsAt: now.Add(-5 * time.Minute),
		}},
	}
	return template.NewRenderer(cluster, maxItems).Render(inc)
}
