package e2e

import (
	"encoding/json"
	"github.com/CommandemAI/commandem/internal/screenlock"
	"github.com/CommandemAI/commandem/internal/testleak"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/CommandemAI/commandem/internal/termhistory"
	"strings"
	"testing"
)

func TestCommandsWriteRefusedForAgents(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("app")
	for _, env := range []string{"COMMANDEM_AGENT_RUN=1", "COMMANDEM_PLUGIN=1"} {
		for _, flags := range [][]string{nil, {"--to-project", "--apply"}} {
			args := append([]string{"terminal", "commands", "app", "--add", "status"}, flags...)
			out, stderr, code := c.runEnv([]string{env}, append(args, "--", "git status")...)
			if code != 1 || out != "" || !strings.Contains(stderr, "owner action") {
				t.Fatalf("write guard: %d %q %q", code, out, stderr)
			}
		}
	}
}

func TestRepoScriptsArePasteOnly(t *testing.T) {
	c := newCLI(t)
	repo := c.gitRepo("app")
	path := filepath.Join(repo, "commandem.toml")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"terminal", "commands", "app", "--add", "status", "--to-project"}
	preview, stderr, code := c.runDetached(nil, append(append([]string{}, args...), "--", "git status")...)
	if code != 0 || !strings.Contains(preview, "[[script]]") {
		t.Fatalf("preview: %d %q %q", code, preview, stderr)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Fatal("preview wrote the manifest")
	}
	out, stderr, code := c.runDetached(nil, append(append([]string{}, args...), "--apply", "--", "git status")...)
	if code != 0 || out != preview {
		t.Fatalf("apply: %d %q %q", code, out, stderr)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before)+preview {
		t.Fatal("apply changed bytes outside the preview")
	}
	out, stderr, code = c.run("terminal", "commands", "app", "--json")
	var listing struct {
		Commands []struct{ Command, Source string } `json:"terminal_commands"`
	}
	decodeErr := json.Unmarshal([]byte(out), &listing)
	if code != 0 || decodeErr != nil || len(listing.Commands) != 1 || listing.Commands[0].Source != "repo" || listing.Commands[0].Command != "git status" {
		t.Fatalf("repo list: %d %q %q", code, out, stderr)
	}
	token := "ghp_" + "012345678901234567890123456789012345"
	out, stderr, code = c.runDetached(nil, "terminal", "commands", "app", "--add", "secret", "--to-project", "--apply", "--", "echo "+token)
	if code != 1 || out != "" || !strings.Contains(stderr, "contain a secret") || strings.Contains(stderr, token) {
		t.Fatal("secret-like command was not refused without disclosure")
	}
	if after, _ := os.ReadFile(path); string(after) != string(before)+preview {
		t.Fatal("secret refusal changed the manifest")
	}
	out, stderr, code = c.run("terminal", "check", "app", "--source", "repo", "--", "git status")
	if code != 0 || !strings.HasPrefix(out, "paste") {
		t.Fatalf("repo verdict: %d %q %q", code, out, stderr)
	}
}

func TestTerminalCommandsSeparatePrivateAndRepoListings(t *testing.T) {
	c := newCLI(t)
	repo := c.gitRepo("app")
	writeF(t, filepath.Join(repo, "commandem.toml"), "name = \"app\"\n[[script]]\nname = \"Repo fixture\"\ncommand = \"git status\"\n")
	const personal = "Owner fixture"
	if _, stderr, code := c.runDetached(nil, "terminal", "commands", "app", "--add", personal, "--", "git diff"); code != 0 {
		t.Fatalf("seed owner command: %d %s", code, stderr)
	}
	for _, tc := range []struct {
		env          []string
		wantPersonal bool
	}{
		{nil, true},
		{[]string{"COMMANDEM_AGENT_RUN=1"}, false},
		{[]string{"COMMANDEM_PLUGIN=1"}, false},
	} {
		out, stderr, code := c.runDetached(tc.env, "terminal", "commands", "app", "--json")
		if code != 0 || !strings.Contains(out, "Repo fixture") || strings.Contains(out, personal) != tc.wantPersonal {
			t.Errorf("listing scope for %v: exit=%d, personal present=%t, stderr=%q", tc.env, code, strings.Contains(out, personal), stderr)
		}
	}
}

func TestSaveToProjectRefusesCredentialShapes(t *testing.T) {
	c := newCLI(t)
	repo := c.gitRepo("app")
	path := filepath.Join(repo, "commandem.toml")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ reason, command string }{
		{"URL password", "git clone https://fixture:placeholder@example.invalid/demo"},
		{"curl credentials", "curl -u fixture:placeholder https://example.invalid"},
		{"mysql password", "mysql -pplaceholder"},
		{"possible AWS secret", "echo 'aBcDeFgHiJkLmNoPqRsTuVwXyZ0123456789ABCD'"},
		{"encoded credential", "echo 'Zml4dHVyZT1wbGFjZWhvbGRlcgodaGVsbG89d29ybGQK'"},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			for _, flags := range [][]string{nil, {"--apply"}} {
				args := append([]string{"terminal", "commands", "app", "--add", tc.reason, "--to-project"}, flags...)
				out, stderr, code := c.runDetached(nil, append(args, "--", tc.command)...)
				if code != 1 || out != "" || !strings.Contains(stderr, tc.reason) || strings.Contains(stderr, tc.command) {
					t.Errorf("expected named refusal for %v: exit %d", flags, code)
				}
			}
		})
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Fatal("refused command changed the manifest")
	}
}

func TestSaveSkipsIncognitoStrictAndConfidential(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS screen holders")
	}
	for _, kind := range []string{"incognito", "strict", "confidential", "restricted", "off", "expiry", "stale claim", "unattached"} {
		t.Run(kind, func(t *testing.T) {
			screenlock.Hold(t)
			c := newCLI(t)
			testleak.Guard(t, c.home)
			t.Cleanup(func() { testleak.Reap(c.home) })
			repo := c.gitRepo("app")
			t.Cleanup(func() { c.runDetached(nil, "open", "--shell-session", "close-all") })
			history := termhistory.Store{Root: supportPath(c.home, "terminal-scrollback")}
			now := time.Now()
			if kind == "expiry" {
				now = now.Add(-15 * 24 * time.Hour)
			}
			if err := history.Save("app", repo, "synthetic scrollback", now); err != nil {
				t.Fatal(err)
			}
			snapshots, err := filepath.Glob(filepath.Join(history.Root, "*", "tab-*.txt"))
			if err != nil || len(snapshots) != 1 {
				t.Fatalf("seeded snapshot missing: %v", err)
			}
			path := snapshots[0]
			var unaffected string
			args := []string{"open", "--shell-session", "close-all"}
			switch kind {
			case "off":
				args = []string{"open", "--shell-session", "purge-scrollback"}
			case "incognito", "strict":
				unaffected = c.gitRepo("other")
				if err := history.Save("other", unaffected, "standard project fixture", now); err != nil {
					t.Fatal(err)
				}
				args = append(args, "--save-scrollback", "--skip-project", "app")
			case "confidential", "restricted":
				writeF(t, filepath.Join(repo, "commandem.toml"), "name = \"app\"\n\n[privacy]\nclassification = \""+kind+"\"\n")
				args = []string{"open", "--shell-session", "create", "app"}
			case "stale claim":
				path = filepath.Join(filepath.Dir(path), "restore-legacy.claim")
				if err := os.Rename(snapshots[0], path); err != nil {
					t.Fatal(err)
				}
				stale := now.Add(-time.Hour)
				if err := os.Chtimes(path, stale, stale); err != nil {
					t.Fatal(err)
				}
			case "unattached":
				out, stderr, code := c.runDetached(nil, "open", "--shell-session", "create", "app", "--restore", "--json")
				var holder struct{ ID string }
				if code != 0 || json.Unmarshal([]byte(out), &holder) != nil || holder.ID == "" {
					t.Fatalf("create: %d %s", code, stderr)
				}
				staged, _ := filepath.Glob(filepath.Join(filepath.Dir(path), "restore-*"))
				if len(staged) != 1 {
					t.Fatalf("expected one staged copy: %d", len(staged))
				}
				path = staged[0]
				args = []string{"open", "--shell-session", "close", "app", "--session-id", holder.ID}
			}
			if _, stderr, code := c.runDetached(nil, args...); code != 0 {
				t.Errorf("history lifecycle: %d %s", code, stderr)
			}
			if _, err := os.Lstat(path); !os.IsNotExist(err) {
				t.Errorf("private artifact remains: %v", err)
			}
			if kind == "unattached" {
				if _, err := os.Stat(snapshots[0]); err != nil {
					t.Errorf("closed unattached holder consumed the snapshot: %v", err)
				}
			}
			if unaffected != "" {
				if _, content, _, err := history.Peek("other", unaffected, time.Now()); err != nil || content != "standard project fixture" {
					t.Fatalf("quit purged the unrelated standard project: %v", err)
				}
			}
		})
	}
}
