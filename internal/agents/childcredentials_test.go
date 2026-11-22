package agents

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/credentialroute"
)

func TestChildCredentialLaunchEnvironment(t *testing.T) {
	const value = "synthetic-child-credential"
	root := t.TempDir()
	store := credentialroute.Store{
		Root: filepath.Join(t.TempDir(), "routes"),
		Read: func(context.Context, string) (string, error) { return value, nil },
		ReadPresence: func(context.Context, string) (string, error) {
			t.Error("unattended launch tried to request presence")
			return "", nil
		},
		Unattended: func() bool { return false },
	}
	for _, route := range []struct{ name, presence string }{
		{"fixture", credentialroute.PresenceNone},
		{"protected", credentialroute.PresenceNeeded},
	} {
		if err := store.AddRoute(route.name, "keychain:item", route.presence); err != nil {
			t.Fatal(err)
		}
		if err := store.GrantWith(route.name, credentialroute.GrantSpec{
			Project: "fixture", Root: root, Agents: []string{"claude"},
		}, true); err != nil {
			t.Fatal(err)
		}
	}
	for _, test := range []struct {
		name, agent, route, reason, output string
		unattended                         bool
	}{
		{"granted", "claude", "fixture", "", value, false},
		{"wrong engine", "codex", "fixture", "agent_not_granted", "", false},
		{"unattended presence", "claude", "protected", "presence_required_unattended", "", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			cmd := exec.CommandContext(t.Context(), "/bin/sh", "-c", `printf '%s' "$FIXTURE_TOKEN"`)
			cmd.Env = []string{"FIXTURE_TOKEN=ambient", "UNRELATED=kept"}
			req := credentialroute.ChildRequest{
				Project: "fixture", Root: root, Agent: test.agent, RunID: "fixture-run",
				Specs:      []credentialroute.ChildEnvSpec{{Name: test.route, Env: "FIXTURE_TOKEN"}},
				Unattended: test.unattended,
			}
			if got := resolveChildCredentialEnv(t.Context(), cmd, store, req); got != test.reason {
				t.Fatalf("child credential reason = %q, want %q", got, test.reason)
			}
			if strings.Contains(strings.Join(cmd.Args, " "), value) {
				t.Fatal("credential value in argv")
			}
			out, err := cmd.Output()
			if err != nil || string(out) != test.output {
				t.Fatalf("unexpected private child pipe result, error = %v", err)
			}
		})
	}
	receipts, err := store.Audit(time.Time{})
	if err != nil || len(receipts) != 3 {
		t.Fatalf("audit count = %d, error = %v", len(receipts), err)
	}
	evidence, err := json.Marshal(receipts)
	if err != nil || strings.Contains(string(evidence), value) {
		t.Fatal("credential value in the audit")
	}
}

func TestChildCredentialBindingUsesLaunchIdentity(t *testing.T) {
	const value = "synthetic-launch-credential"
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	bin, root := t.TempDir(), t.TempDir()
	t.Setenv("PATH", bin)
	t.Setenv("FIXTURE_TOKEN", "ambient")
	if err := os.WriteFile(filepath.Join(bin, "bw"), []byte("#!/bin/sh\nprintf '%s' '"+value+"'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	store := credentialroute.Default()
	if err := store.AddRoute("fixture", "bitwarden:12345678-1234-1234-1234-123456789abc", credentialroute.PresenceNone); err != nil {
		t.Fatal(err)
	}
	if err := store.GrantWith("fixture", credentialroute.GrantSpec{
		Project: "fixture", Root: root, Agents: []string{"acp:example"},
	}, true); err != nil {
		t.Fatal(err)
	}
	var reasons []string
	ctx := WithChildCredentials(WithRunID(t.Context(), "fixture-run"), "fixture", root,
		[]credentialroute.ChildEnvSpec{{Name: "fixture", Env: "FIXTURE_TOKEN"}},
		false, func(reason string) { reasons = append(reasons, reason) })
	for _, tc := range []struct {
		agent, want string
	}{
		{"acp:example", value},
		{"acp:other", ""},
	} {
		cmd := exec.CommandContext(ctx, "/bin/sh", "-c", `printf '%s' "$FIXTURE_TOKEN"`)
		prepareProviderChild(ctx, cmd, tc.agent, false)
		out, err := cmd.Output()
		if err != nil || string(out) != tc.want {
			t.Fatalf("%s: unexpected private child pipe result, error = %v", tc.agent, err)
		}
	}
	if len(reasons) != 1 || reasons[0] != "agent_not_granted" {
		t.Fatalf("unexpected reason codes: %q", reasons)
	}
	if os.Getenv("FIXTURE_TOKEN") != "ambient" {
		t.Fatal("launch changed parent environment")
	}
	receipts, err := store.Audit(time.Time{})
	if err != nil || len(receipts) != 2 {
		t.Fatalf("audit count = %d, error = %v", len(receipts), err)
	}
	for _, entry := range receipts {
		if entry.RunID != "fixture-run" {
			t.Fatalf("unbound audit entry for %s", entry.Agent)
		}
	}
}

func TestProviderChildFindsRunningCommandemDirectory(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(exe)
	for _, path := range []string{"/usr/bin:/bin", "/usr/bin:" + dir + ":/bin"} {
		child := exec.Command("/bin/sh", "-c", `printf '%s' "$PATH"`)
		child.Env = []string{"PATH=" + path}
		prepareProviderChild(t.Context(), child, "acp:copilot", false)
		out, err := child.Output()
		want := dir + ":" + path
		if slices.Contains(filepath.SplitList(path), dir) {
			want = path
		}
		if err != nil || string(out) != want {
			t.Errorf("child PATH = %q, %v; want %q", out, err, want)
		}
	}
}
