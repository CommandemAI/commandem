package agents

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/sandbox"
)

// laneAccountsFixture builds <support>/agent-accounts with an own claude
// account and another claude and codex account holding a transcript and
// credentials.
func laneAccountsFixture(t *testing.T) (support, own, other, otherCodex string) {
	t.Helper()
	support, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_SUPPORT_DIR", support)
	accounts := filepath.Join(support, "agent-accounts")
	own = filepath.Join(accounts, "claude", "own")
	other = filepath.Join(accounts, "claude", "other")
	otherCodex = filepath.Join(accounts, "codex", "other")
	files := map[string]string{
		filepath.Join(own, "projects", "p", "mine.jsonl"):        "mine\n",
		filepath.Join(own, ".credentials.json"):                  "own-secret\n",
		filepath.Join(other, "projects", "p", "x.jsonl"):         "transcript\n",
		filepath.Join(other, ".credentials.json"):                "secret\n",
		filepath.Join(other, "settings.json"):                    "{}\n",
		filepath.Join(otherCodex, "sessions", "2026", "r.jsonl"): "codex transcript\n",
		filepath.Join(otherCodex, "auth.json"):                   "secret\n",
	}
	for path, body := range files {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return support, own, other, otherCodex
}

func TestLaneReadDenialsReallowOnlyOtherAccountTranscripts(t *testing.T) {
	_, own, other, otherCodex := laneAccountsFixture(t)
	denials, reallows := sandbox.SplitReadReallows(laneReadDenials(t.TempDir(), own))
	has := func(list []string, want string) bool {
		for _, p := range list {
			if p == want {
				return true
			}
		}
		return false
	}
	for _, want := range []string{other, otherCodex} {
		if !has(denials, want) {
			t.Errorf("other account home %s must stay denied; denials=%v", want, denials)
		}
	}
	for _, want := range []string{filepath.Join(other, "projects"), filepath.Join(otherCodex, "sessions")} {
		if !has(reallows, want) {
			t.Errorf("transcripts %s must be re-allowed; reallows=%v", want, reallows)
		}
	}
	for _, p := range append(denials, reallows...) {
		if strings.HasPrefix(p, own) {
			t.Errorf("own account must be untouched, got %s", p)
		}
	}
	for _, p := range reallows {
		base := filepath.Base(p)
		if base != "projects" && base != "sessions" && base != "archived_sessions" {
			t.Errorf("re-allow outside the transcript folders: %s", p)
		}
	}
}

// The generated profile must write every re-allow after every denial:
// Seatbelt applies the last matching rule.
func TestLaneReadProfileReallowsAfterDenials(t *testing.T) {
	if runtime.GOOS != "darwin" || !sandbox.Available() {
		t.Skip("Seatbelt profile needs sandbox-exec")
	}
	_, own, other, _ := laneAccountsFixture(t)
	profile := laneProfile(t, own)
	deny := strings.LastIndex(profile, `(deny file-read* (subpath "`+other+`"))`)
	allow := strings.Index(profile, `(allow file-read* (subpath "`+filepath.Join(other, "projects")+`"))`)
	if deny < 0 || allow < 0 || allow < deny {
		t.Fatalf("want the transcript re-allow after the home denial (deny=%d allow=%d)", deny, allow)
	}
	if strings.Contains(profile, `(allow file-read* (subpath "`+other+`"))`) {
		t.Fatal("the other account home itself must not be re-allowed")
	}
}

func laneProfile(t *testing.T, own string) string {
	t.Helper()
	// Approved roots must be canonical: on macOS t.TempDir() is under /var,
	// a symlink to /private/var, and ValidateApprovedRoots refuses it.
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_, argv, err := sandbox.WrapWithApprovedSockets("/bin/cat", nil, nil, []string{root}, nil, nil, nil, nil, nil, nil, false, laneReadDenials(t.TempDir(), own)...)
	if err != nil {
		t.Fatal(err)
	}
	return argv[1]
}

// A real sandbox-exec probe: other-account transcripts read, credentials are
// denied, the own account is unchanged. Skips where Seatbelt cannot nest
// (inside an already-sandboxed lane, sandbox_apply fails).
func TestLaneReadProfileProbe(t *testing.T) {
	if runtime.GOOS != "darwin" || !sandbox.Available() {
		t.Skip("needs sandbox-exec")
	}
	_, own, other, otherCodex := laneAccountsFixture(t)
	profile := laneProfile(t, own)
	read := func(path string) (string, error) {
		out, err := exec.Command("/usr/bin/sandbox-exec", "-p", profile, "/bin/cat", path).CombinedOutput()
		return string(out), err
	}
	if out, err := read(filepath.Join(own, "projects", "p", "mine.jsonl")); err != nil && strings.Contains(out, "sandbox_apply") {
		t.Skipf("Seatbelt cannot nest here: %s", strings.TrimSpace(out))
	}
	for _, path := range []string{
		filepath.Join(other, "projects", "p", "x.jsonl"),
		filepath.Join(otherCodex, "sessions", "2026", "r.jsonl"),
		filepath.Join(own, "projects", "p", "mine.jsonl"),
		filepath.Join(own, ".credentials.json"),
	} {
		if out, err := read(path); err != nil {
			t.Errorf("want readable %s: %v %s", path, err, out)
		}
	}
	for _, path := range []string{
		filepath.Join(other, ".credentials.json"),
		filepath.Join(other, "settings.json"),
		filepath.Join(otherCodex, "auth.json"),
	} {
		if out, err := read(path); err == nil || !strings.Contains(out, "Operation not permitted") {
			t.Errorf("want denied %s, got err=%v out=%q", path, err, out)
		}
	}
}
