// Package mute defines mute-rule matching against alerts.
// The GORM entity is model.MuteRule; persistence lives in internal/service.
package mute

import (
	"regexp"
	"strings"
	"time"

	"smart-alert-aggregator/internal/alert"
	"smart-alert-aggregator/internal/model"
)

// CreateRequest is the API payload for adding a mute rule.
type CreateRequest struct {
	AlertName string `json:"alertname"`
	Instance  string `json:"instance"`
	Hostname  string `json:"hostname"`
	Matchers  map[string]string `json:"matchers"`

	DatasourceType string               `json:"datasource_type"`
	DatasourceIDs  []string             `json:"datasource_ids"`
	Severities     []string             `json:"severities"`
	LabelMatchers  []model.LabelMatcher `json:"label_matchers"`
	Tags           []string             `json:"tags"`
	TimeType       string               `json:"time_type"` // fixed | periodic
	Duration       string               `json:"duration"`
	PeriodicWindows []model.PeriodicWindow `json:"periodic_windows"`
	Reason         string               `json:"reason"`
	StartsAt       *time.Time           `json:"starts_at"`
	ExpiresAt      *time.Time           `json:"expires_at"`
}

// MatchRules returns the first currently-active rule that matches the alert, or nil.
func MatchRules(rules []model.MuteRule, a alert.Alert, now time.Time) *model.MuteRule {
	for i := range rules {
		r := &rules[i]
		if !r.ActiveAt(now) {
			continue
		}
		if ruleMatches(r, a) {
			cp := *r
			return &cp
		}
	}
	return nil
}

// MatchIncidentRules returns a rule if the whole incident should be suppressed.
func MatchIncidentRules(rules []model.MuteRule, alerts []alert.Alert, source string, now time.Time) *model.MuteRule {
	if len(alerts) == 0 {
		return MatchRules(rules, alert.Alert{Labels: map[string]string{"alertname": source}}, now)
	}

	var covering *model.MuteRule
	for _, a := range alerts {
		var matched *model.MuteRule
		for i := range rules {
			r := &rules[i]
			if !r.ActiveAt(now) {
				continue
			}
			if ruleMatches(r, a) {
				matched = r
				break
			}
		}
		if matched == nil {
			return nil
		}
		if covering == nil {
			cp := *matched
			covering = &cp
		}
	}
	return covering
}

func ruleMatches(r *model.MuteRule, a alert.Alert) bool {
	if !matchSeverities(r.Severities, a.Severity()) {
		return false
	}
	if !matchDatasources(r.DatasourceIDs, a.Labels["saa_datasource_id"]) {
		return false
	}

	if len(r.LabelMatchers) > 0 {
		for _, m := range r.LabelMatchers {
			if !matchLabel(m, a) {
				return false
			}
		}
		return true
	}

	// Legacy path: alertname / instance / hostname / equality matchers.
	if r.AlertName != "" && r.AlertName != "*" && r.AlertName != a.AlertName() {
		return false
	}
	if r.Instance != "" && r.Instance != a.Instance() {
		return false
	}
	if r.Hostname != "" && r.Hostname != a.Hostname() {
		return false
	}
	for k, v := range r.Matchers {
		if labelValue(a, k) != v {
			return false
		}
	}
	return true
}

func matchSeverities(want []string, got string) bool {
	if len(want) == 0 {
		return true
	}
	g := normalizeSeverity(got)
	for _, w := range want {
		if normalizeSeverity(w) == g {
			return true
		}
	}
	return false
}

func matchDatasources(ids []string, got string) bool {
	if len(ids) == 0 {
		return true
	}
	got = strings.TrimSpace(got)
	// 告警未打数据源标签时不因数据源条件拦截（兼容 webhook 来源）
	if got == "" {
		return true
	}
	for _, id := range ids {
		if strings.TrimSpace(id) == got {
			return true
		}
	}
	return false
}

func matchLabel(m model.LabelMatcher, a alert.Alert) bool {
	key := strings.TrimSpace(m.Key)
	if key == "" {
		return true
	}
	actual := labelValue(a, key)
	op := strings.TrimSpace(m.Op)
	if op == "" {
		op = "=="
	}
	want := m.Value
	switch op {
	case "==", "=":
		return actual == want
	case "!=":
		return actual != want
	case "=~":
		re, err := regexp.Compile("^(?:" + want + ")$")
		if err != nil {
			return false
		}
		return re.MatchString(actual)
	case "!~":
		re, err := regexp.Compile("^(?:" + want + ")$")
		if err != nil {
			return false
		}
		return !re.MatchString(actual)
	case "in":
		return valueInList(actual, want)
	case "not in", "notin", "not_in":
		return !valueInList(actual, want)
	default:
		return actual == want
	}
}

func valueInList(actual, raw string) bool {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '|' || r == ';' || r == ' '
	})
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" && p == actual {
			return true
		}
	}
	return false
}

func labelValue(a alert.Alert, key string) string {
	k := strings.ToLower(strings.TrimSpace(key))
	switch k {
	case "alertname", "rulename":
		if v := a.AlertName(); v != "" {
			return v
		}
		if v := a.Labels["rulename"]; v != "" {
			return v
		}
		return a.Labels["alertname"]
	case "instance":
		return a.Instance()
	case "hostname", "nodename":
		return a.Hostname()
	default:
		if v := a.Labels[key]; v != "" {
			return v
		}
		// case-insensitive fallback
		for lk, lv := range a.Labels {
			if strings.EqualFold(lk, key) {
				return lv
			}
		}
		return ""
	}
}

func normalizeSeverity(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "critical", "disaster", "fatal", "p0", "s1", "一级", "一级报警":
		return "critical"
	case "warning", "warn", "p1", "s2", "二级", "二级报警":
		return "warning"
	case "info", "information", "p2", "s3", "三级", "三级报警":
		return "info"
	default:
		if s == "" {
			return "warning"
		}
		return strings.ToLower(s)
	}
}
