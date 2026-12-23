package appserver

import (
	"errors"
	"strings"
	"testing"
)

func TestSkillsSeedingAndNoReseedAfterDelete(t *testing.T) {
	store := NewStore(t.TempDir())
	initial, err := store.ListSkills()
	if err != nil {
		t.Fatalf("ListSkills failed: %v", err)
	}
	if len(initial) != 4 {
		t.Fatalf("expected 4 starter skills, got %d", len(initial))
	}

	if err := store.DeleteSkill("code-reviewer"); err != nil {
		t.Fatalf("DeleteSkill failed: %v", err)
	}
	after, err := store.ListSkills()
	if err != nil {
		t.Fatalf("ListSkills after delete failed: %v", err)
	}
	if len(after) != 3 {
		t.Fatalf("expected deleted starter skill not to re-seed, got %d skills", len(after))
	}
}

func TestSkillsRoundtripAndTraversalGuard(t *testing.T) {
	store := NewStore(t.TempDir())

	if _, err := store.SaveSkill(Skill{ID: "../evil", Name: "Evil", Prompt: "nope"}); !errors.Is(err, errInvalidID) {
		t.Fatalf("expected errInvalidID for traversal id, got %v", err)
	}
	if err := store.DeleteSkill("../../outside"); !errors.Is(err, errInvalidID) {
		t.Fatalf("expected errInvalidID on delete traversal, got %v", err)
	}

	saved, err := store.SaveSkill(Skill{
		Name:        "SQL Optimizer",
		Description: "Rewrite slow queries cleanly.",
		DefaultMode: "plan",
		Prompt:      "Analyze indexes and execution plans before rewriting SQL.",
	})
	if err != nil {
		t.Fatalf("SaveSkill failed: %v", err)
	}
	if saved.ID != "sql-optimizer" {
		t.Fatalf("unexpected slug id: %q", saved.ID)
	}

	picked := store.GetSkillsByIDs([]string{"sql-optimizer", "sql-optimizer"})
	if len(picked) != 1 || picked[0].DefaultMode != "plan" {
		t.Fatalf("unexpected GetSkillsByIDs result: %+v", picked)
	}

	if got := composeSystemPrompt("", nil); got != "" {
		t.Fatalf("expected empty prompt with no skills, got %q", got)
	}
	composed := composeSystemPrompt("Base rule.", picked)
	if !strings.Contains(composed, "Base rule.") || !strings.Contains(composed, "[Skill: SQL Optimizer]") {
		t.Fatalf("unexpected composed prompt: %q", composed)
	}
}
