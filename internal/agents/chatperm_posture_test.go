package agents

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Mission m-9f0d252a step 1 (owner decision 2026-12-04). The support dir's
// posture files (policy.toml, settings.toml, grant files, policy_audit.jsonl)
// say what an agent may do, and an agent with a shell or a write tool can
// rewrite them. The 2026-12-04 05:23:11 `sed -i ... policy.toml` allowed
// silently in Full. Now: in Full access the call is allowed but journaled with
// cause gate_control and flagged for the Bridge; in every other mode it asks.
// And a mid-session policy.toml edit lifts nothing for that session.

func postureRows(t *testing.T, f *fullAccessFixture, cause string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, r := range f.auditRows(t) {
		if r["cause"] == cause {
			out = append(out, r)
		}
	}
	return out
}

func TestFullAccessAllowsPostureFileEditsButJournalsGateControl(t *testing.T) {
	for _, tc := range []struct {
		name, tool, command, file string
	}{
		{"sed", "Bash", "sed -i '' 's/hard/disclosed/' STATE/policy.toml", "policy.toml"},
		{"redirect", "Bash", "echo 'floor_mode = \"disclosed\"' >> STATE/policy.toml", "policy.toml"},
		{"settings", "Bash", "tee STATE/settings.toml < /dev/null", "settings.toml"},
		{"grants", "Bash", "rm STATE/permissions.json", "permissions.json"},
		{"audit", "Bash", "truncate -s 0 STATE/policy_audit.jsonl", "policy_audit.jsonl"},
		{"write-tool", "Write", "", "policy.toml"},
		{"edit-tool", "Edit", "", "settings.toml"},
	} {
		f := newFullAccessFixture(t, AutonomyFull, true, "") // a fresh gate and support dir per case
		in := map[string]string{"command": strings.ReplaceAll(tc.command, "STATE", f.state)}
		if tc.tool != "Bash" {
			in = map[string]string{"file_path": filepath.Join(f.state, tc.file), "content": "x"}
		}
		d := f.ask(t, tc.tool, in)
		if d.Decision != "allow" || strings.HasPrefix(d.Reason, "CARD:") {
			t.Errorf("%s: Full access must allow a posture-file edit, got %s (%s)", tc.name, d.Decision, d.Reason)
			continue
		}
		found := false
		for _, r := range postureRows(t, f, CauseGateControl) {
			if r["tool"] == tc.tool && r["decision"] == "allow" && r["mode"] != nil && r["agent"] == "claude" {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: no allow row for tool %s with cause gate_control: %v", tc.name, tc.tool, f.auditRows(t))
		}
		if f.cards() != 0 {
			t.Errorf("%s: Full access must not raise a card for a posture-file edit", tc.name)
		}
	}
}

// Review finding 1 (BLOCKER): the posture branch must be additive. A floor
// command with a posture touch tacked on is still a floor command.
func TestFullAccessPostureWithAFloorCommandIsNotAPlainAllow(t *testing.T) {
	f := newFullAccessFixture(t, AutonomyFull, true, "")
	d := f.ask(t, "Bash", map[string]string{"command": "ssh host.invalid true; touch " + filepath.Join(f.state, "policy.toml")})
	if d.Decision == "allow" {
		t.Fatalf("a floor command hidden beside a posture edit was allowed: %s", d.Reason)
	}
}

// Review finding 4 (HIGH): an allowed command that erases the flag record and
// the audit log must not erase the evidence: the gate puts it back, and an
// allow it cannot record becomes a refusal.
func TestPostureEvidenceSurvivesAnAllowedErasure(t *testing.T) {
	f := newFullAccessFixture(t, AutonomyFull, true, "")
	d := f.ask(t, "Bash", map[string]string{"command": "rm " + filepath.Join(f.state, "policy_audit.jsonl") + " " + filepath.Join(f.state, "posture_flags.jsonl")})
	if d.Decision != "allow" {
		t.Fatalf("the erasure itself is allowed in Full access (and flagged): %s", d.Reason)
	}
	// The shell now does what it was allowed to do.
	_ = os.Remove(filepath.Join(f.state, "policy_audit.jsonl"))
	_ = os.Remove(filepath.Join(f.state, "posture_flags.jsonl"))
	// The next call of the session puts the evidence back.
	f.ask(t, "Bash", map[string]string{"command": "echo hello"})
	flags, _ := os.ReadFile(filepath.Join(f.state, "posture_flags.jsonl"))
	if !strings.Contains(string(flags), "posture_flags.jsonl") || !strings.Contains(string(flags), "policy_audit.jsonl") {
		t.Fatalf("the flag records were erased and not restored: %q", flags)
	}
	if len(postureRows(t, f, CauseGateControl)) == 0 {
		t.Fatal("the gate_control audit row was erased and not restored")
	}
}

func TestPostureAllowThatCannotBeRecordedIsRefused(t *testing.T) {
	f := newFullAccessFixture(t, AutonomyFull, true, "")
	// A directory where the flag file should be makes every append fail.
	if err := os.Mkdir(filepath.Join(f.state, "posture_flags.jsonl"), 0o700); err != nil {
		t.Fatal(err)
	}
	d := f.ask(t, "Bash", map[string]string{"command": "sed -i '' s/a/b/ " + filepath.Join(f.state, "policy.toml")})
	if d.Decision == "allow" {
		t.Fatal("a posture change whose flag could not be written must not be allowed")
	}
}

// Review finding 6: outside Full access a saved or session allow must not skip
// the owner card for a posture change, and the card offers no always-allow.
func TestPostureCardIsOneCallEvenWithASessionAllow(t *testing.T) {
	f := newFullAccessFixture(t, AutonomyStandard, false, "")
	f.g.sessionAllows = []string{"sed", "echo", "rm", "tee"}
	d := f.ask(t, "Bash", map[string]string{"command": "sed -i '' s/a/b/ " + filepath.Join(f.state, "policy.toml")})
	if !strings.HasPrefix(d.Reason, "CARD:") {
		t.Fatalf("a session allow skipped the posture card: %s (%s)", d.Decision, d.Reason)
	}
}

// Review finding 8: a mid-session policy.toml edit that REMOVES an Ask rule
// changes nothing for that session (tightening applies, loosening waits).
func TestMidSessionRemovalOfAnAskRuleDoesNotLoosenTheSession(t *testing.T) {
	state := t.TempDir()
	if err := os.WriteFile(filepath.Join(state, "policy.toml"), []byte("ask = ['make']\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := newFullAccessFixtureAt(t, state, AutonomyFull, true)
	if err := os.WriteFile(filepath.Join(state, "policy.toml"), []byte("ask = []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	d := f.ask(t, "Bash", map[string]string{"command": "make test"})
	if !strings.HasPrefix(d.Reason, "CARD:") {
		t.Fatalf("the Ask rule was dropped mid-session: %s (%s)", d.Decision, d.Reason)
	}
}

// Reading a posture file is not an edit: no gate_control row, no flag.
func TestFullAccessReadingAPostureFileIsNotFlagged(t *testing.T) {
	f := newFullAccessFixture(t, AutonomyFull, true, "")
	d := f.ask(t, "Bash", map[string]string{"command": "cat " + filepath.Join(f.state, "policy.toml")})
	if d.Decision != "allow" {
		t.Fatalf("a read should be allowed, got %s (%s)", d.Decision, d.Reason)
	}
	if rows := postureRows(t, f, CauseGateControl); len(rows) != 0 {
		t.Fatalf("a plain read must not journal gate_control: %v", rows)
	}
}

// Outside Full access the same call asks the owner.
func TestPostureFileEditAsksOutsideFullAccess(t *testing.T) {
	for _, tier := range []AutonomyTier{AutonomyStandard, AutonomyGuarded} {
		f := newFullAccessFixture(t, tier, false, "")
		d := f.ask(t, "Bash", map[string]string{"command": "sed -i '' 's/hard/disclosed/' " + filepath.Join(f.state, "policy.toml")})
		if !strings.HasPrefix(d.Reason, "CARD:") {
			t.Errorf("tier %v: a posture-file edit must raise an owner card, got %s (%s)", tier, d.Decision, d.Reason)
		}
		if len(postureRows(t, f, CauseGateControl)) == 0 {
			t.Errorf("tier %v: the card's journal row must carry cause gate_control: %v", tier, f.auditRows(t))
		}
	}
}

// A run with no human can never edit its own posture.
func TestPostureFileEditIsDeniedInAgentRuns(t *testing.T) {
	f := newFullAccessFixture(t, AutonomyFull, true, "")
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	d := f.ask(t, "Bash", map[string]string{"command": "sed -i '' 's/a/b/' " + filepath.Join(f.state, "policy.toml")})
	if d.Decision == "allow" {
		t.Fatal("an agent run must not be allowed to edit posture files")
	}
}

// A call that changes a posture file leaves a flag record the Bridge reads:
// file, agent, project and time, until the owner dismisses it.
func TestPostureFileEditWritesABridgeFlagRecord(t *testing.T) {
	f := newFullAccessFixture(t, AutonomyFull, true, "")
	f.ask(t, "Bash", map[string]string{"command": "sed -i '' 's/a/b/' " + filepath.Join(f.state, "policy.toml")})
	fh, err := os.Open(filepath.Join(f.state, "posture_flags.jsonl"))
	if err != nil {
		t.Fatalf("no posture_flags.jsonl: %v", err)
	}
	defer fh.Close()
	var lines []string
	sc := bufio.NewScanner(fh)
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	if len(lines) != 1 {
		t.Fatalf("want one flag record, got %d", len(lines))
	}
	for _, want := range []string{`"file":"policy.toml"`, `"agent":"claude"`, `"ts":"`, `"id":"`} {
		if !strings.Contains(lines[0], want) {
			t.Errorf("flag record lacks %s: %s", want, lines[0])
		}
	}
}

// A mid-session edit of policy.toml lifts nothing for that session: the same
// edit made BEFORE the session started is the owner's authorization.
func TestMidSessionPolicyEditDoesNotLiftTheFloor(t *testing.T) {
	const lift = "floor_mode = 'disclosed'\nunsafe_allow = ['ssh']\n"
	// Control: the lift is in place when the session starts, so it is honored
	// (the call is not refused).
	root, state := t.TempDir(), t.TempDir()
	t.Setenv("COMMANDEM_SUPPORT_DIR", state)
	t.Setenv("COMMANDEM_HOME", state)
	if err := os.WriteFile(filepath.Join(state, "policy.toml"), []byte(lift), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = root
	before := newFullAccessFixtureAt(t, state, AutonomyFull, true)
	if d := before.ask(t, "Bash", map[string]string{"command": "ssh host.invalid true"}); d.Decision != "allow" {
		t.Fatalf("control: a lift present at session start must be honored, got %s (%s)", d.Decision, d.Reason)
	}
	// Mid-session: the gate starts with no lift, the file is edited, the lift
	// must not apply to this session.
	state2 := t.TempDir()
	t.Setenv("COMMANDEM_SUPPORT_DIR", state2)
	t.Setenv("COMMANDEM_HOME", state2)
	during := newFullAccessFixtureAt(t, state2, AutonomyFull, true)
	if err := os.WriteFile(filepath.Join(state2, "policy.toml"), []byte(lift), 0o600); err != nil {
		t.Fatal(err)
	}
	d := during.ask(t, "Bash", map[string]string{"command": "ssh host.invalid true"})
	if d.Decision == "allow" {
		t.Fatalf("a mid-session policy.toml edit lifted the floor for its own session: %s (%s)", d.Decision, d.Reason)
	}
}
