package service

import (
	"fmt"
	"smart-alert-aggregator/internal/model"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"smart-alert-aggregator/internal/alertrule"
)

// RuleService persists managed alert rules in the database.
type RuleService struct {
	db *gorm.DB
	mu sync.Mutex
}

func NewRuleService(db *gorm.DB, legacyPath string) (*RuleService, error) {
	s := &RuleService{db: db}
	if err := s.importLegacy(legacyPath); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *RuleService) importLegacy(path string) error {
	var count int64
	if err := s.db.Model(&model.AlertRule{}).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	var rules []model.AlertRule
	ok, err := readLegacyJSON(path, &rules)
	if err != nil {
		return err
	}
	if !ok || len(rules) == 0 {
		return nil
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		for i := range rules {
			if strings.TrimSpace(rules[i].GroupID) == "" {
				rules[i].GroupID = "group-default"
			}
			if strings.TrimSpace(rules[i].EvalInterval) == "" {
				rules[i].EvalInterval = alertrule.DefaultEvalInterval
			}
			if err := tx.Create(&rules[i]).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *RuleService) List() []model.AlertRule {
	var rules []model.AlertRule
	_ = s.db.Order("created_at asc").Find(&rules).Error
	return rules
}

func (s *RuleService) Get(id string) (model.AlertRule, bool) {
	var r model.AlertRule
	if err := s.db.First(&r, "id = ?", id).Error; err != nil {
		return model.AlertRule{}, false
	}
	return r, true
}

func (s *RuleService) Enabled() []model.AlertRule {
	var rules []model.AlertRule
	_ = s.db.Where("enabled = ?", true).Order("created_at asc").Find(&rules).Error
	return rules
}

func (s *RuleService) Create(req alertrule.CreateRequest) (model.AlertRule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	name := strings.TrimSpace(req.Name)
	promQL := strings.TrimSpace(req.PromQL)
	dsID := strings.TrimSpace(req.DatasourceID)
	groupID := strings.TrimSpace(req.GroupID)
	if name == "" {
		return model.AlertRule{}, fmt.Errorf("规则名称不能为空")
	}
	if groupID == "" {
		groupID = "group-default"
	}
	if dsID == "" {
		return model.AlertRule{}, fmt.Errorf("请选择数据源")
	}
	if promQL == "" {
		return model.AlertRule{}, fmt.Errorf("PromQL 查询不能为空")
	}
	forDur, err := normalizeFor(req.For)
	if err != nil {
		return model.AlertRule{}, err
	}
	evalInterval, err := normalizeEvalInterval(req.EvalInterval)
	if err != nil {
		return model.AlertRule{}, err
	}
	cd, err := normalizeCooldown(req.Cooldown)
	if err != nil {
		return model.AlertRule{}, err
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	src := strings.TrimSpace(req.Source)
	if src == "" {
		src = "custom"
	}
	now := time.Now()
	rule := model.AlertRule{
		ID: newID("rule"), Name: name, Note: strings.TrimSpace(req.Note),
		GroupID: groupID, DatasourceID: dsID, PromQL: promQL,
		Severity: normalizeSeverity(req.Severity), For: forDur,
		EvalInterval: evalInterval, Cooldown: cd,
		Labels: cloneMap(req.Labels), Annotations: cloneMap(req.Annotations),
		Enabled: enabled, Source: src, EvalState: "ok",
		CreatedAt: now, UpdatedAt: now,
	}
	if err := s.db.Create(&rule).Error; err != nil {
		return model.AlertRule{}, err
	}
	return rule, nil
}

func (s *RuleService) Update(id string, req alertrule.UpdateRequest) (model.AlertRule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.Get(id)
	if !ok {
		return model.AlertRule{}, fmt.Errorf("规则不存在")
	}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			return model.AlertRule{}, fmt.Errorf("规则名称不能为空")
		}
		r.Name = name
	}
	if req.Note != nil {
		r.Note = strings.TrimSpace(*req.Note)
	}
	if req.GroupID != nil {
		gid := strings.TrimSpace(*req.GroupID)
		if gid == "" {
			return model.AlertRule{}, fmt.Errorf("请选择分组")
		}
		r.GroupID = gid
	}
	if req.DatasourceID != nil {
		dsID := strings.TrimSpace(*req.DatasourceID)
		if dsID == "" {
			return model.AlertRule{}, fmt.Errorf("请选择数据源")
		}
		r.DatasourceID = dsID
	}
	if req.PromQL != nil {
		q := strings.TrimSpace(*req.PromQL)
		if q == "" {
			return model.AlertRule{}, fmt.Errorf("PromQL 查询不能为空")
		}
		r.PromQL = q
	}
	if req.Severity != nil {
		r.Severity = normalizeSeverity(*req.Severity)
	}
	if req.For != nil {
		forDur, err := normalizeFor(*req.For)
		if err != nil {
			return model.AlertRule{}, err
		}
		r.For = forDur
	}
	if req.EvalInterval != nil {
		ei, err := normalizeEvalInterval(*req.EvalInterval)
		if err != nil {
			return model.AlertRule{}, err
		}
		r.EvalInterval = ei
	}
	if req.Cooldown != nil {
		cd, err := normalizeCooldown(*req.Cooldown)
		if err != nil {
			return model.AlertRule{}, err
		}
		r.Cooldown = cd
	}
	if req.Labels != nil {
		r.Labels = cloneMap(req.Labels)
	}
	if req.Annotations != nil {
		r.Annotations = cloneMap(req.Annotations)
	}
	if req.Enabled != nil {
		r.Enabled = *req.Enabled
	}
	r.UpdatedAt = time.Now()
	if err := s.db.Save(&r).Error; err != nil {
		return model.AlertRule{}, err
	}
	return r, nil
}

func (s *RuleService) Delete(id string) error {
	if _, ok := s.Get(id); !ok {
		return fmt.Errorf("规则不存在")
	}
	return s.db.Delete(&model.AlertRule{}, "id = ?", id).Error
}

// DeleteMany removes rules by ID. Returns how many were deleted.
func (s *RuleService) DeleteMany(ids []string) (int, error) {
	ids = uniqueStrings(ids)
	if len(ids) == 0 {
		return 0, nil
	}
	res := s.db.Delete(&model.AlertRule{}, "id IN ?", ids)
	if res.Error != nil {
		return 0, res.Error
	}
	return int(res.RowsAffected), nil
}

func (s *RuleService) SetEnabled(id string, enabled bool) (model.AlertRule, error) {
	return s.Update(id, alertrule.UpdateRequest{Enabled: &enabled})
}

// SetEnabledMany toggles enabled for multiple rules. Returns how many changed.
func (s *RuleService) SetEnabledMany(ids []string, enabled bool) (int, error) {
	ids = uniqueStrings(ids)
	if len(ids) == 0 {
		return 0, nil
	}
	res := s.db.Model(&model.AlertRule{}).
		Where("id IN ? AND enabled <> ?", ids, enabled).
		Updates(map[string]interface{}{"enabled": enabled, "updated_at": time.Now()})
	if res.Error != nil {
		return 0, res.Error
	}
	return int(res.RowsAffected), nil
}

// UpdateEvalStatus updates runtime evaluation fields for a rule.
func (s *RuleService) UpdateEvalStatus(id string, state string, firing int, errMsg string) {
	now := time.Now()
	_ = s.db.Model(&model.AlertRule{}).Where("id = ?", id).
		Updates(map[string]interface{}{
			"last_eval_at": &now,
			"eval_state":   state,
			"firing_count": firing,
			"last_error":   errMsg,
		}).Error
}

func normalizeSeverity(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "critical", "disaster", "p0":
		return "critical"
	case "warning", "warn", "p1":
		return "warning"
	case "info", "information", "p2":
		return "info"
	case "":
		return "warning"
	default:
		return strings.ToLower(strings.TrimSpace(s))
	}
}

func normalizeFor(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "0s", nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return "", fmt.Errorf("无效持续时长 for，例如 0s / 1m / 5m")
	}
	if d < 0 {
		return "", fmt.Errorf("for 不能为负数")
	}
	return d.String(), nil
}

func normalizeCooldown(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return "", fmt.Errorf("无效重复告警时间，例如 2h / 4h / 30m")
	}
	if d <= 0 {
		return "", fmt.Errorf("重复告警时间必须为正数")
	}
	return d.String(), nil
}

func normalizeEvalInterval(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return alertrule.DefaultEvalInterval, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return "", fmt.Errorf("无效查询间隔，例如 15s / 30s / 1m")
	}
	if d < 5*time.Second {
		return "", fmt.Errorf("查询间隔不能小于 5s")
	}
	return d.String(), nil
}

func cloneMap(m map[string]string) map[string]string {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		out[k] = v
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
