package health

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func lagRepo(t *testing.T) (dir string, shas []string) {
	t.Helper()
	dir = t.TempDir()
	run := func(args ...string) string {
		c := exec.Command("git", append([]string{"-C", dir}, args...)...)
		c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@x", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@x")
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "-q", "-b", "main")
	for i := 0; i < 4; i++ {
		run("commit", "-q", "--allow-empty", "-m", "c")
		shas = append(shas, run("rev-parse", "--short=9", "HEAD"))
	}
	run("update-ref", "refs/remotes/origin/main", "HEAD")
	return dir, shas
}

func fakeInstalled(t *testing.T, v string) {
	old := installedVersionFn
	installedVersionFn = func() (string, error) { return v, nil }
	t.Cleanup(func() { installedVersionFn = old })
}

func TestInstalledLagBehindFails(t *testing.T) {
	dir, shas := lagRepo(t)
	fakeInstalled(t, "v1.1.0-8979-g"+shas[0])
	r := checkInstalledLag(dir)
	if r.Status != StatusSkip || r.StatusReason != ReasonStale || !strings.Contains(r.Message, "3 commits behind main") || !strings.Contains(r.FixHint, "make install-native") {
		t.Fatalf("got %+v", r)
	}
}

func TestInstalledLagQuietWhenEqualOrUnknown(t *testing.T) {
	dir, shas := lagRepo(t)
	fakeInstalled(t, "v1.1.0-9000-g"+shas[3])
	if r := checkInstalledLag(dir); r.Status != StatusPass {
		t.Fatalf("equal: %+v", r)
	}
	fakeInstalled(t, "v1.1.0-9000-gdeadbeef1")
	if r := checkInstalledLag(dir); r.Status != StatusSkip {
		t.Fatalf("unknown commit: %+v", r)
	}
	fakeInstalled(t, "dev")
	if r := checkInstalledLag(dir); r.Status != StatusSkip {
		t.Fatalf("no commit: %+v", r)
	}
}
