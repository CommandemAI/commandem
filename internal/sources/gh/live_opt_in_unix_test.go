//go:build !windows

package gh

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Exercise the existing live test in a child with only owned inert tools.
// Neither arm uses real authentication or the installed GitHub CLI.
func TestLiveGitHubSmokeRequiresExplicitOptIn(t *testing.T) {
	for _, optedIn := range []bool{false, true} {
		name := "default_does_not_start_gh"
		if optedIn {
			name = "explicit_opt_in_still_reaches_fixture"
		}
		t.Run(name, func(t *testing.T) {
			tools, home := t.TempDir(), t.TempDir()
			marker := filepath.Join(home, "gh-invocations")
			gh := `#!/bin/sh
printf 'invoked\n' >> "$GH_LIVE_GUARD_WITNESS"
printf 'fixture-login\n'
`
			if err := os.WriteFile(filepath.Join(tools, "gh"), []byte(gh), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(tools, "git"), []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestFetchAgainstPolarisRepo$", "-test.count=1", "-test.v")
			live := ""
			if optedIn {
				live = "1"
			}
			// An explicit environment prevents this receiver from consulting any
			// owner token, keychain/config override or support directory.
			child.Env = []string{"HOME=" + home, "PATH=" + tools + ":/usr/bin:/bin", "COMMANDEM_HOME=" + home,
				"GH_CONFIG_DIR=" + home, "GH_TELEMETRY=0", "GH_LIVE_GUARD_WITNESS=" + marker, "COMMANDEM_LIVE_GITHUB=" + live}
			child.Dir = home
			child.WaitDelay = time.Second
			out, err := child.CombinedOutput()
			if err != nil {
				t.Fatalf("GH_LIVE_GUARD_INSTRUMENT_INVALID: %v\n%s", err, out)
			}
			_, statErr := os.Stat(marker)
			called := statErr == nil
			if statErr != nil && !os.IsNotExist(statErr) {
				t.Fatal(statErr)
			}
			skipped := strings.Contains(string(out), "--- SKIP: TestFetchAgainstPolarisRepo")
			if called != optedIn || skipped == optedIn {
				t.Errorf("LIVE_GITHUB_DEFAULT_AUTH_NOT_FENCED: opt_in=%v called=%v skipped=%v", optedIn, called, skipped)
			}
			if !optedIn && !strings.Contains(string(out), "real authenticated GitHub call") {
				t.Error("LIVE_GITHUB_SKIP_REASON_NOT_DISCLOSED")
			}
		})
	}
}
