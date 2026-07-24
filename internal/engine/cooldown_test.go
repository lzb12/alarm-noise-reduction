package engine

import (
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"smart-alert-aggregator/internal/alert"
	"smart-alert-aggregator/internal/config"
	"smart-alert-aggregator/internal/notifier"
	"smart-alert-aggregator/internal/redisx"
)

// Already-notified firing alerts within cooldown must not enter the aggregation buffer again.
func TestIngestDropsFiringWithinCooldown(t *testing.T) {
	cfg := tinyWindowCfg()
	cfg.Notification.Cooldown = config.Duration{Duration: time.Hour}

	var sent []alert.Message
	stub := notifierStub(func(m alert.Message) error {
		sent = append(sent, m)
		return nil
	})
	agg := NewAggregator(cfg, []notifier.Notifier{stub}, nil, nil, nil)

	first := hostAlert("DiskLatency", "172.16.91.61:9100", "warning")
	agg.Ingest([]alert.Alert{first})
	time.Sleep(80 * time.Millisecond)

	if len(sent) != 1 {
		t.Fatalf("want 1 first notify, got %d", len(sent))
	}

	// Same firing alert again (as rule evaluator would re-query)
	agg.Ingest([]alert.Alert{hostAlert("DiskLatency", "172.16.91.61:9100", "warning")})
	time.Sleep(80 * time.Millisecond)

	if len(sent) != 1 {
		t.Fatalf("within cooldown must not re-notify, got %d messages", len(sent))
	}

	agg.mu.Lock()
	buf := len(agg.buffer)
	agg.mu.Unlock()
	if buf != 0 {
		t.Fatalf("cooldown firing should not enter buffer, buffer=%d", buf)
	}
}

// New target under the same rule should still notify even inside cooldown.
func TestIngestAllowsNewTargetWithinCooldown(t *testing.T) {
	cfg := tinyWindowCfg()
	cfg.Notification.Cooldown = config.Duration{Duration: time.Hour}

	var sent []alert.Message
	stub := notifierStub(func(m alert.Message) error {
		sent = append(sent, m)
		return nil
	})
	agg := NewAggregator(cfg, []notifier.Notifier{stub}, nil, nil, nil)

	agg.Ingest([]alert.Alert{hostAlert("DiskLatency", "172.16.91.61:9100", "warning")})
	time.Sleep(80 * time.Millisecond)
	if len(sent) != 1 {
		t.Fatalf("want 1 first notify, got %d", len(sent))
	}

	agg.Ingest([]alert.Alert{hostAlert("DiskLatency", "172.16.91.62:9100", "warning")})
	time.Sleep(80 * time.Millisecond)
	if len(sent) != 2 {
		t.Fatalf("new target should notify, got %d messages", len(sent))
	}
	// Second message must be delta-only: the new host, not a re-digest of both.
	if strings.Contains(sent[1].RawText, "172.16.91.61") {
		t.Fatalf("second notify must not re-include cooling target 61, got:\n%s", sent[1].RawText)
	}
	if !strings.Contains(sent[1].RawText, "172.16.91.62") {
		t.Fatalf("second notify should include new target 62, got:\n%s", sent[1].RawText)
	}
}

// When an evaluator re-sends the full firing set (old + new), only the new site is notified.
func TestDeltaOnlyWhenFullFiringSetRequeried(t *testing.T) {
	cfg := tinyWindowCfg()
	cfg.Notification.Cooldown = config.Duration{Duration: time.Hour}

	var sent []alert.Message
	stub := notifierStub(func(m alert.Message) error {
		sent = append(sent, m)
		return nil
	})
	agg := NewAggregator(cfg, []notifier.Notifier{stub}, nil, nil, nil)

	agg.Ingest([]alert.Alert{
		hostAlert("DiskLatency", "172.16.91.61:9100", "warning"),
		hostAlert("DiskLatency", "172.16.91.62:9100", "warning"),
		hostAlert("DiskLatency", "172.16.91.63:9100", "warning"),
	})
	time.Sleep(80 * time.Millisecond)
	if len(sent) != 1 {
		t.Fatalf("want 1 first notify, got %d", len(sent))
	}

	// Same 3 still firing + one new host (typical PromQL re-eval payload)
	agg.Ingest([]alert.Alert{
		hostAlert("DiskLatency", "172.16.91.61:9100", "warning"),
		hostAlert("DiskLatency", "172.16.91.62:9100", "warning"),
		hostAlert("DiskLatency", "172.16.91.63:9100", "warning"),
		hostAlert("DiskLatency", "172.16.91.64:9100", "warning"),
	})
	time.Sleep(80 * time.Millisecond)
	if len(sent) != 2 {
		t.Fatalf("want delta notify, got %d messages", len(sent))
	}
	second := sent[1].RawText
	for _, old := range []string{"172.16.91.61", "172.16.91.62", "172.16.91.63"} {
		if strings.Contains(second, old) {
			t.Fatalf("delta notify must not include cooling %s:\n%s", old, second)
		}
	}
	if !strings.Contains(second, "172.16.91.64") {
		t.Fatalf("delta notify must include new 64:\n%s", second)
	}
}

// Redis-backed cooldown survives across Aggregator instances (simulates restart / multi-pod).
func TestRedisCooldownPersistsAcrossAggregators(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer mr.Close()
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer rdb.Close()
	cd := redisx.NewCooldownStore(redisx.NewFromRedis(rdb, "saa:"))

	cfg := tinyWindowCfg()
	cfg.Notification.Cooldown = config.Duration{Duration: time.Hour}

	var sent1 []alert.Message
	agg1 := NewAggregator(cfg, []notifier.Notifier{notifierStub(func(m alert.Message) error {
		sent1 = append(sent1, m)
		return nil
	})}, nil, nil, cd)

	agg1.Ingest([]alert.Alert{hostAlert("DiskLatency", "172.16.91.61:9100", "warning")})
	time.Sleep(80 * time.Millisecond)
	if len(sent1) != 1 {
		t.Fatalf("want 1 first notify, got %d", len(sent1))
	}

	var sent2 []alert.Message
	agg2 := NewAggregator(cfg, []notifier.Notifier{notifierStub(func(m alert.Message) error {
		sent2 = append(sent2, m)
		return nil
	})}, nil, nil, cd)
	agg2.Ingest([]alert.Alert{hostAlert("DiskLatency", "172.16.91.61:9100", "warning")})
	time.Sleep(80 * time.Millisecond)
	if len(sent2) != 0 {
		t.Fatalf("second aggregator must honor Redis cooldown, got %d", len(sent2))
	}
}
