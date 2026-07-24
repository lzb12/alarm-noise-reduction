package model

import "time"

// Tag groups targets and per-rule levels within a business group (table "tags").
type Tag struct {
	ID          string            `json:"id" gorm:"primaryKey"`
	Name        string            `json:"name"`
	GroupID     string            `json:"group_id" gorm:"index"`
	Description string            `json:"description,omitempty"`
	Targets     []string          `json:"targets" gorm:"serializer:json"`     // canonical target tokens
	RuleLevels  map[string]string `json:"rule_levels" gorm:"serializer:json"` // alertname -> S1|S2|S3
	CreatedAt   time.Time         `json:"created_at"`
	UpdatedAt   time.Time         `json:"updated_at"`
}

func (Tag) TableName() string { return "tags" }
