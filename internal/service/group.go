package service

import (
	"fmt"
	"smart-alert-aggregator/internal/model"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"smart-alert-aggregator/internal/config"
	"smart-alert-aggregator/internal/group"
)

// GroupService persists business groups in the database.
type GroupService struct {
	db *gorm.DB
	mu sync.Mutex
}

func NewGroupService(db *gorm.DB, legacyPath string) (*GroupService, error) {
	s := &GroupService{db: db}
	if err := s.importLegacy(legacyPath); err != nil {
		return nil, err
	}
	if err := s.ensureDefault(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *GroupService) importLegacy(path string) error {
	var count int64
	if err := s.db.Model(&model.Group{}).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	var groups []model.Group
	ok, err := readLegacyJSON(path, &groups)
	if err != nil {
		return err
	}
	if !ok || len(groups) == 0 {
		return nil
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		for i := range groups {
			if err := tx.Create(&groups[i]).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *GroupService) ensureDefault() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var count int64
	if err := s.db.Model(&model.Group{}).Where("id = ?", group.DefaultGroupID).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	now := time.Now()
	g := model.Group{
		ID: group.DefaultGroupID, Name: "默认分组", Description: "系统默认业务分组",
		CreatedAt: now, UpdatedAt: now,
	}
	return s.db.Create(&g).Error
}

func (s *GroupService) List() []model.Group {
	var groups []model.Group
	_ = s.db.Order("created_at asc").Find(&groups).Error
	return groups
}

func (s *GroupService) Get(id string) (model.Group, bool) {
	var g model.Group
	if err := s.db.First(&g, "id = ?", id).Error; err != nil {
		return model.Group{}, false
	}
	return g, true
}

func (s *GroupService) Exists(id string) bool {
	_, ok := s.Get(id)
	return ok
}

func (s *GroupService) Create(req group.CreateRequest) (model.Group, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return model.Group{}, fmt.Errorf("分组名称不能为空")
	}
	for _, g := range s.List() {
		if strings.EqualFold(g.Name, name) {
			return model.Group{}, fmt.Errorf("分组名称已存在")
		}
	}
	now := time.Now()
	g := model.Group{
		ID: newGroupID(), Name: name, Description: strings.TrimSpace(req.Description),
		CreatedAt: now, UpdatedAt: now,
	}
	if err := s.db.Create(&g).Error; err != nil {
		return model.Group{}, err
	}
	return g, nil
}

func (s *GroupService) Update(id string, req group.UpdateRequest) (model.Group, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	g, ok := s.Get(id)
	if !ok {
		return model.Group{}, fmt.Errorf("分组不存在")
	}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			return model.Group{}, fmt.Errorf("分组名称不能为空")
		}
		for _, other := range s.List() {
			if other.ID != id && strings.EqualFold(other.Name, name) {
				return model.Group{}, fmt.Errorf("分组名称已存在")
			}
		}
		g.Name = name
	}
	if req.Description != nil {
		g.Description = strings.TrimSpace(*req.Description)
	}
	if req.Channels != nil {
		g.Channels = *req.Channels
		g.ChannelsCustom = true
	}
	if req.Cooldown != nil {
		g.Cooldown = strings.TrimSpace(*req.Cooldown)
	}
	if req.WaitTime != nil {
		g.WaitTime = strings.TrimSpace(*req.WaitTime)
	}
	if req.MaxItems != nil {
		if *req.MaxItems < 0 {
			return model.Group{}, fmt.Errorf("max_items 不能为负数")
		}
		g.MaxItems = *req.MaxItems
	}
	if req.SendResolved != nil {
		v := *req.SendResolved
		g.SendResolved = &v
	}
	g.UpdatedAt = time.Now()
	if err := s.db.Save(&g).Error; err != nil {
		return model.Group{}, err
	}
	return g, nil
}

func (s *GroupService) Delete(id string) error {
	if id == group.DefaultGroupID {
		return fmt.Errorf("默认分组不能删除")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.Get(id); !ok {
		return fmt.Errorf("分组不存在")
	}
	return s.db.Delete(&model.Group{}, "id = ?", id).Error
}

// HasOwnChannels reports whether the group has customized channel config
// (set when saving channels under a specific group in 通知方式).
func HasOwnChannels(g model.Group) bool {
	return g.ChannelsCustom
}

// SyncChannelsToInheriting copies global channels into groups that still inherit
// global notification settings, so business-group UI stays in sync.
func (s *GroupService) SyncChannelsToInheriting(ch config.NotificationChannels) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var groups []model.Group
	if err := s.db.Find(&groups).Error; err != nil {
		return 0, err
	}
	n := 0
	now := time.Now()
	for i := range groups {
		g := &groups[i]
		if HasOwnChannels(*g) {
			continue
		}
		g.Channels = ch
		g.ChannelsCustom = false
		g.UpdatedAt = now
		if err := s.db.Save(g).Error; err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

func newGroupID() string {
	return newID("group")
}
