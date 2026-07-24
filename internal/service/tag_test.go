package service

import (
	"path/filepath"
	"testing"

	"smart-alert-aggregator/internal/model"
	"smart-alert-aggregator/internal/tag"
)

func newTempTagService(t *testing.T) *TagService {
	t.Helper()
	db, err := model.Open(filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	s, err := NewTagService(db, "")
	if err != nil {
		t.Fatalf("new tag service: %v", err)
	}
	return s
}

func TestCreateAndMatchByGroup(t *testing.T) {
	s := newTempTagService(t)
	created, err := s.Create(tag.Request{
		Name:       "core",
		GroupID:    "group-default",
		Targets:    []string{"instance:10.0.0.1", "instance:10.0.0.1"},
		RuleLevels: map[string]string{"RuleA": "S1", "RuleB": "s2"},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if len(created.Targets) != 1 {
		t.Fatalf("want deduped targets=1, got %d", len(created.Targets))
	}
	if created.RuleLevels["RuleB"] != "S2" {
		t.Fatalf("level should be upper-cased, got %q", created.RuleLevels["RuleB"])
	}
	got := s.MatchByGroup("")
	if len(got) != 1 || got[0].ID != created.ID {
		t.Fatalf("MatchByGroup(default) failed: %+v", got)
	}
	if len(s.MatchByGroup("group-other")) != 0 {
		t.Fatalf("unexpected match for other group")
	}
}

func TestCreateRejectsBadLevelAndDupName(t *testing.T) {
	s := newTempTagService(t)
	if _, err := s.Create(tag.Request{Name: "x", RuleLevels: map[string]string{"R": "S9"}}); err == nil {
		t.Fatalf("expected invalid level error")
	}
	if _, err := s.Create(tag.Request{Name: "dup", GroupID: "g1"}); err != nil {
		t.Fatalf("create dup base: %v", err)
	}
	if _, err := s.Create(tag.Request{Name: "DUP", GroupID: "g1"}); err == nil {
		t.Fatalf("expected duplicate name error within same group")
	}
	if _, err := s.Create(tag.Request{Name: "dup", GroupID: "g2"}); err != nil {
		t.Fatalf("same name other group should be allowed: %v", err)
	}
}

func TestUpdatePersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.db")
	db, err := model.Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	s, err := NewTagService(db, "")
	if err != nil {
		t.Fatalf("service: %v", err)
	}
	c, err := s.Create(tag.Request{Name: "t", GroupID: "group-default"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := s.Update(c.ID, tag.Request{Targets: []string{"site:example.com"}, RuleLevels: map[string]string{"R": "S3"}}); err != nil {
		t.Fatalf("update: %v", err)
	}
	db2, err := model.Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	s2, err := NewTagService(db2, "")
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	got, ok := s2.Get(c.ID)
	if !ok || len(got.Targets) != 1 || got.RuleLevels["R"] != "S3" {
		t.Fatalf("persisted state wrong: %+v ok=%v", got, ok)
	}
}

func TestLevelRank(t *testing.T) {
	if !(tag.LevelRank("S1") > tag.LevelRank("S2") && tag.LevelRank("S2") > tag.LevelRank("S3") && tag.LevelRank("S3") > tag.LevelRank("x")) {
		t.Fatalf("level rank ordering wrong")
	}
}
