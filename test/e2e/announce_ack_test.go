package e2e

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestAnnounceAckActedRealBinary(t *testing.T) {
	const project = "ack-fixture"
	c := newCLI(t)
	env := []string{"COMMANDEM_SUPPORT_DIR=" + filepath.Join(c.home, "ack-support")}
	repo := c.gitRepo(project)
	if _, stderr, code := c.runEnv(env, "add", repo); code != 0 {
		t.Fatalf("add: %d %s", code, stderr)
	}
	out, stderr, code := c.runEnv(env, "announce", "--to", "codex@22222222-2222-4222-8222-222222222222", "--yes", "--json", project, "ack me")
	var stage struct {
		IDs []string `json:"ids"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &stage) != nil || len(stage.IDs) != 1 {
		t.Fatalf("stage: %d %q %s", code, stderr, out)
	}
	id := stage.IDs[0]
	lifecycle := func() string {
		out, stderr, code := c.runEnv(env, "announce", "--receipt", id, "--json")
		var r struct {
			Receipt struct {
				Lifecycle string `json:"lifecycle"`
				Evidence  string `json:"acted_evidence"`
			} `json:"receipt"`
		}
		if code != 0 || json.Unmarshal([]byte(out), &r) != nil {
			t.Fatalf("receipt: %d %q %s", code, stderr, out)
		}
		return r.Receipt.Lifecycle + "|" + r.Receipt.Evidence
	}
	if got := lifecycle(); strings.HasPrefix(got, "acted") {
		t.Fatalf("unacked note reads as acted: %s", got)
	}
	if _, stderr, code := c.runEnv(env, "announce", "--ack", id); code != 2 || !strings.Contains(stderr, "evidence") {
		t.Fatalf("ack without evidence: exit=%d stderr=%q", code, stderr)
	}
	if got := lifecycle(); strings.HasPrefix(got, "acted") {
		t.Fatalf("refused ack changed state: %s", got)
	}
	out, stderr, code = c.runEnv(env, "announce", "--ack", id, "--evidence", "go test ok exit 0")
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if code != 0 || stderr != "" || !strings.HasPrefix(lines[len(lines)-1], "acted "+id+" ") {
		t.Fatalf("ack: exit=%d stderr=%q out=%q", code, stderr, out)
	}
	if got := lifecycle(); got != "acted|go test ok exit 0" {
		t.Fatalf("after ack: %s", got)
	}
	if _, _, code := c.runEnv(env, "announce", "--ack", "no-such-note", "--evidence", "x"); code != 1 {
		t.Fatalf("unknown note exit=%d", code)
	}
}
