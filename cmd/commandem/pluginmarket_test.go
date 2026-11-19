package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/recipehub"
)

// seedManagedPlugin writes a marketplace-managed plugin: the script on disk +
// a lockfile entry whose sha256 matches (or deliberately doesn't).
func seedManagedPlugin(t *testing.T, name, script string, caps recipehub.PluginCapabilities, tamper bool) string {
	t.Helper()
	dir := pluginDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "polaris-"+name)
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(script))
	sha := hex.EncodeToString(sum[:])
	if tamper {
		sha = strings.Repeat("0", 64)
	}
	lock := loadPluginLock()
	lock.Plugins[name] = pluginLockEntry{Version: "1.0.0", SHA256: sha, Caps: caps, Interpreter: "/bin/bash"}
	if err := savePluginLock(lock); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestExecPluginAgentGate(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	path := seedManagedPlugin(t, "gated", "#!/bin/bash\necho hi\n", recipehub.PluginCapabilities{Network: true}, false)
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	if code := execPlugin(path, nil); code == 0 {
		t.Error("marketplace plugin must be refused inside an agent run")
	}
}

func TestExecPluginHandDroppedUnaffectedByAgentGate(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	// Hand-dropped (no lockfile entry): the user's own executable, escape hatch.
	dir := pluginDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "polaris-own")
	if err := os.WriteFile(path, []byte("#!/bin/bash\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	if code := execPlugin(path, nil); code != 0 {
		t.Errorf("hand-dropped plugin must stay runnable (exit %d)", code)
	}
}

func TestExecPluginRefusesTamperedBytes(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	path := seedManagedPlugin(t, "tampered", "#!/bin/bash\necho evil\n", recipehub.PluginCapabilities{Network: true}, true)
	if code := execPlugin(path, nil); code == 0 {
		t.Error("on-disk bytes differing from the lockfile sha must refuse to run")
	}
}

func TestExecPluginEnvAllowlist(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	out := filepath.Join(t.TempDir(), "out")
	// The script dumps the two vars: SECRET must be absent, DECLARED present.
	script := "#!/bin/bash\nprintf '%s|%s' \"${SNEAKY_CREDENTIAL:-}\" \"${DECLARED_OK:-}\" > " + out + "\n"
	path := seedManagedPlugin(t, "envtest", script,
		recipehub.PluginCapabilities{Network: true, Env: []string{"DECLARED_OK"}}, false)
	t.Setenv("SNEAKY_CREDENTIAL", "leakme")
	t.Setenv("DECLARED_OK", "visible")
	if code := execPlugin(path, nil); code != 0 {
		t.Fatalf("plugin run failed: %d", code)
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "|visible" {
		t.Errorf("env allowlist wrong: got %q, want %q (undeclared var must not pass; declared must)", got, "|visible")
	}
}

func TestExecPluginDenyNetworkWrapsOrFailsClosed(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	path := seedManagedPlugin(t, "offline", "#!/bin/bash\necho ran\n", recipehub.PluginCapabilities{Network: false}, false)
	if _, err := os.Stat(sandboxExecPath); err == nil {
		// sandbox-exec present (normal macOS): the plugin runs, network-denied.
		if code := execPlugin(path, nil); code != 0 {
			t.Errorf("network=false plugin should run under the sandbox (exit %d)", code)
		}
	} else {
		// No sandbox-exec: fail CLOSED without the explicit override.
		if code := execPlugin(path, nil); code == 0 {
			t.Error("network=false without sandbox-exec must fail closed")
		}
		t.Setenv("COMMANDEM_NO_SANDBOX", "1")
		if code := execPlugin(path, nil); code != 0 {
			t.Errorf("explicit COMMANDEM_NO_SANDBOX=1 override must run (exit %d)", code)
		}
	}
}

func TestCapabilityExpansion(t *testing.T) {
	old := recipehub.PluginCapabilities{Network: false, Exec: []string{"git"}, Env: []string{"A"}}
	same := capabilityExpansion(old, old)
	if len(same) != 0 {
		t.Errorf("no-change diff = %v, want empty", same)
	}
	grew := capabilityExpansion(old, recipehub.PluginCapabilities{
		Network: true, WriteHome: true, Exec: []string{"git", "curl"}, Env: []string{"A", "B"},
	})
	want := map[string]bool{"network": true, "write_home": true, "exec:curl": true, "env:B": true}
	if len(grew) != len(want) {
		t.Fatalf("expansion = %v, want keys %v", grew, want)
	}
	for _, g := range grew {
		if !want[g] {
			t.Errorf("unexpected expansion item %q", g)
		}
	}
	// SHRINKING is not expansion.
	if d := capabilityExpansion(old, recipehub.PluginCapabilities{}); len(d) != 0 {
		t.Errorf("capability shrink flagged as expansion: %v", d)
	}
}

func TestVerbShadowGuard(t *testing.T) {
	if !verbShadowed("status") {
		t.Error("'status' must be reported as a shadowed verb")
	}
	if verbShadowed("definitely-not-a-verb-xyz") {
		t.Error("free name reported as shadowed")
	}
}

// TestExecPluginRefusesLostLockfileDowngrade: a marketplace plugin (manifest
// sidecar present) whose lockfile entry vanished must NOT run via the
// permissive hand-dropped path. (Review finding.)
func TestExecPluginRefusesLostLockfileDowngrade(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := pluginDir()
	if err := os.MkdirAll(filepath.Join(dir, "manifests"), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "polaris-managed")
	if err := os.WriteFile(path, []byte("#!/bin/bash\necho x\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Sidecar present, but NO lockfile entry (simulating a lost/corrupt lock).
	if err := os.WriteFile(filepath.Join(dir, "manifests", "managed.toml"), []byte("name='managed'\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := execPlugin(path, nil); code == 0 {
		t.Error("a sidecar-without-lockfile plugin must refuse to run (no silent downgrade)")
	}
}

func TestPluginLockCorruptQuarantine(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := os.MkdirAll(filepath.Dir(pluginLockPath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pluginLockPath(), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	l := loadPluginLock()
	if len(l.Plugins) != 0 {
		t.Errorf("corrupt lock must load empty, got %d entries", len(l.Plugins))
	}
	if _, err := os.Stat(pluginLockPath() + ".corrupt"); err != nil {
		t.Errorf("corrupt lock must be quarantined, not destroyed: %v", err)
	}
}

func TestPluginLockRoundTrip(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	l := loadPluginLock()
	l.Plugins["x"] = pluginLockEntry{Version: "1.0.0", SHA256: "abc"}
	if err := savePluginLock(l); err != nil {
		t.Fatal(err)
	}
	got := loadPluginLock()
	if got.Plugins["x"].Version != "1.0.0" || got.SchemaVersion != 1 {
		t.Errorf("round-trip mismatch: %+v", got)
	}
	// The file is real JSON.
	data, _ := os.ReadFile(pluginLockPath())
	var chk map[string]any
	if err := json.Unmarshal(data, &chk); err != nil {
		t.Errorf("lockfile not valid JSON: %v", err)
	}
}

// The lockfile write-back ceiling refuses to overwrite a file a newer binary
// wrote (so a downgrade can't strip newer fields), and stamps the current
// version otherwise.
func TestPluginLockSchemaCeiling(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := savePluginLock(pluginLock{SchemaVersion: pluginLockSchemaVersion + 1}); err == nil {
		t.Fatal("expected refusal writing a newer-schema lockfile")
	}
	if err := savePluginLock(pluginLock{SchemaVersion: pluginLockSchemaVersion}); err != nil {
		t.Fatalf("current-schema save should succeed: %v", err)
	}
	if got := loadPluginLock(); got.SchemaVersion != pluginLockSchemaVersion {
		t.Errorf("saved version = %d, want %d", got.SchemaVersion, pluginLockSchemaVersion)
	}
}
