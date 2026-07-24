package model

import "time"

// Role groups permissions (table "roles").
type Role struct {
	ID          string    `json:"id" gorm:"primaryKey"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Permissions []string  `json:"permissions" gorm:"serializer:json"`
	GroupIDs    []string  `json:"group_ids" gorm:"serializer:json"` // empty = no group restriction from this role
	Builtin     bool      `json:"builtin"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (Role) TableName() string { return "roles" }
