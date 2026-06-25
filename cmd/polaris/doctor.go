package main

// `polaris doctor` audits the central registry for stale state -- the
// usual culprit is a project the user renamed or moved on disk
// (`MyApp` -> `myname-myapp`, iCloud -> ~/Code, etc.) while
// the registry still points at the old path. It detects two
// failure modes and proposes a fix per registry entry:
//
//   - working_dir missing: search a small set of likely parents for a
//     replacement directory whose name matches or carries one of the
//     configured project-name prefixes (POLARIS_PROJECT_PREFIXES) and
//     contains a polaris.toml. Auto-fixable iff there is exactly one
//     unambiguous candidate.
//
//   - in-repo polaris.toml's working_dir differs from the registry's:
//     drift that surfaces when the user edits the in-repo manifest
//     but does not re-run `polaris add`. Auto-fixable from the
//     in-repo value (the SPEC source of truth).
//
// Default is read-only ("dry-run is the default" -- same posture as
// `polaris brief` and `polaris sync`). `--apply` writes the
// registry. Nothing in the user's repos is ever modified -- the only
// writes are to ~/Library/Application Support/polaris/projects/*.toml.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/spf13/cobra"

	"github.com/example-org/private-repo/internal/claudebin"
	"github.com/example-org/private-repo/internal/icloud"
	"github.com/example-org/private-repo/internal/registry"
	"github.com/example-org/private-repo/internal/store"
	"github.com/example-org/private-repo/internal/support"
)

// depCheck is one external-dependency preflight result.
type depCheck struct {
	Name     string `json:"name"`
	OK       bool   `json:"ok"`
	Required bool   `json:"required"`
	Detail   string `json:"detail"`
	Fix      string `json:"fix,omitempty"`
}

// depsAudit checks the external tools polaris leans on (claude/git required;
// gh/go optional) and their auth state, printing the fix command for each gap.
// It exists because dependencies otherwise fail lazily, one verb at a time --
// a new user discovers each missing/unauthed tool by hitting a wall.
func depsAudit(asJSON bool) int {
	var checks []depCheck

	if p := claudebin.Path(); p != "" {
		checks = append(checks, depCheck{"claude", true, true, p, ""})
	} else {
		checks = append(checks, depCheck{"claude", false, true, "not found on PATH",
			"install Claude Code (https://claude.com/claude-code), then run `claude` once to sign in"})
	}

	if p, _ := exec.LookPath("git"); p != "" {
		checks = append(checks, depCheck{"git", true, true, p, ""})
	} else {
		checks = append(checks, depCheck{"git", false, true, "not found on PATH", "install git"})
	}

	if _, err := exec.LookPath("gh"); err == nil {
		if exec.Command("gh", "auth", "status").Run() == nil {
			checks = append(checks, depCheck{"gh", true, false, "installed + authenticated", ""})
		} else {
			checks = append(checks, depCheck{"gh", false, false, "installed but NOT logged in (PR awareness disabled)", "run `gh auth login`"})
		}
	} else {
		checks = append(checks, depCheck{"gh", false, false, "not found (optional; enables PR/review awareness)", "brew install gh && gh auth login"})
	}

	if p, _ := exec.LookPath("go"); p != "" {
		checks = append(checks, depCheck{"go", true, false, p, ""})
	} else {
		checks = append(checks, depCheck{"go", false, false, "not found (optional; only needed to build from source)", "install Go from https://go.dev/dl"})
	}

	if asJSON {
		return emitJSON(map[string]any{"deps": checks})
	}

	fmt.Println("polaris: dependency preflight:")
	missingRequired := false
	for _, c := range checks {
		mark := "ok"
		if !c.OK {
			mark = "--"
			if c.Required {
				missingRequired = true
			}
		}
		fmt.Printf("  [%-2s] %-7s %s\n", mark, c.Name, c.Detail)
		if c.Fix != "" {
			fmt.Printf("          -> %s\n", c.Fix)
		}
	}
	if missingRequired {
		return 1
	}
	return 0
}

// likelyParents are the directories `polaris doctor` searches for a
// missing project. Ordered by likelihood for the conventional polaris
// user; expanding this list is harmless beyond a small CPU cost.
// POLARIS_DOCTOR_PARENTS (a `:`-separated list of absolute dirs) PREPENDS
// to the defaults, so the recovery search isn't hardcoded to one machine's
// layout (Gemini-audit portability note).
func likelyParents() []string {
	home, _ := os.UserHomeDir()
	defaults := []string{
		filepath.Join(home, "Code"),
		filepath.Join(home, "Documents", "Shared"),
		filepath.Join(home, "Library", "Mobile Documents",
			"com~apple~CloudDocs", "Code"),
	}
	if env := os.Getenv("POLARIS_DOCTOR_PARENTS"); env != "" {
		var extra []string
		for _, p := range strings.Split(env, ":") {
			if p = strings.TrimSpace(p); p != "" {
				extra = append(extra, p)
			}
		}
		return append(extra, defaults...)
	}
	return defaults
}

// renamePrefixes are the conventional prefixes a moved project may have
// picked up; "" matches the bare basename. The default is just "" (no
// personal naming baked in); set POLARIS_PROJECT_PREFIXES (comma-separated,
// e.g. "myname-,work-") to also match your own project-name convention.
func renamePrefixesList() []string {
	if env := os.Getenv("POLARIS_PROJECT_PREFIXES"); env != "" {
		out := []string{""}
		for _, p := range strings.Split(env, ",") {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
		return out
	}
	return []string{""}
}

type doctorIssue struct {
	Name       string `json:"name"`
	ConfigPath string `json:"config_path"`                   // the on-disk registry toml; the file we'd write to
	Current    string `json:"current"`                       // registry's working_dir
	Suggested  string `json:"suggested"`                     // proposed new working_dir; "" if no candidate found
	Kind       string `json:"kind"`                          // "missing", "drift", "no-manifest"
	InRepoWD   string `json:"in_repo_working_dir,omitempty"` // in-repo polaris.toml's working_dir (for drift)
}

func cmdDoctor(cmd *cobra.Command, _ []string) int {
	apply, _ := cmd.Flags().GetBool("apply")
	asJSON, _ := cmd.Flags().GetBool("json")
	deps, _ := cmd.Flags().GetBool("deps")

	// --deps is a separate preflight: external tools + auth, not the registry.
	if deps {
		return depsAudit(asJSON)
	}

	projects, invalid, err := registry.LoadFromCollect(registry.Dir())
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: load registry: %v\n", err)
		return 1
	}

	// Undecodable / invalid registry tomls are skipped by every other
	// surface (so one bad file can't blank them); doctor is where they
	// get reported. These are user-meaningful registration records, so
	// they are flagged for a hand-fix, never auto-quarantined.
	hadInvalid := len(invalid) > 0
	if hadInvalid {
		fmt.Printf("polaris: %d unreadable registry file(s) -- skipped everywhere, fix by hand:\n", len(invalid))
		for _, iv := range invalid {
			fmt.Printf("  [x]  %s\n       %s\n", iv.Path, iv.Err)
		}
		fmt.Println()
	}

	var (
		okCount     int
		issues      []doctorIssue
		unfixable   []doctorIssue
		applied     int
		applyFailed int
	)

	for _, p := range projects {
		issue := classify(p)
		if issue == nil {
			okCount++
			continue
		}
		if issue.Suggested == "" {
			unfixable = append(unfixable, *issue)
		} else {
			issues = append(issues, *issue)
		}
	}

	if asJSON {
		// Report-only (never applies): structured findings for scripts/MCP.
		out, _ := json.MarshalIndent(map[string]any{
			"checked":   len(projects),
			"ok":        okCount,
			"issues":    issues,
			"unfixable": unfixable,
			"invalid":   invalid,
		}, "", "  ")
		fmt.Println(string(out))
		if len(issues) > 0 || len(unfixable) > 0 || hadInvalid {
			return 1
		}
		return 0
	}

	// Print summary first so the user sees the lay of the land before
	// the per-project rows scroll past.
	total := len(projects)
	fmt.Printf("polaris: %d project(s) checked  --  %d ok, %d fixable, %d unfixable\n\n",
		total, okCount, len(issues), len(unfixable))

	for _, i := range issues {
		fmt.Printf("[!]  %-26s  [%s]\n", i.Name, i.Kind)
		fmt.Printf("   current:    %s\n", i.Current)
		fmt.Printf("   suggested:  %s\n", i.Suggested)
		if i.Kind == "drift" {
			fmt.Printf("   reason:     in-repo polaris.toml carries the new working_dir\n")
		}
		if !apply {
			continue
		}
		if err := patchWorkingDir(i.ConfigPath, i.Suggested); err != nil {
			fmt.Fprintf(os.Stderr, "   apply FAILED: %v\n", err)
			applyFailed++
			continue
		}
		fmt.Println("   applied.")
		applied++
	}

	if len(unfixable) > 0 {
		fmt.Println()
		fmt.Println("Could not auto-fix:")
		for _, i := range unfixable {
			switch i.Kind {
			case "stale-manifest":
				fmt.Printf("!  %-26s  in-repo polaris.toml is stale\n", i.Name)
				fmt.Printf("   registry says:     %s   (correct, exists)\n", i.Current)
				fmt.Printf("   in-repo manifest:  %s   (does not exist)\n", i.InRepoWD)
				fmt.Printf("   fix:               edit %s/polaris.toml and update working_dir to match the registry.\n", i.Current)
			case "stale-glob":
				fmt.Printf("!  %-26s  log_glob matches zero files\n", i.Name)
				fmt.Printf("   log_glob:    %q\n", i.InRepoWD)
				fmt.Printf("   working_dir: %s\n", i.Current)
				fmt.Printf("   effect:      `polaris log %q` and the Log tab can't auto-locate a log.\n", i.Name)
				fmt.Printf("   fix:         edit %s/polaris.toml to a glob that matches your actual log filenames, then `polaris add %s`.\n", i.Current, i.Current)
			case "no-manifest":
				fmt.Printf("?  %-26s  current: %s\n", i.Name, i.Current)
				fmt.Printf("   (path exists but has no polaris.toml; `polaris init` to scaffold one)\n")
			default:
				fmt.Printf("?  %-26s  current: %s  (no unambiguous candidate found)\n",
					i.Name, i.Current)
			}
		}
	}

	// iCloud conflicted-copy sweep: the standing iCloud-hygiene directive
	// calls for removing "<base> <N>.<ext>" duplicates iCloud leaves behind.
	// Dry-run lists them; --apply removes (the real file is in git).
	conflicts := sweepConflicts(projects, apply)

	if !apply && (len(issues) > 0 || len(conflicts) > 0) {
		fmt.Println()
		fmt.Println("Re-run with --apply to write the suggested fixes.")
	}
	if applyFailed > 0 {
		return 1
	}
	if hadInvalid {
		// Unreadable registry files are a real problem doctor exists to
		// surface; signal it in the exit code (they need a hand-fix).
		return 1
	}
	if !apply && len(issues) > 0 {
		return 1
	}
	if applied > 0 {
		fmt.Printf("\napplied %d fix(es). Re-run `polaris doctor` to confirm.\n", applied)
	}
	return 0
}

// sweepConflicts scans every registered project's working dir for iCloud
// conflicted-copy files and lists them; with apply=true it removes them
// (the real, un-numbered file stays). Returns the conflicts found (for the
// caller's exit/summary logic). Safe by construction: icloud.FindConflicts
// only reports a duplicate whose real counterpart exists alongside it.
func sweepConflicts(projects []registry.ProjectConfig, apply bool) []icloud.Conflict {
	var all []icloud.Conflict
	for _, p := range projects {
		if p.WorkingDir == "" {
			continue
		}
		found, err := icloud.FindConflicts(p.WorkingDir)
		if err != nil || len(found) == 0 {
			continue
		}
		all = append(all, found...)
	}
	if len(all) == 0 {
		return nil
	}
	fmt.Println()
	fmt.Printf("iCloud conflicted copies (%d):\n", len(all))
	for _, c := range all {
		fmt.Printf("~  %s\n", c.Path)
		if apply {
			if err := icloud.Remove(c); err != nil {
				fmt.Fprintf(os.Stderr, "   remove FAILED: %v\n", err)
			} else {
				fmt.Println("   removed.")
			}
		}
	}
	return all
}

// classify inspects one project and returns a doctorIssue if it has
// a fixable or unfixable problem, or nil if it's healthy.
func classify(p registry.ProjectConfig) *doctorIssue {
	wd := p.WorkingDir
	issue := func(kind, suggested string) *doctorIssue {
		return &doctorIssue{Name: p.Name, ConfigPath: p.ConfigPath,
			Current: wd, Kind: kind, Suggested: suggested}
	}
	if wd == "" {
		return issue("missing", "")
	}

	st, err := os.Stat(wd)
	if errors.Is(err, os.ErrNotExist) || (err == nil && !st.IsDir()) {
		// The conventional case: working_dir is gone. Hunt for a
		// renamed/moved candidate.
		return issue("missing", findCandidate(p.Name))
	}
	if err != nil {
		return issue("missing", "")
	}

	// Path exists. Check for drift between the in-repo polaris.toml
	// and the registry. Two flavors:
	//   - in-repo points elsewhere AND that elsewhere exists:
	//     the SPEC source of truth has moved; propose pulling the
	//     registry into line ("drift", auto-fixable).
	//   - in-repo points elsewhere but that elsewhere is gone:
	//     the in-repo manifest is itself stale ("stale-manifest").
	//     NOT auto-fixable -- the manifest lives in the user's repo
	//     and `doctor` never touches user repos -- but worth
	//     surfacing so the user knows to edit it themselves.
	if inRepo := readInRepoWorkingDir(wd); inRepo != "" && inRepo != wd {
		if st, err := os.Stat(inRepo); err == nil && st.IsDir() {
			d := issue("drift", inRepo)
			d.InRepoWD = inRepo
			return d
		}
		d := issue("stale-manifest", "")
		d.InRepoWD = inRepo
		return d
	}

	// log_glob freshness check (catches a "polaris log dead-ended
	// on a stale glob" case during the audit, not at the next
	// `polaris log` call). Only meaningful for long-running
	// projects that declare log_glob; periodic projects don't
	// have one and that's fine.
	if p.LogGlob != "" {
		pattern := p.LogGlob
		if !filepath.IsAbs(pattern) {
			pattern = filepath.Join(wd, pattern)
		}
		matches, _ := filepath.Glob(pattern)
		if len(matches) == 0 {
			d := issue("stale-glob", "")
			d.InRepoWD = p.LogGlob // re-use the field for the offending glob
			return d
		}
	}

	return nil
}

// findCandidate searches likelyParents() for a directory whose name
// matches the project (with the conventional renamePrefixes) AND
// contains a polaris.toml at its root. Returns the unambiguous
// match or "" if 0 or >1 candidates fit -- ambiguity is escalated to
// the user rather than guessed.
func findCandidate(name string) string {
	tokens := candidateNames(name, slugFromName(name))
	var hits []string
	for _, parent := range likelyParents() {
		entries, err := os.ReadDir(parent)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			lower := strings.ToLower(e.Name())
			for _, want := range tokens {
				if lower == strings.ToLower(want) {
					full := filepath.Join(parent, e.Name())
					if hasPolarisManifest(full) {
						hits = append(hits, full)
					}
					break
				}
			}
		}
	}
	// Dedupe (different parents could land the same path via symlink).
	hits = dedupe(hits)
	if len(hits) == 1 {
		return hits[0]
	}
	return ""
}

// candidateNames is the set of directory basenames that might host
// project `name` (registry slug `slug`). The bare name + slug are
// always candidates; the prefixed variants cover any project-name
// prefixes configured via POLARIS_PROJECT_PREFIXES.
func candidateNames(name, slug string) []string {
	base := []string{name, slug}
	prefixes := renamePrefixesList()
	out := make([]string, 0, len(base)*len(prefixes))
	seen := map[string]bool{}
	for _, b := range base {
		for _, p := range prefixes {
			n := p + b
			if !seen[strings.ToLower(n)] {
				seen[strings.ToLower(n)] = true
				out = append(out, n)
			}
		}
	}
	return out
}

func hasPolarisManifest(dir string) bool {
	st, err := os.Stat(filepath.Join(dir, registry.ManifestName))
	return err == nil && !st.IsDir()
}

// readInRepoWorkingDir returns the in-repo polaris.toml's working_dir
// value, or "" if the manifest is missing or unreadable. Used by the
// drift detector; never errors out (a missing manifest is a normal
// state, not a problem).
func readInRepoWorkingDir(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, registry.ManifestName))
	if err != nil {
		return ""
	}
	var m struct {
		WorkingDir string `toml:"working_dir"`
	}
	if err := toml.Unmarshal(data, &m); err != nil {
		return ""
	}
	return m.WorkingDir
}

// patchWorkingDir rewrites just the `working_dir = "..."` line of a
// registry toml in place. Atomic via store.WriteAtomic; the rest of
// the file (including comments, ordering, schema fields polaris
// doesn't model) is preserved byte-for-byte.
func patchWorkingDir(path, newWD string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	// Store the home-collapsed form (~/...) for privacy, consistent with
	// Register; Load expands it back on read.
	out, changed := replaceWorkingDir(data, support.CollapseHome(newWD))
	if !changed {
		return fmt.Errorf("working_dir line not found in %s", path)
	}
	return store.WriteAtomic(path, out, 0o644)
}

// workingDirLineRe matches a `working_dir = "..."` assignment tolerant of
// formatting: leading indentation, any spacing/tabs around `=`, and the
// quoted value. Group 1 is everything up to and including the opening
// quote; group 2 is the current value. A full TOML parse + re-marshal
// would discard the file's comments and formatting, so a targeted
// line-rewrite (value only) is deliberately preferred here.
var workingDirLineRe = regexp.MustCompile(`(?m)^(\s*working_dir\s*=\s*")([^"]*)"`)

// replaceWorkingDir swaps the value of the first working_dir assignment in
// data with newWD, preserving the line's surrounding formatting. Pure for
// unit tests.
func replaceWorkingDir(data []byte, newWD string) ([]byte, bool) {
	loc := workingDirLineRe.FindSubmatchIndex(data)
	if loc == nil {
		return data, false
	}
	// loc[2:4] is group 1 (prefix incl. opening quote); loc[4:6] is the
	// value to replace. Rebuild: data[:valueStart] + newWD + data[valueEnd:].
	valStart, valEnd := loc[4], loc[5]
	out := make([]byte, 0, len(data)+len(newWD))
	out = append(out, data[:valStart]...)
	out = append(out, []byte(newWD)...)
	out = append(out, data[valEnd:]...)
	return out, true
}

// slugFromName mirrors the same slugging registry.Register uses so
// `polaris doctor` writes back to the right file. Keep these two in
// sync if the slugging rule changes.
func slugFromName(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	var out []rune
	prevHyphen := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			out = append(out, r)
			prevHyphen = false
		} else if !prevHyphen && len(out) > 0 {
			out = append(out, '-')
			prevHyphen = true
		}
	}
	for len(out) > 0 && out[len(out)-1] == '-' {
		out = out[:len(out)-1]
	}
	return string(out)
}

func dedupe(s []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(s))
	for _, v := range s {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	sort.Strings(out)
	return out
}
