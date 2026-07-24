package model

import (
	"time"

	"smart-alert-aggregator/internal/config"
)

const DefaultGroupID = "group-default"

// Group is a business namespace for rules, channels, and access control (table "groups").
// Empty Cooldown / WaitTime / MaxItems==0 / SendResolved==nil means inherit global notification settings.
// ChannelsCustom=false means channels follow global notification settings (kept in sync on global save).
type Group struct {
	ID             string                      `json:"id" gorm:"primaryKey"`
	Name           string                      `json:"name"`
	Description    string                      `json:"description,omitempty"`
	Channels       config.NotificationChannels `json:"channels" gorm:"serializer:json"`
	ChannelsCustom bool                        `json:"channels_custom"`
	Cooldown       string                      `json:"cooldown,omitempty"`
	WaitTime       string                      `json:"wait_time,omitempty"`
	MaxItems       int                         `json:"max_items,omitempty"`
	SendResolved   *bool                       `json:"send_resolved,omitempty"`
	CreatedAt      time.Time                   `json:"created_at"`
	UpdatedAt      time.Time                   `json:"updated_at"`
}

func (Group) TableName() string { return "groups" }
