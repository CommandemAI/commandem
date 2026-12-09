package launcher

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
)

func testGemini() *GeminiAdapter {
	return &GeminiAdapter{Home: "/h/.gemini", UserHome: "/h"}
}

func TestGeminiYoloInsideFloorNoNativeSandbox(t *testing.T) {
	f := &Floor{Temp: "/tmp/x", Network: NetworkPin{ProxyAddr: "127.0.0.1:9", ProxyCred: "u:p"}}
	a := testGemini()
	a.WallArgs = func() []string { return []string{"--policy", "/s/wall.toml"} }
	args, env, err := a.LaunchArgs(f, agents.ChatOpts{})
	if err != nil {
		t.Fatal(err)
	}
	j := " " + strings.Join(args, " ") + " "
	if !strings.Contains(j, " --yolo ") || !strings.Contains(j, " --policy /s/wall.toml ") {
		t.Fatalf("args %q", j)
	}
	for _, bad := range []string{"-s", "--sandbox", "--approval-mode"} {
		if strings.Contains(j, " "+bad+" ") {
			t.Fatalf("native sandbox flag %q in args", bad)
		}
	}
	e := strings.Join(env, "\n")
	for _, want := range []string{"TMPDIR=/tmp/x", "HTTPS_PROXY=http://u:p@127.0.0.1:9"} {
		if !strings.Contains(e, want) {
			t.Fatalf("env missing %q: %s", want, e)
		}
	}
}

// The wall is secondary: with no floor the adapter refuses to launch --yolo.
func TestGeminiRefusesYoloWithoutFloor(t *testing.T) {
	a := testGemini()
	if _, _, err := a.LaunchArgs(nil, agents.ChatOpts{}); err == nil {
		t.Fatal("nil floor must refuse")
	}
	if _, _, err := a.LaunchArgs(&Floor{Lifted: true}, agents.ChatOpts{}); err == nil {
		t.Fatal("lifted floor must refuse --yolo")
	}
}

func TestGeminiStateProtectedCredentials(t *testing.T) {
	a := testGemini()
	prot := strings.Join(a.ProtectedFiles(), "\n")
	for _, n := range []string{"settings.json", "GEMINI.md"} {
		if !strings.Contains(prot, "/h/.gemini/"+n) {
			t.Fatalf("%s not protected", n)
		}
	}
	for _, s := range a.StateDirs() {
		for _, p := range a.ProtectedFiles() {
			if s.Path == p {
				t.Fatalf("state dir %s also protected", s.Path)
			}
		}
	}
	cred := strings.Join(a.Credentials(), "\n")
	if strings.Contains(cred, ".gemini") || !strings.Contains(cred, ".codex/auth.json") || !strings.Contains(cred, ".claude/.credentials.json") {
		t.Fatalf("credentials %s", cred)
	}
}

func TestGeminiHostsExactAndDisclosure(t *testing.T) {
	a := testGemini()
	for _, h := range a.ModelHosts() {
		if strings.ContainsAny(h, "*?/:") || strings.HasPrefix(h, ".") {
			t.Fatalf("host %q not exact", h)
		}
	}
	d := strings.Join(a.Disclosure(&Floor{}, agents.ChatOpts{}), "\n")
	for _, want := range []string{"--yolo", "secondary", "cards", "tool commands can reach them"} {
		if !strings.Contains(d, want) {
			t.Fatalf("disclosure missing %q: %s", want, d)
		}
	}
}

func TestGeminiBridgeAsksSurfaceDeniesDoNot(t *testing.T) {
	deny := func(ev EngineEvent) bool { return strings.Contains(ev.Command, "rm -rf") }
	b := (&GeminiAdapter{Deny: deny}).Bridge()
	ev := EngineEvent{Kind: "command", Tool: "run_shell_command", Command: "ls"}
	if got := b.Decide(ev); !got.Ask || got.Deny {
		t.Fatalf("ask_user must become one card: %v", got)
	}
	ev.Command = "rm -rf /"
	if got := b.Decide(ev); !got.Deny || got.Ask {
		t.Fatalf("policy deny reached a card: %v", got)
	}
	if got := b.Decide(EngineEvent{Kind: "mystery"}); !got.Deny {
		t.Fatalf("unknown kind: %v", got)
	}
	// Planted-bug control: without the deny rule the same event must not deny.
	if (&GeminiAdapter{}).Bridge().Decide(ev).Deny {
		t.Fatal("control denied; the deny check cannot discriminate")
	}
}
