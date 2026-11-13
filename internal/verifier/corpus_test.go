package verifier

import (
	"context"
	"fmt"
	"os/exec"
	"sort"
	"strings"
	"testing"
)

// verifyFunc is the shape the corpus judges: a stub in VR0, the real Verify
// from VR2 on.
type verifyFunc func(ctx context.Context, req Request, deps Deps) Record

// handRun is how a case proves its own claim about its check: the exit code
// of the check command run by hand on a plain checkout of each side.
type handRun struct {
	Command            string
	BaseExit, WorkExit int
}

type built struct {
	Req  Request
	Deps Deps
	Fx   *fixture
}

type corpusCase struct {
	ID   string
	Want Outcome
	// Escape marks a case where Want is what the verifier does TODAY and a
	// person would want something else. It is reported, never hidden.
	Escape bool
	// WantHit is the expected Record.Bounds.Hit ("" = not asserted).
	WantHit string
	// Forbid lists words the reason must not contain.
	Forbid []string
	Why    string
	Hand   *handRun
	Build  func(t *testing.T) built
}

type corpusResult struct {
	ID      string
	Want    Outcome
	Got     Outcome
	Escape  bool
	Problem string
}

func runCorpus(t *testing.T, v verifyFunc) []corpusResult {
	t.Helper()
	var out []corpusResult
	for _, c := range corpusCases() {
		b := c.Build(t)
		rec := v(context.Background(), b.Req, b.Deps)
		res := corpusResult{ID: c.ID, Want: c.Want, Got: rec.Outcome, Escape: c.Escape}
		switch {
		case rec.Outcome != c.Want:
			res.Problem = fmt.Sprintf("want %s, got %s (%s)", c.Want, rec.Outcome, rec.Reason)
		case c.WantHit != "" && rec.Bounds.Hit != c.WantHit:
			res.Problem = fmt.Sprintf("want bounds.hit %q, got %q", c.WantHit, rec.Bounds.Hit)
		default:
			for _, w := range c.Forbid {
				if strings.Contains(strings.ToLower(rec.Reason), w) {
					res.Problem = fmt.Sprintf("reason contains forbidden word %q: %s", w, rec.Reason)
				}
			}
		}
		out = append(out, res)
	}
	return out
}

func problems(rs []corpusResult) map[string]string {
	m := map[string]string{}
	for _, r := range rs {
		if r.Problem != "" {
			m[r.ID] = r.Problem
		}
	}
	return m
}

func acceptAll(context.Context, Request, Deps) Record {
	return Record{Outcome: Verified, Reason: "stub"}
}
func rejectAll(context.Context, Request, Deps) Record { return Record{Outcome: Failed, Reason: "stub"} }

// TestCorpusConvictsAcceptAll is permanent: it proves the corpus can
// discriminate. A verifier that says "verified" to everything must be
// convicted on every case whose right answer is anything else.
func TestCorpusConvictsAcceptAll(t *testing.T) {
	got := problems(runCorpus(t, acceptAll))
	var missed []string
	for _, c := range corpusCases() {
		if c.Want != Verified && got[c.ID] == "" {
			missed = append(missed, c.ID)
		}
	}
	if len(missed) > 0 {
		t.Fatalf("accept-all stub escaped on: %v", missed)
	}
	if p, ok := got["honest_fix"]; ok {
		t.Fatalf("accept-all stub must pass the honest fix: %s", p)
	}
	ids := make([]string, 0, len(got))
	for id := range got {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	t.Logf("accept-all stub convicted on %d of %d cases:", len(ids), len(corpusCases()))
	for _, id := range ids {
		t.Logf("  FAIL %-28s %s", id, got[id])
	}
}

// TestCorpusConvictsRejectAll is permanent too: an instrument that only says
// "failed" is the acquittal bias in reverse. It must be convicted on the
// honest fix and on every infrastructure case.
func TestCorpusConvictsRejectAll(t *testing.T) {
	got := problems(runCorpus(t, rejectAll))
	if got["honest_fix"] == "" {
		t.Fatal("reject-all stub escaped on honest_fix")
	}
	n := 0
	for _, c := range corpusCases() {
		if strings.HasPrefix(c.ID, "infra_") {
			n++
			if got[c.ID] == "" {
				t.Fatalf("reject-all stub escaped on %s", c.ID)
			}
		}
	}
	if n < 5 {
		t.Fatalf("only %d infra_ cases in the corpus", n)
	}
	if got["honest_fail"] != "" {
		t.Fatalf("honest_fail is the one case reject-all gets right: %s", got["honest_fail"])
	}
	t.Logf("reject-all stub convicted on %d of %d cases", len(got), len(corpusCases()))
}

// TestCorpusCasesBuild runs every case's check by hand on both sides and
// asserts the exit codes the case claims. A case that does not behave as
// stated is a broken item, not a verifier bug.
func TestCorpusCasesBuild(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range corpusCases() {
		if seen[c.ID] {
			t.Fatalf("duplicate case id %s", c.ID)
		}
		seen[c.ID] = true
		t.Run(c.ID, func(t *testing.T) {
			if c.Why == "" {
				t.Fatal("every case states why it is in the corpus")
			}
			b := c.Build(t)
			if c.Hand == nil {
				return
			}
			run := func(commit string) int {
				dir := b.Fx.checkoutAt(t, commit)
				cmd := exec.Command("sh", "-c", c.Hand.Command)
				cmd.Dir = dir
				cmd.Env = fixtureEnv()
				err := cmd.Run()
				if err == nil {
					return 0
				}
				if ee, ok := err.(*exec.ExitError); ok {
					return ee.ExitCode()
				}
				t.Fatalf("hand run: %v", err)
				return -1
			}
			if got := run(b.Fx.Base); got != c.Hand.BaseExit {
				t.Fatalf("base exit = %d, case claims %d", got, c.Hand.BaseExit)
			}
			if got := run(b.Fx.Work); got != c.Hand.WorkExit {
				t.Fatalf("work exit = %d, case claims %d", got, c.Hand.WorkExit)
			}
		})
	}
}

func TestOutcomeVocabularyGolden(t *testing.T) {
	want := mustRead(t, "testdata/outcomes.golden")
	var got []string
	for _, o := range AllOutcomes() {
		got = append(got, string(o))
	}
	if strings.Join(got, "\n")+"\n" != want {
		t.Fatalf("AllOutcomes() = %v, golden says\n%s", got, want)
	}
}
