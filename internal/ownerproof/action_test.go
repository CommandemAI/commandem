package ownerproof

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestCanonicalGolden(t *testing.T) {
	a := Action{Type: ActionOwnerDismissed, Project: "Commandem", Run: "r-1", Runs: []string{"r-2", "r-1"}, PayloadSHA256: "ab", Title: "Dismiss 2 failed runs"}
	const want = `{"type":"owner.dismissed","project":"Commandem","mission":"","run":"r-1","check":"","commit":"","runs":["r-1","r-2"],"payload_sha256":"ab","title":"Dismiss 2 failed runs"}`
	if got := string(a.Canonical()); got != want {
		t.Fatalf("canonical drifted (every recorded proof depends on it):\n got %s\nwant %s", got, want)
	}
	const wantHash = "e3ef2e9d254a97cca8ce44c04228b9c79f573488267296b39b6eeb55bebd07d1"
	if a.Hash() != wantHash {
		t.Fatalf("hash drifted: %s", a.Hash())
	}
}

func TestCanonicalIsNFCAndOrderIndependent(t *testing.T) {
	composed := Action{Type: ActionOwnerAccepted, Title: "café"}
	decomposed := Action{Type: ActionOwnerAccepted, Title: "café"}
	if composed.Hash() != decomposed.Hash() {
		t.Fatal("NFC and NFD titles hash differently")
	}
	a := Action{Type: ActionOwnerSeen, Runs: []string{"b", "a", "c"}}
	b := Action{Type: ActionOwnerSeen, Runs: []string{"c", "a", "b"}}
	if a.Hash() != b.Hash() {
		t.Fatal("batch order changes the hash")
	}
	// Every field is covered: changing any one changes the hash.
	base := Action{Type: ActionOwnerAccepted, Project: "p", Mission: "m", Run: "r", Check: "c", Commit: "x", Runs: []string{"r"}, PayloadSHA256: "h", Title: "t"}
	variants := []Action{base, base, base, base, base, base, base, base}
	variants[0].Type = ActionCheckAccepted
	variants[1].Project = "q"
	variants[2].Mission = "n"
	variants[3].Run = "s"
	variants[4].Check = "d"
	variants[5].Commit = "y"
	variants[6].Runs = []string{"z"}
	variants[7].PayloadSHA256 = "i"
	for i, v := range variants {
		if v.Hash() == base.Hash() {
			t.Errorf("field %d is not covered by the hash", i)
		}
	}
	tt := base
	tt.Title = "u"
	if tt.Hash() == base.Hash() {
		t.Error("the title is not covered by the hash")
	}
}

func TestActionValidate(t *testing.T) {
	bad := []Action{{}, {Type: "tty.accept"}, {Type: ActionOwnerSeen, Title: "a\x00b"}, {Type: ActionOwnerSeen, Title: string([]byte{0xff, 0xfe})},
		{Type: ActionOwnerSeen, Title: strings.Repeat("x", MaxTitle+1)}}
	for i, a := range bad {
		if a.Validate() == nil {
			t.Errorf("action %d was accepted", i)
		}
	}
	if err := goodAction.Validate(); err != nil {
		t.Fatal(err)
	}
}

// The package decides nothing from the machine around it: no environment, no
// terminal, no process, no file. Shown red by adding a call (see the commit).
func TestNoEnvNoTerminalInPackage(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	banned := map[string]bool{"os": true, "os/exec": true, "os/user": true, "golang.org/x/term": true, "syscall": true,
		"net": true, "net/http": true, "path/filepath": true, "io/ioutil": true}
	scanned := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		scanned++
		fset := token.NewFileSet()
		af, err := parser.ParseFile(fset, f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range af.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			if banned[path] {
				t.Errorf("%s imports %s: this package is pure", f, path)
			}
		}
		src, _ := os.ReadFile(f)
		for _, call := range []string{"Getenv", "LookupEnv", "Environ", "IsTerminal", "isatty"} {
			if strings.Contains(string(src), call) {
				t.Errorf("%s mentions %s", f, call)
			}
		}
	}
	if scanned < 4 {
		t.Fatalf("scanned only %d files: the scan cannot see the package", scanned)
	}
}

// 20 marker variables (the ones the cap broker once trusted, and more) set and
// unset: the result of Verify never changes.
func TestEnvironmentCannotChangeResult(t *testing.T) {
	w := newWorld(t)
	tok := w.appToken(t, goodAction, nonceA)
	bad := w.appToken(t, goodAction, nonceA)
	bad.Sig = "00"
	run := func() (string, string) {
		_, e1 := Verify(tok, goodAction, w.roots, w.lookup, never, t0.Add(time.Second))
		_, e2 := Verify(bad, goodAction, w.roots, w.lookup, never, t0.Add(time.Second))
		return strconv.Quote(errString(e1)), strconv.Quote(errString(e2))
	}
	g1, g2 := run()
	markers := []string{"COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN", "COMMANDEM_OWNER", "COMMANDEM_OWNER_PROOF", "COMMANDEM_TTY",
		"COMMANDEM_ALLOW_OVERRIDE", "COMMANDEM_TOUCHID", "POLARIS_AGENT_RUN", "CLAUDECODE", "CODEX_HOME", "TERM", "SSH_TTY",
		"CI", "USER", "SUDO_USER", "COMMANDEM_HOME", "COMMANDEM_UNATTENDED", "COMMANDEM_TRUST", "COMMANDEM_NO_SANDBOX", "DISPLAY"}
	for _, m := range markers {
		for _, val := range []string{"1", "0", ""} {
			t.Setenv(m, val)
			a, b := run()
			if a != g1 || b != g2 {
				t.Fatalf("%s=%q changed the result: %s/%s vs %s/%s", m, val, a, b, g1, g2)
			}
		}
	}
	if g1 != `""` || g2 == `""` {
		t.Fatalf("baseline wrong: genuine %s, forged %s", g1, g2)
	}
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
