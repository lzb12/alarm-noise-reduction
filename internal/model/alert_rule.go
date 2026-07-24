package model

import "time"

// AlertRule is a Nightingale-style Prometheus alert rule (table "alert_rules").
type AlertRule struct {
	ID           string            `json:"id" gorm:"primaryKey"`
	Name         string            `json:"name"`
	Note         string            `json:"note,omitempty"`
	GroupID      string            `json:"group_id" gorm:"index"`
	DatasourceID string            `json:"datasource_id"`
	PromQL       string            `json:"prom_ql"`
	Severity     string            `json:"severity"`      // critical / warning / info
	For          string            `json:"for"`           // e.g. 0s, 1m, 5m
	EvalInterval string            `json:"eval_interval"` // e.g. 30s
	Cooldown     string            `json:"cooldown,omitempty"`
	Labels       map[string]string `json:"labels,omitempty" gorm:"serializer:json"`
	Annotations  map[string]string `json:"annotations,omitempty" gorm:"serializer:json"`
	Enabled      bool              `json:"enabled"`
	Source       string            `json:"source,omitempty"` // custom | prometheus
	LastEvalAt   *time.Time        `json:"last_eval_at,omitempty"`
	LastError    string            `json:"last_error,omitempty"`
	EvalState    string            `json:"eval_state,omitempty"` // ok | pending | firing | error
	FiringCount  int               `json:"firing_count"`
	CreatedAt    time.Time         `json:"created_at"`
	UpdatedAt    time.Time         `json:"updated_at"`
}

func (AlertRule) TableName() string { return "alert_rules" }
