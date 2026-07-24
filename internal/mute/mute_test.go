package mute_test

import (
	"testing"
	"time"

	"smart-alert-aggregator/internal/alert"
	"smart-alert-aggregator/internal/model"
	"smart-alert-aggregator/internal/mute"
)

func TestMatchLabelOps(t *testing.T) {
	now := time.Now()
	a := alert.Alert{Labels: map[string]string{
		"alertname": "HostHighCpuLoad",
		"instance":  "10.0.0.1:9100",
		"job":       "node",
		"severity": "warning",
	}}

	rules := []model.MuteRule{{
		ID:         "m1",
		AlertName:  "HostHighCpuLoad",
		Instance:   "10.0.0.1:9100",
		Severities: []string{"warning"},
		TimeType:   "fixed",
		LabelMatchers: []model.LabelMatcher{
			{Key: "rulename", Op: "==", Value: "HostHighCpuLoad"},
			{Key: "instance", Op: "in", Value: "10.0.0.1:9100,10.0.0.2:9100"},
			{Key: "job", Op: "!=", Value: "blackbox"},
		},
		CreatedAt: now,
	}}

	if mute.MatchRules(rules, a, now) == nil {
		t.Fatal("expected match")
	}

	a.Labels["instance"] = "10.0.0.9:9100"
	if mute.MatchRules(rules, a, now) != nil {
		t.Fatal("expected no match for other instance")
	}
}

func TestPeriodicActiveAt(t *testing.T) {
	// Wednesday 10:30
	now := time.Date(2026, 7, 22, 10, 30, 0, 0, time.Local) // Wed
	r := model.MuteRule{
		TimeType: "periodic",
		PeriodicWindows: []model.PeriodicWindow{{
			Weekdays:  []int{3}, // Wed
			StartTime: "09:00",
			EndTime:   "12:00",
		}},
	}
	if !r.ActiveAt(now) {
		t.Fatal("expected active in window")
	}
	outside := time.Date(2026, 7, 22, 13, 0, 0, 0, time.Local)
	if r.ActiveAt(outside) {
		t.Fatal("expected inactive outside window")
	}
	thursday := time.Date(2026, 7, 23, 10, 30, 0, 0, time.Local)
	if r.ActiveAt(thursday) {
		t.Fatal("expected inactive on other weekday")
	}
}
