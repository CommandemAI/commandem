package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/sandbox"
)

func TestLandingRequestQueuesPinnedCommitWithoutWritingMain(t *testing.T) {
	c := newCLI(t)
	repo := filepath.Join(c.home, "repo")
	if err := os.MkdirAll(repo, 0700); err != nil {
		t.Fatal(err)
	}
	mustHookGit(t, c.home, repo, "init", "-q", "-b", "main")
	mustHookGit(t, c.home, repo, "config", "user.email", "fixture@example.invalid")
	mustHookGit(t, c.home, repo, "config", "user.name", "Fixture")
	commitFile(t, c.home, repo, "commandem.toml", "name = \"fixture\"\n", "chore: fixture")
	if _, stderr, code := c.run("add", repo); code != 0 {
		t.Fatal(stderr)
	}
	main := scopeRev(t, c.home, repo, "main")
	mustHookGit(t, c.home, repo, "checkout", "-qb", "candidate")
	commitFile(t, c.home, repo, "candidate", "fixture", "test: candidate")
	sha := scopeRev(t, c.home, repo, "HEAD")
	msg := filepath.Join(c.home, "message")
	const message = "chore(land): merge the fixture\n\nMission: m-625f8d30\n"
	writeF(t, msg, message)
	run := func(args ...string) ([]byte, error) {
		t.Helper()
		command := exec.CommandContext(t.Context(), binPath, append([]string{"land"}, args...)...)
		command.Dir = repo
		command.Env = baseEnv(c.home)
		return command.CombinedOutput()
	}

	if out, err := run("request", sha[:9], "--msg-file", msg, "--run", "["); err == nil {
		t.Fatalf("invalid test regex accepted: %s", out)
	}
	out, err := run("request", sha[:9], "--msg-file", msg, "--run", "^TestFixture$", "--alone")
	if err != nil {
		t.Fatalf("request: %v: %s", err, out)
	}
	id := strings.TrimSpace(string(out))
	raw, err := os.ReadFile(supportPath(c.home, "landing", "queue", id+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var request struct {
		Schema  int    `json:"schema"`
		SHA     string `json:"sha"`
		Message string `json:"message"`
		Run     string `json:"run"`
		Alone   bool   `json:"alone"`
	}
	if err := json.Unmarshal(raw, &request); err != nil || request.Schema != 1 || request.SHA != sha ||
		request.Message != message || request.Run != "^TestFixture$" || !request.Alone {
		t.Fatalf("request contents: %+v: %v", request, err)
	}
	out, err = run("status", id, "--json")
	if err != nil {
		t.Fatalf("status: %v: %s", err, out)
	}
	var status struct {
		ID     string `json:"id"`
		State  string `json:"state"`
		Hold   string `json:"hold"`
		OnMain bool   `json:"on_main"`
	}
	if err := json.Unmarshal(out, &status); err != nil || status.ID != id || status.State != "queued" || status.OnMain {
		t.Fatalf("status: %+v: %v: %s", status, err, out)
	}
	if got := scopeRev(t, c.home, repo, "main"); got != main {
		t.Fatalf("request changed main: %s to %s", main, got)
	}

	for _, step := range []struct {
		args        []string
		state, hold string
	}{
		{[]string{"hold", "--reason", "app install"}, "queued", "app install"},
		{[]string{"reorder", id, "--first"}, "queued", "app install"},
		{[]string{"resume"}, "queued", ""},
		{[]string{"cancel", id}, "canceled", ""},
	} {
		if out, err = run(step.args...); err != nil {
			t.Fatalf("control %v: %v: %s", step.args, err, out)
		}
		out, err = run("status", id, "--json")
		status.State, status.Hold = "", ""
		if err != nil || json.Unmarshal(out, &status) != nil || status.State != step.state || status.Hold != step.hold {
			t.Fatalf("after %v, status: %s: %v", step.args, out, err)
		}
	}

	t.Run("confined caller", func(t *testing.T) {
		if !sandbox.Available() {
			t.Skip("macOS Seatbelt is unavailable")
		}
		queue, err := filepath.EvalSymlinks(supportPath(c.home, "landing", "queue"))
		if err != nil {
			t.Fatal(err)
		}
		const script = `if (printf probe > primary-write-probe) 2>/dev/null; then exit 9; fi
exec "$@"`
		name, argv, err := sandbox.WrapWithApprovedRoots("/bin/sh",
			[]string{"-c", script, "landing-request-fixture", binPath, "land", "request", sha, "--msg-file", msg},
			nil, []string{queue}, nil, false)
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(t.Context(), name, argv...)
		cmd.Dir = repo
		cmd.Env = baseEnv(c.home)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("confined request: %v: %s", err, out)
		}
		if _, err := os.Stat(filepath.Join(queue, strings.TrimSpace(string(out))+".json")); err != nil {
			t.Fatalf("confined request did not reach the queue: %v", err)
		}
		if _, err := os.Stat(filepath.Join(repo, "primary-write-probe")); !os.IsNotExist(err) {
			t.Fatalf("confined request allowed a primary checkout write: %v", err)
		}
	})
}
