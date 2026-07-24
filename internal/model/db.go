// Package model owns GORM entities and the shared SQLite database.
// Controllers/services must not define table structs elsewhere.
package model

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	glogger "gorm.io/gorm/logger"
)

// Open opens (and migrates) the SQLite database at path using the pure-Go
// driver, so no cgo is required. The empty path defaults to data/app.db.
func Open(path string) (*gorm.DB, error) {
	if path == "" {
		path = "data/app.db"
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("mkdir db dir: %w", err)
		}
	}
	dsn := path + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: glogger.Default.LogMode(glogger.Silent),
	})
	if err != nil {
		return nil, fmt.Errorf("open db %s: %w", path, err)
	}
	if err := Migrate(db); err != nil {
		return nil, err
	}
	return db, nil
}

// Migrate creates/updates the schema for all persistent entities.
func Migrate(db *gorm.DB) error {
	if err := db.AutoMigrate(
		&User{}, &Role{}, &Session{},
		&Group{},
		&Tag{},
		&Datasource{},
		&AlertRule{},
		&MuteRule{},
	); err != nil {
		return fmt.Errorf("auto migrate: %w", err)
	}
	return nil
}
