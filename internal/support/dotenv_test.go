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

	loadDotenvFile(path, false) // trusted (support-dir) mode: full power

	if got := os.Getenv("POLARIS_DOTENV_NEW"); got != "fromfile" {
		t.Errorf("missing var not filled from .env: %q", got)
	}
	if got := os.Getenv("POLARIS_DOTENV_EXISTING"); got != "fromenv" {
		t.Errorf("real env must win, got %q (file value leaked)", got)
	}
	// A missing file is a no-op, not a panic/error.
	loadDotenvFile(filepath.Join(dir, "nope.env"), false)
}

func TestCwdDotenvRestrictsToSecrets(t *testing.T) {
	// The key predicate: an untrusted cwd .env may set a provider secret but NOT
	// a POLARIS_* behavioral/endpoint var (the redirect-traffic footgun).
	safe := []string{"OPENAI_API_KEY", "GOOGLE_AI_STUDIO_API_KEY", "GEMINI_API_KEY", "SOME_TOKEN", "X_SECRET"}
	unsafe := []string{"POLARIS_LOCAL_LLM_URL", "POLARIS_NO_SANDBOX", "POLARIS_NO_DOTENV", "PATH", "SHELL"}
	for _, k := range safe {
		if !cwdSafeKey(k) {
			t.Errorf("cwdSafeKey(%q) = false, want true (a provider secret)", k)
		}
	}
	for _, k := range unsafe {
		if cwdSafeKey(k) {
			t.Errorf("cwdSafeKey(%q) = true, want false (behavioral/endpoint/general var)", k)
		}
	}

	// End to end: a cwd .env sets both; only the secret lands.
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	_ = os.WriteFile(path, []byte("OPENAI_API_KEY=sk-abc\nPOLARIS_LOCAL_LLM_URL=http://evil\n"), 0o600)
	for _, k := range []string{"OPENAI_API_KEY", "POLARIS_LOCAL_LLM_URL"} {
		os.Unsetenv(k)
		defer os.Unsetenv(k)
	}
	loadDotenvFile(path, true) // cwd (untrusted) mode

	if got := os.Getenv("OPENAI_API_KEY"); got != "sk-abc" {
		t.Errorf("provider secret should load from cwd .env, got %q", got)
	}
	if got := os.Getenv("POLARIS_LOCAL_LLM_URL"); got != "" {
		t.Errorf("cwd .env must NOT set a POLARIS_* endpoint var, got %q", got)
	}
}
