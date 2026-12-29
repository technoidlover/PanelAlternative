package systemview

import (
	"strings"
	"testing"
	"time"
)

func TestSystemSnapshotBoundaries(t *testing.T) {
	base := func() Snapshot {
		return Snapshot{Kind: "time", CollectedAt: time.Now(), Sections: []Section{{ID: "clock", Title: "Clock", Status: "ok", Columns: []string{"Key"}, Rows: [][]string{{"UTC"}}, Note: "Read only"}}}
	}
	if err := Validate(base(), "time"); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*Snapshot){func(s *Snapshot) { s.Kind = "security" }, func(s *Snapshot) { s.CollectedAt = time.Time{} }, func(s *Snapshot) { s.Sections[0].Rows[0][0] = strings.Repeat("é", 1025) }, func(s *Snapshot) { s.Sections[0].Rows[0][0] = "hidden\u202e" }, func(s *Snapshot) { s.Sections[0].Columns = nil }, func(s *Snapshot) { s.Sections[0].Rows = nil }, func(s *Snapshot) { s.Sections[0].Rows = [][]string{{"a", "b"}} }, func(s *Snapshot) { s.Sections = append(s.Sections, s.Sections[0]) }, func(s *Snapshot) { s.Sections[0].Status = "success" }} {
		s := base()
		change(&s)
		if Validate(s, "time") == nil {
			t.Fatal("malformed native snapshot accepted")
		}
	}
}
