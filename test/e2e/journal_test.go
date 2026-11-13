package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Current shipping boundary is deliberately write-disabled. Future real mark,
// enable and repair success cases are NOT made green with an environment hook.
type journalE2E struct {
	c        *cli
	state    string
	override bool
}

func newJournalE2E(t *testing.T) *journalE2E {
	c := newCLI(t)
	return &journalE2E{c: c, state: filepath.Join(c.home, "journal-state"), override: true}
}
func (j *journalE2E) env(extra []string) []string {
	env := append(baseEnv(j.c.home), "COMMANDEM_NO_DOTENV=1")
	if j.override {
		env = append(env, "COMMANDEM_HOME="+j.state)
	}
	return append(env, extra...)
}
func (j *journalE2E) run(extra []string, args ...string) (string, string, int) {
	j.c.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	p := journalProcessFixture(j.c.t, journalProcessConfig{Executable: binPath, Args: args, Env: j.env(extra), Dir: j.c.home, Budget: 25 * time.Second})
	cmd := journalOwnerCommand(ctx, p, j.c.home)
	var out, diag bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &diag
	err := cmd.Run()
	if ctx.Err() != nil {
		j.c.t.Fatal("journal real-child parent bound elapsed")
	}
	code := 0
	if e, ok := err.(*exec.ExitError); ok {
		code = e.ExitCode()
	} else if err != nil {
		j.c.t.Fatalf("journal independent owner failed: %v", err)
	}
	childOut, childDiag, receipt, e := journalOwnedOutput(cmd)
	if e != nil || receipt.ChildExit != code {
		j.c.t.Fatalf("independent owner receipt invalid: %v %+v", e, receipt)
	}
	return childOut, childDiag, code
}
func (j *journalE2E) assertAbsent(t *testing.T) {
	t.Helper()
	for _, p := range []string{filepath.Join(j.state, "journal"), filepath.Join(j.state, "journal.birth.json"), filepath.Join(j.state, "journal.commit.json"), filepath.Join(j.state, "journal.quarantine")} {
		if _, e := os.Lstat(p); !os.IsNotExist(e) {
			t.Fatalf("read/refusal created journal state: %v", e)
		}
	}
}
func TestJournalE2ECurrentReadsLeaveMissingJournalAbsent(t *testing.T) {
	j := newJournalE2E(t)
	for _, action := range []string{"show", "marks", "verify"} {
		out, diag, code := j.run(nil, "journal", action, "--json")
		if code != 0 || !json.Valid([]byte(out)) {
			t.Fatalf("read %s: %d %q %q", action, code, out, diag)
		}
		j.assertAbsent(t)
	}
}
func TestJournalE2ECurrentNoNormalWriterUntilPrivacyRelease(t *testing.T) {
	j := newJournalE2E(t)
	for _, args := range [][]string{{"journal", "mark", "--run", "synthetic-run", "--seen", "--json"}, {"journal", "enable", "--yes", "--json"}, {"journal", "verify", "--repair", "--dry-run", "--json"}, {"journal", "verify", "--restore-birth", "--yes", "--json"}} {
		out, diag, code := j.run(nil, args...)
		if code != 1 || out != "" || !strings.Contains(diag, "privacy producer audit") {
			t.Fatalf("unreleased writer behaved as available: %d %q %q", code, out, diag)
		}
		j.assertAbsent(t)
	}
}
func TestJournalE2ECurrentProcessRefusalsCreateNoJournal(t *testing.T) {
	for _, pair := range []string{"COMMANDEM_AGENT_RUN=1", "COMMANDEM_PLUGIN=1", "COMMANDEM_CHAT_INCOGNITO=1", "COMMANDEM_PRIVACY_MODE=strict"} {
		t.Run(strings.Split(pair, "=")[0], func(t *testing.T) {
			j := newJournalE2E(t)
			out, diag, code := j.run([]string{pair}, "journal", "mark", "--run", "synthetic-run", "--seen", "--json")
			if code != 1 || out != "" || !strings.Contains(diag, "commandem:") {
				t.Fatalf("process fence: %d %q %q", code, out, diag)
			}
			j.assertAbsent(t)
		})
	}
}
func TestJournalE2ECurrentLegacyStartupMayMigrateButJournalAbsent(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("Mac startup migration characterization")
	}
	c := newCLI(t)
	legacy := filepath.Join(c.home, "Library", "Application Support", "polaris")
	canonical := supportPath(c.home)
	if e := os.MkdirAll(legacy, 0700); e != nil {
		t.Fatal(e)
	}
	before := []byte(`{"schema_version":2,"agents":{},"runs":[]}`)
	if e := os.WriteFile(filepath.Join(legacy, "agents.json"), before, 0600); e != nil {
		t.Fatal(e)
	}
	j := &journalE2E{c: c, state: legacy, override: false}
	out, diag, code := j.run([]string{"XCTestConfigurationFilePath=synthetic-fixture"}, "journal", "mark", "--run", "synthetic-run", "--seen", "--json")
	if code != 1 || out != "" || !strings.Contains(diag, "test harness") {
		t.Fatalf("legacy child fence: %d %q %q", code, out, diag)
	}
	noJournal := func() {
		t.Helper()
		for _, root := range []string{legacy, canonical} {
			j.state = root
			j.assertAbsent(t)
		}
	}
	noJournal()
	resolved := legacy
	if _, e := os.Stat(canonical); e == nil {
		resolved = canonical
	}
	after, e := os.ReadFile(filepath.Join(resolved, "agents.json"))
	if e != nil || !bytes.Equal(before, after) {
		t.Fatalf("allowed startup migration did not preserve owned source: %v", e)
	}
	for _, action := range []string{"show", "marks", "verify"} {
		out, diag, code = j.run(nil, "journal", action, "--json")
		if code != 0 || !json.Valid([]byte(out)) {
			t.Fatalf("legacy read %s: %d %q %q", action, code, out, diag)
		}
		noJournal()
	}
}
