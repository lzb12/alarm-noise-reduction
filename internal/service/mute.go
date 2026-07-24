package service

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"smart-alert-aggregator/internal/alert"
	"smart-alert-aggregator/internal/model"
	"smart-alert-aggregator/internal/mute"
)

// MuteService persists mute rules in the database.
type MuteService struct {
	db *gorm.DB
	mu sync.Mutex
}

func NewMuteService(db *gorm.DB, legacyPath string) (*MuteService, error) {
	s := &MuteService{db: db}
	if err := s.importLegacy(legacyPath); err != nil {
		return nil, err
	}
	s.purgeExpired(time.Now())
	return s, nil
}

func (s *MuteService) importLegacy(path string) error {
	var count int64
	if err := s.db.Model(&model.MuteRule{}).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	var rules []model.MuteRule
	ok, err := readLegacyJSON(path, &rules)
	if err != nil {
		return err
	}
	if !ok || len(rules) == 0 {
		return nil
	}
	now := time.Now()
	return s.db.Transaction(func(tx *gorm.DB) error {
		for i := range rules {
			if rules[i].ExpiresAt != nil && !rules[i].ExpiresAt.After(now) {
				continue
			}
			if err := tx.Create(&rules[i]).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *MuteService) purgeExpired(now time.Time) {
	_ = s.db.Where("expires_at IS NOT NULL AND expires_at <= ?", now).Delete(&model.MuteRule{}).Error
}

func (s *MuteService) all() []model.MuteRule {
	var rules []model.MuteRule
	_ = s.db.Order("created_at asc").Find(&rules).Error
	return rules
}

func (s *MuteService) List() []model.MuteRule {
	s.purgeExpired(time.Now())
	return s.all()
}

func (s *MuteService) Add(req mute.CreateRequest) (model.MuteRule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	s.purgeExpired(now)

	matchers := normalizeLabelMatchers(req.LabelMatchers)
	alertname := strings.TrimSpace(req.AlertName)
	instance := strings.TrimSpace(req.Instance)
	hostname := strings.TrimSpace(req.Hostname)
	if alertname == "" {
		alertname = matcherValue(matchers, "alertname", "rulename")
	}
	if instance == "" {
		instance = matcherValue(matchers, "instance")
	}
	if hostname == "" {
		hostname = matcherValue(matchers, "hostname", "nodename")
	}
	if alertname == "" {
		return model.MuteRule{}, fmt.Errorf("规则名（rulename / alertname）不能为空")
	}
	if instance == "" {
		return model.MuteRule{}, fmt.Errorf("实例名（instance）不能为空")
	}

	severities := normalizeSeverities(req.Severities)
	if len(severities) == 0 {
		return model.MuteRule{}, fmt.Errorf("请至少选择一个事件等级")
	}

	// Ensure required labels exist in matchers for consistent matching/display.
	matchers = ensureMatcher(matchers, "rulename", alertname)
	matchers = ensureMatcher(matchers, "instance", instance)
	if hostname != "" {
		matchers = ensureMatcher(matchers, "nodename", hostname)
	}

	timeType := strings.TrimSpace(req.TimeType)
	if timeType == "" {
		timeType = "fixed"
	}
	if timeType != "fixed" && timeType != "periodic" {
		return model.MuteRule{}, fmt.Errorf("无效屏蔽时间类型，支持 fixed / periodic")
	}

	windows := normalizePeriodicWindows(req.PeriodicWindows)
	if timeType == "periodic" {
		if len(windows) == 0 {
			return model.MuteRule{}, fmt.Errorf("周期时间至少配置一条屏蔽时段")
		}
	} else {
		if req.StartsAt == nil || req.ExpiresAt == nil {
			return model.MuteRule{}, fmt.Errorf("固定时间须指定开始与结束时间")
		}
		if !req.ExpiresAt.After(*req.StartsAt) {
			return model.MuteRule{}, fmt.Errorf("结束时间必须晚于开始时间")
		}
	}

	dsType := strings.TrimSpace(req.DatasourceType)
	if dsType == "" {
		dsType = "prometheus"
	}

	rule := model.MuteRule{
		ID:              fmt.Sprintf("mute-%d", now.UnixNano()),
		AlertName:       alertname,
		Instance:        instance,
		Hostname:        hostname,
		Matchers:        req.Matchers,
		Tags:            trimStrings(req.Tags),
		DatasourceType:  dsType,
		DatasourceIDs:   trimStrings(req.DatasourceIDs),
		Severities:      severities,
		LabelMatchers:   matchers,
		TimeType:        timeType,
		Duration:        strings.TrimSpace(req.Duration),
		PeriodicWindows: windows,
		Reason:          strings.TrimSpace(req.Reason),
		CreatedAt:       now,
		StartsAt:        req.StartsAt,
		ExpiresAt:       req.ExpiresAt,
	}
	if rule.Reason == "" {
		rule.Reason = "手动屏蔽"
	}

	// Legacy: duration without expires (only for fixed if somehow still sent)
	if timeType == "fixed" && rule.ExpiresAt == nil && req.Duration != "" && !strings.EqualFold(req.Duration, "forever") {
		d, err := time.ParseDuration(req.Duration)
		if err != nil {
			return model.MuteRule{}, fmt.Errorf("无效时长 duration=%q: %w", req.Duration, err)
		}
		if d <= 0 {
			return model.MuteRule{}, fmt.Errorf("时长必须为正数")
		}
		base := now
		if rule.StartsAt != nil {
			base = *rule.StartsAt
		}
		exp := base.Add(d)
		rule.ExpiresAt = &exp
	}

	if timeType == "fixed" && rule.StartsAt != nil && rule.ExpiresAt != nil && !rule.ExpiresAt.After(*rule.StartsAt) {
		return model.MuteRule{}, fmt.Errorf("结束时间必须晚于开始时间")
	}

	if err := s.db.Create(&rule).Error; err != nil {
		return model.MuteRule{}, err
	}
	return rule, nil
}

func normalizePeriodicWindows(in []model.PeriodicWindow) []model.PeriodicWindow {
	out := make([]model.PeriodicWindow, 0, len(in))
	for _, w := range in {
		days := make([]int, 0, len(w.Weekdays))
		seen := map[int]struct{}{}
		for _, d := range w.Weekdays {
			if d < 1 || d > 7 {
				continue
			}
			if _, ok := seen[d]; ok {
				continue
			}
			seen[d] = struct{}{}
			days = append(days, d)
		}
		start := strings.TrimSpace(w.StartTime)
		end := strings.TrimSpace(w.EndTime)
		if len(days) == 0 || start == "" || end == "" {
			continue
		}
		out = append(out, model.PeriodicWindow{Weekdays: days, StartTime: start, EndTime: end})
	}
	return out
}

func normalizeLabelMatchers(in []model.LabelMatcher) []model.LabelMatcher {
	out := make([]model.LabelMatcher, 0, len(in))
	for _, m := range in {
		key := strings.TrimSpace(m.Key)
		if key == "" {
			continue
		}
		op := strings.TrimSpace(m.Op)
		if op == "" {
			op = "=="
		}
		switch op {
		case "==", "=", "!=", "=~", "!~", "in", "not in", "notin", "not_in":
			if op == "notin" || op == "not_in" {
				op = "not in"
			}
		default:
			op = "=="
		}
		out = append(out, model.LabelMatcher{Key: key, Op: op, Value: m.Value})
	}
	return out
}

func matcherValue(ms []model.LabelMatcher, keys ...string) string {
	for _, m := range ms {
		for _, k := range keys {
			if strings.EqualFold(m.Key, k) && (m.Op == "" || m.Op == "==" || m.Op == "=") {
				if v := strings.TrimSpace(m.Value); v != "" {
					return v
				}
			}
		}
	}
	return ""
}

func ensureMatcher(ms []model.LabelMatcher, key, value string) []model.LabelMatcher {
	value = strings.TrimSpace(value)
	if value == "" {
		return ms
	}
	for i := range ms {
		if strings.EqualFold(ms[i].Key, key) {
			if strings.TrimSpace(ms[i].Value) == "" {
				ms[i].Value = value
				if ms[i].Op == "" {
					ms[i].Op = "=="
				}
			}
			return ms
		}
	}
	return append(ms, model.LabelMatcher{Key: key, Op: "==", Value: value})
}

func normalizeSeverities(in []string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		n := muteNormalizeSeverity(s)
		if n == "" {
			continue
		}
		if _, ok := seen[n]; ok {
			continue
		}
		seen[n] = struct{}{}
		out = append(out, n)
	}
	return out
}

func muteNormalizeSeverity(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "critical", "disaster", "fatal", "p0", "s1", "一级", "一级报警":
		return "critical"
	case "warning", "warn", "p1", "s2", "二级", "二级报警":
		return "warning"
	case "info", "information", "p2", "s3", "三级", "三级报警":
		return "info"
	default:
		return ""
	}
}

func trimStrings(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func (s *MuteService) Delete(id string) bool {
	res := s.db.Delete(&model.MuteRule{}, "id = ?", id)
	return res.Error == nil && res.RowsAffected > 0
}

func (s *MuteService) CountActive() int {
	now := time.Now()
	s.purgeExpired(now)
	n := 0
	for _, r := range s.all() {
		if r.ActiveAt(now) {
			n++
		}
	}
	return n
}

func (s *MuteService) Match(a alert.Alert) *model.MuteRule {
	return mute.MatchRules(s.all(), a, time.Now())
}

func (s *MuteService) MatchIncident(alerts []alert.Alert, source string) *model.MuteRule {
	return mute.MatchIncidentRules(s.all(), alerts, source, time.Now())
}
