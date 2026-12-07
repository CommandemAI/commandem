package main

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/mergedriver"
	"github.com/spf13/cobra"
)

// A Mac without the Command Line Tools has only the /usr/bin/git shim, which
// prints an xcode-select note and exits 1. `commandem init` must say git is
// missing and name the installer, not surface the raw probe failure.
func TestInitExplainsMissingGit(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	old := installMergeDriver
	defer func() { installMergeDriver = old }()
	for _, diag := range []string{
		"inspect git repository /x: exit status 1: xcode-select: note: No developer tools were found, requesting install.",
		"inspect git repository /x: exit status 1: xcode-select: note: no developer tools were found at '/Applications/Xcode.app', requesting install.",
		"no trusted git binary found (checked /usr/bin, /opt/homebrew/bin, /usr/local/bin)",
	} {
		installMergeDriver = func(string, bool) (mergedriver.InstallResult, error) {
			return mergedriver.InstallResult{}, errors.New(diag)
		}
		dir := t.TempDir()
		c := &cobra.Command{}
		c.Flags().String("name", "", "")
		c.Flags().Bool("force", false, "")
		var code int
		errs := captureStderr(t, func() { code = cmdInit(c, []string{dir}) })
		if code == 0 {
			t.Fatalf("want non-zero so the app offers the installer, got 0")
		}
		for _, want := range []string{"git is missing", "xcode-select --install"} {
			if !strings.Contains(errs, want) {
				t.Errorf("diag %q: stderr lacks %q:\n%s", diag, want, errs)
			}
		}
		if _, err := os.Stat(dir + "/commandem.toml"); err != nil {
			t.Errorf("manifest should still be written: %v", err)
		}
	}
}
