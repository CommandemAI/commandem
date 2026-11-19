package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/support"
)

func TestPortableImportModeDetector(t *testing.T) {
	for _, test := range []struct {
		name string
		args []string
		want bool
	}{
		{"ordinary", []string{"import", "--json"}, false},
		{"selected", []string{"import", "--preview-portable=request.json", "--json"}, true},
		{"missing", []string{"import", "--preview-portable"}, true},
		{"blank", []string{"import", "--preview-portable="}, true},
		{"json_prefix", []string{"--json", "import", "--preview-portable=request.json"}, true},
		{"mode_prefix", []string{"--preview-portable", "request.json", "--json", "import"}, true},
		{"mode_prefix_stdin", []string{"--preview-portable", "-", "import", "--json"}, true},
		{"mode_prefix_delimiter_value", []string{"--preview-portable", "--", "--json", "import"}, true},
		{"forbidden_apply", []string{"import", "--apply", "--preview-portable=request.json", "--json"}, true},
		{"mode_before_literal", []string{"import", "--preview-portable=request.json", "--", "--apply"}, true},
		{"literal_only", []string{"import", "--", "--preview-portable=request.json"}, false},
		{"tell_text", []string{"tell", "Commandem", "--preview-portable"}, false},
		{"other_verb", []string{"status", "--preview-portable=request.json"}, false},
		{"near_spelling", []string{"import", "--preview-portable-extra=request.json"}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if portableImportPreviewRequested(test.args) != test.want {
				t.Fatal("mode detector selected the wrong startup boundary")
			}
		})
	}
}

func TestPortableImportStandaloneInvocationRefusals(t *testing.T) {
	for _, args := range [][]string{
		{"import", "--preview-portable"},
		{"import", "--preview-portable="},
		{"import", "--preview-portable=-"},
		{"import", "--preview-portable=-", "--json=false"},
		{"import", "--preview-portable=-", "--json", "--apply"},
		{"import", "--preview-portable=-", "--json", "--apply=false"},
		{"import", "--preview-portable=-", "--json", "--all-workspaces"},
		{"import", "--preview-portable=-", "--json", "--unknown"},
		{"import", "--preview-portable=-", "--json", "--", "--apply"},
		{"tell", "Commandem", "--preview-portable=-", "--json"},
	} {
		var out, diagnostic bytes.Buffer
		code := runPortableImportPreview(args, strings.NewReader("{\"private-input-canary\":1}"), &out, &diagnostic)
		if code != 2 || out.Len() != 0 || diagnostic.String() != "commandem: portable_preview invalid_invocation\n" {
			t.Fatal("invalid portable invocation fell through, read input or exposed data")
		}
	}
}

func TestPortableImportStartupCredentialControl(t *testing.T) {
	portableImportStartupCredentialControl(t, []string{"import", "--preview-portable=", "--json"})
}

func TestPortableImportPrefixStdinStartupCredentialControl(t *testing.T) {
	portableImportStartupCredentialControl(t, []string{"--preview-portable", "-", "import", "--json"})
}

func TestPortableImportDelimiterValueStartupCredentialControl(t *testing.T) {
	portableImportStartupCredentialControl(t, []string{"--preview-portable", "--", "--json", "import"})
}

func portableImportStartupCredentialControl(t *testing.T, args []string) {
	t.Helper()
	home := t.TempDir()
	root, err := filepath.EvalSymlinks(home)
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	t.Setenv("HOME", root)
	t.Setenv("COMMANDEM_HOME", root)
	t.Setenv("COMMANDEM_NO_DOTENV", "")
	t.Setenv("POLARIS_NO_DOTENV", "")
	const key = "COMMANDEM_PORTABLE_SYNTHETIC_ENV_WITNESS"
	old, present := os.LookupEnv(key)
	if err := os.Unsetenv(key); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if present {
			_ = os.Setenv(key, old)
		} else {
			_ = os.Unsetenv(key)
		}
	})
	const value = "synthetic-read-detection-value"
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte(key+"="+value+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Calibrate the instrument through the real loader using only an isolated
	// synthetic non-secret variable, then clear its observed effect.
	support.LoadDotenv()
	if actual := os.Getenv(key); actual != value {
		t.Fatal("synthetic dotenv read detector did not witness its control")
	}
	if err := os.Unsetenv(key); err != nil {
		t.Fatal(err)
	}
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer write.Close()
	oldInput := os.Stdin
	os.Stdin = read
	t.Cleanup(func() { os.Stdin = oldInput; _ = read.Close() })
	if _, err := write.Write([]byte("{\"synthetic-invalid-request\":true}")); err != nil {
		t.Fatal(err)
	}
	if err := write.Close(); err != nil {
		t.Fatal(err)
	}
	code := execute(args)
	if _, read := os.LookupEnv(key); read {
		t.Fatal("portable preview ran normal startup's credential loader")
	}
	if code != 2 {
		t.Fatal("invalid selected preview did not refuse through execute")
	}
	t.Log("delivery: real dotenv loader sets the calibrated isolated witness; exact selected-mode execute refuses without loading it; omitting early execute routing must fail")
}
