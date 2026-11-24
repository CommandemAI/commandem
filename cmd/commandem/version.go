package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

// version is injected at build time via -ldflags "-X main.version=...".
// Empty for a plain `go build`/`go install` (no Makefile) - in that
// case resolveVersion() falls back to the Go module/VCS build info, so
// the reported version is ALWAYS honest without a hand-maintained
// constant that goes stale every release (the bug this replaces).
var version string

// resolveVersion returns a human version string. Priority:
//  1. ldflags-injected `version` (Makefile build: `git describe`).
//  2. module version from build info (`go install ...@vX.Y.Z`).
//  3. VCS revision/time/dirty embedded by the Go toolchain.
//  4. "dev" as a last resort.
func resolveVersion() string {
	if version != "" {
		return version
	}
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return "dev"
	}
	if v := bi.Main.Version; v != "" && v != "(devel)" {
		return v // e.g. v0.5.0 from `go install ...@v0.5.0`
	}
	var rev, t string
	var dirty bool
	for _, s := range bi.Settings {
		switch s.Key {
		case "vcs.revision":
			if len(s.Value) >= 7 {
				rev = s.Value[:7]
			} else {
				rev = s.Value
			}
		case "vcs.time":
			t = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	if rev == "" {
		return "dev"
	}
	out := "dev+" + rev
	if t != "" {
		out += " " + t
	}
	if dirty {
		out += " (dirty)"
	}
	return out
}

// cmdVersion prints the resolved version (+ build env). With --check
// it queries GitHub tags and reports whether a newer release exists -
// it NEVER applies anything (notify, don't auto-update).
func cmdVersion(cmd *cobra.Command, _ []string) int {
	check, _ := cmd.Flags().GetBool("check")
	asJSON, _ := cmd.Flags().GetBool("json")
	cur := resolveVersion()

	info := map[string]any{
		"version": cur,
		"go":      runtime.Version(),
		"os":      runtime.GOOS,
		"arch":    runtime.GOARCH,
	}
	updateAvailable := false
	if check {
		latest, err := latestTag(context.Background())
		if err != nil {
			if asJSON {
				info["check_error"] = err.Error()
				emitJSON(info)
				return 1
			}
			fmt.Fprintf(os.Stderr, "commandem: version check failed: %v\n", err)
			return 1
		}
		updateAvailable = isNewer(latest, cur)
		info["latest"] = latest
		info["update_available"] = updateAvailable
	}

	if asJSON {
		emitJSON(info)
		return 0
	}

	fmt.Printf("commandem %s\n", cur)
	fmt.Printf("  %s %s/%s\n", runtime.Version(), runtime.GOOS, runtime.GOARCH)
	if !check {
		return 0
	}
	if updateAvailable {
		fmt.Printf("update available: %s -> %s  (run `commandem update`)\n", baseSemver(cur), info["latest"])
		return 0
	}
	fmt.Println("up to date.")
	return 0
}

// cmdUpdate points at the supported update paths. It never installs
// anything itself and never runs automatically. --restart-daemon is kept
// so existing scripts do not break; it has nothing to restart now.
func cmdUpdate(_ *cobra.Command, _ []string) int {
	fmt.Printf("Installed version: %s\n", resolveVersion())
	fmt.Println("Desktop: update the Mac app via its built-in updater.")
	fmt.Println("Standalone macOS CLI: download the commandem-cli-*.zip and matching .sha256 from https://github.com/CommandemAI/commandem/releases.")
	fmt.Println("In the download folder, run shasum -a 256 -c <archive>.sha256 with the downloaded sidecar's name.")
	fmt.Println("Replace the standalone binary manually after the checksum passes.")
	return 0
}

var semverRE = regexp.MustCompile(`v?(\d+)\.(\d+)\.(\d+)`)

// baseSemver extracts the leading vX.Y.Z from a possibly-decorated
// version string (e.g. "v0.5.0-3-gabc1234 (dirty)" -> "v0.5.0").
func baseSemver(s string) string {
	if m := semverRE.FindString(s); m != "" {
		if !strings.HasPrefix(m, "v") {
			return "v" + m
		}
		return m
	}
	return s
}

// isNewer reports whether release tag `latest` is a strictly higher
// semver than `cur`. Tolerant of decoration on `cur` (commit/dirty
// suffix); a non-semver `cur` (e.g. "dev") is always considered older.
func isNewer(latest, cur string) bool {
	lp := parseSemver(latest)
	cp := parseSemver(cur)
	if lp == nil {
		return false
	}
	if cp == nil {
		return true // unknown/dev current - any real tag is newer
	}
	for i := 0; i < 3; i++ {
		if lp[i] != cp[i] {
			return lp[i] > cp[i]
		}
	}
	return false
}

func parseSemver(s string) []int {
	m := semverRE.FindStringSubmatch(s)
	if m == nil {
		return nil
	}
	out := make([]int, 3)
	for i := 0; i < 3; i++ {
		out[i], _ = strconv.Atoi(m[i+1]) // regex guarantees digits; Atoi won't fail
	}
	return out
}

// latestTag returns the highest semver tag for the commandem repo.
//
// It tries the `gh` CLI first (internal/sources/gh, already a commandem
// dependency), which reuses the user's existing auth and avoids the
// unauthenticated API rate limit. If gh is absent / not logged in, it
// falls back to an unauthenticated GitHub API GET against the public repo. Read-only; failure is surfaced, never fatal to anything but
// `version --check`.
func latestTag(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if names, err := tagsViaGH(ctx); err == nil {
		if best := bestSemverTag(names); best != "" {
			return best, nil
		}
	}
	names, err := tagsViaHTTP(ctx)
	if err != nil {
		return "", err
	}
	if best := bestSemverTag(names); best != "" {
		return best, nil
	}
	return "", fmt.Errorf("no semver tags found")
}

// bestSemverTag picks the highest vX.Y.Z from raw tag names (ignoring
// any non-semver tags), returning a normalized `vX.Y.Z`.
func bestSemverTag(names []string) string {
	best := ""
	for _, n := range names {
		if parseSemver(n) != nil && (best == "" || isNewer(n, best)) {
			best = baseSemver(n)
		}
	}
	return best
}

// tagsViaGH lists tag names through the authenticated gh CLI. Errors (gh missing, not logged in, network)
// are returned so the caller can fall back.
func tagsViaGH(ctx context.Context) ([]string, error) {
	if _, err := exec.LookPath("gh"); err != nil {
		return nil, err
	}
	out, err := exec.CommandContext(ctx, "gh", "api",
		"repos/CommandemAI/commandem/tags?per_page=100").Output()
	if err != nil {
		return nil, err
	}
	return decodeTagNames(bytes.NewReader(out))
}

// tagsViaHTTP is the unauthenticated fallback (no gh).
func tagsViaHTTP(ctx context.Context) ([]string, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet,
		"https://api.github.com/repos/CommandemAI/commandem/tags?per_page=100", nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("github tags: HTTP %d", resp.StatusCode)
	}
	return decodeTagNames(resp.Body)
}

// decodeTagNames extracts `.[].name` from the GitHub tags JSON shape,
// shared by both the gh and raw-HTTP paths.
func decodeTagNames(r io.Reader) ([]string, error) {
	var tags []struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r).Decode(&tags); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(tags))
	for _, t := range tags {
		names = append(names, t.Name)
	}
	return names, nil
}
