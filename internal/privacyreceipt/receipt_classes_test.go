package privacyreceipt

import (
	"fmt"
	"testing"
)

// Labelled sends used to share the 500-row allow cap with clean allows, which
// evicted them within about a day. They are their own class: the last
// maxLabelled survive any amount of clean allow traffic and refusals.
func TestLabelledSendsHaveTheirOwnRetentionClass(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	add := func(id, decision string, labelled bool, n int) {
		for i := 0; i < n; i++ {
			if err := Append(Receipt{DecisionID: fmt.Sprintf("%s-%d", id, i), Provider: "claude", Account: "default",
				Classification: "internal", Posture: "unknown", Decision: decision, Rule: "test", Labelled: labelled}); err != nil {
				t.Fatal(err)
			}
		}
	}
	add("labelled", "allow", true, maxLabelled+30)
	add("refusal", "require_ack", false, 3)
	add("clean", "allow", false, maxRecords+40)
	got, err := Recent(10 * maxLabelled)
	if err != nil {
		t.Fatal(err)
	}
	labelled, clean, refusals := 0, 0, 0
	oldestLabelled := ""
	for _, r := range got {
		switch {
		case r.Decision != "allow":
			refusals++
		case r.Labelled:
			if labelled == 0 {
				oldestLabelled = r.DecisionID
			}
			labelled++
		default:
			clean++
		}
	}
	if labelled != maxLabelled || clean != maxRecords || refusals != 3 {
		t.Fatalf("labelled=%d clean=%d refusals=%d, want %d, %d and 3", labelled, clean, refusals, maxLabelled, maxRecords)
	}
	if oldestLabelled != "labelled-30" {
		t.Fatalf("the oldest labelled rows go first; oldest kept = %s", oldestLabelled)
	}
}

// Classification must not depend on how a line was formatted, and a line that
// is not one whole object is never treated as allow noise.
func TestLineClassHandlesForeignFormattingAndCorruption(t *testing.T) {
	for line, want := range map[string]int{
		`{"decision":"allow","rule":"r"}`:                                 classAllow,
		`{"decision":"allow","rule":"r","labelled":true}`:                 classLabelled,
		`{"decision":"require_ack","labelled":true}`:                      classOther,
		`{"decision":"block"}`:                                            classOther,
		`{ "decision" : "allow", "labelled" : true }`:                     classLabelled,
		`{ "decision" : "allow" }`:                                        classAllow,
		`{"decision":"allow","labelled":true`:                             classOther, // torn
		`not json`:                                                        classOther,
		`{"project":"say \"decision\":\"allow\"","decision":"block"}`:     classOther,
		`{"decision":"block","rule":"x \"labelled\":true"}`:               classOther,
		`{"decision":"allow","project":"p \"labelled\":true","rule":"r"}`: classAllow,
	} {
		if got := lineClass([]byte(line)); got != want {
			t.Errorf("lineClass(%s) = %d, want %d", line, got, want)
		}
	}
}
