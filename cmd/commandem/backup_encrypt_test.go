package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// seedSupport writes a small fake support dir and returns it.
func seedSupport(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"state.json":          `{"schema_version":1}`,
		"projects/alpha.toml": `name = "alpha"`,
		"notes/n.md":          "- note\n",
	}
	// Incompressible, so the archive spans several 64 KiB frames and a dropped
	// final frame still leaves earlier frames that would extract files.
	rnd := make([]byte, 300_000)
	_, _ = rand.New(rand.NewSource(7)).Read(rnd)
	files["big.bin"] = string(rnd)
	for name, body := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func tarNames(t *testing.T, plain []byte) map[string]bool {
	t.Helper()
	gr, err := gzip.NewReader(bytes.NewReader(plain))
	if err != nil {
		t.Fatalf("gzip: %v", err)
	}
	tr := tar.NewReader(gr)
	names := map[string]bool{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return names
		}
		if err != nil {
			t.Fatal(err)
		}
		names[h.Name] = true
	}
}

func sameTree(t *testing.T, a, b string, rels ...string) {
	t.Helper()
	for _, rel := range rels {
		x, err1 := os.ReadFile(filepath.Join(a, rel))
		y, err2 := os.ReadFile(filepath.Join(b, rel))
		if err1 != nil || err2 != nil || !bytes.Equal(x, y) {
			t.Fatalf("%s differs after restore (%v, %v)", rel, err1, err2)
		}
	}
}

func TestBackupDefaultNameIsCommandemNotPolaris(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	src := seedSupport(t)
	if code := createBackupWithOptions("", src, backupOptions{Home: home}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	m, _ := filepath.Glob(filepath.Join(home, "commandem-backup-*.tar.gz"))
	p, _ := filepath.Glob(filepath.Join(home, "polaris-backup-*"))
	if len(m) != 1 || len(p) != 0 {
		t.Fatalf("want one commandem-backup-*.tar.gz and no polaris-backup, got %v / %v", m, p)
	}
	if n := backupDefaultName(true, time.Now()); !strings.HasPrefix(n, "commandem-backup-") || !strings.HasSuffix(n, ".tar.gz.enc") {
		t.Fatalf("encrypted name %q", n)
	}
}

func encryptedBackup(t *testing.T, src string, ks backupKeyStore) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "b.tar.gz.enc")
	if code := createBackupWithOptions(out, src, backupOptions{Encrypt: true, KeyStore: ks, Home: t.TempDir()}); code != 0 {
		t.Fatalf("encrypted backup exit %d", code)
	}
	return out
}

func TestEncryptedBackupIsNotGzipAndRoundTrips(t *testing.T) {
	src := seedSupport(t)
	ks := fileBackupKeyStore{dir: t.TempDir()}
	out := encryptedBackup(t, src, ks)
	raw, _ := os.ReadFile(out)
	if _, err := gzip.NewReader(bytes.NewReader(raw)); err == nil {
		t.Fatal("encrypted archive must not be a readable gzip")
	}
	if bytes.Contains(raw, []byte("alpha")) || bytes.Contains(raw, []byte("schema_version")) {
		t.Fatal("plaintext leaked into the encrypted archive")
	}
	dst := t.TempDir()
	if code := restoreBackupWithOptions(out, dst, restoreOptions{SkipConfirm: true, KeyStore: ks, Home: t.TempDir()}); code != 0 {
		t.Fatalf("restore exit %d", code)
	}
	sameTree(t, src, dst, "state.json", "projects/alpha.toml", "notes/n.md", "big.bin")
}

func TestEncryptedRestoreRefusesTamperTruncateAndPlain(t *testing.T) {
	src := seedSupport(t)
	ks := fileBackupKeyStore{dir: t.TempDir()}
	out := encryptedBackup(t, src, ks)
	raw, _ := os.ReadFile(out)
	try := func(name string, data []byte) {
		t.Helper()
		p := filepath.Join(t.TempDir(), name)
		_ = os.WriteFile(p, data, 0o600)
		dst := t.TempDir()
		if code := restoreBackupWithOptions(p, dst, restoreOptions{SkipConfirm: true, KeyStore: ks, Home: t.TempDir()}); code == 0 {
			t.Fatalf("%s: restore must be refused", name)
		}
		if ents, _ := os.ReadDir(dst); len(ents) != 0 {
			t.Fatalf("%s: refused restore still wrote %d entries", name, len(ents))
		}
	}
	flipped := append([]byte(nil), raw...)
	flipped[len(flipped)/2] ^= 0x01
	try("flip.tar.gz.enc", flipped)

	// Drop the final frame: cut at the start of the last frame.
	h, _ := readBackupHeader(bytes.NewReader(raw))
	off, last := len(h.raw), -1
	for off < len(raw) {
		last = off
		off += 5 + 12 + int(uint32(raw[off+1])<<24|uint32(raw[off+2])<<16|uint32(raw[off+3])<<8|uint32(raw[off+4]))
	}
	try("trunc.tar.gz.enc", raw[:last])
	try("trunc-mid.tar.gz.enc", raw[:len(raw)-3])
	try("trailing.tar.gz.enc", append(append([]byte(nil), raw...), 0))

	// A plain gzip under an .enc name is refused.
	plain := filepath.Join(t.TempDir(), "p.tar.gz")
	if code := createBackup(plain, src); code != 0 {
		t.Fatal("plain backup")
	}
	pb, _ := os.ReadFile(plain)
	try("plain.tar.gz.enc", pb)
	// And with the require-encrypted flag, under any name.
	dst := t.TempDir()
	if code := restoreBackupWithOptions(plain, dst, restoreOptions{SkipConfirm: true, RequireEncrypted: true}); code == 0 {
		t.Fatal("RequireEncrypted must refuse a plain archive")
	}
}

func TestEncryptedRestoreWrongKeyRefused(t *testing.T) {
	src := seedSupport(t)
	out := encryptedBackup(t, src, fileBackupKeyStore{dir: t.TempDir()})
	hdr, _ := os.Open(out)
	h, _ := readBackupHeader(hdr)
	hdr.Close()
	wrong := strings.Repeat("ab", 32)
	dst := t.TempDir()
	code := restoreBackupWithOptions(out, dst, restoreOptions{SkipConfirm: true, KeyStore: fileBackupKeyStore{dir: t.TempDir()},
		KeyText: h.keyIDHex() + ":" + wrong, Home: t.TempDir()})
	if code == 0 {
		t.Fatal("wrong key must be refused")
	}
}

// The recovery path: back up in HOME A, export the key, restore in a fresh
// HOME B whose key store is empty, using only the exported key.
func TestEncryptedRecoveryWithExportedKeyOnly(t *testing.T) {
	src := seedSupport(t)
	ksA := fileBackupKeyStore{dir: t.TempDir()}
	out := encryptedBackup(t, src, ksA)

	id, _ := ksA.Current()
	key, _ := ksA.Get(id)
	_ = key
	// Capture the export text exactly as the verb prints it.
	r, w, _ := os.Pipe()
	old := os.Stdout
	os.Stdout = w
	code := backupKeyExport(true, ksA)
	w.Close()
	os.Stdout = old
	exported, _ := io.ReadAll(r)
	if code != 0 || !strings.HasPrefix(string(exported), id+":") {
		t.Fatalf("export exit %d out %q", code, exported)
	}

	dst := t.TempDir()
	empty := fileBackupKeyStore{dir: t.TempDir()}
	if c := restoreBackupWithOptions(out, dst, restoreOptions{SkipConfirm: true, KeyStore: empty}); c == 0 {
		t.Fatal("restore without any key must fail")
	}
	if c := restoreBackupWithOptions(out, dst, restoreOptions{SkipConfirm: true, KeyStore: empty, KeyText: string(exported), Home: t.TempDir()}); c != 0 {
		t.Fatalf("restore with exported key exit %d", c)
	}
	sameTree(t, src, dst, "state.json", "projects/alpha.toml", "notes/n.md", "big.bin")
}

func TestBackupKeyExportRefusedInAgentRunAndPlugin(t *testing.T) {
	ks := fileBackupKeyStore{dir: t.TempDir()}
	_, _, _ = loadOrCreateBackupKey(ks)
	for _, env := range []string{"COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN"} {
		t.Setenv(env, "1")
		if backupKeyExport(true, ks) == 0 {
			t.Fatalf("export must be refused under %s", env)
		}
		t.Setenv(env, "")
	}
}

func TestPassphraseBackupRoundTripAndWrongPassphrase(t *testing.T) {
	src := seedSupport(t)
	out := filepath.Join(t.TempDir(), "p.tar.gz.enc")
	if code := createBackupWithOptions(out, src, backupOptions{Passphrase: "correct horse", Home: t.TempDir()}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	raw, _ := os.ReadFile(out)
	h, err := readBackupHeader(bytes.NewReader(raw))
	if err != nil || h.Mode != backupModePassphrase || h.Iter < 600000 {
		t.Fatalf("header %+v err %v", h, err)
	}
	if code := restoreBackupWithOptions(out, t.TempDir(), restoreOptions{SkipConfirm: true, Passphrase: "wrong", Home: t.TempDir()}); code == 0 {
		t.Fatal("wrong passphrase must be refused")
	}
	if code := restoreBackupWithOptions(out, t.TempDir(), restoreOptions{SkipConfirm: true, Home: t.TempDir()}); code == 0 {
		t.Fatal("missing passphrase must be refused")
	}
	dst := t.TempDir()
	if code := restoreBackupWithOptions(out, dst, restoreOptions{SkipConfirm: true, Passphrase: "correct horse", Home: t.TempDir()}); code != 0 {
		t.Fatalf("restore exit %d", code)
	}
	sameTree(t, src, dst, "state.json", "big.bin")
}

func TestClaudeSessionsIncludedCredentialsExcluded(t *testing.T) {
	home := t.TempDir()
	proj := filepath.Join(home, ".claude", "projects", "x")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	must := func(p, body string) {
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	must(filepath.Join(proj, "y.jsonl"), `{"role":"user"}`)
	for _, bad := range []string{".credentials.json", "oauth_token.txt", "signing.key", "AuthKey_X.p8", "auth.json"} {
		must(filepath.Join(proj, bad), "SECRET")
	}
	src := seedSupport(t)
	// A per-account projects dir inside the support dir, with a credentials file.
	acct := filepath.Join(src, "agent-accounts", "claude", "work", "projects", "p")
	_ = os.MkdirAll(acct, 0o755)
	must(filepath.Join(acct, "z.jsonl"), "{}")
	must(filepath.Join(src, "agent-accounts", "claude", "work", ".credentials.json"), "SECRET")

	out := filepath.Join(t.TempDir(), "b.tar.gz")
	if code := createBackupWithOptions(out, src, backupOptions{ClaudeSessions: true, Home: home}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	plain, _ := os.ReadFile(out)
	names := tarNames(t, plain)
	if !names["claude-sessions/home/x/y.jsonl"] || !names["agent-accounts/claude/work/projects/p/z.jsonl"] {
		t.Fatalf("sessions missing: %v", names)
	}
	for n := range names {
		b := filepath.Base(n)
		if backupDeniedName(b) && !strings.HasSuffix(n, "/") {
			t.Fatalf("credential-like file archived: %s", n)
		}
	}
	// Without the flag, home sessions stay out.
	out2 := filepath.Join(t.TempDir(), "b2.tar.gz")
	_ = createBackupWithOptions(out2, src, backupOptions{Home: home})
	p2, _ := os.ReadFile(out2)
	if tarNames(t, p2)["claude-sessions/home/x/y.jsonl"] {
		t.Fatal("sessions included without --claude-sessions")
	}
	// Restore puts the sessions back under $HOME/.claude/projects.
	home2 := t.TempDir()
	if code := restoreBackupWithOptions(out, t.TempDir(), restoreOptions{SkipConfirm: true, Home: home2}); code != 0 {
		t.Fatal("restore")
	}
	sameTree(t, home, home2, ".claude/projects/x/y.jsonl")
}

func TestOldPolarisBackupStillRestores(t *testing.T) {
	// An archive as the old code wrote it: plain tar.gz named polaris-backup-*.
	dir := t.TempDir()
	old := filepath.Join(dir, "polaris-backup-2026-01-02.tar.gz")
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	body := []byte(`{"old":true}`)
	_ = tw.WriteHeader(&tar.Header{Name: "state.json", Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg})
	_, _ = tw.Write(body)
	tw.Close()
	gw.Close()
	if err := os.WriteFile(old, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	dst := t.TempDir()
	if code := restoreBackupWithOptions(old, dst, restoreOptions{SkipConfirm: true, Home: t.TempDir()}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if b, _ := os.ReadFile(filepath.Join(dst, "state.json")); string(b) != string(body) {
		t.Fatalf("got %q", b)
	}
}
