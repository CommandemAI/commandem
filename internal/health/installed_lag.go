package health

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const installedLagCheck = "installed_binary_lag"

// installedCommitRe pulls the abbreviated commit out of a `git describe`
// version such as v1.1.0-8979-g73750d4ab (the Makefile ldflags form) or the
// VCS fallback dev+73750d4.
var installedCommitRe = regexp.MustCompile(`(?:-g|dev\+)([0-9a-f]{7,40})`)

// installedVersionFn reports the version string of the installed CLI. It is a
// variable so tests can supply a fake installed commit.
var installedVersionFn = installedCLIVersion

func installedCLIVersion() (string, error) {
	bin := filepath.Join(os.Getenv("HOME"), "go", "bin", "commandem")
	if _, err := os.Stat(bin); err != nil {
		return "", err
	}
	out, err := exec.Command(bin, "version", "--json").Output()
	if err != nil {
		return "", err
	}
	var v struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return "", err
	}
	return v.Version, nil
}

// checkInstalledLag compares the installed binary's embedded commit with
// origin/main of this checkout and fails when the binary is behind.
//
// Trigger: 2026-12-03, landings pushed from a side worktree skipped the
// post-commit install, so ~/go/bin/commandem stayed ~100 commits behind main
// and Lookout raised false positives from the stale binary. Mechanism: the
// install happens in a commit hook, never on push. Change: name the gap.
// Quiet (pass) when equal or ahead; skip when the state cannot be read.
func checkInstalledLag(dir string) Result {
	r := Result{Name: installedLagCheck, Status: StatusSkip}
	ver, err := installedVersionFn()
	if err != nil {
		r.Message = "installed commandem version unavailable"
		return r
	}
	m := installedCommitRe.FindStringSubmatch(ver)
	if m == nil {
		r.Message = "installed version " + ver + " carries no commit"
		return r
	}
	sha := m[1]
	git := func(args ...string) (string, error) {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		timer := time.AfterFunc(10*time.Second, func() {
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
		})
		defer timer.Stop()
		out, err := cmd.Output()
		return strings.TrimSpace(string(out)), err
	}
	if _, err := git("rev-parse", "-q", "--verify", "origin/main^{commit}"); err != nil {
		r.Message = "origin/main not available in this checkout"
		return r
	}
	if _, err := git("cat-file", "-e", sha+"^{commit}"); err != nil {
		r.Message = "installed commit " + sha + " is not in this checkout"
		return r
	}
	out, err := git("rev-list", "--count", sha+"..origin/main")
	n, convErr := strconv.Atoi(out)
	if err != nil || convErr != nil {
		r.Message = "could not count commits behind origin/main"
		return r
	}
	if n == 0 {
		r.Status = StatusPass
		r.Message = "installed commandem " + sha + " is at or ahead of origin/main"
		return r
	}
	r.StatusReason = ReasonStale
	r.Message = fmt.Sprintf("installed commandem is %d commits behind main (installed %s)", n, sha)
	r.FixHint = "From the primary checkout on main HEAD, run: make install-native"
	return r
}
