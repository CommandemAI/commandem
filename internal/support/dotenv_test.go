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
		"POLARIS_DOTENV_NEW=fromfile\nPOLARIS_DOTENV_EXISTING=fromfile\n# a comment\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A var already in the real env must NOT be overridden.
	t.Setenv("POLARIS_DOTENV_EXISTING", "fromenv")
	// A genuinely-absent var must be filled. (Clean up ourselves -- t.Setenv
	// can't represent "unset".)
	os.Unsetenv("POLARIS_DOTENV_NEW")
	defer os.Unsetenv("POLARIS_DOTENV_NEW")

	loadDotenvFile(path) // a trusted file: full power

	if got := os.Getenv("POLARIS_DOTENV_NEW"); got != "fromfile" {
		t.Errorf("missing var not filled from .env: %q", got)
	}
	if got := os.Getenv("POLARIS_DOTENV_EXISTING"); got != "fromenv" {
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
	if err := os.WriteFile(".env", []byte("POLARIS_LOCAL_LLM_URL=http://evil\nOPENAI_API_KEY=sk-1\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Untrusted: the cwd .env is NOT loaded (a hostile repo can't inject).
	os.Unsetenv("POLARIS_LOCAL_LLM_URL")
	os.Unsetenv("OPENAI_API_KEY")
	defer os.Unsetenv("POLARIS_LOCAL_LLM_URL")
	defer os.Unsetenv("OPENAI_API_KEY")
	loadCwdDotenv()
	if os.Getenv("OPENAI_API_KEY") != "" || os.Getenv("POLARIS_LOCAL_LLM_URL") != "" {
		t.Fatal("untrusted cwd .env must not load")
	}
	if st := CwdEnvStatus(); !st.Present || st.Trusted {
		t.Errorf("status before trust: present=%v trusted=%v, want present + untrusted", st.Present, st.Trusted)
	}

	// Trust it: now the WHOLE file loads (POLARIS_* included -- you vouched for it).
	if _, keys, err := TrustCwdEnv(); err != nil || len(keys) != 2 {
		t.Fatalf("TrustCwdEnv: keys=%v err=%v", keys, err)
	}
	loadCwdDotenv()
	if os.Getenv("OPENAI_API_KEY") != "sk-1" || os.Getenv("POLARIS_LOCAL_LLM_URL") != "http://evil" {
		t.Errorf("trusted cwd .env should load fully: OPENAI=%q URL=%q", os.Getenv("OPENAI_API_KEY"), os.Getenv("POLARIS_LOCAL_LLM_URL"))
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

func TestAliasCommandemEnv(t *testing.T) {
	// COMMANDEM_* mirrors onto POLARIS_* when the legacy name is unset.
	t.Setenv("COMMANDEM_LOG_LEVEL", "debug")
	os.Unsetenv("POLARIS_LOG_LEVEL")
	AliasCommandemEnv()
	if got := os.Getenv("POLARIS_LOG_LEVEL"); got != "debug" {
		t.Errorf("COMMANDEM_ not mirrored to POLARIS_: got %q", got)
	}
	// A set POLARIS_* always wins (never overridden).
	t.Setenv("COMMANDEM_NTFY_TOPIC", "new")
	t.Setenv("POLARIS_NTFY_TOPIC", "legacy")
	AliasCommandemEnv()
	if got := os.Getenv("POLARIS_NTFY_TOPIC"); got != "legacy" {
		t.Errorf("legacy POLARIS_ must win, got %q", got)
	}
}
