// Package tag holds level helpers and request DTOs for target tags.
// The GORM entity is model.Tag.
package tag

import "strings"

// Valid levels, highest first.
const (
	LevelS1 = "S1"
	LevelS2 = "S2"
	LevelS3 = "S3"
)

// LevelRank returns a comparable rank (higher = more severe). Unknown = 0.
func LevelRank(level string) int {
	switch strings.ToUpper(strings.TrimSpace(level)) {
	case LevelS1:
		return 3
	case LevelS2:
		return 2
	case LevelS3:
		return 1
	default:
		return 0
	}
}

// IsValidLevel reports whether level is S1/S2/S3.
func IsValidLevel(level string) bool {
	return LevelRank(level) > 0
}

// Request is the create/update payload.
type Request struct {
	Name        string            `json:"name"`
	GroupID     string            `json:"group_id"`
	Description string            `json:"description"`
	Targets     []string          `json:"targets"`
	RuleLevels  map[string]string `json:"rule_levels"`
}
