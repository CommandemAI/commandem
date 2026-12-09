package launcher

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
)

func testAdapter(avail bool) *CodexAdapter {
	return &CodexAdapter{Home: "/h/.codex", Available: func() bool { return avail }}
}

func TestCodexNoFloorGuard(t *testing.T) {
	opts := agents.ChatOpts{WorkingDir: "/w"}
	cases := []struct {
		name   string
		f      *Floor
		avail  bool
		native bool
	}{
		{"floor+seatbelt", &Floor{}, true, false},
		{"nil floor", nil, true, true},
		{"lifted floor", &Floor{Lifted: true}, true, true},
		{"seatbelt unavailable", &Floor{}, false, true},
	}
	for _, c := range cases {
		sb := testAdapter(c.avail).SandboxFor(c.f, opts)
		if sb.Native != c.native {
			t.Fatalf("%s: native=%v want %v", c.name, sb.Native, c.native)
		}
		if c.native && (sb.Thread != "workspace-write" || sb.Turn["type"] != "workspaceWrite" || sb.Reason == "") {
			t.Fatalf("%s: bad fallback %+v", c.name, sb)
		}
		if !c.native && (sb.Thread != "danger-full-access" || sb.Turn["type"] != "dangerFullAccess") {
			t.Fatalf("%s: bad floor sandbox %+v", c.name, sb)
		}
	}
}

func TestCodexDisclosureNamesFallback(t *testing.T) {
	d := strings.Join(testAdapter(true).Disclosure(nil, agents.ChatOpts{WorkingDir: "/w"}), "\n")
	if !strings.Contains(d, "native sandbox ON") {
		t.Fatalf("fallback not disclosed: %s", d)
	}
	d = strings.Join(testAdapter(true).Disclosure(&Floor{}, agents.ChatOpts{}), "\n")
	if !strings.Contains(d, "native sandbox off (danger-full-access)") || !strings.Contains(d, "tool commands can reach them") {
		t.Fatalf("floor disclosure: %s", d)
	}
}

func TestCodexModelHostsExact(t *testing.T) {
	hosts := testAdapter(true).ModelHosts()
	if len(hosts) == 0 {
		t.Fatal("no hosts")
	}
	for _, h := range hosts {
		if strings.ContainsAny(h, "*?/:") || strings.HasPrefix(h, ".") {
			t.Fatalf("host %q is not exact", h)
		}
	}
	hosts[0] = "evil.example"
	if testAdapter(true).ModelHosts()[0] == "evil.example" {
		t.Fatal("ModelHosts leaks internal slice")
	}
}

func TestCodexLaunchArgsEnv(t *testing.T) {
	f := &Floor{Temp: "/tmp/x", Network: NetworkPin{ProxyAddr: "127.0.0.1:9", ProxyCred: "u:p"}}
	args, env, err := testAdapter(true).LaunchArgs(f, agents.ChatOpts{})
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	if joined != "app-server --listen stdio://" {
		t.Fatalf("args %q", joined)
	}
	for _, bad := range []string{"-s", "--sandbox", "workspace-write"} {
		if strings.Contains(" "+joined+" ", " "+bad+" ") {
			t.Fatalf("native sandbox flag %q in args", bad)
		}
	}
	e := strings.Join(env, "\n")
	for _, want := range []string{"CODEX_HOME=/h/.codex", "TMPDIR=/tmp/x", "HTTPS_PROXY=http://u:p@127.0.0.1:9", "ALL_PROXY=http://u:p@127.0.0.1:9"} {
		if !strings.Contains(e, want) {
			t.Fatalf("env missing %q: %s", want, e)
		}
	}
}

func TestCodexProtectedAndState(t *testing.T) {
	a := testAdapter(true)
	prot := strings.Join(a.ProtectedFiles(), "\n")
	for _, n := range []string{"config.toml", "AGENTS.md", "rules", "skills", "plugins", "memories", "hooks"} {
		if !strings.Contains(prot, "/h/.codex/"+n) {
			t.Fatalf("%s not protected", n)
		}
	}
	for _, s := range a.StateDirs() {
		for _, p := range a.ProtectedFiles() {
			if s.Path == p {
				t.Fatalf("state dir %s is also protected", s.Path)
			}
		}
		if !s.Writable {
			t.Fatalf("%s not writable", s.Path)
		}
	}
	if strings.Contains(strings.Join(a.Credentials(), "\n"), ".codex") {
		t.Fatal("own account must not be read-denied")
	}
}

func TestCodexBridgeDecide(t *testing.T) {
	denyRm := func(ev EngineEvent) bool { return strings.Contains(ev.Command, "rm -rf") }
	b := (&CodexAdapter{Deny: denyRm}).Bridge()
	cmd := EngineEvent{Kind: codexKindCommand, Command: "ls"}
	if got := b.Decide(cmd); !got.Ask || got.Deny {
		t.Fatalf("ls: %v", got)
	}
	cmd.Command = "rm -rf /"
	if got := b.Decide(cmd); !got.Deny {
		t.Fatalf("policy deny reached a card: %v", got)
	}
	if got := b.Decide(EngineEvent{Kind: codexKindFileChange}); !got.Ask || got.Deny {
		t.Fatalf("file change: %v", got)
	}
	if got := b.Decide(EngineEvent{Kind: "tool"}); !got.Deny {
		t.Fatalf("unknown method: %v", got)
	}
	// Planted-bug control: a bridge without the deny rule must NOT deny the same
	// event, so the check above can fail.
	noRule := (&CodexAdapter{}).Bridge()
	if noRule.Decide(cmd).Deny {
		t.Fatal("control bridge denied; the deny test cannot discriminate")
	}
}

func TestCodexFakeAppServerReceivesLaunch(t *testing.T) {
	dir := t.TempDir()
	logf := filepath.Join(dir, "log")
	f := &Floor{Network: NetworkPin{ProxyAddr: "127.0.0.1:9"}}
	args, env, _ := testAdapter(true).LaunchArgs(f, agents.ChatOpts{})
	cmd := exec.Command("testdata/fake_appserver/fake_appserver.sh", args...)
	cmd.Env = append(append(os.Environ(), env...), "FAKE_APPSERVER_LOG="+logf)
	cmd.Stdin = strings.NewReader(`{"method":"initialize","id":1}` + "\n")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	b, _ := os.ReadFile(logf)
	for _, want := range []string{"args=app-server --listen stdio://", "CODEX_HOME=/h/.codex", "HTTPS_PROXY=http://127.0.0.1:9", `rpc={"method":"initialize"`} {
		if !strings.Contains(string(b), want) {
			t.Fatalf("fake log missing %q:\n%s", want, b)
		}
	}
}
