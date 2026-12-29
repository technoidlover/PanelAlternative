// Package systemview defines bounded, read-only server inspection responses.
package systemview

import (
	"errors"
	"time"
	"unicode"
	"unicode/utf8"
)

type Section struct {
	ID      string     `json:"id"`
	Title   string     `json:"title"`
	Status  string     `json:"status"`
	Columns []string   `json:"columns"`
	Rows    [][]string `json:"rows"`
	Note    string     `json:"note"`
}
type Snapshot struct {
	Kind        string    `json:"kind"`
	CollectedAt time.Time `json:"collected_at"`
	Sections    []Section `json:"sections"`
}

func ValidKind(kind string) bool {
	switch kind {
	case "network", "time", "software", "security", "certificates":
		return true
	}
	return false
}
func text(s string, limit int) bool {
	if len(s) > limit || !utf8.ValidString(s) {
		return false
	}
	for _, c := range s {
		if unicode.IsControl(c) || unicode.Is(unicode.Cf, c) {
			return false
		}
	}
	return true
}
func Validate(s Snapshot, kind string) error {
	if !ValidKind(kind) || s.Kind != kind || s.CollectedAt.IsZero() || len(s.Sections) == 0 || len(s.Sections) > 12 {
		return errors.New("invalid system snapshot")
	}
	seen := map[string]bool{}
	for _, section := range s.Sections {
		if section.ID == "" || !text(section.ID, 80) || seen[section.ID] || section.Title == "" || !text(section.Title, 160) || !text(section.Note, 2048) || len(section.Columns) == 0 || len(section.Columns) > 8 || section.Rows == nil || len(section.Rows) > 64 {
			return errors.New("invalid system section")
		}
		seen[section.ID] = true
		if section.Status != "ok" && section.Status != "partial" && section.Status != "unavailable" {
			return errors.New("invalid system section status")
		}
		for _, col := range section.Columns {
			if col == "" || !text(col, 160) {
				return errors.New("invalid system column")
			}
		}
		for _, row := range section.Rows {
			if len(row) != len(section.Columns) {
				return errors.New("invalid system row")
			}
			for _, cell := range row {
				if !text(cell, 2048) {
					return errors.New("invalid system cell")
				}
			}
		}
	}
	return nil
}
