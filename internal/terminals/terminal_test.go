package terminals

import (
	"context"
	"fmt"
	"github.com/CommandemAI/commandem/internal/screenlock"
	"github.com/CommandemAI/commandem/internal/testleak"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestRealHolderSurvivesNewManagerAndNeverRecreatesGoneSession(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS system screen integration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	screenlock.Hold(t)
	root := tempRoot(t)
	work := t.TempDir()
	m := Manager{Root: filepath.Join(root, "state"), Sockets: filepath.Join(root, "s"), Screen: "/usr/bin/screen"}
	s, err := m.Create(ctx, "Project", work, "/bin/cat", nil)
	defer m.Close(ctx, "Project", work, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	// A separately initialized manager has no app memory or prior PTY.
	restored := Manager{Root: m.Root, Sockets: m.Sockets, Screen: m.Screen}
	list, err := restored.List("Project", work)
	if err != nil || len(list) != 1 || list[0].State != "running" {
		t.Fatalf("restore: %+v %v", list, err)
	}
	if _, _, err := restored.Attach("Other", work, s.ID); err == nil {
		t.Fatal("cross-project attach admitted")
	}
	if _, _, err := restored.Attach("Project", t.TempDir(), s.ID); err == nil {
		t.Fatal("changed project root admitted")
	}
	unavailable := restored
	unavailable.Screen = "/not-a-terminal-holder"
	unknown, err := unavailable.List("Project", work)
	if err != nil || len(unknown) != 1 || unknown[0].State != "unknown" {
		t.Fatalf("liveness must stay unknown: %+v %v", unknown, err)
	}
	if err := unavailable.Close(ctx, "Project", work, s.ID); err == nil {
		t.Fatal("unknown holder was forgotten")
	}
	retained, err := restored.load(s.ID)
	if err != nil {
		t.Fatal("unknown close discarded reference")
	}
	retained.Socket = ""
	if err := restored.save(retained); err != nil {
		t.Fatal(err)
	}
	recovered, err := restored.List("Project", work)
	if err != nil || len(recovered) != 1 || recovered[0].State != "running" {
		t.Fatalf("interrupted readiness recovery: %+v %v", recovered, err)
	}
	if err := restored.Close(ctx, "Project", work, s.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := restored.Attach("Project", work, s.ID); err == nil {
		t.Fatal("closed holder silently recreated")
	}
	list, err = restored.List("Project", work)
	if err != nil || len(list) != 0 {
		t.Fatalf("closed: %+v %v", list, err)
	}
	entries, _ := os.ReadDir(m.Sockets)
	if len(entries) != 0 {
		t.Fatal("owned holder not closed")
	}
}
func TestTerminalNamespaceAndReferenceRefusals(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	link := filepath.Join(root, "linked")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	m := Manager{Root: link, Sockets: filepath.Join(root, "s"), Screen: "/usr/bin/screen"}
	if _, err := m.List("P", root); err == nil {
		t.Fatal("symlinked state namespace admitted")
	}
	m.Root = filepath.Join(root, "state")
	m.Sockets = link
	if _, err := m.Create(context.Background(), "P", root, "/bin/cat", nil); err == nil {
		t.Fatal("symlinked socket namespace admitted")
	}
	if _, _, err := m.Attach("P", root, "../../other"); err == nil {
		t.Fatal("path-like session admitted")
	}
}

func newTestManager(t *testing.T) (Manager, string) {
	t.Helper()
	base, err := os.MkdirTemp("/tmp", "cmterm-t-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(base) })
	return Manager{Root: filepath.Join(base, "state"), Sockets: filepath.Join(base, "s"), Screen: "/not-a-terminal-holder"}, t.TempDir()
}

func TestFailedCreateLeavesNoReference(t *testing.T) {
	m, work := newTestManager(t)
	if _, err := m.Create(context.Background(), "P", work, "/bin/cat", nil); err == nil {
		t.Fatal("create with missing holder succeeded")
	}
	entries, _ := os.ReadDir(m.Root)
	if len(entries) != 0 {
		t.Fatalf("failed create left %d reference(s)", len(entries))
	}
}

func TestStuckStartingReferenceIsRemovable(t *testing.T) {
	m, work := newTestManager(t)
	if err := privateDir(m.Root); err != nil {
		t.Fatal(err)
	}
	if err := privateDir(m.Sockets); err != nil {
		t.Fatal(err)
	}
	canon, _ := canonical(work)
	s := Session{ID: "aaaaaaaaaaaaaaaaaaaaaaaa", Project: "P", Root: canon, State: "starting", CreatedAt: time.Now().Add(-time.Hour).UTC()}
	if err := m.save(s); err != nil {
		t.Fatal(err)
	}
	list, err := m.List("P", work)
	if err != nil || len(list) != 1 || list[0].State != "gone" {
		t.Fatalf("stale starting ref should read gone: %+v %v", list, err)
	}
	if err := m.Close(context.Background(), "P", work, s.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ = m.List("P", work); len(list) != 0 {
		t.Fatalf("stuck ref not removed: %+v", list)
	}
}

func TestPrunedSocketWithLiveHolderIsNotGone(t *testing.T) {
	m, work := newTestManager(t)
	if err := privateDir(m.Root); err != nil {
		t.Fatal(err)
	}
	if err := privateDir(m.Sockets); err != nil {
		t.Fatal(err)
	}
	canon, _ := canonical(work)
	id := "bbbbbbbbbbbbbbbbbbbbbbbb"
	holder := exec.Command("/bin/sh", "-c", "sleep 60; true", "cmterm-"+id)
	if err := holder.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { holder.Process.Kill(); holder.Wait() }()
	s := Session{ID: id, Project: "P", Root: canon, State: "running", CreatedAt: time.Now().UTC(),
		Socket: fmt.Sprintf("%d.cmterm-%s", holder.Process.Pid, id)}
	if err := m.save(s); err != nil {
		t.Fatal(err)
	}
	// The socket file does not exist (pruned), but the holder process does.
	list, err := m.List("P", work)
	if err != nil || len(list) != 1 || list[0].State != "unknown" {
		t.Fatalf("live holder with pruned socket must not read gone: %+v %v", list, err)
	}
	if err := m.Close(context.Background(), "P", work, id); err == nil {
		t.Fatal("close forgot the only reference to a live holder")
	}
	holder.Process.Kill()
	holder.Wait()
	list, _ = m.List("P", work)
	if len(list) != 1 || list[0].State != "gone" {
		t.Fatalf("dead holder should read gone: %+v", list)
	}
}

func TestListSkipsCorruptReferenceAndMovedProject(t *testing.T) {
	m, work := newTestManager(t)
	if err := privateDir(m.Root); err != nil {
		t.Fatal(err)
	}
	if err := privateDir(m.Sockets); err != nil {
		t.Fatal(err)
	}
	canon, _ := canonical(work)
	good := Session{ID: "cccccccccccccccccccccccc", Project: "P", Root: canon, State: "closed", CreatedAt: time.Now().UTC()}
	moved := Session{ID: "dddddddddddddddddddddddd", Project: "Q", Root: "/somewhere/else", State: "closed", CreatedAt: time.Now().UTC()}
	for _, s := range []Session{good, moved} {
		if err := m.save(s); err != nil {
			t.Fatal(err)
		}
	}
	bad := filepath.Join(m.Root, "eeeeeeeeeeeeeeeeeeeeeeee.json")
	if err := os.WriteFile(bad, []byte("{not json"), 0600); err != nil {
		t.Fatal(err)
	}
	list, err := m.List("P", work)
	if err != nil || len(list) != 1 || list[0].ID != good.ID {
		t.Fatalf("one bad reference broke the list: %+v %v", list, err)
	}
	if _, err := os.Stat(bad + ".corrupt"); err != nil {
		t.Fatal("corrupt reference not quarantined")
	}
	if list, err = m.List("Q", work); err != nil || len(list) != 0 {
		t.Fatalf("moved project dir must not error: %+v %v", list, err)
	}
}

func TestCloseAllClosesOnlyOwnHoldersAndLeavesForeignScreenAlone(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS system screen integration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	screenlock.Hold(t)
	root := tempRoot(t)
	work := t.TempDir()
	m := Manager{Root: filepath.Join(root, "state"), Sockets: filepath.Join(root, "s"), Screen: "/usr/bin/screen"}
	a, err := m.Create(ctx, "Project", work, "/bin/cat", nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := m.Create(ctx, "@fleet", work, "/bin/cat", nil)
	if err != nil {
		t.Fatal(err)
	}
	// A foreign session in the same private namespace, with no Commandem
	// reference and a name that is not Commandem's.
	foreign := exec.CommandContext(ctx, m.Screen, "-c", "/dev/null", "-dmS", "foreign-keep", "/bin/cat")
	foreign.Env = m.env()
	if err := foreign.Run(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		q := exec.Command(m.Screen, "-c", "/dev/null", "-S", "foreign-keep", "-X", "quit")
		q.Env = m.env()
		_ = q.Run()
	}()
	closed, retained, err := m.CloseAll(ctx)
	if err != nil || closed != 2 || retained != 0 {
		t.Fatalf("CloseAll = %d closed, %d retained, %v", closed, retained, err)
	}
	for _, id := range []string{a.ID, b.ID} {
		if _, err := m.load(id); err == nil {
			t.Fatalf("reference %s kept", id)
		}
	}
	ls := exec.Command(m.Screen, "-c", "/dev/null", "-ls")
	ls.Env = m.env()
	out, _ := ls.CombinedOutput()
	if strings.Contains(string(out), ".cmterm-") {
		t.Fatalf("own holder survived:\n%s", out)
	}
	if !strings.Contains(string(out), "foreign-keep") {
		t.Fatalf("foreign screen session was closed:\n%s", out)
	}
}

func TestWithUTF8LocaleAddsOnlyWhenNoLocaleIsSet(t *testing.T) {
	has := func(env []string, want string) bool {
		for _, v := range env {
			if v == want {
				return true
			}
		}
		return false
	}
	if !has(withUTF8Locale([]string{"PATH=/bin"}), "LANG=en_US.UTF-8") {
		t.Fatal("a launchd-style environment must gain a UTF-8 LANG")
	}
	for _, k := range []string{"LANG=de_DE.UTF-8", "LC_ALL=C", "LC_CTYPE=en_US.UTF-8"} {
		out := withUTF8Locale([]string{k})
		if len(out) != 1 {
			t.Fatalf("%s must be kept untouched, got %v", k, out)
		}
	}
}

// tempRoot is the short /tmp root a screen holder needs (socket paths are
// length-limited). Its path is in every holder and login shell command line, so
// testleak.Guard fails the test if one survives and Reap (which runs first)
// kills them: the login shells are session leaders that ignore SIGTERM.
func tempRoot(t *testing.T) string {
	t.Helper()
	root, err := os.MkdirTemp("/tmp", "cmterm-test-")
	if err != nil {
		t.Fatal(err)
	}
	testleak.Guard(t, root)
	t.Cleanup(func() { testleak.Reap(root); os.RemoveAll(root) })
	return root
}
