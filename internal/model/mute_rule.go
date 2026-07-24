package model

import (
	"strconv"
	"strings"
	"time"
)

// LabelMatcher is one event-label condition (AND with siblings).
type LabelMatcher struct {
	Key   string `json:"key"`
	Op    string `json:"op"` // == != =~ !~ in not_in
	Value string `json:"value"`
}

// PeriodicWindow is a recurring mute window.
// Weekdays: 1=周一 … 7=周日. StartTime/EndTime: "HH:MM" (local).
// If EndTime <= StartTime, the window crosses midnight.
type PeriodicWindow struct {
	Weekdays  []int  `json:"weekdays"`
	StartTime string `json:"start_time"`
	EndTime   string `json:"end_time"`
}

// MuteRule suppresses notifications matching filters (table "mute_rules").
// Fixed: [StartsAt, ExpiresAt). Periodic: active when now falls in any PeriodicWindows.
type MuteRule struct {
	ID        string `json:"id" gorm:"primaryKey"`
	AlertName string `json:"alertname"`
	Instance  string `json:"instance,omitempty"`
	Hostname  string `json:"hostname,omitempty"`
	Matchers  map[string]string `json:"matchers,omitempty" gorm:"serializer:json"`

	Tags             []string         `json:"tags,omitempty" gorm:"serializer:json"`
	DatasourceType   string           `json:"datasource_type,omitempty"`
	DatasourceIDs    []string         `json:"datasource_ids,omitempty" gorm:"serializer:json"`
	Severities       []string         `json:"severities,omitempty" gorm:"serializer:json"`
	LabelMatchers    []LabelMatcher   `json:"label_matchers,omitempty" gorm:"serializer:json"`
	TimeType         string           `json:"time_type,omitempty"` // fixed | periodic
	Duration         string           `json:"duration,omitempty"`  // display/legacy
	PeriodicWindows  []PeriodicWindow `json:"periodic_windows,omitempty" gorm:"serializer:json"`

	Reason    string     `json:"reason"`
	CreatedAt time.Time  `json:"created_at"`
	StartsAt  *time.Time `json:"starts_at,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

func (MuteRule) TableName() string { return "mute_rules" }

func (r MuteRule) ActiveAt(now time.Time) bool {
	if strings.EqualFold(r.TimeType, "periodic") {
		return r.inAnyPeriodicWindow(now)
	}
	if r.StartsAt != nil && now.Before(*r.StartsAt) {
		return false
	}
	if r.ExpiresAt != nil && !r.ExpiresAt.After(now) {
		return false
	}
	return true
}

func (r MuteRule) StatusAt(now time.Time) string {
	if strings.EqualFold(r.TimeType, "periodic") {
		if r.inAnyPeriodicWindow(now) {
			return "active"
		}
		return "idle"
	}
	if r.ExpiresAt != nil && !r.ExpiresAt.After(now) {
		return "expired"
	}
	if r.StartsAt != nil && now.Before(*r.StartsAt) {
		return "scheduled"
	}
	return "active"
}

func (r MuteRule) inAnyPeriodicWindow(now time.Time) bool {
	if len(r.PeriodicWindows) == 0 {
		return false
	}
	for _, w := range r.PeriodicWindows {
		if periodicWindowMatches(w, now) {
			return true
		}
	}
	return false
}

func periodicWindowMatches(w PeriodicWindow, now time.Time) bool {
	if len(w.Weekdays) == 0 {
		return false
	}
	startMin, ok1 := parseHHMM(w.StartTime)
	endMin, ok2 := parseHHMM(w.EndTime)
	if !ok1 || !ok2 {
		return false
	}
	cur := now.Hour()*60 + now.Minute()
	wd := weekdayCN(now.Weekday()) // 1..7

	if endMin > startMin {
		// same-day window
		if !containsInt(w.Weekdays, wd) {
			return false
		}
		return cur >= startMin && cur < endMin
	}
	if endMin == startMin {
		// full day on selected weekdays
		return containsInt(w.Weekdays, wd)
	}
	// crosses midnight: [start, 24:00) on day D OR [00:00, end) on day D+1
	if containsInt(w.Weekdays, wd) && cur >= startMin {
		return true
	}
	prev := wd - 1
	if prev < 1 {
		prev = 7
	}
	return containsInt(w.Weekdays, prev) && cur < endMin
}

func weekdayCN(d time.Weekday) int {
	// time.Sunday=0 → 7; Monday=1 → 1 … Saturday=6 → 6
	if d == time.Sunday {
		return 7
	}
	return int(d)
}

func parseHHMM(s string) (int, bool) {
	s = strings.TrimSpace(s)
	parts := strings.Split(s, ":")
	if len(parts) < 2 {
		return 0, false
	}
	h, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, false
	}
	return h*60 + m, true
}

func containsInt(list []int, v int) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
