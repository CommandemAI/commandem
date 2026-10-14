package support

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseDotenvLine(t *testing.T) {
	cases := []struct {
		in, k, v string
		ok       bool
	}{
		{"FOO=bar", "FOO", "bar", true},
		{"export FOO=bar", "FOO", "bar", true},
		{"  SPACED = trimmed ", "SPACED", "trimmed", true},
		{`Q="a b c"`, "Q", "a b c", true},
		{`S='a b'`, "S", "a b", true},
		{"C=val # comment", "C", "val", true},
		{`H="val # kept"`, "H", "val # kept", true},
		{"A_1=x", "A_1", "x", true},
		{"# comment", "", "", false},
		{"", "", "", false},
		{"NOEQUALS", "", "", false},
		{"=noname", "", "", false},
		{"BAD-KEY=x", "", "", false},
	}
	for _, c := range cases {
		k, v, ok := parseDotenvLine(c.in)
		if ok != c.ok || k != c.k || v != c.v {
			t.Errorf("parseDotenvLine(%q) = (%q,%q,%v), want (%q,%q,%v)", c.in, k, v, ok, c.k, c.v, c.ok)
		}
	}
}

func TestLoadDotenvFileFillsMissingOnly(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	if err := os.WriteFile(path, []byte(
		"COMMANDEM_DOTENV_NEW=fromfile\nCOMMANDEM_DOTENV_EXISTING=fromfile\n# a comment\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A var already in the real env must NOT be overridden.
	t.Setenv("COMMANDEM_DOTENV_EXISTING", "fromenv")
	// A genuinely-absent var must be filled. (Clean up ourselves -- t.Setenv
	// can't represent "unset".)
	os.Unsetenv("COMMANDEM_DOTENV_NEW")
	defer os.Unsetenv("COMMANDEM_DOTENV_NEW")

	loadDotenvFile(path) // a trusted file: full power

	if got := os.Getenv("COMMANDEM_DOTENV_NEW"); got != "fromfile" {
		t.Errorf("missing var not filled from .env: %q", got)
	}
	if got := os.Getenv("COMMANDEM_DOTENV_EXISTING"); got != "fromenv" {
		t.Errorf("real env must win, got %q (file value leaked)", got)
	}
	// A missing file is a no-op, not a panic/error.
	loadDotenvFile(filepath.Join(dir, "nope.env"))
}

// TestCwdEnvTrust drives the direnv-style trust: an untrusted cwd .env does not
// load; after --allow it loads; editing it drops back to untrusted (drift).
func TestCwdEnvTrust(t *testing.T) {
	home := t.TempDir() // isolate the trust store under a temp support dir
	t.Setenv("HOME", home)
	dir := t.TempDir()
	chdir(t, dir)
	if err := os.WriteFile(".env", []byte("COMMANDEM_LOCAL_LLM_URL=http://evil\nOPENAI_API_KEY=sk-1\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Untrusted: the cwd .env is NOT loaded (a hostile repo can't inject).
	os.Unsetenv("COMMANDEM_LOCAL_LLM_URL")
	os.Unsetenv("OPENAI_API_KEY")
	defer os.Unsetenv("COMMANDEM_LOCAL_LLM_URL")
	defer os.Unsetenv("OPENAI_API_KEY")
	loadCwdDotenv()
	if os.Getenv("OPENAI_API_KEY") != "" || os.Getenv("COMMANDEM_LOCAL_LLM_URL") != "" {
		t.Fatal("untrusted cwd .env must not load")
	}
	if st := CwdEnvStatus(); !st.Present || st.Trusted {
		t.Errorf("status before trust: present=%v trusted=%v, want present + untrusted", st.Present, st.Trusted)
	}

	// Trust it: now the WHOLE file loads (COMMANDEM_* included -- you vouched for it).
	if _, keys, err := TrustCwdEnv(); err != nil || len(keys) != 2 {
		t.Fatalf("TrustCwdEnv: keys=%v err=%v", keys, err)
	}
	loadCwdDotenv()
	if os.Getenv("OPENAI_API_KEY") != "sk-1" || os.Getenv("COMMANDEM_LOCAL_LLM_URL") != "http://evil" {
		t.Errorf("trusted cwd .env should load fully: OPENAI=%q URL=%q", os.Getenv("OPENAI_API_KEY"), os.Getenv("COMMANDEM_LOCAL_LLM_URL"))
	}

	// Drift: editing the .env invalidates trust (content-pinned), so it stops
	// loading until re-allowed.
	if err := os.WriteFile(".env", []byte("OPENAI_API_KEY=sk-2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if st := CwdEnvStatus(); st.Trusted || !st.Drifted {
		t.Errorf("after edit: trusted=%v drifted=%v, want drifted", st.Trusted, st.Drifted)
	}
	os.Unsetenv("OPENAI_API_KEY")
	loadCwdDotenv()
	if os.Getenv("OPENAI_API_KEY") == "sk-2" {
		t.Error("a drifted (edited) .env must NOT auto-load until re-trusted")
	}

	// Revoke.
	if _, was, _ := RevokeCwdEnv(); !was {
		t.Error("revoke should report the dir was trusted (from the edit it was drifted, but the entry still existed)")
	}
}

func chdir(t *testing.T, dir string) {
	t.Helper()
	old, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
}

// TestStashGuardVarsRefusedFromSupportDirEnv guards the self-escalation hole
// internal/stashguard's two env vars would otherwise reopen: the support-dir
// .env is agent-writable, exactly like every other state file under it, so
// an unattended run could plant COMMANDEM_NO_STASH_GUARD=1 or
// COMMANDEM_ALLOW_STASH=1 there to silently defeat its own guard on every
// later spawn. Mirrors the existing COMMANDEM_POWER_MODE/NO_SANDBOX
// refusal the 2026-07-24 hard-floor hole fixed.
func TestStashGuardVarsRefusedFromSupportDirEnv(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	if err := os.WriteFile(path, []byte(
		"COMMANDEM_NO_STASH_GUARD=1\nCOMMANDEM_ALLOW_STASH=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	os.Unsetenv("COMMANDEM_NO_STASH_GUARD")
	os.Unsetenv("COMMANDEM_ALLOW_STASH")
	defer os.Unsetenv("COMMANDEM_NO_STASH_GUARD")
	defer os.Unsetenv("COMMANDEM_ALLOW_STASH")

	loadDotenvFileFiltered(path, escalationVars)

	if got := os.Getenv("COMMANDEM_NO_STASH_GUARD"); got != "" {
		t.Errorf("COMMANDEM_NO_STASH_GUARD leaked from the support-dir .env: %q", got)
	}
	if got := os.Getenv("COMMANDEM_ALLOW_STASH"); got != "" {
		t.Errorf("COMMANDEM_ALLOW_STASH leaked from the support-dir .env: %q", got)
	}
}

func TestAliasCommandemEnv(t *testing.T) {
	// A legacy POLARIS_* var mirrors onto its canonical COMMANDEM_* name.
	t.Setenv("POLARIS_LOG_LEVEL", "debug")
	t.Setenv("COMMANDEM_LOG_LEVEL", "") // ensure unset-equivalent for the test
	os.Unsetenv("COMMANDEM_LOG_LEVEL")
	AliasCommandemEnv()
	if got := os.Getenv("COMMANDEM_LOG_LEVEL"); got != "debug" {
		t.Errorf("legacy POLARIS_ not mirrored to COMMANDEM_: got %q", got)
	}
	// An explicit COMMANDEM_* always wins over a legacy POLARIS_*.
	t.Setenv("POLARIS_NTFY_TOPIC", "legacy")
	t.Setenv("COMMANDEM_NTFY_TOPIC", "canonical")
	AliasCommandemEnv()
	if got := os.Getenv("COMMANDEM_NTFY_TOPIC"); got != "canonical" {
		t.Errorf("explicit COMMANDEM_ must win, got %q", got)
	}
}
