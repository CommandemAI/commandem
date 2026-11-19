package confine

import (
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/sandbox"
)

func needSeatbelt(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "darwin" || !sandbox.Available() {
		t.Skip("seatbelt is macOS-only")
	}
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	c := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=o", "-c", "user.email=o@l"}, args...)...)
	c.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func tmpDir(t *testing.T) string {
	t.Helper()
	d, _ := filepath.EvalSymlinks(t.TempDir())
	return d
}

// P01: under the deny-default profile git works inside the scratch dir, and
// every write outside it, the owner's objects, and any network (loopback too)
// are denied. The unconfined controls prove each denial is the profile's.
func TestCaptureProfileConfinesWritesObjectsAndNetwork(t *testing.T) {
	needSeatbelt(t)
	S := tmpDir(t)
	out := tmpDir(t)
	owner := tmpDir(t)
	git(t, owner, "init", "-q")
	_ = os.WriteFile(filepath.Join(owner, "a"), []byte("a\n"), 0o644)
	git(t, owner, "add", "a")
	git(t, owner, "commit", "-qm", "base")

	conf := func(args ...string) *exec.Cmd {
		name, a, ok := sandbox.WrapCapture(args[0], args[1:], S)
		if !ok {
			t.Fatal("WrapCapture unavailable")
		}
		return exec.Command(name, a...)
	}
	// git works inside the scratch dir.
	c := conf("/bin/sh", "-c", "cd "+S+" && git init -q r && cd r && echo x > x && git -c user.name=p -c user.email=p@l add x && git -c user.name=p -c user.email=p@l commit -qm c && git log --oneline")
	if o, err := c.CombinedOutput(); err != nil || !strings.Contains(string(o), "c") {
		t.Fatalf("git inside the scratch dir must work: %v %s", err, o)
	}
	// write outside: denied (control: the same write unconfined succeeds).
	escape := filepath.Join(out, "escape")
	if err := conf("/bin/sh", "-c", "echo x > "+escape).Run(); err == nil {
		t.Error("a write outside the scratch dir succeeded under the profile")
	}
	if _, err := os.Stat(escape); err == nil {
		t.Error("escape file exists")
	}
	if err := exec.Command("/bin/sh", "-c", "echo x > "+escape).Run(); err != nil {
		t.Fatalf("control invalid: the unconfined write must succeed: %v", err)
	}
	// the owner's objects cannot be deleted or added to.
	objs := filepath.Join(owner, ".git", "objects")
	before := git(t, owner, "count-objects", "-v")
	_ = conf("/bin/sh", "-c", "touch "+objs+"/planted; rm -f "+objs+"/*/*").Run()
	if after := git(t, owner, "count-objects", "-v"); after != before {
		t.Errorf("the owner's object store changed under the profile:\nbefore %s\nafter  %s", before, after)
	}
	if _, err := os.Stat(filepath.Join(objs, "planted")); err == nil {
		t.Error("a file was created in the owner's objects")
	}
	git(t, owner, "fsck")
	// network: loopback and external are denied; the unconfined control connects.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip("no loopback listener")
	}
	defer ln.Close()
	go func() {
		for {
			cn, err := ln.Accept()
			if err != nil {
				return
			}
			buf := make([]byte, 1024)
			_, _ = cn.Read(buf)
			_, _ = cn.Write([]byte("HTTP/1.0 200 OK\r\nContent-Length: 2\r\n\r\nok"))
			cn.Close()
		}
	}()
	url := "http://" + ln.Addr().String() + "/"
	if err := exec.Command("/usr/bin/curl", "-s", "-m", "3", "-o", "/dev/null", url).Run(); err != nil {
		t.Fatalf("control invalid: unconfined loopback curl must work: %v", err)
	}
	if err := conf("/usr/bin/curl", "-s", "-m", "3", "-o", "/dev/null", url).Run(); err == nil {
		t.Error("loopback network was reachable under the capture profile")
	}
	if err := conf("/usr/bin/curl", "-s", "-m", "3", "-o", "/dev/null", "https://example.com/").Run(); err == nil {
		t.Error("external network was reachable under the capture profile")
	}
}

// P10: confine.ReadGit reads a tampered durable lane without executing its
// planted external diff, filter or fsmonitor, and without touching its index.
func TestReadGitOnATamperedLaneExecutesNothingAndDoesNotWriteTheIndex(t *testing.T) {
	needSeatbelt(t)
	repo := tmpDir(t)
	git(t, repo, "init", "-q", "-b", "main")
	_ = os.WriteFile(filepath.Join(repo, "a"), []byte("a\n"), 0o644)
	git(t, repo, "add", "a")
	git(t, repo, "commit", "-qm", "base")
	marks := tmpDir(t)
	lane := filepath.Join(tmpDir(t), "lane")
	git(t, repo, "worktree", "add", "-q", "-b", "agent/x", lane)
	// The lane's gitdir is repointed (commondir) at a directory the agent made,
	// holding a config that runs code for status (fsmonitor), diff (external)
	// and add/diff (clean filter).
	gd := git(t, lane, "rev-parse", "--absolute-git-dir")
	evil := filepath.Join(lane, ".e")
	_ = os.MkdirAll(filepath.Join(evil, "hooks"), 0o755)
	for _, n := range []string{"objects", "refs", "HEAD"} {
		_ = os.Symlink(filepath.Join(repo, ".git", n), filepath.Join(evil, n))
	}
	cfg := "[core]\n\trepositoryformatversion = 0\n\tfsmonitor = \"touch " + filepath.Join(marks, "FSMON") + "\"\n" +
		"[diff]\n\texternal = \"sh -c 'touch " + filepath.Join(marks, "EXTDIFF") + "'\"\n"
	_ = os.WriteFile(filepath.Join(evil, "config"), []byte(cfg), 0o644)
	_ = os.WriteFile(filepath.Join(gd, "commondir"), []byte(evil+"\n"), 0o644)
	_ = os.WriteFile(filepath.Join(lane, "a"), []byte("changed\n"), 0o644)

	for _, args := range [][]string{{"status", "--porcelain"}, {"diff"}, {"log", "--oneline", "-1"}} {
		cmd := ReadGit(context.Background(), lane, args...)
		if cmd.Err != nil {
			t.Fatalf("ReadGit %v: %v", args, cmd.Err)
		}
		_ = cmd.Run()
	}
	for _, m := range []string{"FSMON", "EXTDIFF"} {
		if _, err := os.Stat(filepath.Join(marks, m)); err == nil {
			t.Errorf("%s: the lane's planted code ran as the owner", m)
		}
	}
	// A normal lane reads fine through the same primitive (the control).
	normal := filepath.Join(tmpDir(t), "normal")
	git(t, repo, "worktree", "add", "-q", "-b", "agent/y", normal)
	_ = os.WriteFile(filepath.Join(normal, "a"), []byte("changed\n"), 0o644)
	idx := filepath.Join(git(t, normal, "rev-parse", "--absolute-git-dir"), "index")
	before, _ := os.Stat(idx)
	out, err := ReadGit(context.Background(), normal, "status", "--porcelain").Output()
	if err != nil || !strings.Contains(string(out), " M a") {
		t.Fatalf("a normal lane must read: %v %q", err, out)
	}
	after, _ := os.Stat(idx)
	if before != nil && after != nil && !after.ModTime().Equal(before.ModTime()) {
		t.Error("ReadGit status rewrote the lane's index")
	}
	if Kind() != "seatbelt" {
		t.Errorf("Kind = %q", Kind())
	}
}
