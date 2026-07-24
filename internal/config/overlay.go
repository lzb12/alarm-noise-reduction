package config

import (
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// NotificationOverlayPath returns the UI-editable notification settings file.
// Kept under the same directory as mute store so Docker only needs a writable data volume.
func NotificationOverlayPath(muteStorePath string) string {
	dir := filepath.Dir(muteStorePath)
	if dir == "" || dir == "." {
		return filepath.Join("data", "notification.yaml")
	}
	return filepath.Join(dir, "notification.yaml")
}

// UIOverlay is the Web-editable settings persisted under data/notification.yaml.
// Notification fields stay flat for backward compatibility; aggregation is nested.
type UIOverlay struct {
	NotificationConfig `yaml:",inline"`
	Aggregation        *AggregationConfig `yaml:"aggregation,omitempty"`
}

// ApplyNotificationOverlay overlays Web-saved settings onto cfg if the file exists.
func ApplyNotificationOverlay(path string, cfg *Config) (bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, fmt.Errorf("read notification overlay: %w", err)
	}
	if len(data) == 0 {
		return false, nil
	}
	var o UIOverlay
	if err := yaml.Unmarshal(data, &o); err != nil {
		return false, fmt.Errorf("parse notification overlay: %w", err)
	}
	n := o.NotificationConfig
	// Preserve retry defaults if overlay omitted them.
	if n.Retry.Count == 0 {
		n.Retry.Count = cfg.Notification.Retry.Count
	}
	if n.Retry.Interval.Duration == 0 {
		n.Retry.Interval = cfg.Notification.Retry.Interval
	}
	cfg.Notification = n
	if o.Aggregation != nil {
		agg := *o.Aggregation
		if agg.WaitTime.Duration > 0 {
			cfg.Aggregation.WaitTime = agg.WaitTime
		}
		if agg.MaxWait.Duration > 0 {
			cfg.Aggregation.MaxWait = agg.MaxWait
		}
		if agg.ResolveWait.Duration > 0 {
			cfg.Aggregation.ResolveWait = agg.ResolveWait
		}
	}
	cfg.applyDefaults()
	return true, nil
}

// SaveNotificationOverlay persists notification + aggregation settings for the Web UI.
func SaveNotificationOverlay(path string, n NotificationConfig, agg AggregationConfig) error {
	if path == "" {
		return fmt.Errorf("notification overlay path is empty")
	}
	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("mkdir notification overlay: %w", err)
		}
	}
	o := UIOverlay{
		NotificationConfig: n,
		Aggregation: &AggregationConfig{
			WaitTime:    agg.WaitTime,
			MaxWait:     agg.MaxWait,
			ResolveWait: agg.ResolveWait,
		},
	}
	data, err := yaml.Marshal(o)
	if err != nil {
		return fmt.Errorf("marshal notification overlay: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		if werr := os.WriteFile(path, data, 0o644); werr != nil {
			return fmt.Errorf("write notification overlay: %w", err)
		}
		return nil
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		if werr := os.WriteFile(path, data, 0o644); werr != nil {
			return fmt.Errorf("write notification overlay: %w", werr)
		}
	}
	return nil
}
