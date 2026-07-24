package model

import "time"

// Datasource is a Prometheus data source (table "datasources").
type Datasource struct {
	ID        string    `json:"id" gorm:"primaryKey"`
	Name      string    `json:"name"`
	URL       string    `json:"url"` // e.g. http://prometheus:9090
	Username  string    `json:"username,omitempty"`
	Password  string    `json:"password,omitempty"`
	GroupID   string    `json:"group_id,omitempty" gorm:"index"`
	Enabled   bool      `json:"enabled"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (Datasource) TableName() string { return "datasources" }

// Public omits password.
func (s Datasource) Public() Datasource {
	cp := s
	if cp.Password != "" {
		cp.Password = "********"
	}
	return cp
}
