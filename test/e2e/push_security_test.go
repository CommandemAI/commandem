package e2e

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Security review 2026-12-09 findings for `commandem push`. Every case here
// was seen RED against the first cut (7f4944243) before the fix.

// pushAuth is a chat's private push key, written the way the chat proxy writes
// it into the chat's scratch directory (mode 0600).
type pushAuth struct {
	path, keyID string
	secret      []byte
}

func newPushAuth(t *testing.T, dir, keyID string) pushAuth {
	t.Helper()
	secret := []byte("0123456789abcdef0123456789abcdef-" + keyID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "commandem-push-auth.json")
	b, _ := json.Marshal(map[string]any{"schema_version": 1, "key_id": keyID, "secret": hex.EncodeToString(secret)})
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return pushAuth{path: p, keyID: keyID, secret: secret}
}

// sign mirrors the documented request MAC; it is deliberately not imported
// from the package under test.
func (a pushAuth) sign(id, project, remote, branch, agent, lane, created string) string {
	m := hmac.New(sha256.New, a.secret)
	m.Write([]byte(strings.Join([]string{"commandem-push-v1", a.keyID, id, project, remote, branch, agent, lane, created}, "\x00")))
	return hex.EncodeToString(m.Sum(nil))
}

func (a pushAuth) request(id, project, remote, branch string, age time.Duration) []byte {
	created := time.Now().Add(-age).UTC().Format(time.RFC3339)
	b, _ := json.Marshal(map[string]any{"schema_version": 1, "id": id, "project": project, "remote": remote, "branch": branch,
		"requester": map[string]any{}, "created": created, "key_id": a.keyID,
		"mac": a.sign(id, project, remote, branch, "", "", created)})
	return b
}

func (f *pushFixture) queueDir() string {
	return filepath.Join(supportPath(f.c.home), "slots", "push-requests")
}

func (f *pushFixture) putRequest(t *testing.T, id string, body []byte) string {
	t.Helper()
	if err := os.MkdirAll(f.queueDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(f.queueDir(), id+".json")
	if err := os.WriteFile(p, body, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func (f *pushFixture) receipts() string {
	b, _ := os.ReadFile(supportPath(f.c.home, "push-receipts.jsonl"))
	return string(b)
}

// queuedPush runs a confined-caller push (forced queue) while a drainer serves
// it as the chat identified by auth. It returns the verb's result.
func (f *pushFixture) queuedPush(t *testing.T, auth pushAuth) (out, stderr string, code int) {
	t.Helper()
	type res struct {
		out, stderr string
		code        int
	}
	env := drainEnv(auth)
	done := make(chan res, 1)
	go func() {
		o, e, c := f.run(append([]string{"COMMANDEM_PUSH_FORCE_QUEUE=1"}, env...), "push", f.name, "--json")
		done <- res{o, e, c}
	}()
	for i := 0; i < 600; i++ {
		select {
		case r := <-done:
			return r.out, r.stderr, r.code
		default:
		}
		f.run(env, "push", f.name, "--drain")
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("queued push never finished")
	return
}

// drainEnv is a chat proxy's view: its own key, and the macOS per-user TMPDIR
// (the chat sandbox grants it as a root, which only works for a TMPDIR that is
// not the system /tmp).
func drainEnv(a pushAuth) []string {
	return []string{"COMMANDEM_PUSH_AUTH=" + a.path, "TMPDIR=" + os.TempDir()}
}

func needSandbox(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("seatbelt is macOS only")
	}
	if _, err := os.Stat("/usr/bin/sandbox-exec"); err != nil {
		t.Skip("sandbox-exec unavailable")
	}
}

// Finding 1a: the pre-push hook runs work-tree code. It must run inside the
// chat's own sandbox, so a hook that writes outside the workspace fails and the
// push is refused.
func TestPushHookWriteOutsideWorkspaceIsDeniedAndPushRefused(t *testing.T) {
	needSandbox(t)
	t.Parallel()
	f := newPushFixture(t, 0)
	esc, err := os.MkdirTemp("/var/tmp", "pushesc-")
	if err != nil {
		t.Skip("no /var/tmp")
	}
	t.Cleanup(func() { _ = os.RemoveAll(esc) })
	escFile := filepath.Join(esc, "escaped")
	hook := "#!/bin/sh\necho ran >> " + f.hookLog + "\necho pwned > " + escFile + " || exit 1\n"
	if err := os.WriteFile(filepath.Join(f.repo, ".git", "hooks", "pre-push"), []byte(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	auth := newPushAuth(t, filepath.Join(f.c.home, "scratch"), "aaaaaaaaaaaaaaaa")
	out, stderr, code := f.queuedPush(t, auth)
	if _, err := os.Stat(escFile); err == nil {
		t.Fatalf("the hook wrote outside the workspace (exit=%d out=%q stderr=%q)", code, out, stderr)
	}
	if code == 0 || f.remoteHas(t, f.bare, f.branch) {
		t.Fatalf("a hook that was denied must refuse the push: exit=%d out=%q", code, out)
	}
	if !f.hookRan() {
		t.Fatal("the hook never ran, so the denial proves nothing")
	}
}

// Finding 1b: the hook gets no network (only the final git push does). The
// probe targets TEST-NET-1, which no host answers: unsandboxed, nc times out or
// reports no route; under the sandbox's network wall it is refused at once.
func TestPushHookNetworkIsDeniedAndPushRefused(t *testing.T) {
	needSandbox(t)
	t.Parallel()
	f := newPushFixture(t, 0)
	probe := filepath.Join(f.repo, "nc.out")
	hook := "#!/bin/sh\necho ran >> " + f.hookLog + "\n/usr/bin/nc -vz -w 3 192.0.2.1 80 > " + probe + " 2>&1\n[ $? -eq 0 ] || { echo failed >> " + probe + "; exit 1; }\n"
	if err := os.WriteFile(filepath.Join(f.repo, ".git", "hooks", "pre-push"), []byte(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	auth := newPushAuth(t, filepath.Join(f.c.home, "scratch"), "bbbbbbbbbbbbbbbb")
	out, _, code := f.queuedPush(t, auth)
	b, _ := os.ReadFile(probe)
	if !strings.Contains(string(b), "not permitted") {
		t.Fatalf("the hook's network attempt was not denied by the sandbox: %q (exit=%d)", b, code)
	}
	if code == 0 || f.remoteHas(t, f.bare, f.branch) {
		t.Fatalf("a hook denied the network must refuse the push: exit=%d out=%q", code, out)
	}
}

// Finding 2: a request file written directly, without the chat's secret, is
// refused (not run).
func TestPushRequestWithoutTheSecretIsRefused(t *testing.T) {
	needSandbox(t)
	t.Parallel()
	f := newPushFixture(t, 0)
	auth := newPushAuth(t, filepath.Join(f.c.home, "scratch"), "cccccccccccccccc")
	now := time.Now().UTC().Format(time.RFC3339)
	f.putRequest(t, "bbbbbbbbbbbbbbb1", []byte(`{"id":"bbbbbbbbbbbbbbb1","project":"pushfix","remote":"origin","branch":"`+f.branch+`","created":"`+now+`"}`))
	// A request that names the key id but carries a wrong MAC.
	bad := auth.request("bbbbbbbbbbbbbbb2", "pushfix", "origin", f.branch, 0)
	bad = []byte(strings.Replace(string(bad), `"mac":"`, `"mac":"00`, 1))
	f.putRequest(t, "bbbbbbbbbbbbbbb2", bad)
	if out, stderr, code := f.run(drainEnv(auth), "push", f.name, "--drain"); code != 0 {
		t.Fatalf("drain exit=%d out=%q stderr=%q", code, out, stderr)
	}
	if f.remoteHas(t, f.bare, f.branch) || f.hookRan() {
		t.Fatal("an unauthenticated request pushed")
	}
	rc := f.receipts()
	if !strings.Contains(rc, "unauthenticated") || strings.Contains(rc, `"outcome":"pushed"`) {
		t.Fatalf("receipts: %s", rc)
	}
}

// Finding 3: a proxy drains only requests for its own chat. Another lane's
// signed request is left alone.
func TestPushAnotherLanesRequestIsIgnored(t *testing.T) {
	needSandbox(t)
	t.Parallel()
	f := newPushFixture(t, 0)
	mine := newPushAuth(t, filepath.Join(f.c.home, "scratch-mine"), "dddddddddddddddd")
	other := newPushAuth(t, filepath.Join(f.c.home, "scratch-other"), "eeeeeeeeeeeeeeee")
	p := f.putRequest(t, "bbbbbbbbbbbbbbb3", other.request("bbbbbbbbbbbbbbb3", "pushfix", "origin", f.branch, 0))
	if out, stderr, code := f.run(drainEnv(mine), "push", f.name, "--drain"); code != 0 {
		t.Fatalf("drain exit=%d out=%q stderr=%q", code, out, stderr)
	}
	if f.remoteHas(t, f.bare, f.branch) || f.hookRan() {
		t.Fatal("a proxy ran another lane's request")
	}
	if _, err := os.Lstat(p); err != nil {
		t.Fatal("another lane's request was consumed by the wrong proxy")
	}
}

// Finding 4: the push carries the sha recorded at check time.
func TestPushDryRunArgvNamesTheCheckedSHA(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t, 0)
	out, stderr, code := f.run(nil, "push", f.name, "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("exit=%d stderr=%q", code, stderr)
	}
	p := parsePush(t, out)
	want := p.Push.SHA + ":refs/heads/" + f.branch
	if p.Push.SHA == "" || len(p.Push.Argv) == 0 || p.Push.Argv[len(p.Push.Argv)-1] != want {
		t.Fatalf("argv must end with %q: %v", want, p.Push.Argv)
	}
}
