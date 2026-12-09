package launcher

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
)

func testGrok() *GrokAdapter { return &GrokAdapter{Home: "/h/.grok", UserHome: "/h"} }

func TestGrokDisabledSandboxInsideFloor(t *testing.T) {
	f := &Floor{Temp: "/tmp/x", Network: NetworkPin{ProxyAddr: "127.0.0.1:9", ProxyCred: "u:p"}}
	args, env, err := testGrok().LaunchArgs(f, agents.ChatOpts{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(args, " ") != "--sandbox disabled" {
		t.Fatalf("args %q", args)
	}
	e := strings.Join(env, "\n")
	for _, want := range []string{"TMPDIR=/tmp/x", "GROK_HOME=/h/.grok", "HTTPS_PROXY=http://u:p@127.0.0.1:9"} {
		if !strings.Contains(e, want) {
			t.Fatalf("env missing %q: %s", want, e)
		}
	}
}

// With Grok's own sandbox disabled, a missing or lifted floor must refuse.
func TestGrokRefusesDisabledSandboxWithoutFloor(t *testing.T) {
	if _, _, err := testGrok().LaunchArgs(nil, agents.ChatOpts{}); err == nil {
		t.Fatal("nil floor must refuse")
	}
	if _, _, err := testGrok().LaunchArgs(&Floor{Lifted: true}, agents.ChatOpts{}); err == nil {
		t.Fatal("lifted floor must refuse")
	}
}

func TestGrokStateProtectedDisclosure(t *testing.T) {
	a := testGrok()
	if s := a.StateDirs(); len(s) != 1 || s[0].Path != "/h/.grok" || !s[0].Writable {
		t.Fatalf("state %v", s)
	}
	if p := strings.Join(a.ProtectedFiles(), "\n"); !strings.Contains(p, "/h/.grok/sandbox.toml") || !strings.Contains(p, "/h/.grok/hooks") {
		t.Fatalf("protected %s", p)
	}
	if c := strings.Join(a.Credentials(), "\n"); strings.Contains(c, ".grok") {
		t.Fatalf("own credentials denied: %s", c)
	}
	if d := strings.Join(a.Disclosure(&Floor{}, agents.ChatOpts{}), "\n"); !strings.Contains(d, "grok sandbox profile unused") {
		t.Fatalf("disclosure %s", d)
	}
	if got := a.Bridge().Decide(EngineEvent{Kind: "mystery"}); !got.Deny {
		t.Fatalf("unknown kind: %v", got)
	}
	if got := a.Bridge().Decide(EngineEvent{Kind: "command"}); !got.Ask {
		t.Fatalf("command: %v", got)
	}
}
