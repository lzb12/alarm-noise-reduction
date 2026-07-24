package service

import (
	"fmt"
	"net/url"
	"smart-alert-aggregator/internal/model"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"smart-alert-aggregator/internal/datasource"
)

// DatasourceService persists Prometheus data sources in the database.
type DatasourceService struct {
	db *gorm.DB
	mu sync.Mutex
}

func NewDatasourceService(db *gorm.DB, legacyPath string) (*DatasourceService, error) {
	s := &DatasourceService{db: db}
	if err := s.importLegacy(legacyPath); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *DatasourceService) importLegacy(path string) error {
	var count int64
	if err := s.db.Model(&model.Datasource{}).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	var list []model.Datasource
	ok, err := readLegacyJSON(path, &list)
	if err != nil {
		return err
	}
	if !ok || len(list) == 0 {
		return nil
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		for i := range list {
			if err := tx.Create(&list[i]).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *DatasourceService) all() []model.Datasource {
	var list []model.Datasource
	_ = s.db.Order("created_at asc").Find(&list).Error
	return list
}

// List returns all sources with passwords masked.
func (s *DatasourceService) List() []model.Datasource {
	list := s.all()
	out := make([]model.Datasource, 0, len(list))
	for _, src := range list {
		out = append(out, src.Public())
	}
	return out
}

// Get returns a source with its password masked.
func (s *DatasourceService) Get(id string) (model.Datasource, bool) {
	src, ok := s.GetFull(id)
	if !ok {
		return model.Datasource{}, false
	}
	return src.Public(), true
}

// GetFull returns the source including its real password (for query/eval).
func (s *DatasourceService) GetFull(id string) (model.Datasource, bool) {
	var src model.Datasource
	if err := s.db.First(&src, "id = ?", id).Error; err != nil {
		return model.Datasource{}, false
	}
	return src, true
}

// ListFullByGroup returns enabled sources (with real passwords) for a business
// group. Empty GroupID sources belong to the default group; an empty groupID
// argument returns all enabled sources.
func (s *DatasourceService) ListFullByGroup(groupID string) []model.Datasource {
	groupID = strings.TrimSpace(groupID)
	out := make([]model.Datasource, 0)
	for _, src := range s.all() {
		if !src.Enabled {
			continue
		}
		sg := strings.TrimSpace(src.GroupID)
		if sg == "" {
			sg = "group-default"
		}
		if groupID == "" || sg == groupID {
			out = append(out, src)
		}
	}
	return out
}

func (s *DatasourceService) Create(req datasource.CreateRequest) (model.Datasource, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	name := strings.TrimSpace(req.Name)
	rawURL := strings.TrimSpace(req.URL)
	if name == "" {
		return model.Datasource{}, fmt.Errorf("名称不能为空")
	}
	if rawURL == "" {
		return model.Datasource{}, fmt.Errorf("Prometheus URL 不能为空")
	}
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return model.Datasource{}, fmt.Errorf("无效的 Prometheus URL，需含 http/https")
	}
	rawURL = strings.TrimRight(rawURL, "/")
	for _, src := range s.all() {
		if strings.EqualFold(src.Name, name) {
			return model.Datasource{}, fmt.Errorf("名称已存在")
		}
	}
	now := time.Now()
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	src := model.Datasource{
		ID: newID("ds"), Name: name, URL: rawURL,
		Username: strings.TrimSpace(req.Username), Password: req.Password,
		GroupID: strings.TrimSpace(req.GroupID),
		Enabled: enabled, CreatedAt: now, UpdatedAt: now,
	}
	if err := s.db.Create(&src).Error; err != nil {
		return model.Datasource{}, err
	}
	return src.Public(), nil
}

func (s *DatasourceService) Update(id string, req datasource.UpdateRequest) (model.Datasource, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	src, ok := s.GetFull(id)
	if !ok {
		return model.Datasource{}, fmt.Errorf("数据源不存在")
	}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			return model.Datasource{}, fmt.Errorf("名称不能为空")
		}
		for _, other := range s.all() {
			if other.ID != id && strings.EqualFold(other.Name, name) {
				return model.Datasource{}, fmt.Errorf("名称已存在")
			}
		}
		src.Name = name
	}
	if req.URL != nil {
		rawURL := strings.TrimSpace(*req.URL)
		u, err := url.Parse(rawURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return model.Datasource{}, fmt.Errorf("无效的 Prometheus URL")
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
	if req.GroupID != nil {
		src.GroupID = strings.TrimSpace(*req.GroupID)
	}
	if req.Enabled != nil {
		src.Enabled = *req.Enabled
	}
	src.UpdatedAt = time.Now()
	if err := s.db.Save(&src).Error; err != nil {
		return model.Datasource{}, err
	}
	return src.Public(), nil
}

func (s *DatasourceService) Delete(id string) error {
	if _, ok := s.GetFull(id); !ok {
		return fmt.Errorf("数据源不存在")
	}
	return s.db.Delete(&model.Datasource{}, "id = ?", id).Error
}

// Test checks connectivity of a stored source (uses the real password).
func (s *DatasourceService) Test(id string) (datasource.TestResult, error) {
	src, ok := s.GetFull(id)
	if !ok {
		return datasource.TestResult{}, fmt.Errorf("数据源不存在")
	}
	return datasource.TestSource(src)
}
