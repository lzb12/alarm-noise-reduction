package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

const (
	DefaultBrandName     = "聚合告警"
	DefaultBrandSubtitle = "Alert Aggregate"
	DefaultBrandMark     = "聚"
	maxBrandAvatarBytes  = 350_000 // ~350KB data-URL payload
)

// BrandConfig is the UI product identity (sidebar / login).
type BrandConfig struct {
	Name     string `json:"name" yaml:"name"`
	Subtitle string `json:"subtitle" yaml:"subtitle"`
	Mark     string `json:"mark" yaml:"mark"`     // short text when Avatar empty
	Avatar   string `json:"avatar" yaml:"avatar"` // data:image/...;base64,...
}

// DefaultBrand returns the built-in product branding.
func DefaultBrand() BrandConfig {
	return BrandConfig{
		Name:     DefaultBrandName,
		Subtitle: DefaultBrandSubtitle,
		Mark:     DefaultBrandMark,
	}
}

// BrandOverlayPath returns data/brand.yaml next to the mute store.
func BrandOverlayPath(muteStorePath string) string {
	dir := filepath.Dir(muteStorePath)
	if dir == "" || dir == "." {
		return filepath.Join("data", "brand.yaml")
	}
	return filepath.Join(dir, "brand.yaml")
}

// LoadBrand reads brand.yaml or returns defaults when missing.
func LoadBrand(path string) (BrandConfig, error) {
	b := DefaultBrand()
	if path == "" {
		return b, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return b, nil
		}
		return b, fmt.Errorf("read brand: %w", err)
	}
	if len(data) == 0 {
		return b, nil
	}
	var o BrandConfig
	if err := yaml.Unmarshal(data, &o); err != nil {
		return b, fmt.Errorf("parse brand: %w", err)
	}
	return NormalizeBrand(o), nil
}

// SaveBrand persists brand settings.
func SaveBrand(path string, b BrandConfig) error {
	if path == "" {
		return fmt.Errorf("brand path is empty")
	}
	b = NormalizeBrand(b)
	if err := ValidateBrand(b); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("mkdir brand: %w", err)
		}
	}
	data, err := yaml.Marshal(b)
	if err != nil {
		return fmt.Errorf("marshal brand: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("write brand: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("rename brand: %w", err)
	}
	return nil
}

// NormalizeBrand fills defaults for empty fields.
func NormalizeBrand(b BrandConfig) BrandConfig {
	b.Name = strings.TrimSpace(b.Name)
	b.Subtitle = strings.TrimSpace(b.Subtitle)
	b.Mark = strings.TrimSpace(b.Mark)
	b.Avatar = strings.TrimSpace(b.Avatar)
	if b.Name == "" {
		b.Name = DefaultBrandName
	}
	if b.Subtitle == "" {
		b.Subtitle = DefaultBrandSubtitle
	}
	if b.Mark == "" {
		r, _ := utf8.DecodeRuneInString(b.Name)
		if r != utf8.RuneError && r != 0 {
			b.Mark = string(r)
		} else {
			b.Mark = DefaultBrandMark
		}
	}
	if utf8.RuneCountInString(b.Mark) > 2 {
		var out []rune
		for _, r := range b.Mark {
			out = append(out, r)
			if len(out) == 2 {
				break
			}
		}
		b.Mark = string(out)
	}
	return b
}

// ValidateBrand checks avatar payload constraints.
func ValidateBrand(b BrandConfig) error {
	if b.Avatar == "" {
		return nil
	}
	if !strings.HasPrefix(b.Avatar, "data:image/") {
		return fmt.Errorf("头像必须是图片 data URL")
	}
	if len(b.Avatar) > maxBrandAvatarBytes {
		return fmt.Errorf("头像过大，请压缩到约 200KB 以内")
	}
	return nil
}
