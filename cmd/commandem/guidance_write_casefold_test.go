package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/brief"
)

// This tests the real shared API, not an imitation of its Git guard. Legacy
// canonical-path queries are only delivery witnesses for the case-folded edge.
func TestGuidancePlanCasefoldTrackedDirty(t *testing.T) {
	for _, kind := range []string{"canonical_dirty_opposite", "casefold_default_env", "casefold_literal_pathspec_env"} {
		t.Run(kind, func(t *testing.T) {
			f := guidanceContractNew(t)
			upper := filepath.Join(f.dir, "CLAUDE.md")
			lower := filepath.Join(f.dir, "claude.md")
			if strings.HasPrefix(kind, "casefold_") {
				// Two hops make the real index spelling deterministic without changing
				// core.ignorecase, forcing a rename, or depending on git mv case quirks.
				guidanceContractGit(t, f.dir, "mv", "--", "CLAUDE.md", "casefold-fixture-intermediate.md")
				guidanceContractGit(t, f.dir, "mv", "--", "casefold-fixture-intermediate.md", "claude.md")
				guidanceContractGit(t, f.dir, "commit", "-qm", "fixture lowercase guidance spelling")
				lowInfo, err := os.Stat(lower)
				if err != nil || !lowInfo.Mode().IsRegular() {
					t.Fatal("INVALID_CASEFOLD_LOWER_FILE", err)
				}
				upInfo, err := os.Stat(upper)
				if os.IsNotExist(err) {
					t.Skip("case-folded CLAUDE.md/claude.md alias is not delivered on this case-sensitive filesystem")
				}
				if err != nil {
					t.Fatal("INVALID_CASEFOLD_UPPER_FILE", err)
				}
				if !os.SameFile(lowInfo, upInfo) {
					t.Skip("case-folded CLAUDE.md/claude.md physical alias is not delivered on this filesystem")
				}
				stored := strings.Split(strings.TrimSuffix(guidanceContractGit(t, f.dir, "ls-files", "-z"), "\x00"), "\x00")
				if !reflect.DeepEqual(stored, []string{"AGENTS.md", "GEMINI.md", "claude.md"}) {
					t.Fatal("INVALID_CASEFOLD_INDEX_SPELLING", stored)
				}
				if got := guidanceContractGit(t, f.dir, "status", "--porcelain=v1", "-z", "--untracked-files=no"); got != "" {
					t.Fatal("INVALID_CASEFOLD_BASE_NOT_CLEAN", got)
				}
			}
			raw, err := os.ReadFile(upper)
			if err != nil {
				t.Fatal("INVALID_CASEFOLD_PREIMAGE_READ", err)
			}
			edit := append([]byte("SYNTHETIC UNCOMMITTED CASEFOLD GUIDANCE EDIT\n"), raw...)
			if err := os.WriteFile(upper, edit, 0600); err != nil {
				t.Fatal("INVALID_CASEFOLD_EDIT", err)
			}
			canonicalStatus := guidanceContractGit(t, f.dir, "status", "--porcelain=v1", "-z", "--untracked-files=no", "--", "CLAUDE.md", "AGENTS.md", "GEMINI.md")
			canonicalNames := guidanceContractGit(t, f.dir, "ls-files", "-z", "--", "CLAUDE.md", "AGENTS.md", "GEMINI.md")
			fullStatus := guidanceContractGit(t, f.dir, "status", "--porcelain=v1", "-z", "--untracked-files=no")
			if strings.HasPrefix(kind, "casefold_") {
				upperInfo, ue := os.Stat(upper)
				lowerInfo, le := os.Stat(lower)
				actual, re := os.ReadFile(lower)
				if ue != nil || le != nil || re != nil || !os.SameFile(upperInfo, lowerInfo) || !bytes.Equal(actual, edit) {
					t.Fatal("INVALID_CASEFOLD_IDENTITY_OR_EDIT_DELIVERY", ue, le, re)
				}
				lowerStatus := guidanceContractGit(t, f.dir, "status", "--porcelain=v1", "-z", "--untracked-files=no", "--", "claude.md")
				if lowerStatus != " M claude.md\x00" || fullStatus != lowerStatus || canonicalStatus != "" || strings.Contains(canonicalNames, "claude.md") || strings.Contains(canonicalNames, "CLAUDE.md") {
					t.Fatal("INVALID_CASEFOLD_QUERY_MISS_NOT_DELIVERED", canonicalStatus, lowerStatus, fullStatus, canonicalNames)
				}
				t.Logf("CASEFOLD_PLAN_DELIVERY same_file=true stored_lower=true uppercase_edit_delivered=true canonical_status=%q lower_status=%q full_status=%q canonical_names=%q", canonicalStatus, lowerStatus, fullStatus, canonicalNames)
			} else if canonicalStatus != " M CLAUDE.md\x00" || fullStatus != canonicalStatus || !strings.Contains(canonicalNames, "CLAUDE.md\x00") {
				t.Fatal("INVALID_CASEFOLD_CANONICAL_OPPOSITE", canonicalStatus, fullStatus, canonicalNames)
			}
			guidanceContractDirectiveChange(t, f)
			directives, err := os.ReadFile(brief.DirectivesPath())
			if err != nil {
				t.Fatal("INVALID_CASEFOLD_DIRECTIVE_READ", err)
			}
			composed := brief.ComposeForProject(guidanceContractProject, f.dir, "", string(directives))
			if !strings.Contains(composed, "Deliver the exact synthetic directive.") {
				t.Fatal("INVALID_CASEFOLD_DIRECTIVE_NOT_DELIVERED")
			}
			before := guidanceContractFiles(t, f)
			indexBefore := guidanceContractGit(t, f.dir, "ls-files", "--stage", "-z")
			if kind == "casefold_literal_pathspec_env" {
				// Set only after real Git setup, alias/query delivery and preimage
				// capture. The production child must not inherit this pathspec
				// mode when it adds its own case-insensitive selector.
				t.Setenv("GIT_LITERAL_PATHSPECS", "1")
				if got := guidanceContractGit(t, f.dir, "status", "--porcelain=v1", "-z", "--untracked-files=no", "--", "CLAUDE.md", "AGENTS.md", "GEMINI.md"); got != "" {
					t.Fatal("INVALID_CASEFOLD_LITERAL_PATHSPEC_QUERY", got)
				}
				t.Log("CASEFOLD_LITERAL_PATHSPEC_DELIVERY inherited_flag=1 canonical_status_empty=true")
			}
			plan, planErr := brief.PlanGuidance(f.dir, composed, false, true)
			written := 0
			if planErr == nil {
				changed := 0
				for _, target := range plan.Targets {
					if target.Changed {
						changed++
					}
				}
				if changed != 3 {
					t.Fatal("INVALID_CASEFOLD_PLANNED_MUTATION", changed)
				}
				written, planErr = plan.Apply(brief.WriteOrigin{Writer: "brief_apply", Trigger: "explicit"})
			}
			after := guidanceContractFiles(t, f)
			for _, name := range guidanceContractNames {
				if after[name] != before[name] {
					t.Errorf("GUIDANCE_CASEFOLD_DIRTY_WRITE kind=%s target=%s", kind, name)
				}
			}
			indexAfter := guidanceContractGit(t, f.dir, "ls-files", "--stage", "-z")
			statusAfter := guidanceContractGit(t, f.dir, "status", "--porcelain=v1", "-z", "--untracked-files=no")
			if indexBefore != indexAfter || statusAfter != fullStatus {
				t.Errorf("GUIDANCE_CASEFOLD_INDEX_OR_STATUS_CHANGED kind=%s", kind)
			}
			if written != 0 || planErr == nil {
				t.Errorf("GUIDANCE_CASEFOLD_GUARD_MISSED kind=%s written=%d err=%v", kind, written, planErr)
			} else {
				var refused *brief.GuidanceWriteError
				wantReason := "dirty_tracked_guidance"
				if strings.HasPrefix(kind, "casefold_") {
					wantReason = "guidance_git_state_unknown"
				}
				if !errors.As(planErr, &refused) || refused.Reason != wantReason {
					t.Fatalf("INVALID_CASEFOLD_UNRELATED_REFUSAL kind=%s err=%v", kind, planErr)
				}
			}
			t.Logf("CASEFOLD_PLAN_RESULT kind=%s written=%d reason=%q", kind, written, brief.GuidanceWriteReason(planErr))
		})
	}
}
