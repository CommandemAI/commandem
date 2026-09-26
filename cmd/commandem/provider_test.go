package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/provider"
)

func runProviderCommand(t *testing.T, args ...string) (string, error) {
	t.Helper()
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	original := os.Stdout
	os.Stdout = write
	root := newRootCmd()
	root.SetArgs(args)
	runErr := root.Execute()
	os.Stdout = original
	if err := write.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(read)
	if err != nil {
		t.Fatal(err)
	}
	read.Close()
	return string(data), runErr
}

func TestProviderExportImportCLI(t *testing.T) {
	sourceHome := t.TempDir()
	t.Setenv("COMMANDEM_HOME", sourceHome)
	t.Setenv("PORTABLE_CLI_KEY", "fixture-secret-value")
	p := provider.Profile{Name: "portable", Family: "openai-compatible",
		BaseURL: "https://example.invalid/v1", CredentialRef: "PORTABLE_CLI_KEY",
		DefaultModel: "small", Capabilities: provider.Capabilities{Streaming: true}}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	bundlePath := filepath.Join(t.TempDir(), "providers.json")
	if _, err := runProviderCommand(t, "provider", "export", "portable", "--output", bundlePath); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(bundlePath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "fixture-secret-value") || !strings.Contains(string(data), `"schema": "commandem.provider-profiles/v1"`) {
		t.Fatalf("unsafe or invalid bundle: %s", data)
	}
	info, err := os.Stat(bundlePath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("bundle permissions = %v", info.Mode().Perm())
	}

	t.Setenv("COMMANDEM_HOME", t.TempDir())
	out, err := runProviderCommand(t, "provider", "import", bundlePath, "--json")
	if err != nil || !strings.Contains(out, `"credential":"available"`) {
		t.Fatalf("import output = %q, %v", out, err)
	}
	got, err := provider.Get("portable")
	if err != nil || got.CredentialRef != "PORTABLE_CLI_KEY" || got.DefaultModel != "small" {
		t.Fatalf("imported = %+v, %v", got, err)
	}
}

func TestProviderAddPersistsDeclaredCapabilities(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	if _, err := runProviderCommand(t, "provider", "add", "tools-api",
		"--family", "openai-compatible", "--url", "https://example.invalid/v1",
		"--default-model", "fixture", "--streaming=true", "--tools=true", "--json"); err != nil {
		t.Fatal(err)
	}
	got, err := provider.Get("tools-api")
	if err != nil || !got.Capabilities.Streaming || !got.Capabilities.Tools {
		t.Fatalf("profile capabilities = %+v, %v", got.Capabilities, err)
	}
}
