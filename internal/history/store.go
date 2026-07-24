package history

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "github.com/glebarez/go-sqlite" // same pure-Go driver as GORM (glebarez/sqlite)
)

// Event is a persisted notify / mute / suppress / recovery record.
type Event struct {
	ID        int64     `json:"id"`
	Time      time.Time `json:"time"`
	Action    string    `json:"action"`
	AlertName string    `json:"alertname"`
	Severity  string    `json:"severity"`
	Count     int       `json:"count"`
	Targets   []string  `json:"targets,omitempty"`
	Detail    string    `json:"detail,omitempty"`
	Resolved  bool      `json:"resolved"`
}

// Store persists alert history in SQLite.
type Store struct {
	db         *sql.DB
	path       string
	retainDays int
}

func NewStore(path string, retainDays int) (*Store, error) {
	if path == "" {
		path = "data/history.db"
	}
	if retainDays <= 0 {
		retainDays = 90
	}
	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("mkdir history db: %w", err)
		}
	}
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, fmt.Errorf("open history db: %w", err)
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db, path: path, retainDays: retainDays}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Path() string { return s.path }

func (s *Store) Close() error {
	if s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *Store) migrate() error {
	_, err := s.db.Exec(`
CREATE TABLE IF NOT EXISTS alert_history (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  ts INTEGER NOT NULL,
  action TEXT NOT NULL,
  alertname TEXT NOT NULL DEFAULT '',
  severity TEXT NOT NULL DEFAULT '',
  count INTEGER NOT NULL DEFAULT 0,
  targets_json TEXT NOT NULL DEFAULT '[]',
  detail TEXT NOT NULL DEFAULT '',
  resolved INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_alert_history_ts ON alert_history(ts DESC);
`)
	return err
}

// Append writes one history event.
func (s *Store) Append(ev Event) error {
	if s == nil || s.db == nil {
		return nil
	}
	if ev.Time.IsZero() {
		ev.Time = time.Now()
	}
	targets := ev.Targets
	if targets == nil {
		targets = []string{}
	}
	b, _ := json.Marshal(targets)
	resolved := 0
	if ev.Resolved {
		resolved = 1
	}
	_, err := s.db.Exec(
		`INSERT INTO alert_history(ts, action, alertname, severity, count, targets_json, detail, resolved)
		 VALUES(?,?,?,?,?,?,?,?)`,
		ev.Time.UnixMilli(), ev.Action, ev.AlertName, ev.Severity, ev.Count, string(b), ev.Detail, resolved,
	)
	return err
}

// List returns newest-first events.
func (s *Store) List(limit, offset int) ([]Event, int, error) {
	if s == nil || s.db == nil {
		return nil, 0, nil
	}
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}
	if offset < 0 {
		offset = 0
	}
	var total int
	if err := s.db.QueryRow(`SELECT COUNT(1) FROM alert_history`).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Query(
		`SELECT id, ts, action, alertname, severity, count, targets_json, detail, resolved
		 FROM alert_history ORDER BY ts DESC, id DESC LIMIT ? OFFSET ?`,
		limit, offset,
	)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	out := make([]Event, 0, limit)
	for rows.Next() {
		var (
			ev         Event
			ts         int64
			targetsRaw string
			resolved   int
		)
		if err := rows.Scan(&ev.ID, &ts, &ev.Action, &ev.AlertName, &ev.Severity, &ev.Count, &targetsRaw, &ev.Detail, &resolved); err != nil {
			return nil, 0, err
		}
		ev.Time = time.UnixMilli(ts)
		ev.Resolved = resolved == 1
		_ = json.Unmarshal([]byte(targetsRaw), &ev.Targets)
		out = append(out, ev)
	}
	return out, total, rows.Err()
}

// PurgeOlderThan deletes records older than retainDays.
func (s *Store) PurgeOlderThan() (int64, error) {
	if s == nil || s.db == nil {
		return 0, nil
	}
	cutoff := time.Now().AddDate(0, 0, -s.retainDays).UnixMilli()
	res, err := s.db.Exec(`DELETE FROM alert_history WHERE ts < ?`, cutoff)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// StartRetentionLoop periodically deletes expired history.
func (s *Store) StartRetentionLoop(stop <-chan struct{}) {
	if s == nil {
		return
	}
	run := func() {
		n, err := s.PurgeOlderThan()
		if err != nil {
			log.Printf("history: purge error: %v", err)
			return
		}
		if n > 0 {
			log.Printf("history: purged %d expired record(s)", n)
		}
	}
	run()
	ticker := time.NewTicker(6 * time.Hour)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				run()
			case <-stop:
				return
			}
		}
	}()
}

func NormalizeAction(action string) string {
	return strings.TrimSpace(action)
}
