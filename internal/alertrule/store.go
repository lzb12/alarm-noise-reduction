package alertrule

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Rule is a Nightingale-style Prometheus alert rule managed in this service.
type Rule struct {
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	Note          string            `json:"note,omitempty"`
	GroupID       string            `json:"group_id"`
	DatasourceID  string            `json:"datasource_id"`
	PromQL        string            `json:"prom_ql"`
	Severity      string            `json:"severity"` // critical / warning / info
	For           string            `json:"for"`      // e.g. 0s, 1m, 5m
	Cooldown      string            `json:"cooldown,omitempty"` // empty = use global notification.cooldown
	Labels        map[string]string `json:"labels,omitempty"`
	Annotations   map[string]string `json:"annotations,omitempty"`
	Enabled       bool              `json:"enabled"`
	Source        string            `json:"source,omitempty"` // custom | prometheus
	LastEvalAt    *time.Time        `json:"last_eval_at,omitempty"`
	LastError     string            `json:"last_error,omitempty"`
	EvalState     string            `json:"eval_state,omitempty"` // ok | pending | firing | error
	FiringCount   int               `json:"firing_count"`
	CreatedAt     time.Time         `json:"created_at"`
	UpdatedAt     time.Time         `json:"updated_at"`
}

type Store struct {
	mu    sync.RWMutex
	path  string
	rules []Rule
}

func NewStore(path string) (*Store, error) {
	if path == "" {
		path = "data/alert_rules.json"
	}
	s := &Store{path: path, rules: make([]Rule, 0)}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) Path() string { return s.path }

func (s *Store) load() error {
	data, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read alert rule store: %w", err)
	}
	if len(data) == 0 {
		return nil
	}
	var rules []Rule
	if err := json.Unmarshal(data, &rules); err != nil {
		return fmt.Errorf("parse alert rule store: %w", err)
	}
	changed := false
	for i := range rules {
		if strings.TrimSpace(rules[i].GroupID) == "" {
			rules[i].GroupID = "group-default"
			changed = true
		}
	}
	s.rules = rules
	if changed {
		return s.saveLocked()
	}
	return nil
}

func (s *Store) saveLocked() error {
	dir := filepath.Dir(s.path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("mkdir alert rule store: %w", err)
		}
	}
	data, err := json.MarshalIndent(s.rules, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("write alert rule store: %w", err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		if err2 := os.WriteFile(s.path, data, 0o644); err2 != nil {
			return fmt.Errorf("write alert rule store: %w", err2)
		}
	}
	return nil
}

func (s *Store) List() []Rule {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Rule, len(s.rules))
	copy(out, s.rules)
	return out
}

func (s *Store) Get(id string) (Rule, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, r := range s.rules {
		if r.ID == id {
			return r, true
		}
	}
	return Rule{}, false
}

func (s *Store) Enabled() []Rule {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Rule, 0)
	for _, r := range s.rules {
		if r.Enabled {
			out = append(out, r)
		}
	}
	return out
}

type CreateRequest struct {
	Name         string            `json:"name"`
	Note         string            `json:"note"`
	GroupID      string            `json:"group_id"`
	DatasourceID string            `json:"datasource_id"`
	PromQL       string            `json:"prom_ql"`
	Severity     string            `json:"severity"`
	For          string            `json:"for"`
	Cooldown     string            `json:"cooldown"`
	Labels       map[string]string `json:"labels"`
	Annotations  map[string]string `json:"annotations"`
	Enabled      *bool             `json:"enabled"`
	Source       string            `json:"source"`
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

// normalizeCooldown returns "" for empty (use global), or a valid duration string.
func normalizeCooldown(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return "", fmt.Errorf("无效冷却时长，例如 2h / 4h / 30m")
	}
	if d <= 0 {
		return "", fmt.Errorf("冷却时长必须为正数")
	}
	return d.String(), nil
}

func (s *Store) Create(req CreateRequest) (Rule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	name := strings.TrimSpace(req.Name)
	promQL := strings.TrimSpace(req.PromQL)
	dsID := strings.TrimSpace(req.DatasourceID)
	groupID := strings.TrimSpace(req.GroupID)
	if name == "" {
		return Rule{}, fmt.Errorf("规则名称不能为空")
	}
	if groupID == "" {
		groupID = "group-default"
	}
	if dsID == "" {
		return Rule{}, fmt.Errorf("请选择数据源")
	}
	if promQL == "" {
		return Rule{}, fmt.Errorf("PromQL 查询不能为空")
	}
	forDur, err := normalizeFor(req.For)
	if err != nil {
		return Rule{}, err
	}
	cd, err := normalizeCooldown(req.Cooldown)
	if err != nil {
		return Rule{}, err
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
	rule := Rule{
		ID: newID(), Name: name, Note: strings.TrimSpace(req.Note),
		GroupID: groupID, DatasourceID: dsID, PromQL: promQL,
		Severity: normalizeSeverity(req.Severity), For: forDur, Cooldown: cd,
		Labels: cloneMap(req.Labels), Annotations: cloneMap(req.Annotations),
		Enabled: enabled, Source: src, EvalState: "ok",
		CreatedAt: now, UpdatedAt: now,
	}
	s.rules = append(s.rules, rule)
	if err := s.saveLocked(); err != nil {
		s.rules = s.rules[:len(s.rules)-1]
		return Rule{}, err
	}
	return rule, nil
}

type UpdateRequest struct {
	Name         *string           `json:"name"`
	Note         *string           `json:"note"`
	GroupID      *string           `json:"group_id"`
	DatasourceID *string           `json:"datasource_id"`
	PromQL       *string           `json:"prom_ql"`
	Severity     *string           `json:"severity"`
	For          *string           `json:"for"`
	Cooldown     *string           `json:"cooldown"` // nil=keep; ""=clear to global
	Labels       map[string]string `json:"labels"`
	Annotations  map[string]string `json:"annotations"`
	Enabled      *bool             `json:"enabled"`
}

func (s *Store) Update(id string, req UpdateRequest) (Rule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := -1
	for i := range s.rules {
		if s.rules[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return Rule{}, fmt.Errorf("规则不存在")
	}
	r := s.rules[idx]
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			return Rule{}, fmt.Errorf("规则名称不能为空")
		}
		r.Name = name
	}
	if req.Note != nil {
		r.Note = strings.TrimSpace(*req.Note)
	}
	if req.GroupID != nil {
		gid := strings.TrimSpace(*req.GroupID)
		if gid == "" {
			return Rule{}, fmt.Errorf("请选择分组")
		}
		r.GroupID = gid
	}
	if req.DatasourceID != nil {
		dsID := strings.TrimSpace(*req.DatasourceID)
		if dsID == "" {
			return Rule{}, fmt.Errorf("请选择数据源")
		}
		r.DatasourceID = dsID
	}
	if req.PromQL != nil {
		q := strings.TrimSpace(*req.PromQL)
		if q == "" {
			return Rule{}, fmt.Errorf("PromQL 查询不能为空")
		}
		r.PromQL = q
	}
	if req.Severity != nil {
		r.Severity = normalizeSeverity(*req.Severity)
	}
	if req.For != nil {
		forDur, err := normalizeFor(*req.For)
		if err != nil {
			return Rule{}, err
		}
		r.For = forDur
	}
	if req.Cooldown != nil {
		cd, err := normalizeCooldown(*req.Cooldown)
		if err != nil {
			return Rule{}, err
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
	s.rules[idx] = r
	if err := s.saveLocked(); err != nil {
		return Rule{}, err
	}
	return r, nil
}

func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := -1
	for i := range s.rules {
		if s.rules[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return fmt.Errorf("规则不存在")
	}
	s.rules = append(s.rules[:idx], s.rules[idx+1:]...)
	return s.saveLocked()
}

// DeleteMany removes rules by ID. Returns how many were deleted.
func (s *Store) DeleteMany(ids []string) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	want := map[string]struct{}{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id != "" {
			want[id] = struct{}{}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := s.rules[:0]
	n := 0
	for _, r := range s.rules {
		if _, ok := want[r.ID]; ok {
			n++
			continue
		}
		kept = append(kept, r)
	}
	s.rules = kept
	if n == 0 {
		return 0, nil
	}
	if err := s.saveLocked(); err != nil {
		return 0, err
	}
	return n, nil
}

func (s *Store) SetEnabled(id string, enabled bool) (Rule, error) {
	return s.Update(id, UpdateRequest{Enabled: &enabled})
}

// SetEnabledMany toggles enabled for multiple rules. Returns how many changed.
func (s *Store) SetEnabledMany(ids []string, enabled bool) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	want := map[string]struct{}{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id != "" {
			want[id] = struct{}{}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	now := time.Now()
	for i := range s.rules {
		if _, ok := want[s.rules[i].ID]; !ok {
			continue
		}
		if s.rules[i].Enabled == enabled {
			continue
		}
		s.rules[i].Enabled = enabled
		s.rules[i].UpdatedAt = now
		n++
	}
	if n == 0 {
		return 0, nil
	}
	if err := s.saveLocked(); err != nil {
		return 0, err
	}
	return n, nil
}

// UpdateEvalStatus updates runtime evaluation fields in memory (not persisted every tick).
func (s *Store) UpdateEvalStatus(id string, state string, firing int, errMsg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for i := range s.rules {
		if s.rules[i].ID != id {
			continue
		}
		s.rules[i].LastEvalAt = &now
		s.rules[i].EvalState = state
		s.rules[i].FiringCount = firing
		s.rules[i].LastError = errMsg
		return
	}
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

func newID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "rule-" + hex.EncodeToString(b[:])
}
