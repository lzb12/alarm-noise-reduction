// Package group holds business-group request DTOs.
// The GORM entity is model.Group.
package group

import "smart-alert-aggregator/internal/config"

// DefaultGroupID mirrors model.DefaultGroupID for DTO-layer convenience.
const DefaultGroupID = "group-default"

// CreateRequest is the API payload for creating a group.
type CreateRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// UpdateRequest is the API payload for updating a group.
type UpdateRequest struct {
	Name         *string                      `json:"name"`
	Description  *string                      `json:"description"`
	Channels     *config.NotificationChannels `json:"channels"`
	Cooldown     *string                      `json:"cooldown"`
	WaitTime     *string                      `json:"wait_time"`
	MaxItems     *int                         `json:"max_items"`
	SendResolved *bool                        `json:"send_resolved"`
}
