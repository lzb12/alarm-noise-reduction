package model

import "time"

// User is a login account (table "users").
type User struct {
	ID           string    `json:"id" gorm:"primaryKey"`
	Username     string    `json:"username" gorm:"uniqueIndex"`
	DisplayName  string    `json:"display_name"`
	PasswordHash string    `json:"password_hash"`
	RoleIDs      []string  `json:"role_ids" gorm:"serializer:json"`
	ExtraPerms   []string  `json:"extra_perms" gorm:"serializer:json"`
	GroupIDs     []string  `json:"group_ids" gorm:"serializer:json"` // empty + roles empty groups => all groups
	Disabled     bool      `json:"disabled"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

func (User) TableName() string { return "users" }

// PublicUser omits password hash.
type PublicUser struct {
	ID          string    `json:"id"`
	Username    string    `json:"username"`
	DisplayName string    `json:"display_name"`
	RoleIDs     []string  `json:"role_ids"`
	ExtraPerms  []string  `json:"extra_perms"`
	GroupIDs    []string  `json:"group_ids"`
	Disabled    bool      `json:"disabled"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (u User) Public() PublicUser {
	return PublicUser{
		ID:          u.ID,
		Username:    u.Username,
		DisplayName: u.DisplayName,
		RoleIDs:     append([]string(nil), u.RoleIDs...),
		ExtraPerms:  append([]string(nil), u.ExtraPerms...),
		GroupIDs:    append([]string(nil), u.GroupIDs...),
		Disabled:    u.Disabled,
		CreatedAt:   u.CreatedAt,
		UpdatedAt:   u.UpdatedAt,
	}
}
