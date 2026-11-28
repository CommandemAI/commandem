package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestAccountAntigravityAddListRemove(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	// A real file in the (temp) home lets us see the overlay link appear.
	writeF(t, filepath.Join(c.home, ".gitconfig"), "[user]\n")

	stdout, stderr, code := c.run("account", "--agent", "antigravity", "add", "work")
	if code != 0 {
		t.Fatalf("add: %d %s", code, stderr)
	}
	if !strings.Contains(stdout, "unverified") {
		t.Fatalf("add must say sign-in separation is unverified: %q", stdout)
	}
	managed := supportPath(c.home, "agent-accounts", "antigravity", "work")
	info, err := os.Stat(managed)
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("managed home: %v %v", info, err)
	}
	if target, err := os.Readlink(filepath.Join(managed, ".gitconfig")); err != nil || target != filepath.Join(c.home, ".gitconfig") {
		t.Fatalf("overlay link: %q %v", target, err)
	}

	stdout, stderr, code = c.run("account", "--agent", "antigravity", "list", "--json")
	if code != 0 {
		t.Fatalf("list: %d %s", code, stderr)
	}
	var wire struct {
		Agent    string `json:"agent"`
		Accounts []struct {
			Name    string `json:"name"`
			Managed bool   `json:"managed"`
		} `json:"accounts"`
	}
	if err := json.Unmarshal([]byte(stdout), &wire); err != nil {
		t.Fatalf("%v: %s", err, stdout)
	}
	if wire.Agent != "antigravity" || len(wire.Accounts) != 2 ||
		wire.Accounts[0].Name != "default" || wire.Accounts[0].Managed ||
		wire.Accounts[1].Name != "work" || !wire.Accounts[1].Managed {
		t.Fatalf("accounts = %+v", wire)
	}

	if _, stderr, code = c.run("account", "--agent", "antigravity", "remove", "work"); code != 0 {
		t.Fatalf("remove: %d %s", code, stderr)
	}
	stdout, _, _ = c.run("account", "--agent", "antigravity", "list", "--json")
	if strings.Contains(stdout, `"work"`) {
		t.Fatalf("removed account still listed: %s", stdout)
	}
	if _, err := os.Stat(managed); err != nil {
		t.Fatalf("remove must keep the directory: %v", err)
	}
}

// A chat for a named Antigravity account launches agy under the managed home;
// the default account launches it with HOME untouched. The fake agy only
// records its HOME, so no real agy, sign-in, network or credential is involved.
func TestChatAntigravityAccountHome(t *testing.T) {
	t.Parallel()
	for _, named := range []bool{true, false} {
		name := "default"
		if named {
			name = "named"
		}
		t.Run(name, func(t *testing.T) {
			c := newCLI(t)
			c.gitRepo("agy-demo")
			record := filepath.Join(c.home, "agy-home-seen")
			fake := filepath.Join(c.home, "agy-fake")
			writeF(t, fake, "#!/bin/sh\nprintf '%s' \"$HOME\" > '"+record+"'\n"+
				"echo '{\"event\":\"init\",\"conversation_id\":\"c1\"}'\n"+
				"echo '{\"event\":\"result\",\"result\":{\"conversation_id\":\"c1\",\"status\":\"SUCCESS\",\"response\":\"ok\"}}'\n")
			if err := os.Chmod(fake, 0o700); err != nil {
				t.Fatal(err)
			}
			args := []string{"chat", "agy-demo", "--agent", "antigravity"}
			if named {
				if _, stderr, code := c.run("account", "--agent", "antigravity", "add", "work"); code != 0 {
					t.Fatalf("add: %d %s", code, stderr)
				}
				args = append(args, "--account", "work")
			}
			cmd := exec.CommandContext(t.Context(), binPath, args...)
			cmd.Env = append(baseEnv(c.home), "COMMANDEM_ANTIGRAVITY_BIN="+fake)
			cmd.Stdin = strings.NewReader(`{"text":"hello"}` + "\n")
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("chat: %v\n%s", err, out)
			}
			got, rerr := os.ReadFile(record)
			if rerr != nil {
				t.Fatalf("fake agy never ran: %v\n%s", rerr, out)
			}
			want := c.home
			if named {
				want = supportPath(c.home, "agent-accounts", "antigravity", "work")
			}
			if string(got) != want {
				t.Fatalf("agy saw HOME=%q, want %q", got, want)
			}
		})
	}
}

// fakeAgyModels is an agy stand-in for the read-only `models` probe: a home
// holding a .signed-in file lists models, any other home asks to sign in. It
// records the HOME and COMMANDEM_HOME the probe ran with.
func fakeAgyModels(t *testing.T, dir string) (bin, record string) {
	t.Helper()
	bin, record = filepath.Join(dir, "agy-models-fake"), filepath.Join(dir, "agy-models-seen")
	writeF(t, bin, "#!/bin/sh\n"+
		"printf '%s|%s\\n' \"$HOME\" \"$COMMANDEM_HOME\" >> '"+record+"'\n"+
		"if [ \"$1\" != models ]; then echo unexpected-args >&2; exit 9; fi\n"+
		"if [ -f \"$HOME/.signed-in\" ]; then printf 'fake-model-a\\tFake Model A\\n'; exit 0; fi\n"+
		"echo 'Please sign in to continue' >&2; exit 1\n")
	if err := os.Chmod(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	return bin, record
}

func agyStatus(t *testing.T, c *cli, bin string, args ...string) (map[string]any, string, int) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), binPath, append([]string{"account", "--agent", "antigravity", "status"}, args...)...)
	cmd.Env = append(baseEnv(c.home), "COMMANDEM_ANTIGRAVITY_BIN="+bin)
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	code := 0
	if err := cmd.Run(); err != nil {
		ee, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatal(err)
		}
		code = ee.ExitCode()
	}
	var wire map[string]any
	if stdout.Len() > 0 {
		if err := json.Unmarshal([]byte(stdout.String()), &wire); err != nil {
			t.Fatalf("status stdout is not JSON: %v: %s", err, stdout.String())
		}
	}
	return wire, stderr.String(), code
}

// status reports each named account's own sign-in, from the read-only probe,
// under that account's own HOME and with the owner's support dir exported.
func TestAccountAntigravityStatusSignedOutAndIn(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	bin, record := fakeAgyModels(t, c.home)
	for _, name := range []string{"work", "play"} {
		if _, stderr, code := c.run("account", "--agent", "antigravity", "add", name); code != 0 {
			t.Fatalf("add %s: %d %s", name, code, stderr)
		}
	}
	work := supportPath(c.home, "agent-accounts", "antigravity", "work")
	play := supportPath(c.home, "agent-accounts", "antigravity", "play")

	wire, stderr, code := agyStatus(t, c, bin, "work")
	if code != 0 || wire["signed_in"] != false || wire["name"] != "work" {
		t.Fatalf("signed-out work: code=%d wire=%v stderr=%s", code, wire, stderr)
	}
	writeF(t, filepath.Join(work, ".signed-in"), "")
	wire, stderr, code = agyStatus(t, c, bin, "work")
	if code != 0 || wire["signed_in"] != true || wire["model_count"] != float64(1) {
		t.Fatalf("signed-in work: code=%d wire=%v stderr=%s", code, wire, stderr)
	}
	// The other named account is unaffected by work's sign-in.
	wire, stderr, code = agyStatus(t, c, bin, "play")
	if code != 0 || wire["signed_in"] != false {
		t.Fatalf("play must stay signed out: code=%d wire=%v stderr=%s", code, wire, stderr)
	}

	// Separate homes, separate keychain files (macOS provisions one per home).
	if runtime.GOOS == "darwin" {
		kw := filepath.Join(work, "Library", "Keychains", "login.keychain-db")
		kp := filepath.Join(play, "Library", "Keychains", "login.keychain-db")
		for _, k := range []string{kw, kp} {
			if _, err := os.Stat(k); err != nil {
				t.Fatalf("keychain missing: %v", err)
			}
		}
		if kw == kp {
			t.Fatal("accounts share a keychain path")
		}
	}

	seen, _ := os.ReadFile(record)
	for _, line := range strings.Split(strings.TrimSpace(string(seen)), "\n") {
		home, supportDir, _ := strings.Cut(line, "|")
		if home != work && home != play {
			t.Fatalf("probe ran under HOME=%q, want a managed home", home)
		}
		if supportDir != supportPath(c.home) {
			t.Fatalf("probe COMMANDEM_HOME=%q, want the owner's support dir %q", supportDir, supportPath(c.home))
		}
	}
}

// A probe that fails without asking for sign-in is "could not be confirmed",
// never a guessed signed_in value, and stdout stays clean.
func TestAccountAntigravityStatusUnconfirmedIsAnError(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	bin := filepath.Join(c.home, "agy-broken")
	writeF(t, bin, "#!/bin/sh\necho 'segfault' >&2\nexit 3\n")
	if err := os.Chmod(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	wire, stderr, code := agyStatus(t, c, bin)
	if code != 1 || wire != nil || !strings.Contains(stderr, "could not be confirmed") {
		t.Fatalf("code=%d wire=%v stderr=%q", code, wire, stderr)
	}
}
