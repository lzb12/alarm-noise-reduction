package datasource

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Source is a Prometheus data source.
type Source struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	URL       string    `json:"url"` // e.g. http://prometheus:9090
	Username  string    `json:"username,omitempty"`
	Password  string    `json:"password,omitempty"`
	Enabled   bool      `json:"enabled"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Public omits password.
func (s Source) Public() Source {
	cp := s
	if cp.Password != "" {
		cp.Password = "********"
	}
	return cp
}

// Store persists Prometheus data sources.
type Store struct {
	mu      sync.RWMutex
	path    string
	sources []Source
}

func NewStore(path string) (*Store, error) {
	if path == "" {
		path = "data/datasources.json"
	}
	s := &Store{path: path, sources: make([]Source, 0)}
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
		return fmt.Errorf("read datasource store: %w", err)
	}
	if len(data) == 0 {
		return nil
	}
	var list []Source
	if err := json.Unmarshal(data, &list); err != nil {
		return fmt.Errorf("parse datasource store: %w", err)
	}
	s.sources = list
	return nil
}

func (s *Store) saveLocked() error {
	dir := filepath.Dir(s.path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("mkdir datasource store: %w", err)
		}
	}
	data, err := json.MarshalIndent(s.sources, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		if werr := os.WriteFile(s.path, data, 0o644); werr != nil {
			return fmt.Errorf("write datasource store: %w", err)
		}
		return nil
	}
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		if werr := os.WriteFile(s.path, data, 0o644); werr != nil {
			return fmt.Errorf("write datasource store: %w", werr)
		}
	}
	return nil
}

func newID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("ds-%d-%s", time.Now().UnixNano(), hex.EncodeToString(b[:]))
}

func (s *Store) List() []Source {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Source, 0, len(s.sources))
	for _, src := range s.sources {
		out = append(out, src.Public())
	}
	return out
}

func (s *Store) Get(id string) (Source, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, src := range s.sources {
		if src.ID == id {
			return src.Public(), true
		}
	}
	return Source{}, false
}

// GetFull returns the source including real password (for internal query/eval).
func (s *Store) GetFull(id string) (Source, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, src := range s.sources {
		if src.ID == id {
			return src, true
		}
	}
	return Source{}, false
}

type CreateRequest struct {
	Name     string `json:"name"`
	URL      string `json:"url"`
	Username string `json:"username"`
	Password string `json:"password"`
	Enabled  *bool  `json:"enabled"`
}

func (s *Store) Create(req CreateRequest) (Source, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	name := strings.TrimSpace(req.Name)
	rawURL := strings.TrimSpace(req.URL)
	if name == "" {
		return Source{}, fmt.Errorf("名称不能为空")
	}
	if rawURL == "" {
		return Source{}, fmt.Errorf("Prometheus URL 不能为空")
	}
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return Source{}, fmt.Errorf("无效的 Prometheus URL，需含 http/https")
	}
	rawURL = strings.TrimRight(rawURL, "/")
	for _, src := range s.sources {
		if strings.EqualFold(src.Name, name) {
			return Source{}, fmt.Errorf("名称已存在")
		}
	}
	now := time.Now()
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	src := Source{
		ID: newID(), Name: name, URL: rawURL,
		Username: strings.TrimSpace(req.Username), Password: req.Password,
		Enabled: enabled, CreatedAt: now, UpdatedAt: now,
	}
	s.sources = append(s.sources, src)
	if err := s.saveLocked(); err != nil {
		s.sources = s.sources[:len(s.sources)-1]
		return Source{}, err
	}
	return src.Public(), nil
}

type UpdateRequest struct {
	Name     *string `json:"name"`
	URL      *string `json:"url"`
	Username *string `json:"username"`
	Password *string `json:"password"` // nil = keep; "" = clear
	Enabled  *bool   `json:"enabled"`
}

func (s *Store) Update(id string, req UpdateRequest) (Source, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := -1
	for i := range s.sources {
		if s.sources[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return Source{}, fmt.Errorf("数据源不存在")
	}
	src := s.sources[idx]
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			return Source{}, fmt.Errorf("名称不能为空")
		}
		for _, other := range s.sources {
			if other.ID != id && strings.EqualFold(other.Name, name) {
				return Source{}, fmt.Errorf("名称已存在")
			}
		}
		src.Name = name
	}
	if req.URL != nil {
		rawURL := strings.TrimSpace(*req.URL)
		u, err := url.Parse(rawURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return Source{}, fmt.Errorf("无效的 Prometheus URL")
		}
		src.URL = strings.TrimRight(rawURL, "/")
	}
	if req.Username != nil {
		src.Username = strings.TrimSpace(*req.Username)
	}
	if req.Password != nil {
		if *req.Password != "********" {
			src.Password = *req.Password
		}
	}
	if req.Enabled != nil {
		src.Enabled = *req.Enabled
	}
	src.UpdatedAt = time.Now()
	s.sources[idx] = src
	if err := s.saveLocked(); err != nil {
		return Source{}, err
	}
	return src.Public(), nil
}

func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := -1
	for i := range s.sources {
		if s.sources[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return fmt.Errorf("数据源不存在")
	}
	s.sources = append(s.sources[:idx], s.sources[idx+1:]...)
	return s.saveLocked()
}

// TestResult is the outcome of a connectivity check.
type TestResult struct {
	OK           bool   `json:"ok"`
	Message      string `json:"message"`
	Version      string `json:"version,omitempty"`
	AlertRules   int    `json:"alert_rules"`
	LatencyMS    int64  `json:"latency_ms"`
}

// Test checks /api/v1/status/buildinfo and optionally counts alert rules.
func (s *Store) Test(id string) (TestResult, error) {
	src, ok := s.Get(id)
	if !ok {
		return TestResult{}, fmt.Errorf("数据源不存在")
	}
	// need real password for test — Get returns masked; fetch internal
	s.mu.RLock()
	var full Source
	for _, x := range s.sources {
		if x.ID == id {
			full = x
			break
		}
	}
	s.mu.RUnlock()
	_ = src
	return TestSource(full)
}

// TestSource probes a Prometheus endpoint (used for unsaved form too).
func TestSource(src Source) (TestResult, error) {
	start := time.Now()
	client := &http.Client{Timeout: 8 * time.Second}

	buildURL := strings.TrimRight(src.URL, "/") + "/api/v1/status/buildinfo"
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, buildURL, nil)
	if err != nil {
		return TestResult{OK: false, Message: err.Error()}, nil
	}
	if src.Username != "" {
		req.SetBasicAuth(src.Username, src.Password)
	}
	resp, err := client.Do(req)
	if err != nil {
		return TestResult{OK: false, Message: "连接失败: " + err.Error(), LatencyMS: time.Since(start).Milliseconds()}, nil
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode >= 300 {
		return TestResult{
			OK: false, Message: fmt.Sprintf("HTTP %d: %s", resp.StatusCode, truncate(string(body), 200)),
			LatencyMS: time.Since(start).Milliseconds(),
		}, nil
	}

	version := ""
	var build struct {
		Status string `json:"status"`
		Data   struct {
			Version string `json:"version"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &build) == nil && build.Data.Version != "" {
		version = build.Data.Version
	}

	alertCount := 0
	rulesURL := strings.TrimRight(src.URL, "/") + "/api/v1/rules?type=alert"
	rreq, err := http.NewRequestWithContext(context.Background(), http.MethodGet, rulesURL, nil)
	if err == nil {
		if src.Username != "" {
			rreq.SetBasicAuth(src.Username, src.Password)
		}
		if rresp, err := client.Do(rreq); err == nil {
			defer rresp.Body.Close()
			rbody, _ := io.ReadAll(io.LimitReader(rresp.Body, 8<<20))
			if rresp.StatusCode < 300 {
				alertCount = countAlertRules(rbody)
			}
		}
	}

	msg := "连接成功"
	if version != "" {
		msg = "连接成功 · Prometheus " + version
	}
	return TestResult{
		OK: true, Message: msg, Version: version,
		AlertRules: alertCount, LatencyMS: time.Since(start).Milliseconds(),
	}, nil
}

func countAlertRules(body []byte) int {
	var payload struct {
		Data struct {
			Groups []struct {
				Rules []struct {
					Type string `json:"type"`
				} `json:"rules"`
			} `json:"groups"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &payload) != nil {
		return 0
	}
	n := 0
	for _, g := range payload.Data.Groups {
		for _, r := range g.Rules {
			if r.Type == "alerting" || r.Type == "" {
				n++
			}
		}
	}
	return n
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
