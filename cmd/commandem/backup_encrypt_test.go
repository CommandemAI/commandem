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
	offs := frameOffsets(raw, len(h.raw))
	try("trunc.tar.gz.enc", raw[:offs[len(offs)-1]])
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
	if code := restoreBackupWithOptions(out, t.TempDir(), restoreOptions{SkipConfirm: true, Home: home2, RestoreClaudeSessions: true}); code != 0 {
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

// frameOffsets returns the start offset of each frame after a header of hdrLen.
func frameOffsets(raw []byte, hdrLen int) []int {
	var offs []int
	for off := hdrLen; off < len(raw); {
		offs = append(offs, off)
		off += 5 + 12 + int(uint32(raw[off+1])<<24|uint32(raw[off+2])<<16|uint32(raw[off+3])<<8|uint32(raw[off+4]))
	}
	return offs
}

// A frame from another archive made with the SAME key must not authenticate.
func TestEncryptedFrameSplicedFromOtherArchiveRefused(t *testing.T) {
	src := seedSupport(t)
	ks := fileBackupKeyStore{dir: t.TempDir()}
	a, _ := os.ReadFile(encryptedBackup(t, src, ks))
	b, _ := os.ReadFile(encryptedBackup(t, src, ks))
	ha, _ := readBackupHeader(bytes.NewReader(a))
	hb, _ := readBackupHeader(bytes.NewReader(b))
	if ha.ArchiveID == hb.ArchiveID {
		t.Fatal("two archives share an archive id")
	}
	oa, ob := frameOffsets(a, len(ha.raw)), frameOffsets(b, len(hb.raw))
	if len(oa) < 3 || len(ob) < 3 {
		t.Fatalf("need several frames, got %d and %d", len(oa), len(ob))
	}
	// Frame 1 is a full, non-final frame in both: same length, swap it in.
	spliced := append([]byte(nil), a...)
	copy(spliced[oa[1]:oa[2]], b[ob[1]:ob[2]])
	id, key, _ := loadOrCreateBackupKey(ks)
	_ = id
	h, _ := readBackupHeader(bytes.NewReader(spliced))
	r, err := newChunkReader(bytes.NewReader(spliced[len(h.raw):]), h, key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(io.Discard, r); err != errBackupAuth {
		t.Fatalf("spliced frame must fail authentication, got %v", err)
	}
	// Control: the untouched archive reads cleanly.
	h2, _ := readBackupHeader(bytes.NewReader(a))
	r2, _ := newChunkReader(bytes.NewReader(a[len(h2.raw):]), h2, key)
	if _, err := io.Copy(io.Discard, r2); err != nil {
		t.Fatalf("control archive failed: %v", err)
	}
}

func plainTar(t *testing.T, entries ...tar.Header) string {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	for _, h := range entries {
		body := []byte("PWNED")
		if h.Typeflag == tar.TypeReg {
			h.Size = int64(len(body))
			if h.Mode == 0 {
				h.Mode = 0o644
			}
		}
		if err := tw.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			_, _ = tw.Write(body)
		}
	}
	tw.Close()
	gw.Close()
	p := filepath.Join(t.TempDir(), "x.tar.gz")
	if err := os.WriteFile(p, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRestoreRefusesSymlinkEntryAndWriteThroughIt(t *testing.T) {
	outside := t.TempDir()
	arc := plainTar(t,
		tar.Header{Name: "link", Typeflag: tar.TypeSymlink, Linkname: outside},
		tar.Header{Name: "link/pwn.txt", Typeflag: tar.TypeReg},
	)
	dst := t.TempDir()
	if code := restoreBackupWithOptions(arc, dst, restoreOptions{SkipConfirm: true, Home: t.TempDir()}); code == 0 {
		t.Fatal("an archive with a symlink entry must be refused")
	}
	if ents, _ := os.ReadDir(outside); len(ents) != 0 {
		t.Fatal("wrote outside the restore target")
	}
	if ents, _ := os.ReadDir(dst); len(ents) != 0 {
		t.Fatal("a refused archive still wrote into the target")
	}
}

func TestRestoreRefusesWritingThroughExistingSymlink(t *testing.T) {
	outside := t.TempDir()
	dst := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dst, "projects")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "target.txt"), filepath.Join(dst, "leaf.txt")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"projects/alpha.toml", "leaf.txt"} {
		arc := plainTar(t, tar.Header{Name: name, Typeflag: tar.TypeReg})
		if code := restoreBackupWithOptions(arc, dst, restoreOptions{SkipConfirm: true, Home: t.TempDir()}); code == 0 {
			t.Fatalf("restore through existing symlink %s must be refused", name)
		}
	}
	if ents, _ := os.ReadDir(outside); len(ents) != 0 {
		t.Fatalf("wrote outside the restore target: %v", ents)
	}
}

func TestRestoreClaudeSessionsNeedsOwnFlag(t *testing.T) {
	home := t.TempDir()
	proj := filepath.Join(home, ".claude", "projects", "x")
	_ = os.MkdirAll(proj, 0o755)
	_ = os.WriteFile(filepath.Join(proj, "y.jsonl"), []byte("{}"), 0o600)
	out := filepath.Join(t.TempDir(), "b.tar.gz")
	if code := createBackupWithOptions(out, seedSupport(t), backupOptions{ClaudeSessions: true, Home: home}); code != 0 {
		t.Fatal("backup")
	}
	home2 := t.TempDir()
	if code := restoreBackupWithOptions(out, t.TempDir(), restoreOptions{SkipConfirm: true, Home: home2}); code != 0 {
		t.Fatal("restore without flag")
	}
	if _, err := os.Stat(filepath.Join(home2, ".claude")); err == nil {
		t.Fatal("sessions restored without --restore-claude-sessions")
	}
	if code := restoreBackupWithOptions(out, t.TempDir(), restoreOptions{SkipConfirm: true, Home: home2, RestoreClaudeSessions: true}); code != 0 {
		t.Fatal("restore with flag")
	}
	sameTree(t, home, home2, ".claude/projects/x/y.jsonl")
}

func TestFailedBackupLeavesExistingArchiveAndNoPartialFile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permission-based failure needs a non-root user")
	}
	src := seedSupport(t)
	bad := filepath.Join(src, "zz-unreadable.bin")
	_ = os.WriteFile(bad, []byte("x"), 0o644)
	if err := os.Chmod(bad, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(bad, 0o644) })
	dir := t.TempDir()
	out := filepath.Join(dir, "commandem-backup-x.tar.gz")
	if err := os.WriteFile(out, []byte("OLD BACKUP"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := createBackupWithOptions(out, src, backupOptions{Home: t.TempDir()}); code == 0 {
		t.Fatal("backup should have failed on the unreadable file")
	}
	if b, _ := os.ReadFile(out); string(b) != "OLD BACKUP" {
		t.Fatalf("existing backup was modified: %q", b)
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 1 {
		t.Fatalf("partial or temp file left behind: %v", ents)
	}
}

// A parent directory swapped for a symlink to the outside AFTER the checks
// and BEFORE the write must not let anything land outside the target.
func TestRestoreSymlinkSwapBetweenCheckAndWriteStaysConfined(t *testing.T) {
	outside := t.TempDir()
	dst := t.TempDir()
	arc := plainTar(t,
		tar.Header{Name: "projects/", Typeflag: tar.TypeDir, Mode: 0o755},
		tar.Header{Name: "projects/alpha.toml", Typeflag: tar.TypeReg},
	)
	swapped := false
	restoreRaceHook = func(target string) {
		if swapped || !strings.HasSuffix(target, "alpha.toml") {
			return
		}
		swapped = true
		dir := filepath.Dir(target)
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, dir); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { restoreRaceHook = nil })
	code := restoreBackupWithOptions(arc, dst, restoreOptions{SkipConfirm: true, Home: t.TempDir()})
	if !swapped {
		t.Fatal("the race hook never fired")
	}
	if ents, _ := os.ReadDir(outside); len(ents) != 0 {
		t.Fatalf("a file landed outside the restore target: %v", ents)
	}
	if code == 0 {
		t.Fatal("restore should refuse once a parent became a symlink")
	}
}

func TestRestoreRootMustNotBeASymlink(t *testing.T) {
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "support")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	arc := plainTar(t, tar.Header{Name: "state.json", Typeflag: tar.TypeReg})
	if code := restoreBackupWithOptions(arc, link, restoreOptions{SkipConfirm: true, Home: t.TempDir()}); code == 0 {
		t.Fatal("a symlinked restore root must be refused")
	}
	if ents, _ := os.ReadDir(real); len(ents) != 0 {
		t.Fatal("wrote through a symlinked restore root")
	}
}
