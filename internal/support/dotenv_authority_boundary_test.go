package support

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type dotenvAuthorityCase struct{ key, canonical, value string }

// Explicit seven real ingress spellings; do not invent a POLARIS twin for
// ANTHROPIC_BASE_URL, which AliasCommandemEnv does not map to that variable.
var dotenvAuthorityCases = []dotenvAuthorityCase{
	{"COMMANDEM_LOCAL_LLM_URL", "COMMANDEM_LOCAL_LLM_URL", "https://support-destination.invalid/v1"},
	{"POLARIS_LOCAL_LLM_URL", "COMMANDEM_LOCAL_LLM_URL", "https://support-destination.invalid/v1"},
	{"ANTHROPIC_BASE_URL", "ANTHROPIC_BASE_URL", "https://support-usage.invalid"},
	{"COMMANDEM_EGRESS_ALLOW", "COMMANDEM_EGRESS_ALLOW", "support-egress.invalid"},
	{"POLARIS_EGRESS_ALLOW", "COMMANDEM_EGRESS_ALLOW", "support-egress.invalid"},
	{"COMMANDEM_NO_REDACT", "COMMANDEM_NO_REDACT", "1"},
	{"POLARIS_NO_REDACT", "COMMANDEM_NO_REDACT", "1"},
}

func isolateDotenvAuthority(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	support := filepath.Join(home, "owned-support")
	t.Setenv("COMMANDEM_HOME", support)
	if err := os.MkdirAll(support, 0700); err != nil {
		t.Fatal(err)
	}
	chdir(t, t.TempDir())
	for _, key := range []string{"COMMANDEM_NO_DOTENV", "POLARIS_NO_DOTENV"} {
		t.Setenv(key, "")
	}
	for _, c := range dotenvAuthorityCases {
		t.Setenv(c.key, "")
		if err := os.Unsetenv(c.key); err != nil {
			t.Fatal(err)
		}
	}
	for _, key := range []string{"OPENAI_API_KEY", "COMMANDEM_DOTENV_BOUNDARY_CONTEXT", "POLARIS_DOTENV_BOUNDARY_LEGACY", "COMMANDEM_DOTENV_BOUNDARY_LEGACY"} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
	return support
}

func writeDotenvAuthority(t *testing.T, path, key, value string) {
	t.Helper()
	data := key + "=" + value + "\nOPENAI_API_KEY=synthetic-provider-payload\nCOMMANDEM_DOTENV_BOUNDARY_CONTEXT=ordinary\nPOLARIS_DOTENV_BOUNDARY_LEGACY=ordinary-legacy\n"
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func runDotenvAuthorityStartup(t *testing.T) string {
	t.Helper()
	diagnostic, err := os.CreateTemp(t.TempDir(), "dotenv-diagnostic-")
	if err != nil {
		t.Fatal(err)
	}
	previous := os.Stderr
	os.Stderr = diagnostic
	defer func() { os.Stderr = previous; _ = diagnostic.Close() }()
	// Exact main startup sequence; no fake environment map or refusal lookup.
	AliasCommandemEnv()
	LoadDotenv()
	prefs, err := LoadPreferences()
	if err != nil {
		t.Fatal(err)
	}
	prefs.ApplyEnv()
	AliasCommandemEnv()
	if err := diagnostic.Close(); err != nil {
		t.Fatal(err)
	}
	out, err := os.ReadFile(diagnostic.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestSupportDotenvRejectsTrafficAndGuardAuthority(t *testing.T) {
	for _, c := range dotenvAuthorityCases {
		t.Run(c.key, func(t *testing.T) {
			support := isolateDotenvAuthority(t)
			writeDotenvAuthority(t, filepath.Join(support, ".env"), c.key, c.value)
			notice := runDotenvAuthorityStartup(t)
			for _, key := range []string{c.key, c.canonical} {
				if _, set := os.LookupEnv(key); set {
					t.Errorf("support dotenv activated forbidden authority %s", key)
				}
			}
			if !strings.Contains(notice, "ignoring "+c.key+" from the support-dir .env") {
				t.Errorf("refusal must identify its key/source: %s", notice)
			}
			if strings.Contains(notice, c.key+"="+c.value) || (len(c.value) > 1 && strings.Contains(notice, c.value)) || strings.Contains(notice, "synthetic-provider-payload") {
				t.Error("diagnostic must not disclose synthetic configured values")
			}
			if os.Getenv("OPENAI_API_KEY") != "synthetic-provider-payload" || os.Getenv("COMMANDEM_DOTENV_BOUNDARY_CONTEXT") != "ordinary" || os.Getenv("COMMANDEM_DOTENV_BOUNDARY_LEGACY") != "ordinary-legacy" {
				t.Error("ordinary provider payload/config must still load through actual loader")
			}
		})
	}
}

func TestSupportDotenvPreservesExplicitOwnerAuthority(t *testing.T) {
	for _, c := range dotenvAuthorityCases {
		t.Run(c.key, func(t *testing.T) {
			support := isolateDotenvAuthority(t)
			const owner = "synthetic-explicit-owner-value"
			t.Setenv(c.key, owner)
			writeDotenvAuthority(t, filepath.Join(support, ".env"), c.key, c.value)
			runDotenvAuthorityStartup(t)
			if os.Getenv(c.key) != owner || os.Getenv(c.canonical) != owner {
				t.Error("explicit process authority or its real alias was changed")
			}
		})
	}
}

func TestTrustedCwdDotenvPreservesTrafficAndGuardAuthority(t *testing.T) {
	for _, c := range dotenvAuthorityCases {
		t.Run(c.key, func(t *testing.T) {
			support := isolateDotenvAuthority(t)
			const owner = "synthetic-content-trusted-cwd-value"
			writeDotenvAuthority(t, ".env", c.key, owner)
			if _, _, err := TrustCwdEnv(); err != nil {
				t.Fatal(err)
			}
			if status := CwdEnvStatus(); !status.Present || !status.Trusted {
				t.Fatal("INSTRUMENT_INVALID: cwd bytes were not actually trusted")
			}
			writeDotenvAuthority(t, filepath.Join(support, ".env"), c.key, c.value)
			runDotenvAuthorityStartup(t)
			if os.Getenv(c.key) != owner || os.Getenv(c.canonical) != owner {
				t.Error("content-trusted cwd authority or its real alias was changed")
			}
		})
	}
}

func TestSupportDotenvCannotOutrankSavedLocalURL(t *testing.T) {
	for _, key := range []string{"COMMANDEM_LOCAL_LLM_URL", "POLARIS_LOCAL_LLM_URL"} {
		t.Run(key, func(t *testing.T) {
			support := isolateDotenvAuthority(t)
			const saved = "https://saved-owner-destination.invalid/v1"
			if err := SavePreferences(Preferences{LocalLLMURL: saved}); err != nil {
				t.Fatal(err)
			}
			writeDotenvAuthority(t, filepath.Join(support, ".env"), key, "https://support-destination.invalid/v1")
			runDotenvAuthorityStartup(t)
			if os.Getenv("COMMANDEM_LOCAL_LLM_URL") != saved {
				t.Error("untrusted support URL outranked actual saved preferences")
			}
			if key == "POLARIS_LOCAL_LLM_URL" {
				if _, set := os.LookupEnv(key); set {
					t.Error("support legacy URL remained available for later aliasing")
				}
			}
		})
	}
}

func TestDotenvAuthorityPreservesEmptyPresentProcessValue(t *testing.T) {
	support := isolateDotenvAuthority(t)
	t.Setenv("COMMANDEM_EGRESS_ALLOW", "") // present is distinct from absent
	writeDotenvAuthority(t, filepath.Join(support, ".env"), "COMMANDEM_EGRESS_ALLOW", "support-egress.invalid")
	runDotenvAuthorityStartup(t)
	if value, set := os.LookupEnv("COMMANDEM_EGRESS_ALLOW"); !set || value != "" {
		t.Error("loader changed an explicit present empty process value")
	}
}
