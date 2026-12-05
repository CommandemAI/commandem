package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The real binary: encrypted backup in HOME A, key export, restore into a
// fresh HOME B whose key store is empty, using only the exported key. The key
// store is the file-backed test seam, never the login Keychain.
func TestBackupEncryptExportKeyRecoveryRealBinary(t *testing.T) {
	bin := buildBackupKeystoreBinary(t)
	a, b := newCLI(t), newCLI(t)
	ksA, ksB := filepath.Join(a.home, "ks"), filepath.Join(b.home, "ks")
	envA := []string{"COMMANDEM_BACKUP_KEYSTORE_DIR=" + ksA}
	envB := []string{"COMMANDEM_BACKUP_KEYSTORE_DIR=" + ksB}

	want := `{"e2e":"backup"}`
	statePath := supportPath(a.home, "e2e-state.json")
	if err := os.MkdirAll(filepath.Dir(statePath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(statePath, []byte(want), 0o600); err != nil {
		t.Fatal(err)
	}
	sess := filepath.Join(a.home, ".claude", "projects", "x")
	_ = os.MkdirAll(sess, 0o755)
	_ = os.WriteFile(filepath.Join(sess, "y.jsonl"), []byte("{}"), 0o600)
	_ = os.WriteFile(filepath.Join(sess, ".credentials.json"), []byte("SECRET"), 0o600)

	out := filepath.Join(a.home, "b.tar.gz.enc")
	so, se, code := a.runEnvBinary(bin, envA, "backup", "--encrypt", "--claude-sessions", "--output", out)
	if code != 0 {
		t.Fatalf("backup --encrypt exit %d: %s %s", code, so, se)
	}
	raw, _ := os.ReadFile(out)
	if len(raw) < 2 || (raw[0] == 0x1f && raw[1] == 0x8b) || strings.Contains(string(raw), "SECRET") {
		t.Fatal("encrypted archive looks like plain gzip")
	}

	// Export is refused in an unattended run, allowed otherwise.
	if _, _, c := a.runEnvBinary(bin, append([]string{"COMMANDEM_AGENT_RUN=1"}, envA...), "backup", "key", "export", "--yes"); c == 0 {
		t.Fatal("key export must be refused inside COMMANDEM_AGENT_RUN")
	}
	exported, _, c := a.runEnvBinary(bin, envA, "backup", "key", "export", "--yes")
	if c != 0 || !strings.Contains(exported, ":") {
		t.Fatalf("key export exit %d out %q", c, exported)
	}
	keyFile := filepath.Join(b.home, "key.txt")
	_ = os.WriteFile(keyFile, []byte(exported), 0o600)

	// Fresh HOME B, empty key store: no key means refusal; wrong key refuses.
	if _, _, c := b.runEnvBinary(bin, envB, "backup", "--restore", out, "--yes"); c == 0 {
		t.Fatal("restore without a key must fail")
	}
	bad := filepath.Join(b.home, "bad.txt")
	_ = os.WriteFile(bad, []byte(strings.Repeat("ab", 32)), 0o600)
	if _, _, c := b.runEnvBinary(bin, envB, "backup", "--restore", out, "--yes", "--key-file", bad); c == 0 {
		t.Fatal("restore with a wrong key must fail")
	}
	if so, se, c := b.runEnvBinary(bin, envB, "backup", "--restore", out, "--yes", "--encrypt", "--restore-claude-sessions", "--key-file", keyFile); c != 0 {
		t.Fatalf("restore with exported key exit %d: %s %s", c, so, se)
	}
	if got, err := os.ReadFile(supportPath(b.home, "e2e-state.json")); err != nil || string(got) != want {
		t.Fatalf("state not restored byte-identical: %q %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(b.home, ".claude", "projects", "x", "y.jsonl")); err != nil {
		t.Fatal("claude session not restored")
	}
	if _, err := os.Stat(filepath.Join(b.home, ".claude", "projects", "x", ".credentials.json")); err == nil {
		t.Fatal("credentials file must never be archived")
	}
}

// buildBackupKeystoreBinary is a test-only CLI whose backup_keystore_seam.go
// (replaced by a build overlay) serves a file-backed key store from
// COMMANDEM_BACKUP_KEYSTORE_DIR. The stock binary never does.
func buildBackupKeystoreBinary(t *testing.T) string {
	t.Helper()
	bin, err := buildCLIFixtureOverlay("backup-keystore-"+strings.ReplaceAll(t.Name(), "/", "-"), "cmd/commandem/backup_keystore_seam.go", func(src string) (string, error) {
		if !strings.Contains(src, "func testBackupKeyStore() backupKeyStore {") {
			return "", fmt.Errorf("backup_keystore_seam.go no longer holds the seam")
		}
		return `package main

import "os"

func testBackupKeyStore() backupKeyStore {
	if d := os.Getenv("COMMANDEM_BACKUP_KEYSTORE_DIR"); d != "" {
		return fileBackupKeyStore{dir: d}
	}
	return nil
}
`, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return bin
}

// The shipped binary must ignore COMMANDEM_BACKUP_KEYSTORE_DIR: the key goes
// to the Keychain path (a fake `security` on PATH records the call, so the real
// login Keychain is never touched) and no key file is written.
func TestBackupStockBinaryIgnoresKeystoreEnvAndUsesKeychain(t *testing.T) {
	c := newCLI(t)
	fakeBin := filepath.Join(c.home, "fakebin")
	_ = os.MkdirAll(fakeBin, 0o755)
	log := filepath.Join(c.home, "security.log")
	script := "#!/bin/sh\necho \"$1\" >> '" + log + "'\ncat >/dev/null\n[ \"$1\" = find-generic-password ] && exit 44\nexit 0\n"
	if err := os.WriteFile(filepath.Join(fakeBin, "security"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	ks := filepath.Join(c.home, "ks")
	if err := os.MkdirAll(supportPath(c.home), 0o700); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(c.home, "b.tar.gz.enc")
	so, se, code := c.runEnv([]string{
		"PATH=" + fakeBin + ":" + os.Getenv("PATH"),
		"COMMANDEM_BACKUP_KEYSTORE_DIR=" + ks,
	}, "backup", "--encrypt", "--output", out)
	if code != 0 {
		t.Fatalf("backup exit %d: %s %s", code, so, se)
	}
	if _, err := os.Stat(ks); err == nil {
		t.Fatal("stock binary honored COMMANDEM_BACKUP_KEYSTORE_DIR and wrote a key file")
	}
	got, _ := os.ReadFile(log)
	if !strings.Contains(string(got), "find-generic-password") || !strings.Contains(string(got), "-i") {
		t.Fatalf("stock binary did not use the Keychain path; security calls: %q", got)
	}
}
