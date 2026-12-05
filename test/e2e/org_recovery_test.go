package e2e

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/serverteam/serverteamtest"
)

var recoveryCodeShape = regexp.MustCompile(`[A-Z2-7]{4}(-[A-Z2-7]{4}){7,}`)

// requireNoCode fails when text holds anything shaped like a recovery code.
func requireNoCode(t *testing.T, what, text string) {
	t.Helper()
	if m := recoveryCodeShape.FindString(text); m != "" {
		t.Fatalf("%s revealed a recovery code: %q", what, text)
	}
}

// requireNoOrg fails when the Mac holds any organization.
func requireNoOrg(t *testing.T, c *cli) {
	t.Helper()
	out, _, _ := orgRun(t, c, nil, "", "ls", "--json")
	if strings.Contains(out, "acme") {
		t.Fatalf("an organization was created: %s", out)
	}
}

// codeLeaks lists every file under root whose bytes contain code.
func codeLeaks(t *testing.T, root, code string) []string {
	t.Helper()
	var hits []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if b, err := os.ReadFile(p); err == nil && strings.Contains(string(b), code) {
			hits = append(hits, p)
		}
		return nil
	})
	return hits
}

// TestOrgCreateRecoveryFileHandoff: --recovery-file writes the code to a new
// 0600 file and nowhere else; an existing file or a loose directory is refused
// before the organization is created; --json documents where the code goes.
func TestOrgCreateRecoveryFileHandoff(t *testing.T) {
	srv := serverteamtest.New(t, "owner@example.com")
	orgTestBinary = buildOrgTestBinary(t, srv.CAPEM)
	defer func() { orgTestBinary = "" }()
	c := newCLI(t)
	safe := t.TempDir()
	if err := os.Chmod(safe, 0o700); err != nil {
		t.Fatal(err)
	}
	args := func(extra ...string) []string {
		return append([]string{"create", "acme", "--server", srv.URL, "--email", "owner@example.com"}, extra...)
	}

	// An existing file is refused, and nothing was created.
	taken := filepath.Join(safe, "taken.txt")
	if err := os.WriteFile(taken, []byte("keep me"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, errs, code := orgRun(t, c, nil, "", args("--recovery-file", taken)...); code == 0 || !strings.Contains(errs, "already exists") {
		t.Fatalf("an existing file must be refused (exit %d): %s", code, errs)
	}
	if b, _ := os.ReadFile(taken); string(b) != "keep me" {
		t.Fatalf("the existing file was modified: %q", b)
	}

	// A group- or world-writable parent is refused.
	loose := t.TempDir()
	if err := os.Chmod(loose, 0o777); err != nil {
		t.Fatal(err)
	}
	if _, errs, code := orgRun(t, c, nil, "", args("--recovery-file", filepath.Join(loose, "code.txt"))...); code == 0 || !strings.Contains(errs, "writable") {
		t.Fatalf("a world-writable directory must be refused (exit %d): %s", code, errs)
	}
	if out, _, _ := orgRun(t, c, nil, "", "ls", "--json"); strings.Contains(out, "acme") {
		t.Fatalf("a refused destination must not create the organization: %s", out)
	}

	// The happy path: the file is 0600 and holds the code; stdout does not.
	path := filepath.Join(safe, "recovery.txt")
	out, errs, code := orgRun(t, c, nil, "", args("--recovery-file", path)...)
	if code != 0 {
		t.Fatalf("create --recovery-file exited %d: %s", code, errs)
	}
	st, err := os.Stat(path)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("recovery file: %v mode %v", err, st)
	}
	raw, _ := os.ReadFile(path)
	recovery := strings.TrimSpace(string(raw))
	if recovery == "" {
		t.Fatal("recovery file is empty")
	}
	if strings.Contains(out+errs, recovery) {
		t.Fatalf("the code reached the terminal despite --recovery-file:\n%s%s", out, errs)
	}
	if !strings.Contains(out, path) || !strings.Contains(out, "password manager") {
		t.Fatalf("stdout should name the file and say how to store it: %s", out)
	}
	if hits := codeLeaks(t, c.home, recovery); len(hits) != 0 {
		t.Fatalf("the code reached logs or receipts under HOME: %v", hits)
	}

	// --json with a file: the file path, never the code.
	c2 := newCLI(t)
	path2 := filepath.Join(safe, "recovery2.txt")
	jout, _, code := orgRun(t, c2, nil, "", "create", "beta", "--server", srv.URL, "--email", "owner@example.com", "--recovery-file", path2, "--json")
	if code != 0 {
		t.Fatalf("create --json --recovery-file exited %d", code)
	}
	m := orgJSONOut(t, jout)
	if _, ok := m["recovery_code"]; ok {
		t.Fatalf("--json with --recovery-file must omit recovery_code: %s", jout)
	}
	var gotPath string
	if err := json.Unmarshal(m["recovery_file"], &gotPath); err != nil || gotPath != path2 {
		t.Fatalf("recovery_file: %v %s", err, m["recovery_file"])
	}
	raw2, _ := os.ReadFile(path2)
	if strings.Contains(jout, strings.TrimSpace(string(raw2))) {
		t.Fatal("the code leaked into --json output")
	}

	// --json with explicit consent: the documented one-time stdout print.
	c3 := newCLI(t)
	jout3, _, code := orgRun(t, c3, nil, "", "create", "gamma", "--server", srv.URL, "--email", "owner@example.com", "--show-recovery-code", "--json")
	if code != 0 {
		t.Fatalf("create --show-recovery-code --json exited %d", code)
	}
	var code3 string
	if err := json.Unmarshal(orgJSONOut(t, jout3)["recovery_code"], &code3); err != nil || code3 == "" {
		t.Fatalf("--json with consent must print recovery_code once: %v", err)
	}
	if hits := codeLeaks(t, c3.home, code3); len(hits) != 0 {
		t.Fatalf("the code reached files under HOME: %v", hits)
	}
}

// TestOrgCreateRefusesWithoutAHandoff: with no --recovery-file and no consent
// (including --json and a pipe), create refuses before making anything and
// reveals no code. A failed file handoff never falls back to the terminal.
func TestOrgCreateRefusesWithoutAHandoff(t *testing.T) {
	srv := serverteamtest.New(t, "owner@example.com")
	orgTestBinary = buildOrgTestBinary(t, srv.CAPEM)
	defer func() { orgTestBinary = "" }()
	base := []string{"create", "acme", "--server", srv.URL, "--email", "owner@example.com"}
	run := func(c *cli, extra ...string) {
		t.Helper()
		out, errs, code := orgRun(t, c, nil, "", append(append([]string{}, base...), extra...)...)
		if code == 0 {
			t.Fatalf("create %v must fail; stdout %s", extra, out)
		}
		requireNoCode(t, "stdout of create "+strings.Join(extra, " "), out)
		requireNoCode(t, "stderr of create "+strings.Join(extra, " "), errs)
		requireNoOrg(t, c)
	}
	c := newCLI(t)
	run(c)
	run(c, "--json")

	safe := t.TempDir()
	if err := os.Chmod(safe, 0o700); err != nil {
		t.Fatal(err)
	}
	taken := filepath.Join(safe, "taken.txt")
	if err := os.WriteFile(taken, []byte("keep me"), 0o600); err != nil {
		t.Fatal(err)
	}
	run(c, "--recovery-file", taken)
	run(c, "--recovery-file", taken, "--json")
	if b, _ := os.ReadFile(taken); string(b) != "keep me" {
		t.Fatalf("the existing file was modified: %q", b)
	}
	ro := filepath.Join(t.TempDir(), "ro")
	if err := os.Mkdir(ro, 0o500); err != nil {
		t.Fatal(err)
	}
	run(c, "--recovery-file", filepath.Join(ro, "code.txt"))
	loose := t.TempDir()
	if err := os.Chmod(loose, 0o777); err != nil {
		t.Fatal(err)
	}
	run(c, "--recovery-file", filepath.Join(loose, "code.txt"))
	run(c, "--recovery-file", filepath.Join(safe, "both.txt"), "--show-recovery-code")
	if _, err := os.Stat(filepath.Join(safe, "both.txt")); err == nil {
		t.Fatal("a refused create left a recovery file behind")
	}
}
