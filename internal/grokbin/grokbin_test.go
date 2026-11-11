package grokbin

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestExplicitOverrideNeverFallsBack(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("native Grok executable-mode and private-directory qualification is macOS-only; Windows runtime unqualified")
	}
	root := t.TempDir()
	fake := filepath.Join(root, "grok")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nexit 99\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", root)
	t.Setenv("COMMANDEM_GROK_BIN", "")
	if Path() != fake {
		t.Fatal("PATH executable not found")
	}
	for _, bad := range []string{"relative", filepath.Join(root, "missing"), root} {
		t.Setenv("COMMANDEM_GROK_BIN", bad)
		if Path() != "" {
			t.Fatal("invalid explicit path fell back")
		}
	}
	t.Setenv("COMMANDEM_GROK_BIN", fake)
	if Path() != fake {
		t.Fatal("valid explicit path refused")
	}
	// The executable exits99 if launched. Resolution performs metadata checks only.
}

func TestEnvironmentUsesOnlySelectedProviderRoot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("native Grok executable-mode and private-directory qualification is macOS-only; Windows runtime unqualified")
	}
	root := t.TempDir()
	state := filepath.Join(root, "state")
	bin := filepath.Join(root, "bin", "grok")
	if err := os.MkdirAll(filepath.Dir(bin), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin, []byte("synthetic never executed"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"XAI_API_KEY", "ANTHROPIC_API_KEY", "OPENAI_API_KEY", "GROK_CONFIG", "GROK_AUTH_PROVIDER_COMMAND", "GROK_XAI_API_BASE_URL", "HTTPS_PROXY", "OTEL_EXPORTER_OTLP_ENDPOINT", "CLAUDE_CONFIG_DIR", "CODEX_HOME", "GEMINI_CLI_HOME"} {
		t.Setenv(key, "synthetic-must-not-inherit")
	}
	env, err := EnvAt(bin, state)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		if _, ok := got[k]; ok {
			t.Fatalf("duplicate key %s", k)
		}
		got[k] = v
		if strings.Contains(v, "synthetic-must-not-inherit") {
			t.Fatal("parent environment escaped")
		}
	}
	if got["GROK_HOME"] != state || got["HOME"] != filepath.Join(state, "commandem", "home") || got["GROK_DISABLE_AUTOUPDATER"] != "1" {
		t.Fatalf("wrong owned roots/update policy")
	}
	for _, k := range []string{"HOME", "TMPDIR", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME"} {
		rel, err := filepath.Rel(state, got[k])
		if err != nil || strings.HasPrefix(rel, "..") {
			t.Fatalf("%s escapes provider root", k)
		}
	}
	for _, vendor := range []string{"CLAUDE", "CURSOR"} {
		for _, kind := range []string{"AGENTS", "HOOKS", "MCPS", "RULES", "SKILLS"} {
			if got["GROK_"+vendor+"_"+kind+"_ENABLED"] != "false" {
				t.Fatal("compatibility scanner not disabled")
			}
		}
	}
	if got["PATH"] != strings.Join([]string{filepath.Dir(bin), "/usr/bin", "/bin", "/usr/sbin", "/sbin"}, string(os.PathListSeparator)) {
		t.Fatal("unqualified inherited PATH")
	}
}

func TestStateRootRefusesMissingRelativeAndSymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("native Grok executable-mode and private-directory qualification is macOS-only; Windows runtime unqualified")
	}
	root := t.TempDir()
	bin := filepath.Join(root, "grok")
	if err := os.WriteFile(bin, []byte("synthetic never executed"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{"", "relative", string(filepath.Separator)} {
		if _, err := EnvAt(bin, state); err == nil {
			t.Fatal("unsafe root admitted")
		}
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Fatal(err)
	}
	if _, err := EnvAt(bin, link); err == nil {
		t.Fatal("symlink root admitted")
	}
}

func TestEnvironmentRejectsUnsafeExistingDirectories(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("native Grok executable-mode and private-directory qualification is macOS-only; Windows runtime unqualified")
	}
	root := t.TempDir()
	bin := filepath.Join(root, "grok")
	if err := os.WriteFile(bin, []byte("synthetic never executed"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, relative := range []string{"commandem", "commandem/home", "commandem/tmp", "commandem/home/.config", "commandem/home/.cache", "commandem/home/.local", "commandem/home/.local/share"} {
		for _, mode := range []os.FileMode{0755, 0710, 0701} {
			t.Run(relative+"-"+mode.String(), func(t *testing.T) {
				state := filepath.Join(t.TempDir(), "state")
				if _, err := EnvAt(bin, state); err != nil {
					t.Fatal(err)
				}
				bad := filepath.Join(state, filepath.FromSlash(relative))
				if err := os.Chmod(bad, mode); err != nil {
					t.Fatal(err)
				}
				if _, err := EnvAt(bin, state); err == nil {
					t.Fatal("unsafe directory admitted")
				}
				info, _ := os.Stat(bad)
				if info.Mode().Perm() != mode {
					t.Fatal("foreign directory permissions modified")
				}
			})
		}
	}
}
func TestInvalidBinaryCreatesNoState(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("native Grok executable-mode and private-directory qualification is macOS-only; Windows runtime unqualified")
	}
	root := t.TempDir()
	for _, bin := range []string{"", "relative", filepath.Join(root, "missing"), root} {
		state := filepath.Join(root, "state")
		if _, err := EnvAt(bin, state); err == nil {
			t.Fatal("invalid binary admitted")
		}
		if _, err := os.Stat(state); !os.IsNotExist(err) {
			t.Fatal("state created before binary validation")
		}
	}
}

func TestFallbackDirsOverride(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("macOS-only qualification")
	}
	root := t.TempDir()
	fake := filepath.Join(root, "grok")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nexit 99\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_GROK_BIN", "")
	t.Setenv("COMMANDEM_GROK_FALLBACK_DIRS", "")
	if Path() != "" {
		t.Fatal("empty fallback list must exclude the system install dirs")
	}
	t.Setenv("COMMANDEM_GROK_FALLBACK_DIRS", root)
	if Path() != fake {
		t.Fatal("named fallback dir not probed")
	}
}
