// Package alertrule holds alert-rule DTOs and the background PromQL evaluator.
// The GORM entity is model.AlertRule.
package alertrule

import (
	"strings"
	"time"
)

type CreateRequest struct {
	Name         string            `json:"name"`
	Note         string            `json:"note"`
	GroupID      string            `json:"group_id"`
	DatasourceID string            `json:"datasource_id"`
	PromQL       string            `json:"prom_ql"`
	Severity     string            `json:"severity"`
	For          string            `json:"for"`
	EvalInterval string            `json:"eval_interval"`
	Cooldown     string            `json:"cooldown"`
	Labels       map[string]string `json:"labels"`
	Annotations  map[string]string `json:"annotations"`
	Enabled      *bool             `json:"enabled"`
	Source       string            `json:"source"`
}

type UpdateRequest struct {
	Name         *string           `json:"name"`
	Note         *string           `json:"note"`
	GroupID      *string           `json:"group_id"`
	DatasourceID *string           `json:"datasource_id"`
	PromQL       *string           `json:"prom_ql"`
	Severity     *string           `json:"severity"`
	For          *string           `json:"for"`
	EvalInterval *string           `json:"eval_interval"`
	Cooldown     *string           `json:"cooldown"` // nil=keep; ""=clear to global
	Labels       map[string]string `json:"labels"`
	Annotations  map[string]string `json:"annotations"`
	Enabled      *bool             `json:"enabled"`
}

const DefaultEvalInterval = "30s"

// ParseEvalInterval returns the rule's query interval (default 30s).
func ParseEvalInterval(s string) time.Duration {
	d, err := time.ParseDuration(strings.TrimSpace(s))
	if err != nil || d < 5*time.Second {
		return 30 * time.Second
	}
	return d
}
