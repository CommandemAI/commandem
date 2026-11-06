package recipehub

import (
	"errors"
	"reflect"
	"testing"
)

func TestAuditSkillMeasurementFollowsExactSubmittedContent(t *testing.T) {
	const md = "---\nname: measured-fixture\n---\nfixture body"
	const eval = "[[case]]\nprompt = \"fixture\"\n"
	for _, change := range []string{"skill", "eval", "unchanged"} {
		t.Run(change, func(t *testing.T) {
			store, err := Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if _, err := store.SubmitSkill("measured-fixture", md, eval, "owner", true, t0()); err != nil {
				t.Fatal(err)
			}
			verdict := SkillVerdict{Model: "fixture", Verdict: "HELPS", Delta: 4, Pairs: 10, MeasuredAt: t0()}
			if _, err := store.SetSkillVerdict("measured-fixture", verdict); err != nil {
				t.Fatal(err)
			}
			if _, err := store.ModerateSkill("measured-fixture", true, false, "", t0()); err != nil {
				t.Fatal(err)
			}
			if _, err := store.IncSkillDownload("measured-fixture"); err != nil {
				t.Fatal(err)
			}
			nextMD, nextEval := md, eval
			if change == "skill" {
				nextMD += "\nnew treatment"
			}
			if change == "eval" {
				nextEval += "expect_contains = [\"changed criterion\"]\n"
			}
			entry, err := store.SubmitSkill("measured-fixture", nextMD, nextEval, "owner", true, t0())
			if err != nil {
				t.Fatal(err)
			}
			if entry.Downloads != 1 {
				t.Error("resubmit lost owner download count")
			}
			if change == "unchanged" {
				if !reflect.DeepEqual(entry.Verdict, &verdict) {
					t.Error("byte-identical measured skill lost its verdict")
				}
				if _, err := store.ModerateSkill(entry.Slug, true, false, "", t0()); err != nil {
					t.Fatalf("identical measurement refused: %v", err)
				}
			} else {
				if entry.Verdict != nil {
					t.Error("changed artifact kept an old measured verdict")
				}
				if _, err := store.ModerateSkill(entry.Slug, true, false, "", t0()); !errors.Is(err, ErrUnmeasuredSkill) {
					t.Errorf("changed artifact passed measured gate: %v", err)
				}
				if _, err := store.ModerateSkill(entry.Slug, true, true, "explicit owner override", t0()); err != nil {
					t.Fatalf("explicit owner override removed: %v", err)
				}
			}
		})
	}
}
