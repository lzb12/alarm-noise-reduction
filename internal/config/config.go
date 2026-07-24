package config

import (
	"fmt"
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Server       ServerConfig       `yaml:"server"`
	Database     DatabaseConfig     `yaml:"database"`
	Redis        RedisConfig        `yaml:"redis"`
	Aggregation  AggregationConfig  `yaml:"aggregation"`
	Blackbox     BlackboxConfig     `yaml:"blackbox"`
	HostFailure  HostFailureConfig  `yaml:"host_failure"`
	Severity     SeverityConfig     `yaml:"severity"`
	Notification NotificationConfig `yaml:"notification"`
	Mute         MuteConfig         `yaml:"mute"`
	Auth         AuthConfig         `yaml:"auth"`
	Datasource   DatasourceConfig   `yaml:"datasource"`
	AlertRule    AlertRuleConfig    `yaml:"alert_rule"`
	Group        GroupConfig        `yaml:"group"`
	Tag          TagConfig          `yaml:"tag"`
	History      HistoryConfig      `yaml:"history"`
}

// DatabaseConfig is the shared GORM/SQLite database used by auth, groups, tags,
// datasources, alert rules and mute rules. History remains on its own SQLite
// file (HistoryConfig.DBPath) for compatibility.
type DatabaseConfig struct {
	Path string `yaml:"path"` // e.g. data/app.db
}

// RedisConfig is required for sessions and notify cooldown dedupe.
type RedisConfig struct {
	Enabled   bool   `yaml:"enabled"`
	Addr      string `yaml:"addr"`
	Password  string `yaml:"password"`
	DB        int    `yaml:"db"`
	KeyPrefix string `yaml:"key_prefix"` // default saa:
}

type ServerConfig struct {
	Port        int      `yaml:"port"`
	UIDir       string   `yaml:"ui_dir"`       // Vue dist dir served by Gin (same origin); empty = API only
	CORSOrigins []string `yaml:"cors_origins"` // for Vite dev (localhost:5173); empty = defaults
}

type AggregationConfig struct {
	WaitTime    Duration `yaml:"wait_time"`    // idle debounce after last alert (firing)
	MaxWait     Duration `yaml:"max_wait"`     // force flush after first alert in window
	ResolveWait Duration `yaml:"resolve_wait"` // idle debounce for recovery-only batches
}

type BlackboxConfig struct {
	Enabled         bool                  `yaml:"enabled"`
	DomainThreshold DomainThresholdConfig `yaml:"domain_threshold"`
}

type DomainThresholdConfig struct {
	Critical int `yaml:"critical"`
}

type HostFailureConfig struct {
	CriticalAlerts []string `yaml:"critical_alerts"`
}

type SeverityConfig struct {
	Rules []SeverityRule `yaml:"rules"`
}

type SeverityRule struct {
	Condition SeverityCondition `yaml:"condition"`
	Level     string            `yaml:"level"`
}

type SeverityCondition struct {
	DomainCount string `yaml:"domain_count"`
}

type NotificationConfig struct {
	Cluster      string               `yaml:"cluster"` // 告警集群显示名
	MaxItems     int                  `yaml:"max_items"`
	Cooldown     Duration             `yaml:"cooldown"`      // 相同 alertname 重复告警抑制时间
	SendResolved bool                 `yaml:"send_resolved"` // 是否发送恢复通知
	Retry        RetryConfig          `yaml:"retry"`
	Channels     NotificationChannels `yaml:"channels"`
}

type RetryConfig struct {
	Count    int      `yaml:"count"`
	Interval Duration `yaml:"interval"`
}

type NotificationChannels struct {
	Feishu   ChannelConfig `yaml:"feishu"`
	Dingtalk ChannelConfig `yaml:"dingtalk"`
	Wechat   ChannelConfig `yaml:"wechat"`
}

type ChannelConfig struct {
	Enabled    bool   `yaml:"enabled"`
	WebhookURL string `yaml:"webhook_url"`
}

type MuteConfig struct {
	StorePath string `yaml:"store_path"` // JSON persistence path for mute rules
}

type AuthConfig struct {
	StorePath  string   `yaml:"store_path"`  // users / roles / sessions JSON
	SessionTTL Duration `yaml:"session_ttl"` // bearer session lifetime
}

type DatasourceConfig struct {
	StorePath string `yaml:"store_path"` // Prometheus data sources JSON
}

type AlertRuleConfig struct {
	StorePath    string   `yaml:"store_path"`    // custom alert rules JSON
	EvalInterval Duration `yaml:"eval_interval"` // PromQL evaluation interval
}

type GroupConfig struct {
	StorePath string `yaml:"store_path"` // business groups JSON
}

type TagConfig struct {
	StorePath string `yaml:"store_path"` // target tags JSON
}

type HistoryConfig struct {
	DBPath     string `yaml:"db_path"`     // SQLite path for alert history
	RetainDays int    `yaml:"retain_days"` // delete older records
}

// Duration wraps time.Duration for YAML unmarshaling of values like "30s".
type Duration struct {
	time.Duration
}

func (d *Duration) UnmarshalYAML(value *yaml.Node) error {
	var s string
	if err := value.Decode(&s); err != nil {
		return err
	}
	parsed, err := time.ParseDuration(s)
	if err != nil {
		return fmt.Errorf("invalid duration %q: %w", s, err)
	}
	d.Duration = parsed
	return nil
}

func (d Duration) MarshalYAML() (interface{}, error) {
	if d.Duration == 0 {
		return "0s", nil
	}
	return d.Duration.String(), nil
}

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}

	cfg := Default()
	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	cfg.applyDefaults()
	return cfg, nil
}

// Save writes the config back to path (used by Web UI settings).
// On Docker file bind-mounts, rename(tmp → target) fails with "device or resource busy";
// we fall back to in-place overwrite in that case.
func (c *Config) Save(path string) error {
	if path == "" {
		return fmt.Errorf("config path is empty")
	}
	c.applyDefaults()
	data, err := yaml.Marshal(c)
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}

	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err == nil {
		if err := os.Rename(tmp, path); err == nil {
			return nil
		}
		_ = os.Remove(tmp)
		// fall through: common when path is a Docker bind-mounted file
	}

	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	return nil
}

func Default() *Config {
	return &Config{
		Server: ServerConfig{
			Port:  8088,
			UIDir: "web/dist",
		},
		Database: DatabaseConfig{Path: "data/app.db"},
		Redis: RedisConfig{
			Enabled:   true,
			Addr:      "127.0.0.1:6379",
			KeyPrefix: "saa:",
		},
		Aggregation: AggregationConfig{
			WaitTime:    Duration{Duration: 60 * time.Second},
			MaxWait:     Duration{Duration: 60 * time.Second},
			ResolveWait: Duration{Duration: 60 * time.Second},
		},
		Blackbox: BlackboxConfig{
			Enabled: true,
			DomainThreshold: DomainThresholdConfig{
				Critical: 2,
			},
		},
		HostFailure: HostFailureConfig{
			CriticalAlerts: []string{
				"NodeDown",
				"TargetDown",
				"PrometheusTargetMissing",
				"InstanceDown",
			},
		},
		Severity: SeverityConfig{
			Rules: []SeverityRule{
				{
					Condition: SeverityCondition{DomainCount: ">=2"},
					Level:     "critical",
				},
			},
		},
		Notification: NotificationConfig{
			Cluster:      "default",
			MaxItems:     10,
			Cooldown:     Duration{Duration: 2 * time.Hour},
			SendResolved: true,
			Retry: RetryConfig{
				Count:    3,
				Interval: Duration{Duration: 5 * time.Second},
			},
		},
		Mute: MuteConfig{
			StorePath: "data/mutes.json",
		},
		Auth: AuthConfig{
			StorePath:  "data/auth.json",
			SessionTTL: Duration{Duration: 8 * time.Hour},
		},
		Datasource: DatasourceConfig{
			StorePath: "data/datasources.json",
		},
		AlertRule: AlertRuleConfig{
			StorePath:    "data/alert_rules.json",
			EvalInterval: Duration{Duration: 30 * time.Second},
		},
		Group: GroupConfig{
			StorePath: "data/groups.json",
		},
		Tag: TagConfig{
			StorePath: "data/tags.json",
		},
		History: HistoryConfig{
			DBPath:     "data/history.db",
			RetainDays: 90,
		},
	}
}

func (c *Config) applyDefaults() {
	if c.Server.Port == 0 {
		c.Server.Port = 8088
	}
	if c.Server.UIDir == "" {
		c.Server.UIDir = "web/dist"
	}
	if len(c.Server.CORSOrigins) == 0 {
		c.Server.CORSOrigins = []string{"http://localhost:5173", "http://127.0.0.1:5173"}
	}
	if c.Database.Path == "" {
		c.Database.Path = "data/app.db"
	}
	if c.Redis.Addr == "" {
		c.Redis.Addr = "127.0.0.1:6379"
	}
	if c.Redis.KeyPrefix == "" {
		c.Redis.KeyPrefix = "saa:"
	}
	if c.Aggregation.WaitTime.Duration == 0 {
		c.Aggregation.WaitTime = Duration{Duration: 60 * time.Second}
	}
	// Single aggregation window: max_wait / resolve_wait follow wait_time.
	c.Aggregation.MaxWait = Duration{Duration: c.Aggregation.WaitTime.Duration}
	c.Aggregation.ResolveWait = Duration{Duration: c.Aggregation.WaitTime.Duration}
	if c.Blackbox.DomainThreshold.Critical == 0 {
		c.Blackbox.DomainThreshold.Critical = 2
	}
	if len(c.HostFailure.CriticalAlerts) == 0 {
		c.HostFailure.CriticalAlerts = []string{
			"NodeDown",
			"TargetDown",
			"PrometheusTargetMissing",
			"InstanceDown",
		}
	}
	if c.Notification.Cluster == "" {
		c.Notification.Cluster = "default"
	}
	if c.Notification.MaxItems == 0 {
		c.Notification.MaxItems = 10
	}
	if c.Notification.Cooldown.Duration == 0 {
		c.Notification.Cooldown = Duration{Duration: 2 * time.Hour}
	}
	if c.Notification.Retry.Count == 0 {
		c.Notification.Retry.Count = 3
	}
	if c.Notification.Retry.Interval.Duration == 0 {
		c.Notification.Retry.Interval = Duration{Duration: 5 * time.Second}
	}
	if c.Mute.StorePath == "" {
		c.Mute.StorePath = "data/mutes.json"
	}
	if c.Auth.StorePath == "" {
		c.Auth.StorePath = "data/auth.json"
	}
	if c.Auth.SessionTTL.Duration == 0 {
		c.Auth.SessionTTL = Duration{Duration: 8 * time.Hour}
	}
	if c.Datasource.StorePath == "" {
		c.Datasource.StorePath = "data/datasources.json"
	}
	if c.AlertRule.StorePath == "" {
		c.AlertRule.StorePath = "data/alert_rules.json"
	}
	if c.AlertRule.EvalInterval.Duration == 0 {
		c.AlertRule.EvalInterval = Duration{Duration: 30 * time.Second}
	}
	if c.Group.StorePath == "" {
		c.Group.StorePath = "data/groups.json"
	}
	if c.Tag.StorePath == "" {
		c.Tag.StorePath = "data/tags.json"
	}
	if c.History.DBPath == "" {
		c.History.DBPath = "data/history.db"
	}
	if c.History.RetainDays <= 0 {
		c.History.RetainDays = 90
	}
}

func (c *Config) IsHostFailureAlert(alertname string) bool {
	for _, name := range c.HostFailure.CriticalAlerts {
		if name == alertname {
			return true
		}
	}
	return false
}
