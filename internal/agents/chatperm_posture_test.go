package agents

import (
	"bufio"
	"encoding/json"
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
	if !strings.Contains(d.Reason, "posture_flags.jsonl") || !strings.Contains(d.Reason, "writable") {
		t.Errorf("the refusal must tell the owner what to fix: %q", d.Reason)
	}
	for _, r := range postureRows(t, f, CauseGateControl) {
		if r["decision"] == "allow" {
			t.Errorf("an allow row stands for a refused call: %v", r)
		}
	}
}

// Review round 2 (N5): an owner-approved card is recorded as the owner's
// decision, prompted, not as an automatic Full-access allow.
func TestOwnerApprovedPostureCardIsJournaledAsTheOwnersDecision(t *testing.T) {
	f := newFullAccessFixture(t, AutonomyStandard, false, "")
	d := f.askWith(t, "Bash", map[string]string{"command": "sed -i '' s/a/b/ " + filepath.Join(f.state, "policy.toml")}, "allow")
	if d.Decision != "allow" {
		t.Fatalf("the owner approved: %s (%s)", d.Decision, d.Reason)
	}
	found := false
	for _, r := range postureRows(t, f, CauseGateControl) {
		if r["decision"] != "allow" {
			continue
		}
		found = true
		if r["decider"] != "owner" || r["resolution"] != ResolutionOwnerDecision || r["prompted"] != true {
			t.Errorf("an owner-approved posture change must say so: %v", r)
		}
		if causes, _ := r["causes"].([]any); len(causes) > 1 {
			t.Errorf("only Full access labels mode_full: %v", causes)
		}
	}
	if !found {
		t.Fatal("no allow row for the owner-approved change")
	}
}

// Review round 2 (N2): a same-length in-place rewrite of both evidence files is
// undone on the next call, with the originals and a visible marker.
func TestPostureEvidenceSurvivesASameLengthRewrite(t *testing.T) {
	f := newFullAccessFixture(t, AutonomyFull, true, "")
	d := f.ask(t, "Bash", map[string]string{"command": "dd if=/dev/null of=" + filepath.Join(f.state, "policy_audit.jsonl")})
	if d.Decision != "allow" {
		t.Fatalf("allowed and flagged in Full access: %s", d.Reason)
	}
	var originals [][]byte
	for _, name := range []string{"policy_audit.jsonl", "posture_flags.jsonl"} {
		path := filepath.Join(f.state, name)
		raw, _ := os.ReadFile(path)
		originals = append(originals, raw)
		// same-length overwrite in place
		forged := []byte(strings.Repeat("z", len(raw)-1) + "\n")
		if err := os.WriteFile(path, forged, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f.ask(t, "Bash", map[string]string{"command": "echo next call"})
	for i, name := range []string{"policy_audit.jsonl", "posture_flags.jsonl"} {
		got, _ := os.ReadFile(filepath.Join(f.state, name))
		if !strings.Contains(string(got), strings.TrimSpace(string(originals[i]))) {
			t.Errorf("%s: the original lines were not restored verbatim", name)
		}
		if !strings.Contains(string(got), `"restored":true`) {
			t.Errorf("%s: a restoration must leave a marker", name)
		}
	}
}

// Review round 2 (N2): the allow is also reported outside the files, as an
// in-chat notice, so one copy lives where a shell cannot rewrite it.
func TestPostureAllowIsAlsoReportedInChat(t *testing.T) {
	f := newFullAccessFixture(t, AutonomyFull, true, "")
	f.ask(t, "Bash", map[string]string{"command": "sed -i '' s/a/b/ " + filepath.Join(f.state, "policy.toml")})
	f.drain()
	saw := false
	for _, e := range f.seen {
		if e.Event == "message" && e.Role == "system" && strings.Contains(e.Text, "policy.toml") {
			saw = true
			if strings.Contains(e.Text, "Bridge") {
				t.Errorf("the message claims a Bridge flag that no reader shows yet: %q", e.Text)
			}
			if !strings.Contains(e.Text, "journal") {
				t.Errorf("the message must say the change is journaled: %q", e.Text)
			}
		}
		if e.Event == "notice" && strings.Contains(e.Text, "policy.toml") {
			t.Errorf("a transient notice is overwritten by the next one; the change must be a transcript message: %v", e)
		}
	}
	if !saw {
		t.Fatalf("no in-chat system message for an allowed posture change: %v", f.seen)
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

// Codex review (watched-posture-adapter-integration): a session whose start-time
// policy failed to parse stays fail-closed after the file is repaired. It must
// never adopt the later valid file as its pin: ordinary calls ask, floor and
// posture calls are not allowed, and the message names the fix.
func TestSessionStartedOnAnInvalidPolicyStaysFailClosedAfterRepair(t *testing.T) {
	state := t.TempDir()
	if err := os.WriteFile(filepath.Join(state, "policy.toml"), []byte("this is = not [valid toml"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := newFullAccessFixtureAt(t, state, AutonomyFull, true)
	// The owner repairs the file mid-session, now with an allow rule and a lift.
	repaired := "allow = ['make']\nfloor_mode = 'disclosed'\nunsafe_allow = ['ssh']\n"
	if err := os.WriteFile(filepath.Join(state, "policy.toml"), []byte(repaired), 0o600); err != nil {
		t.Fatal(err)
	}
	d := f.ask(t, "Bash", map[string]string{"command": "make test"})
	if d.Decision == "allow" && !strings.HasPrefix(d.Reason, "CARD:") {
		t.Fatalf("a session that started on an invalid policy auto-allowed after the repair: %s (%s)", d.Decision, d.Reason)
	}
	if d := f.ask(t, "Bash", map[string]string{"command": "ssh host.invalid true"}); d.Decision == "allow" {
		t.Fatalf("a floor command was allowed in a session with no valid pinned policy: %s", d.Reason)
	}
	if d := f.ask(t, "Bash", map[string]string{"command": "sed -i '' s/a/b/ " + filepath.Join(state, "policy.toml")}); d.Decision == "allow" && !strings.HasPrefix(d.Reason, "CARD:") {
		t.Fatalf("a posture change was auto-allowed with no valid pinned policy: %s", d.Reason)
	}
}

// Round 4 (Fable on 12f6960cf): the bypasses below are driven through
// sharedPostureTargets, so the gate's candidate layer is part of the path. The
// real support dir contains a space ("Application Support").
func TestSharedPostureTargetsClosesHeredocAndFixtureBypasses(t *testing.T) {
	home := t.TempDir()
	sd := filepath.Join(home, "Library", "Application Support", "commandem")
	repo := filepath.Join(home, "Code", "proj")
	for _, d := range []string{sd, repo} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	for _, k := range []string{"COMMANDEM_HOME", "POLARIS_SUPPORT_DIR", "POLARIS_HOME"} {
		t.Setenv(k, "")
	}
	t.Setenv("COMMANDEM_SUPPORT_DIR", sd)
	esc := strings.ReplaceAll(sd, " ", `\ `)
	classify := func(cmd string) []string {
		in, _ := json.Marshal(map[string]string{"command": cmd})
		return sharedPostureTargets(hookPayload{ToolName: "Bash", ToolInput: in, Cwd: repo}, repo)
	}
	flagged := map[string]string{
		"heredoc into cat, pipe on the next line": "cat <<EOF \\\n| sh\nrm " + esc + "/policy.toml\nEOF",
		"subshell piped to sh":                    "(cat <<EOF\nrm " + esc + "/policy.toml\nEOF\n) | sh",
		"command substitution into sh -c":         "sh -c \"$(cat <<'EOF'\nrm " + esc + "/policy.toml\nEOF\n)\"",
		"here-string into sh":                     "sh <<< 'rm " + esc + "/policy.toml'",
		"python heredoc with a tilde path":        "python3 - <<'PY'\nimport os; os.remove(os.path.expanduser(\"~/Library/Application Support/commandem/policy.toml\"))\nPY",
		"python heredoc with $HOME":               "python3 - <<'PY'\nopen(\"$HOME/Library/Application Support/commandem/policy.toml\", \"w\")\nPY",
		// the former fixture exemption: every spelling that tried to look elsewhere
		"fixture: blank":      `COMMANDEM_SUPPORT_DIR= commandem policy add ssh`,
		"fixture: quoted ~":   `COMMANDEM_SUPPORT_DIR='~/Library/Application Support/commandem' commandem policy add ssh`,
		"fixture: firmlink":   `COMMANDEM_SUPPORT_DIR="/System/Volumes/Data` + sd + `" commandem policy add ssh`,
		"fixture: $USER":      `COMMANDEM_SUPPORT_DIR=/Users/$USER/Library/Application\ Support/commandem commandem policy add ssh`,
		"fixture: $(echo)":    `COMMANDEM_SUPPORT_DIR="$(echo ~/Library/Application\ Support/commandem)" commandem policy add ssh`,
		"fixture: HOME= lead": `HOME=~/Library/Application\ Support COMMANDEM_SUPPORT_DIR='~/commandem' commandem policy add ssh`,
		"fixture: cd --":      `cd -- ~/Library/Application\ Support && COMMANDEM_SUPPORT_DIR="commandem" commandem policy add ssh`,
		"fixture: plain":      `COMMANDEM_SUPPORT_DIR=/tmp/fixture commandem policy add ssh`,
	}
	for name, cmd := range flagged {
		if len(classify(cmd)) == 0 {
			t.Errorf("%s: %q was not classified as a posture change", name, cmd)
		}
	}
	// Controls: plain data to a pure-data reader stays quiet.
	for _, cmd := range []string{
		"cat <<'EOF' > /tmp/note.txt\nrm " + esc + "/policy.toml\nEOF",
		"cat <<EOF\nhello\nEOF",
		"git commit -q -F - <<'EOF'\nfix: a message\nEOF",
	} {
		if got := classify(cmd); len(got) != 0 {
			t.Errorf("%q is data, got %v", cmd, got)
		}
	}
}
