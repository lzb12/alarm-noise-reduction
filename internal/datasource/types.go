// Package datasource holds Prometheus client helpers and request DTOs.
// The GORM entity is model.Datasource.
package datasource

// CreateRequest is the API payload for adding a data source.
type CreateRequest struct {
	Name     string `json:"name"`
	URL      string `json:"url"`
	Username string `json:"username"`
	Password string `json:"password"`
	GroupID  string `json:"group_id"`
	Enabled  *bool  `json:"enabled"`
}

// UpdateRequest is the API payload for updating a data source.
type UpdateRequest struct {
	Name     *string `json:"name"`
	URL      *string `json:"url"`
	Username *string `json:"username"`
	Password *string `json:"password"` // nil = keep; "" = clear
	GroupID  *string `json:"group_id"`
	Enabled  *bool   `json:"enabled"`
}

// TestResult is the outcome of a connectivity check.
type TestResult struct {
	OK         bool   `json:"ok"`
	Message    string `json:"message"`
	Version    string `json:"version,omitempty"`
	AlertRules int    `json:"alert_rules"`
	LatencyMS  int64  `json:"latency_ms"`
}
