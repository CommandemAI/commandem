package health

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

func TestProjectChecksWarnWhenCheckoutBinaryShadowsInstalledCLI(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX PATH and executable fixture")
	}
	root := t.TempDir()
	checkout := filepath.Join(root, "checkout")
	installed := filepath.Join(root, "installed")
	for _, dir := range []string{checkout, installed} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "commandem"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(checkout, "go.mod"), []byte("module github.com/CommandemAI/commandem\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	pathSep := string(os.PathListSeparator)
	for _, c := range []struct {
		name, path string
		want       Status
	}{
		{"checkout first", checkout + pathSep + installed, StatusFail},
		{"installed first", installed + pathSep + checkout, StatusPass},
		{"relative PATH from checkout", "." + pathSep + filepath.Join("..", "installed"), StatusFail},
		{"empty entry means checkout", pathSep + installed, StatusFail},
		{"no later executable", checkout, StatusSkip},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("PATH", c.path)
			assertCheckoutShadowStatus(t, checkout, c.want)
		})
	}
}

func assertCheckoutShadowStatus(t *testing.T, checkout string, want Status) {
	t.Helper()
	report := RunProjectChecks(registry.ProjectConfig{Name: "fixture", WorkingDir: checkout})
	for _, result := range report.Checks {
		if result.Name == "checkout_binary_shadow" {
			if result.Status != want {
				t.Fatalf("check status = %s, want %s (%s)", result.Status, want, result.Message)
			}
			return
		}
	}
	t.Fatal("checkout_binary_shadow check missing")
}

func TestCheckoutBinaryShadowIgnoresLinkToOutsideCandidate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX PATH and symlink fixture")
	}
	checkout, installed := t.TempDir(), t.TempDir()
	outside := filepath.Join(installed, "commandem")
	if err := os.WriteFile(outside, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(checkout, "commandem")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(checkout, "go.mod"), []byte("module github.com/CommandemAI/commandem\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", checkout+string(os.PathListSeparator)+installed)
	assertCheckoutShadowStatus(t, checkout, StatusPass)
}
