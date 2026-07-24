package engine

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"smart-alert-aggregator/internal/alert"
	"smart-alert-aggregator/internal/config"
	"smart-alert-aggregator/internal/model"
	"smart-alert-aggregator/internal/notifier"
	"smart-alert-aggregator/internal/service"
	"smart-alert-aggregator/internal/tag"
)

func tinyWindowCfg() *config.Config {
	cfg := config.Default()
	cfg.Aggregation.WaitTime = config.Duration{Duration: 20 * time.Millisecond}
	cfg.Notification.Cooldown = config.Duration{Duration: time.Hour}
	return cfg
}

func hostAlert(name, instance, severity string) alert.Alert {
	if severity == "" {
		severity = "warning"
	}
	return alert.Alert{
		Status:      "firing",
		Fingerprint: name + "|" + instance,
		Labels: map[string]string{
			"alertname": name, "instance": instance,
			"job": "node_exporter", "severity": severity,
		},
		Annotations: map[string]string{"value": "1", "description": name},
	}
}

func newTagServiceWith(t *testing.T, tg tag.Request) *service.TagService {
	t.Helper()
	db, err := model.Open(filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	s, err := service.NewTagService(db, "")
	if err != nil {
		t.Fatalf("tag service: %v", err)
	}
	if _, err := s.Create(tg); err != nil {
		t.Fatalf("create tag: %v", err)
	}
	return s
}

// Alerts under one tag collapse into a single digest using highest alert-rule severity.
func TestTagDigestHighestSeverityAndMerge(t *testing.T) {
	cfg := tinyWindowCfg()
	tags := newTagServiceWith(t, tag.Request{
		Name:    "core",
		GroupID: "group-default",
		Targets: []string{"instance:10.0.0.1", "instance:10.0.0.2"},
	})

	var sent []alert.Message
	stub := notifierStub(func(m alert.Message) error { sent = append(sent, m); return nil })
	agg := NewAggregator(cfg, []notifier.Notifier{stub}, nil, nil, nil)
	agg.SetTags(tags)

	agg.Ingest([]alert.Alert{
		hostAlert("RuleA", "10.0.0.1:9100", "info"),
		hostAlert("RuleB", "10.0.0.1:9100", "critical"),
		hostAlert("RuleC", "10.0.0.2:9100", "warning"),
	})
	time.Sleep(80 * time.Millisecond)

	if len(sent) != 1 {
		t.Fatalf("want 1 merged tag message, got %d", len(sent))
	}
	m := sent[0]
	if !strings.Contains(m.Title, "标签分组") || !strings.Contains(m.Title, "core") {
		t.Fatalf("want tag title, got %q", m.Title)
	}
	if !strings.Contains(m.RawText, "标签分组") || !strings.Contains(m.RawText, "core") {
		t.Fatalf("body should include 标签分组:\n%s", m.RawText)
	}
	if !strings.Contains(m.RawText, "taggroup=core") {
		t.Fatalf("事件标签 should include taggroup=core:\n%s", m.RawText)
	}
	if !strings.Contains(m.RawText, "告警规则") {
		t.Fatalf("body should list 告警规则:\n%s", m.RawText)
	}
	if !strings.Contains(m.RawText, "告警对象") {
		t.Fatalf("body should list 告警对象:\n%s", m.RawText)
	}
	// critical → S1 in renderer
	if !strings.Contains(m.RawText, "S1 Triggered") {
		t.Fatalf("want highest severity mapped to S1, got:\n%s", m.RawText)
	}
	for _, rule := range []string{"RuleA", "RuleB", "RuleC"} {
		if !strings.Contains(m.RawText, rule) {
			t.Fatalf("digest missing rule %s:\n%s", rule, m.RawText)
		}
	}
}

// Alerts under one 标签分组 are always merged into a single digest.
func TestTagFewAlertsStillMergedByTag(t *testing.T) {
	cfg := tinyWindowCfg()
	tags := newTagServiceWith(t, tag.Request{
		Name:    "core",
		GroupID: "group-default",
		Targets: []string{"instance:10.0.0.1"},
	})

	var sent []alert.Message
	stub := notifierStub(func(m alert.Message) error { sent = append(sent, m); return nil })
	agg := NewAggregator(cfg, []notifier.Notifier{stub}, nil, nil, nil)
	agg.SetTags(tags)

	agg.Ingest([]alert.Alert{
		hostAlert("RuleA", "10.0.0.1:9100", "critical"),
		hostAlert("RuleB", "10.0.0.1:9100", "warning"),
	})
	time.Sleep(80 * time.Millisecond)

	if len(sent) != 1 {
		t.Fatalf("want 1 merged tag message, got %d", len(sent))
	}
	m := sent[0]
	if !strings.Contains(m.Title, "标签分组") || !strings.Contains(m.Title, "core") {
		t.Fatalf("want 标签分组 title, got %q", m.Title)
	}
	if !strings.Contains(m.RawText, "S1 Triggered") {
		t.Fatalf("want highest severity S1, got:\n%s", m.RawText)
	}
	if !strings.Contains(m.RawText, "RuleA") || !strings.Contains(m.RawText, "RuleB") {
		t.Fatalf("want both rules listed:\n%s", m.RawText)
	}
}

// Alerts whose target is not in any tag fall back to legacy aggregation.
func TestUntaggedFallsBackToLegacy(t *testing.T) {
	cfg := tinyWindowCfg()
	tags := newTagServiceWith(t, tag.Request{
		Name:    "core",
		GroupID: "group-default",
		Targets: []string{"instance:10.0.0.1"},
	})

	var sent []alert.Message
	stub := notifierStub(func(m alert.Message) error { sent = append(sent, m); return nil })
	agg := NewAggregator(cfg, []notifier.Notifier{stub}, nil, nil, nil)
	agg.SetTags(tags)

	agg.Ingest([]alert.Alert{hostAlert("RuleA", "10.9.9.9:9100", "warning")})
	time.Sleep(80 * time.Millisecond)

	if len(sent) != 1 {
		t.Fatalf("want 1 legacy message, got %d", len(sent))
	}
	if strings.Contains(sent[0].Title, "标签分组") || strings.Contains(sent[0].Title, "标签告警") {
		t.Fatalf("untagged alert should not be a tag digest: %q", sent[0].Title)
	}
}
