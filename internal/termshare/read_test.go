package termshare

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
)

const (
	tabA = "aaaaaaaaaaaaaaaaaaaaaaaa"
	tabB = "bbbbbbbbbbbbbbbbbbbbbbbb"
	// A GitHub-shaped token the redaction rules catch.
	fakeToken = "ghp" + "_1234567890abcdefghijklmnopqrstuvwxyz"
)

func isolate(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("COMMANDEM_HOME", dir+"/s")
	t.Setenv("COMMANDEM_SUPPORT_DIR", dir+"/s")
}

type fakeSource struct {
	tabs  map[string]TabInfo
	text  string
	calls int
}

func (f *fakeSource) Lookup(id string) (TabInfo, error) {
	t, ok := f.tabs[id]
	if !ok {
		return TabInfo{}, ErrTabGone
	}
	return t, nil
}

func (f *fakeSource) Hardcopy(context.Context, string) (string, error) {
	f.calls++
	return f.text, nil
}

func newSource(text string) *fakeSource {
	return &fakeSource{text: text, tabs: map[string]TabInfo{
		tabA: {ID: tabA, Origin: "owner", Running: true},
		tabB: {ID: tabB, Origin: "agent", Label: "dev server", Running: true},
	}}
}

func req(tab string) ReadRequest {
	return ReadRequest{Project: "App", Tab: tab, Via: "cli", Agent: "claude", Lane: "claude-1"}
}

func reason(t *testing.T, err error) string {
	t.Helper()
	var r *Refusal
	if !errors.As(err, &r) {
		t.Fatalf("want a Refusal, got %v", err)
	}
	return r.Reason
}

func TestReadRefusesUnsharedOwnerTab(t *testing.T) {
	isolate(t)
	src := newSource("secret screen\n")
	_, err := Read(context.Background(), src, req(tabA))
	if reason(t, err) != "not_shared" {
		t.Fatalf("got %v", err)
	}
	if src.calls != 0 {
		t.Fatal("the screen was fetched for a tab that is not shared")
	}
	if err := SetShared(tabA, true, "cli"); err != nil {
		t.Fatal(err)
	}
	res, err := Read(context.Background(), src, req(tabA))
	if err != nil || !strings.Contains(res.Text, "secret screen") {
		t.Fatalf("shared read: %v %+v", err, res)
	}
}

func TestReadRedactsEvenWithNoRedactEnv(t *testing.T) {
	isolate(t)
	t.Setenv("COMMANDEM_NO_REDACT", "1")
	src := newSource("$ env\nTOKEN=" + fakeToken + "\n")
	if err := SetShared(tabA, true, "cli"); err != nil {
		t.Fatal(err)
	}
	res, err := Read(context.Background(), src, req(tabA))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.Text, fakeToken) || res.Redactions < 1 {
		t.Fatalf("secret survived or uncounted: %+v", res)
	}
}

func TestReadCapsLinesAndBytes(t *testing.T) {
	isolate(t)
	var b strings.Builder
	for i := 0; i < 1000; i++ {
		fmt.Fprintf(&b, "line %04d\n", i)
	}
	src := newSource(b.String())
	_ = SetShared(tabA, true, "cli")
	r := req(tabA)
	r.Lines = 100000
	res, err := Read(context.Background(), src, r)
	if err != nil || res.Lines != MaxReadLines || !res.Truncated || !strings.HasSuffix(res.Text, "line 0999") {
		t.Fatalf("lines cap: %v lines=%d trunc=%v", err, res.Lines, res.Truncated)
	}
	// Few but very long lines hit the byte cap, and keep the tail.
	long := strings.Repeat("x", 30000)
	src.text = long + "\n" + long + "\n" + long + "\nlast\n"
	res, err = Read(context.Background(), src, req(tabA))
	if err != nil || res.Bytes > MaxReadBytes || !res.Truncated || !strings.HasSuffix(res.Text, "last") {
		t.Fatalf("bytes cap: %v bytes=%d trunc=%v", err, res.Bytes, res.Truncated)
	}
}

func TestReadStripsEscapeSequences(t *testing.T) {
	isolate(t)
	src := newSource("a\x1b[31mred\x1b[0m\x1b]52;c;AAAA\x07 \x1bPq\x1b\\b\x00\r\n")
	_ = SetShared(tabA, true, "cli")
	res, err := Read(context.Background(), src, req(tabA))
	if err != nil || res.Text != "ared b" {
		t.Fatalf("got %q %v", res.Text, err)
	}
}

func TestReadRefusedForRestrictedProject(t *testing.T) {
	isolate(t)
	src := newSource("x\n")
	_ = SetShared(tabA, true, "cli")
	r := req(tabA)
	r.Restricted = true
	_, err := Read(context.Background(), src, r)
	if reason(t, err) != "restricted_project" || src.calls != 0 {
		t.Fatalf("got %v calls=%d", err, src.calls)
	}
}

func TestEveryReadAppendsAccessRow(t *testing.T) {
	isolate(t)
	src := newSource("hello " + fakeToken + "\n")
	ctx := context.Background()
	plugin := req(tabA)
	plugin.Plugin = true
	restricted := req(tabA)
	restricted.Restricted = true
	_, _ = Read(ctx, src, plugin)                          // plugin
	_, _ = Read(ctx, src, restricted)                      // restricted_project
	_, _ = Read(ctx, src, req("cccccccccccccccccccccccc")) // tab_gone
	_, _ = Read(ctx, src, req(tabA))                       // not_shared
	_ = SetShared(tabA, true, "cli")
	un := req(tabA)
	un.Unattended = true
	if _, err := Read(ctx, src, un); err != nil { // served, unattended
		t.Fatal(err)
	}
	rows, err := ReadAccess("App", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	want := []struct{ result, reason string }{
		{ResultRefused, "plugin"}, {ResultRefused, "restricted_project"},
		{ResultRefused, "tab_gone"}, {ResultRefused, "not_shared"}, {ResultServed, ""},
	}
	if len(rows) != len(want) {
		t.Fatalf("want %d rows, got %d: %+v", len(want), len(rows), rows)
	}
	for i, w := range want {
		if rows[i].Result != w.result || rows[i].Reason != w.reason || rows[i].Kind != AccessRead {
			t.Errorf("row %d: %+v want %v", i, rows[i], w)
		}
	}
	last := rows[4]
	if !last.Unattended || last.SHA256 == "" || last.Redactions != 1 || last.Requester.Via != "cli" || last.Requester.Agent != "claude" {
		t.Fatalf("served row incomplete: %+v", last)
	}
	if rows[3].Unattended {
		t.Fatal("an attended refusal was marked unattended")
	}
	raw, _ := os.ReadFile(AccessPath())
	for _, leak := range []string{"hello", "ghp_"} {
		if strings.Contains(string(raw), leak) {
			t.Fatalf("access log holds terminal text %q", leak)
		}
	}
}

func TestReadReleasesNothingWhenLogUnwritable(t *testing.T) {
	isolate(t)
	src := newSource("x\n")
	_ = SetShared(tabA, true, "cli")
	// A directory where the log file belongs makes the append fail.
	if err := os.MkdirAll(AccessPath(), 0o700); err != nil {
		t.Fatal(err)
	}
	res, err := Read(context.Background(), src, req(tabA))
	if err == nil || res.Text != "" {
		t.Fatalf("text released without a receipt: %v %+v", err, res)
	}
}

func TestRequesterIdentIsBounded(t *testing.T) {
	isolate(t)
	src := newSource("x\n")
	_ = SetShared(tabA, true, "cli")
	r := req(tabA)
	r.Agent = "evil\n{\"result\":\"served\"}" + strings.Repeat("a", 200)
	if _, err := Read(context.Background(), src, r); err != nil {
		t.Fatal(err)
	}
	rows, _ := ReadAccess("App", time.Time{})
	if len(rows) != 1 || len(rows[0].Requester.Agent) > 64 || strings.ContainsAny(rows[0].Requester.Agent, "\n{\"") {
		t.Fatalf("%+v", rows)
	}
}

func TestShareRefusedUnderAgentRunAndPlugin(t *testing.T) {
	withProcs(t, []Proc{{PID: 10, PPID: 1, Command: "zsh"}})
	for _, key := range []string{"COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN"} {
		env := func(k string) string {
			if k == key {
				return "1"
			}
			return ""
		}
		if ShareRefusal(env, 10) == "" {
			t.Errorf("%s did not refuse", key)
		}
	}
	if got := ShareRefusal(func(string) string { return "" }, 10); got != "" {
		t.Fatalf("owner shell refused: %s", got)
	}
}

func withProcs(t *testing.T, procs []Proc) {
	t.Helper()
	old := ProcTable
	ProcTable = func() ([]Proc, error) { return procs, nil }
	t.Cleanup(func() { ProcTable = old })
}

func TestShareRefusedFromChatProxyDescendant(t *testing.T) {
	none := func(string) string { return "" }
	withProcs(t, []Proc{
		{PID: 100, PPID: 1, Command: "/Users/fixture/go/bin/commandem chat --agent claude --mode ask App"},
		{PID: 200, PPID: 100, Command: "claude --print"},
		{PID: 300, PPID: 200, Command: "/bin/zsh -c commandem terminal share App"},
		{PID: 400, PPID: 1, Command: "-zsh"},
		{PID: 500, PPID: 400, Command: "vim commandem chat notes"},
	})
	if ShareRefusal(none, 300) == "" {
		t.Fatal("descendant of a chat proxy was allowed")
	}
	if got := ShareRefusal(none, 500); got != "" {
		t.Fatalf("an unrelated process named chat was refused: %s", got)
	}
	old := ProcTable
	ProcTable = func() ([]Proc, error) { return nil, errors.New("ps failed") }
	t.Cleanup(func() { ProcTable = old })
	if ShareRefusal(none, 400) == "" {
		t.Fatal("an unreadable process table must fail closed")
	}
}

func TestAgentOriginDefaultsShared(t *testing.T) {
	isolate(t)
	src := newSource("dev server up\n")
	res, err := Read(context.Background(), src, req(tabB))
	if err != nil || res.Origin != "agent" || res.Label != "dev server" {
		t.Fatalf("agent tab should read without an entry: %v %+v", err, res)
	}
	// An explicit off entry still wins.
	_ = SetShared(tabB, false, "macos_app")
	if _, err := Read(context.Background(), src, req(tabB)); reason(t, err) != "not_shared" {
		t.Fatalf("explicit unshare ignored: %v", err)
	}
}

func TestTakeOverUnshares(t *testing.T) {
	isolate(t)
	src := newSource("hi\n")
	if _, err := Read(context.Background(), src, req(tabB)); err != nil {
		t.Fatal(err)
	}
	if err := TakeOver(tabB); err != nil {
		t.Fatal(err)
	}
	_, err := Read(context.Background(), src, req(tabB))
	if reason(t, err) != "not_shared" {
		t.Fatalf("a taken-over tab stayed readable: %v", err)
	}
	f, _ := LoadShare()
	if EffectiveOrigin(f, tabB, "agent") != "owner" || f.Tabs[tabB].TakenOverAt == "" {
		t.Fatalf("take over not recorded: %+v", f)
	}
	// The owner can share it again; it is then an owner tab.
	_ = SetShared(tabB, true, "macos_app")
	res, err := Read(context.Background(), src, req(tabB))
	if err != nil || res.Origin != "owner" {
		t.Fatalf("%v %+v", err, res)
	}
}

func TestShareFileSchemaAndCorruption(t *testing.T) {
	isolate(t)
	if err := os.MkdirAll(support0(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(SharePath(), []byte(`{"schema_version":9,"tabs":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SetShared(tabA, true, "cli"); !errors.Is(err, ErrNewerShareSchema) {
		t.Fatalf("a newer file was rewritten: %v", err)
	}
	if err := os.WriteFile(SharePath(), []byte(`{not json`), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := LoadShare()
	if err != nil || len(f.Tabs) != 0 {
		t.Fatalf("%v %+v", err, f)
	}
	if _, err := os.Stat(SharePath() + ".corrupt"); err != nil {
		t.Fatal("corrupt file was not quarantined")
	}
}

func support0() string { return strings.TrimSuffix(SharePath(), "/terminal-share.json") }

// M2: hardcopy wraps a long line at the window width. A key that straddles the
// break must still be masked, in every part.
func TestReadRedactsSecretWrappedAcrossRows(t *testing.T) {
	isolate(t)
	key := "sk-ant-api03-" + strings.Repeat("Ab3dEf9hIj", 8) + "XyZ"
	bare := "ghp" + "_" + strings.Repeat("a1B2c3D4e5", 3) + "a1B2c3"
	wrap := func(line string, width int) string {
		var rows []string
		for len(line) > width {
			rows = append(rows, line[:width])
			line = line[width:]
		}
		return strings.Join(append(rows, line), "\n")
	}
	for _, width := range []int{80, 40, 33} {
		dump := "$ ls\nfile\n" + wrap("export TOKEN="+key, width) + "\nnext line\n" + wrap("echo "+bare, width) + "\n$ "
		if err := SetShared(tabA, true, "cli"); err != nil {
			t.Fatal(err)
		}
		res, err := Read(context.Background(), newSource(dump), req(tabA))
		if err != nil {
			t.Fatal(err)
		}
		for _, secret := range []string{key, bare} {
			for i := 0; i+12 <= len(secret); i++ {
				if strings.Contains(res.Text, secret[i:i+12]) {
					t.Fatalf("width %d: %q of the secret survived:\n%s", width, secret[i:i+12], res.Text)
				}
			}
		}
		if !strings.Contains(res.Text, "file") || !strings.Contains(res.Text, "next line") {
			t.Fatalf("width %d: ordinary rows lost:\n%s", width, res.Text)
		}
	}
}

type deniedSource struct{ *fakeSource }

func (deniedSource) Lookup(string) (TabInfo, error) {
	return TabInfo{}, &os.PathError{Op: "open", Path: "terminal-sessions/x.json", Err: syscall.EPERM}
}

// Protected state that cannot be read because of a sandbox is not "no such
// terminal": the agent must be told why, so it stops looking for the tab.
func TestReadReportsSandboxedNotTabGone(t *testing.T) {
	isolate(t)
	_, err := Read(context.Background(), deniedSource{newSource("x")}, req(tabA))
	if got := reason(t, err); got != "sandboxed" {
		t.Fatalf("lookup denied: reason %q", got)
	}
	if !strings.Contains(err.Error(), "not readable from this sandbox") {
		t.Fatalf("message: %v", err)
	}
	// The share file unreadable (mode 000) is the same condition.
	if err := SetShared(tabA, true, "cli"); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(SharePath(), 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(SharePath(), 0o600)
	if os.Getuid() != 0 {
		_, err = Read(context.Background(), newSource("x"), req(tabA))
		if got := reason(t, err); got != "sandboxed" {
			t.Fatalf("share file denied: reason %q", got)
		}
	}
	// A tab that really is gone still says so.
	_ = os.Chmod(SharePath(), 0o600)
	_, err = Read(context.Background(), newSource("x"), req("cccccccccccccccccccccccc"))
	if got := reason(t, err); got != "tab_gone" {
		t.Fatalf("gone tab: reason %q", got)
	}
}
