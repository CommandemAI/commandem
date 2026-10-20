package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The public binary traverses actual startup/Cobra/registry/store paths. It
// never starts notify/daemon; every provider override is a fail-if-called fake.
func TestOwnedRemindersPublicCLILifecycle(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	supportDir := filepath.Join(c.home, "owned-support")
	projectDir := filepath.Join(c.home, "owned-project")
	emptyBin := filepath.Join(c.home, "empty-bin")
	if err := os.Mkdir(emptyBin, 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	manifest := "name = \"OwnedFixture\"\n[[mission]]\nid = \"m-owned-fixture\"\ntitle = \"Review the fixture\"\nstatus = \"now\"\n"
	definition := "schema = \"commandem.agent\"\nversion = 1\nname = \"Reviewer\"\nslug = \"reviewer\"\nsystem = \"synthetic-owner-source-canary-must-not-be-emitted\"\n"
	settings := "# synthetic-settings-canary-must-not-be-emitted\nagent_format = \"toml\"\n"
	write(filepath.Join(projectDir, "commandem.toml"), manifest)
	write(filepath.Join(projectDir, ".commandem", "agents", "reviewer.toml"), definition)
	write(filepath.Join(supportDir, "projects", "owned-fixture.toml"), fmt.Sprintf("name = \"OwnedFixture\"\nworking_dir = %q\n", projectDir))
	settingsPath := filepath.Join(supportDir, "settings.toml")
	write(settingsPath, settings)
	marker := filepath.Join(c.home, "provider-called")
	fake := filepath.Join(c.home, "fail-if-called-provider")
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }
	write(fake, "#!/bin/sh\nprintf 'called\\n' >> "+quote(marker)+"\nexit 91\n")
	if err := os.Chmod(fake, 0o700); err != nil {
		t.Fatal(err)
	}
	env := []string{
		"COMMANDEM_HOME=" + supportDir, "POLARIS_HOME=", "USERPROFILE=" + c.home, "CFFIXED_USER_HOME=" + c.home,
		"XDG_DATA_HOME=" + filepath.Join(c.home, "xdg-data"), "XDG_CONFIG_HOME=" + filepath.Join(c.home, "xdg-config"),
		"LOCALAPPDATA=" + filepath.Join(c.home, "local-app-data"), "APPDATA=" + filepath.Join(c.home, "app-data"),
		"PATH=" + emptyBin, "COMMANDEM_NO_DOTENV=1", "POLARIS_NO_DOTENV=1", "COMMANDEM_NO_ROADMAP_AUTOSYNC=1",
		"COMMANDEM_CLAUDE_BIN=" + fake, "COMMANDEM_CODEX_BIN=" + fake, "COMMANDEM_GEMINI_BIN=" + fake,
		"CLAUDE_CONFIG_DIR=" + filepath.Join(c.home, "claude-profile"), "CODEX_HOME=" + filepath.Join(c.home, "codex-profile"), "GEMINI_CLI_HOME=" + filepath.Join(c.home, "gemini-profile"),
		"NO_COLOR=1", "COMMANDEM_COLOR=never", "COMMANDEM_HOOK_DRYRUN=1",
	}
	t.Cleanup(func() {
		if _, err := os.Stat(marker); !os.IsNotExist(err) {
			t.Errorf("provider invoked or marker unreadable: %v", err)
		}
		for path, want := range map[string]string{settingsPath: settings, filepath.Join(projectDir, "commandem.toml"): manifest, filepath.Join(projectDir, ".commandem", "agents", "reviewer.toml"): definition} {
			got, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(got, []byte(want)) {
				t.Error("unrelated fixture settings/manifest/definition changed")
			}
		}
	})
	run := func(args ...string) string {
		t.Helper()
		out, stderr, code := c.runEnv(env, args...)
		if code != 0 || stderr != "" {
			t.Fatalf("public command %q failed: code=%d stdout=%q stderr=%q", args, code, out, stderr)
		}
		for _, canary := range []string{"synthetic-owner-source-canary", "synthetic-settings-canary", "project_root"} {
			if strings.Contains(out, canary) {
				t.Fatal("public projection emitted private source/root field")
			}
		}
		return out
	}
	before := run("reminders", "--json")
	created := run("reminders", "OwnedFixture", "--add", "Review fixture expiry", "--owner", "reviewer", "--mission", "m-owned-fixture", "--at", time.Now().Add(time.Hour).UTC().Format(time.RFC3339), "--json")
	var result struct {
		Reminder struct{ ID, Owner, Mission, State string } `json:"reminder"`
		Next     string                                     `json:"next"`
	}
	if err := json.Unmarshal([]byte(created), &result); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(result.Reminder.ID, "owned:") || result.Reminder.Owner != "reviewer" || result.Reminder.Mission != "m-owned-fixture" || result.Reminder.State != "pending" || result.Next != "commandem reminders --include-owned --json" {
		t.Fatal("creation lost identity, ownership, state or discovery hint")
	}
	if after := run("reminders", "--json"); after != before {
		t.Fatal("default public JSON changed after owned creation")
	}
	var list struct {
		Reminders []struct{ ID, Owner, Mission, State string }
		Count     int
	}
	if err := json.Unmarshal([]byte(run("reminders", "--include-owned", "--json")), &list); err != nil {
		t.Fatal(err)
	}
	if list.Count != 1 || len(list.Reminders) != 1 || list.Reminders[0].ID != result.Reminder.ID || list.Reminders[0].Owner != "reviewer" || list.Reminders[0].Mission != "m-owned-fixture" || list.Reminders[0].State != "pending" {
		t.Fatal("explicit public list did not reveal the owned reminder")
	}
	run("reminders", "--disable", result.Reminder.ID)
	if err := json.Unmarshal([]byte(run("reminders", "--include-owned", "--json")), &list); err != nil {
		t.Fatal(err)
	}
	if list.Count != 1 || len(list.Reminders) != 1 || list.Reminders[0].State != "cancelled" {
		t.Fatal("cancelled public record is not discoverable")
	}
	if after := run("reminders", "--json"); after != before {
		t.Fatal("default public JSON changed after owned cancellation")
	}
}
