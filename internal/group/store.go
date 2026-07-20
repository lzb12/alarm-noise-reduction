package group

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

	"smart-alert-aggregator/internal/config"
)

const DefaultGroupID = "group-default"

// Group is a business namespace for rules, channels, and access control.
type Group struct {
	ID          string                     `json:"id"`
	Name        string                     `json:"name"`
	Description string                     `json:"description,omitempty"`
	Channels    config.NotificationChannels `json:"channels"`
	CreatedAt   time.Time                  `json:"created_at"`
	UpdatedAt   time.Time                  `json:"updated_at"`
}

type Store struct {
	mu     sync.RWMutex
	path   string
	groups []Group
}

func NewStore(path string) (*Store, error) {
	if path == "" {
		path = "data/groups.json"
	}
	s := &Store{path: path, groups: make([]Group, 0)}
	if err := s.load(); err != nil {
		return nil, err
	}
	if err := s.ensureDefault(); err != nil {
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
		return fmt.Errorf("read group store: %w", err)
	}
	if len(data) == 0 {
		return nil
	}
	var groups []Group
	if err := json.Unmarshal(data, &groups); err != nil {
		return fmt.Errorf("parse group store: %w", err)
	}
	s.groups = groups
	return nil
}

func (s *Store) saveLocked() error {
	dir := filepath.Dir(s.path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("mkdir group store: %w", err)
		}
	}
	data, err := json.MarshalIndent(s.groups, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("write group store: %w", err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		if err2 := os.WriteFile(s.path, data, 0o644); err2 != nil {
			return fmt.Errorf("write group store: %w", err2)
		}
	}
	return nil
}

func (s *Store) ensureDefault() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, g := range s.groups {
		if g.ID == DefaultGroupID {
			return nil
		}
	}
	now := time.Now()
	s.groups = append([]Group{{
		ID: DefaultGroupID, Name: "默认分组", Description: "系统默认业务分组",
		CreatedAt: now, UpdatedAt: now,
	}}, s.groups...)
	return s.saveLocked()
}

func (s *Store) List() []Group {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Group, len(s.groups))
	copy(out, s.groups)
	return out
}

func (s *Store) Get(id string) (Group, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, g := range s.groups {
		if g.ID == id {
			return g, true
		}
	}
	return Group{}, false
}

func (s *Store) Exists(id string) bool {
	_, ok := s.Get(id)
	return ok
}

type CreateRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

func (s *Store) Create(req CreateRequest) (Group, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return Group{}, fmt.Errorf("分组名称不能为空")
	}
	for _, g := range s.groups {
		if strings.EqualFold(g.Name, name) {
			return Group{}, fmt.Errorf("分组名称已存在")
		}
	}
	now := time.Now()
	g := Group{
		ID: newID(), Name: name, Description: strings.TrimSpace(req.Description),
		CreatedAt: now, UpdatedAt: now,
	}
	s.groups = append(s.groups, g)
	if err := s.saveLocked(); err != nil {
		s.groups = s.groups[:len(s.groups)-1]
		return Group{}, err
	}
	return g, nil
}

type UpdateRequest struct {
	Name        *string                      `json:"name"`
	Description *string                      `json:"description"`
	Channels    *config.NotificationChannels `json:"channels"`
}

func (s *Store) Update(id string, req UpdateRequest) (Group, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := -1
	for i := range s.groups {
		if s.groups[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return Group{}, fmt.Errorf("分组不存在")
	}
	g := s.groups[idx]
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			return Group{}, fmt.Errorf("分组名称不能为空")
		}
		for _, other := range s.groups {
			if other.ID != id && strings.EqualFold(other.Name, name) {
				return Group{}, fmt.Errorf("分组名称已存在")
			}
		}
		g.Name = name
	}
	if req.Description != nil {
		g.Description = strings.TrimSpace(*req.Description)
	}
	if req.Channels != nil {
		g.Channels = *req.Channels
	}
	g.UpdatedAt = time.Now()
	s.groups[idx] = g
	if err := s.saveLocked(); err != nil {
		return Group{}, err
	}
	return g, nil
}

func (s *Store) Delete(id string) error {
	if id == DefaultGroupID {
		return fmt.Errorf("默认分组不能删除")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := -1
	for i := range s.groups {
		if s.groups[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return fmt.Errorf("分组不存在")
	}
	s.groups = append(s.groups[:idx], s.groups[idx+1:]...)
	return s.saveLocked()
}

func newID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "group-" + hex.EncodeToString(b[:])
}
