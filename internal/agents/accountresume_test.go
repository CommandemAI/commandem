package agents

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/sources/claude"
	"github.com/CommandemAI/commandem/internal/support"
)

const acctSessID = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"

func acctFixture(t *testing.T) (work string, old, cur string, profiles []agentaccount.Profile) {
	t.Helper()
	root := t.TempDir()
	work = filepath.Join(root, "proj")
	if err := os.MkdirAll(work, 0o700); err != nil {
		t.Fatal(err)
	}
	old, cur = filepath.Join(root, "acct-old"), filepath.Join(root, "acct-new")
	profiles = []agentaccount.Profile{{Name: "old", Home: old}, {Name: "new", Home: cur}}
	return
}

func acctPut(t *testing.T, home, work, body string) string {
	t.Helper()
	dir := filepath.Join(home, "projects", claude.EncodePath(work))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, acctSessID+".jsonl")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// acctBody builds a transcript of n user/assistant turns, optionally with a
// compaction summary line.
func acctBody(n int, summary string) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		fmt.Fprintf(&b, `{"type":%q,"uuid":"u%d","timestamp":"2026-11-27T10:%02d:00Z","message":{"role":%q,"content":"turn %d"}}`+"\n", role, i, i%60, role, i)
	}
	if summary != "" {
		fmt.Fprintf(&b, `{"type":"user","isCompactSummary":true,"uuid":"s","timestamp":"2026-11-27T11:00:00Z","message":{"role":"user","content":%q}}`+"\n", summary)
	}
	return b.String()
}

var defaultCarry = carryConfig{Mode: support.CarryOverModeCarry, Limit: 3000}

func TestPlanAccountResumeCarriesEveryChatAndForks(t *testing.T) {
	work, old, cur, profiles := acctFixture(t)
	src := acctPut(t, old, work, acctBody(6, ""))
	side := filepath.Join(old, "projects", claude.EncodePath(work), acctSessID, "subagents")
	if err := os.MkdirAll(side, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(side, "a.jsonl"), []byte("side\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// An ordinary chat: CarryOverSession (the old Admiral-only flag) is NOT set.
	opts := &ChatOpts{WorkingDir: work, AgentHome: cur, ResumeID: acctSessID}
	plan := planAccountResume(opts, profiles, defaultCarry)
	if !plan.Handled || plan.Category != CarryNoticeCategory {
		t.Fatalf("plan = %+v", plan)
	}
	if opts.ResumeID != acctSessID || !opts.Fork {
		t.Fatalf("must resume the copy with --fork: resume=%q fork=%v", opts.ResumeID, opts.Fork)
	}
	for _, want := range []string{`Continued from your "old" session (6 messages)`, `"new"`, "backup"} {
		if !strings.Contains(plan.Notice, want) {
			t.Fatalf("notice %q lacks %q", plan.Notice, want)
		}
	}
	if strings.Contains(plan.Notice, "\u2014") {
		t.Fatalf("no em-dashes: %q", plan.Notice)
	}
	p, ok := claude.SessionPathAt(cur, work, acctSessID)
	if !ok {
		t.Fatal("transcript not present under the new account")
	}
	if b, _ := os.ReadFile(p); string(b) != acctBody(6, "") {
		t.Fatal("copy differs from the source")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(p), acctSessID, "subagents", "a.jsonl")); err != nil {
		t.Fatalf("sidecar folder not carried: %v", err)
	}
	if _, err := os.Stat(src); err != nil {
		t.Fatal("original must remain as the backup")
	}
}

func TestPlanAccountResumeOverLimitResumesFromSummary(t *testing.T) {
	work, old, cur, profiles := acctFixture(t)
	acctPut(t, old, work, acctBody(10, "SUMMARY-MARKER we were migrating the registry"))
	opts := &ChatOpts{WorkingDir: work, AgentHome: cur, ResumeID: acctSessID}
	plan := planAccountResume(opts, profiles, carryConfig{Mode: support.CarryOverModeCarry, Limit: 5})
	if opts.ResumeID != "" || opts.Fork {
		t.Fatalf("over the limit must not resume the full history: %q fork=%v", opts.ResumeID, opts.Fork)
	}
	if !strings.Contains(plan.Seed, "SUMMARY-MARKER") {
		t.Fatalf("seed must carry the summary: %q", plan.Seed)
	}
	if !strings.Contains(plan.Notice, "Resumed from its summary (11 messages, over the limit of 5)") {
		t.Fatalf("notice = %q", plan.Notice)
	}
	if _, ok := claude.SessionPathAt(cur, work, acctSessID); ok {
		t.Fatal("an over-limit session must not be copied")
	}
}

func TestPlanAccountResumeOverLimitWithoutSummaryFallsBackToFreshSeed(t *testing.T) {
	root := freshSeedEnv(t)
	work := root
	old, cur := filepath.Join(filepath.Dir(work), "acct-old"), filepath.Join(filepath.Dir(work), "acct-new")
	profiles := []agentaccount.Profile{{Name: "old", Home: old}, {Name: "new", Home: cur}}
	acctPut(t, old, work, acctBody(10, ""))
	opts := &ChatOpts{WorkingDir: work, AgentHome: cur, ResumeID: acctSessID}
	plan := planAccountResume(opts, profiles, carryConfig{Mode: support.CarryOverModeCarry, Limit: 5})
	if opts.ResumeID != "" || !strings.Contains(plan.Seed, "deploy only from main") {
		t.Fatalf("no summary: want the fresh-chat seed, got resume=%q seed=%q", opts.ResumeID, plan.Seed)
	}
	if !strings.Contains(plan.Notice, "no summary") || !strings.Contains(plan.Notice, "Started with context from") {
		t.Fatalf("notice = %q", plan.Notice)
	}
}

func TestPlanAccountResumeModes(t *testing.T) {
	work, old, cur, profiles := acctFixture(t)
	acctPut(t, old, work, acctBody(10, "SUMMARY-MARKER"))
	// full: copies and forks even over the limit.
	full := &ChatOpts{WorkingDir: work, AgentHome: cur, ResumeID: acctSessID}
	plan := planAccountResume(full, profiles, carryConfig{Mode: support.CarryOverModeFull, Limit: 5})
	if !full.Fork || full.ResumeID != acctSessID || plan.Seed != "" {
		t.Fatalf("full mode must copy and fork regardless of size: %+v fork=%v", plan, full.Fork)
	}
	// digest: never copies.
	work2, old2, cur2, profiles2 := acctFixture(t)
	acctPut(t, old2, work2, acctBody(4, "SUMMARY-MARKER"))
	dig := &ChatOpts{WorkingDir: work2, AgentHome: cur2, ResumeID: acctSessID}
	plan = planAccountResume(dig, profiles2, carryConfig{Mode: support.CarryOverModeDigest, Limit: 3000})
	if _, ok := claude.SessionPathAt(cur2, work2, acctSessID); ok || dig.ResumeID != "" || dig.Fork {
		t.Fatal("digest mode must not copy or resume")
	}
	if !strings.Contains(plan.Seed, "SUMMARY-MARKER") || !strings.Contains(plan.Notice, "digest") && !strings.Contains(plan.Notice, "summary") {
		t.Fatalf("digest plan = %+v", plan)
	}
}

func TestPlanAccountResumeAmbiguousAndConflictCopyNothing(t *testing.T) {
	work, old, cur, profiles := acctFixture(t)
	third := filepath.Join(filepath.Dir(old), "acct-third")
	profiles = append(profiles, agentaccount.Profile{Name: "third", Home: third})
	acctPut(t, old, work, "a\n")
	acctPut(t, third, work, "b\n")
	opts := &ChatOpts{WorkingDir: work, AgentHome: cur, ResumeID: acctSessID}
	plan := planAccountResume(opts, profiles, defaultCarry)
	if plan.Category != CarryChoiceCategory || opts.ResumeID != "" || opts.Fork {
		t.Fatalf("ambiguous: want a choice notice and a cleared resume: %+v", plan)
	}
	if !strings.Contains(plan.Notice, `"old"`) || !strings.Contains(plan.Notice, `"third"`) {
		t.Fatalf("notice must name the accounts: %q", plan.Notice)
	}
	if _, ok := claude.SessionPathAt(cur, work, acctSessID); ok {
		t.Fatal("ambiguous carry-over must copy nothing")
	}

	// Identical copies under two accounts are one session, not ambiguity.
	work2, old2, cur2, profiles2 := acctFixture(t)
	third2 := filepath.Join(filepath.Dir(old2), "acct-third")
	profiles2 = append(profiles2, agentaccount.Profile{Name: "third", Home: third2})
	acctPut(t, old2, work2, acctBody(2, ""))
	acctPut(t, third2, work2, acctBody(2, ""))
	same := &ChatOpts{WorkingDir: work2, AgentHome: cur2, ResumeID: acctSessID}
	if p := planAccountResume(same, profiles2, defaultCarry); p.Category != CarryNoticeCategory || !same.Fork {
		t.Fatalf("identical copies must carry: %+v", p)
	}

	// Conflict: the target holds a DIFFERENT sidecar for the same id.
	work3, old3, cur3, profiles3 := acctFixture(t)
	acctPut(t, old3, work3, acctBody(2, ""))
	for home, body := range map[string]string{old3: "x", cur3: "y"} {
		d := filepath.Join(home, "projects", claude.EncodePath(work3), acctSessID)
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "r.txt"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	c := &ChatOpts{WorkingDir: work3, AgentHome: cur3, ResumeID: acctSessID}
	p := planAccountResume(c, profiles3, defaultCarry)
	if p.Category != CarryChoiceCategory || c.ResumeID != "" || !strings.Contains(p.Notice, "different copy") {
		t.Fatalf("conflict: %+v", p)
	}
	if _, ok := claude.SessionPathAt(cur3, work3, acctSessID); ok {
		t.Fatal("a conflict must not write the transcript")
	}
}

func TestPlanAccountResumePrivacyModesCarryNothing(t *testing.T) {
	for name, mod := range map[string]func(*ChatOpts){
		"incognito": func(o *ChatOpts) { o.Incognito = true },
		"strict":    func(o *ChatOpts) { o.PrivacyMode = PrivacyStrict },
	} {
		work, old, cur, profiles := acctFixture(t)
		acctPut(t, old, work, acctBody(2, ""))
		opts := &ChatOpts{WorkingDir: work, AgentHome: cur, ResumeID: acctSessID}
		mod(opts)
		plan := planAccountResume(opts, profiles, defaultCarry)
		if plan.Category != CarryChoiceCategory || opts.ResumeID != "" || opts.Fork {
			t.Errorf("%s: %+v", name, plan)
		}
		if _, ok := claude.SessionPathAt(cur, work, acctSessID); ok {
			t.Errorf("%s: must not copy", name)
		}
	}
}

func TestPlanAccountResumeSilentWhenVisibleOrMissing(t *testing.T) {
	work, old, cur, profiles := acctFixture(t)
	acctPut(t, old, work, "a\n")
	acctPut(t, cur, work, "different\n") // visible to the active account
	opts := &ChatOpts{WorkingDir: work, AgentHome: cur, ResumeID: acctSessID}
	if p := planAccountResume(opts, profiles, defaultCarry); p.Handled || opts.ResumeID != acctSessID || opts.Fork {
		t.Fatalf("a session the active account can see is left alone: %+v", p)
	}
	work2, _, cur2, profiles2 := acctFixture(t)
	opts2 := &ChatOpts{WorkingDir: work2, AgentHome: cur2, ResumeID: acctSessID}
	if p := planAccountResume(opts2, profiles2, defaultCarry); p.Handled || opts2.ResumeID != acctSessID {
		t.Fatalf("missing everywhere keeps the existing fallback: %+v", p)
	}
}

func TestLoadCarryConfigReadsPreferences(t *testing.T) {
	freshSeedEnv(t)
	if c := loadCarryConfig(); c.Mode != support.CarryOverModeCarry || c.Limit != support.CarryOverDefaultLimit {
		t.Fatalf("defaults = %+v", c)
	}
	if err := support.SavePreferences(support.Preferences{CarryOverMode: support.CarryOverModeDigest, CarryOverLimit: 42}); err != nil {
		t.Fatal(err)
	}
	if c := loadCarryConfig(); c.Mode != support.CarryOverModeDigest || c.Limit != 42 {
		t.Fatalf("saved = %+v", c)
	}
}

func TestCarryWireWordsMatchVocab(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		C struct {
			ModeKey    string   `json:"mode_key"`
			LimitKey   string   `json:"limit_key"`
			Modes      []string `json:"modes"`
			Limit      int      `json:"default_limit"`
			Category   string   `json:"notice_category"`
			Choice     string   `json:"choice_category"`
			StartFresh string   `json:"start_fresh_label"`
		} `json:"chat_carry_over"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	if v.C.ModeKey != "carry_over_mode" || v.C.LimitKey != "carry_over_limit" ||
		strings.Join(v.C.Modes, ",") != strings.Join(support.CarryOverModes, ",") ||
		v.C.Limit != support.CarryOverDefaultLimit || v.C.Category != CarryNoticeCategory ||
		v.C.Choice != CarryChoiceCategory || v.C.StartFresh != CarryStartFreshLabel {
		t.Fatalf("vocab %+v drifted from the Go constants", v.C)
	}
}

// never mode (mission m-17cf3691): nothing is copied or seeded across accounts.
func TestPlanAccountResumeNeverCopiesAndSeedsNothing(t *testing.T) {
	work, old, cur, profiles := acctFixture(t)
	acctPut(t, old, work, acctBody(4, "SUMMARY-MARKER"))
	opts := &ChatOpts{WorkingDir: work, AgentHome: cur, ResumeID: acctSessID}
	plan := planAccountResume(opts, profiles, carryConfig{Mode: "never", Limit: 3000})
	if _, ok := claude.SessionPathAt(cur, work, acctSessID); ok || opts.ResumeID != "" || opts.Fork {
		t.Fatalf("never must not copy or resume: resume=%q fork=%v", opts.ResumeID, opts.Fork)
	}
	if !plan.Handled || plan.Seed != "" || strings.Contains(plan.Notice, "SUMMARY-MARKER") {
		t.Fatalf("never must seed nothing and mark the plan handled: %+v", plan)
	}
	if !strings.Contains(plan.Notice, "never") || !strings.Contains(plan.Notice, `"old"`) {
		t.Fatalf("the notice must say nothing was carried and from where: %q", plan.Notice)
	}
}

func TestFreshStartSeedNeverModeSeedsNothing(t *testing.T) {
	work := freshSeedEnv(t)
	if err := support.SavePreferences(support.Preferences{CarryOverMode: "never"}); err != nil {
		t.Fatal(err)
	}
	acct := filepath.Join(filepath.Dir(work), "acct")
	if text, note := freshStartSeed("claude", ChatOpts{WorkingDir: work, AgentHome: acct}, true, ""); text != "" || note != "" {
		t.Fatalf("never mode must seed nothing: %q / %q", text, note)
	}
}
