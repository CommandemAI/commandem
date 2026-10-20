package e2e

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/webshot"
)

// Only opt-in site QA calls this helper. A controlled fresh-profile contrast
// delivered HTTP when requesting the OSCrypt test provider while the default launch stalled.
// This does not identify the historical caller or change production browser code.
func siteBrowserChrome(t *testing.T) string {
	t.Helper()
	chrome, ok := webshot.ChromePath()
	if !ok {
		t.Fatal("opt-in browser check requires installed Chrome")
	}
	if runtime.GOOS != "darwin" {
		return chrome
	}
	chrome, err := filepath.Abs(chrome)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	wrapper := filepath.Join(dir, "chrome")
	// POSIX single quotes protect the resolved executable; "$@" preserves every
	// original argument, including empty values. exec preserves child exit status.
	quoted := "'" + strings.ReplaceAll(chrome, "'", "'\"'\"'") + "'"
	body := "#!/bin/sh\nexec " + quoted + " \"$@\" --use-mock-keychain\n"
	if err := os.WriteFile(wrapper, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CHROME", wrapper)
	return wrapper
}

func TestSiteBrowserMockKeychainLauncher(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS site QA launcher is Darwin-only")
	}
	for _, status := range []int{0, 23} {
		t.Run(fmt.Sprintf("exit-%d", status), func(t *testing.T) {
			dir := t.TempDir()
			child := filepath.Join(dir, "child ' $() ; .sh")
			// This executable records actual argv bytes through the real wrapper.
			body := fmt.Sprintf("#!/bin/sh\nprintf '%%s\\0' \"$@\"\nexit %d\n", status)
			if err := os.WriteFile(child, []byte(body), 0o700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("COMMANDEM_CHROME", child)
			t.Run("installed", func(t *testing.T) {
				wrapper := siteBrowserChrome(t)
				if os.Getenv("COMMANDEM_CHROME") != wrapper || wrapper == child {
					t.Fatal("test-scoped wrapper override not installed")
				}
				for _, name := range []string{wrapper, filepath.Dir(wrapper)} {
					info, err := os.Stat(name)
					if err != nil || info.Mode().Perm() != 0o700 {
						t.Fatalf("launcher path must be private0700: %v", err)
					}
				}
				sentinel := filepath.Join(dir, "must-not-exist")
				args := []string{"--headless=new", "space value", "single'quote", `"double"`,
					"$(touch " + sentinel + ")", "`touch " + sentinel + "`", "semi; value", "*", "$HOME", "", "line\nbreak", "--profile=a=b"}
				out, err := exec.Command(wrapper, args...).Output()
				if status == 0 {
					if err != nil {
						t.Fatalf("healthy child: %v", err)
					}
				} else {
					var exit *exec.ExitError
					if !errors.As(err, &exit) || exit.ExitCode() != status {
						t.Fatalf("child exit status not propagated: %v", err)
					}
				}
				if len(out) == 0 || out[len(out)-1] != 0 {
					t.Fatal("actual argv receiver did not finish its NUL-delimited receipt")
				}
				got := strings.Split(string(out[:len(out)-1]), "\x00")
				want := append(append([]string{}, args...), "--use-mock-keychain")
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("literal argv changed: got %q, want %q", got, want)
				}
				if _, err := os.Stat(sentinel); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("literal metacharacters executed or sentinel inspection failed")
				}
			})
			if os.Getenv("COMMANDEM_CHROME") != child {
				t.Fatal("test cleanup did not restore original Chrome override")
			}
		})
	}
}
