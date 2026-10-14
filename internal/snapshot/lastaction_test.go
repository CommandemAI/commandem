package snapshot

import (
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/project"
)

func TestMergeLastActionCommit(t *testing.T) {
	commitTime := time.Date(2026, 5, 16, 9, 0, 0, 0, time.UTC)
	projects := []project.Project{
		{
			Name: "P",
			Git: &project.GitStatus{
				LastCommitTime:    commitTime,
				LastCommitSubject: "feat(cli): add the pricing page hero",
			},
		},
		{Name: "NoGit"}, // no git, no runs -> no action stamped
	}
	mergeLastAction(projects)

	// Conventional-commit prefix stripped; "committed <subject>" form.
	if got := projects[0].LastAction; got != "committed add the pricing page hero" {
		t.Errorf("LastAction = %q, want %q", got, "committed add the pricing page hero")
	}
	if projects[0].LastActionTime == nil || !projects[0].LastActionTime.Equal(commitTime) {
		t.Errorf("LastActionTime = %v, want %v", projects[0].LastActionTime, commitTime)
	}
	if projects[1].LastAction != "" {
		t.Errorf("project with no git/runs should have no LastAction, got %q", projects[1].LastAction)
	}
	if projects[1].LastActionTime != nil {
		t.Errorf("project with no git/runs should have a nil LastActionTime, got %v", *projects[1].LastActionTime)
	}
}

func TestStripConvPrefix(t *testing.T) {
	cases := map[string]string{
		"feat(cli): smart-reply chips": "smart-reply chips",
		"fix: rotate the key":          "rotate the key",
		"refactor!: rename foo":        "rename foo",
		"docs(readme): update install": "update install",
		"plain subject no prefix":      "plain subject no prefix",
		"WIP: half done":               "half done",
	}
	for in, want := range cases {
		if got := stripConvPrefix(in); got != want {
			t.Errorf("stripConvPrefix(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFirstClause(t *testing.T) {
	if got := firstClause("refactor the parser. also add tests"); got != "refactor the parser" {
		t.Errorf("firstClause = %q", got)
	}
	if got := firstClause("single line goal"); got != "single line goal" {
		t.Errorf("firstClause = %q", got)
	}
}
