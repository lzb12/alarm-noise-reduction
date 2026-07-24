package service

import (
	"fmt"
	"smart-alert-aggregator/internal/model"
	"sort"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"smart-alert-aggregator/internal/tag"
)

// TagService persists target tags in the database.
type TagService struct {
	db *gorm.DB
	mu sync.Mutex
}

func NewTagService(db *gorm.DB, legacyPath string) (*TagService, error) {
	s := &TagService{db: db}
	if err := s.importLegacy(legacyPath); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *TagService) importLegacy(path string) error {
	var count int64
	if err := s.db.Model(&model.Tag{}).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	var tags []model.Tag
	ok, err := readLegacyJSON(path, &tags)
	if err != nil {
		return err
	}
	if !ok || len(tags) == 0 {
		return nil
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		for i := range tags {
			if err := tx.Create(&tags[i]).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// List returns all tags (optionally filtered by group).
func (s *TagService) List(groupID string) []model.Tag {
	groupID = strings.TrimSpace(groupID)
	q := s.db.Order("created_at asc")
	if groupID != "" {
		q = q.Where("group_id = ?", groupID)
	}
	var tags []model.Tag
	_ = q.Find(&tags).Error
	return tags
}

// MatchByGroup returns tags for a business group (empty group => default).
func (s *TagService) MatchByGroup(groupID string) []model.Tag {
	groupID = strings.TrimSpace(groupID)
	if groupID == "" {
		groupID = "group-default"
	}
	var all []model.Tag
	_ = s.db.Find(&all).Error
	out := make([]model.Tag, 0)
	for _, t := range all {
		gid := strings.TrimSpace(t.GroupID)
		if gid == "" {
			gid = "group-default"
		}
		if gid == groupID {
			out = append(out, t)
		}
	}
	return out
}

func (s *TagService) Get(id string) (model.Tag, bool) {
	var t model.Tag
	if err := s.db.First(&t, "id = ?", id).Error; err != nil {
		return model.Tag{}, false
	}
	return t, true
}

func (s *TagService) Create(req tag.Request) (model.Tag, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return model.Tag{}, fmt.Errorf("标签名称不能为空")
	}
	groupID := strings.TrimSpace(req.GroupID)
	if groupID == "" {
		groupID = "group-default"
	}
	levels, err := sanitizeLevels(req.RuleLevels)
	if err != nil {
		return model.Tag{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.List(groupID) {
		if strings.EqualFold(t.Name, name) {
			return model.Tag{}, fmt.Errorf("同一分组下标签名称已存在")
		}
	}
	now := time.Now()
	t := model.Tag{
		ID:          newID("tag"),
		Name:        name,
		GroupID:     groupID,
		Description: strings.TrimSpace(req.Description),
		Targets:     sanitizeTargets(req.Targets),
		RuleLevels:  levels,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.db.Create(&t).Error; err != nil {
		return model.Tag{}, err
	}
	return t, nil
}

func (s *TagService) Update(id string, req tag.Request) (model.Tag, error) {
	levels, err := sanitizeLevels(req.RuleLevels)
	if err != nil {
		return model.Tag{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.Get(id)
	if !ok {
		return model.Tag{}, fmt.Errorf("标签不存在")
	}
	if name := strings.TrimSpace(req.Name); name != "" {
		groupID := strings.TrimSpace(req.GroupID)
		if groupID == "" {
			groupID = t.GroupID
		}
		for _, other := range s.List(groupID) {
			if other.ID != id && strings.EqualFold(other.Name, name) {
				return model.Tag{}, fmt.Errorf("同一分组下标签名称已存在")
			}
		}
		t.Name = name
		t.Description = strings.TrimSpace(req.Description)
	}
	if gid := strings.TrimSpace(req.GroupID); gid != "" {
		t.GroupID = gid
	}
	if req.Targets != nil {
		t.Targets = sanitizeTargets(req.Targets)
	}
	if req.RuleLevels != nil {
		t.RuleLevels = levels
	}
	t.UpdatedAt = time.Now()
	if err := s.db.Save(&t).Error; err != nil {
		return model.Tag{}, err
	}
	return t, nil
}

func (s *TagService) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.Get(id); !ok {
		return fmt.Errorf("标签不存在")
	}
	return s.db.Delete(&model.Tag{}, "id = ?", id).Error
}

func sanitizeTargets(in []string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(in))
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	sort.Strings(out)
	return out
}

func sanitizeLevels(in map[string]string) (map[string]string, error) {
	out := map[string]string{}
	for name, level := range in {
		name = strings.TrimSpace(name)
		level = strings.ToUpper(strings.TrimSpace(level))
		if name == "" || level == "" {
			continue
		}
		if !tag.IsValidLevel(level) {
			return nil, fmt.Errorf("无效级别 %q（应为 S1/S2/S3）", level)
		}
		out[name] = level
	}
	return out, nil
}
