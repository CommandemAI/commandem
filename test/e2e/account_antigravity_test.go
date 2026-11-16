package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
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
