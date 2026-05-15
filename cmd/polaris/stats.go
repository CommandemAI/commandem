package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/example-org/private-repo/internal/sources/claude"
)

// projectStats is the JSON shape `polaris stats --json` emits and the
// window's Stats tab decodes.
type projectStats struct {
	Project string `json:"project"`
	Git     struct {
		IsRepo       bool   `json:"is_repo"`
		Branch       string `json:"branch"`
		Commits      int    `json:"commits"`
		TrackedFiles int    `json:"tracked_files"`
	} `json:"git"`
	Claude claude.Stats `json:"claude"`
}

// cmdStats reports per-project stats: Claude message/token usage
// (yours vs the agent's) aggregated across all sessions, plus cheap
// git facts (commits, tracked files). Read-only. LOC is deliberately
// omitted — an accurate count is language-dependent and expensive
// (cloc-class); commits + tracked files are O(1)-ish and honest.
func cmdStats(args []string) int {
	fs := flag.NewFlagSet("stats", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: polaris stats [--json] <pattern>")
		fmt.Fprintln(fs.Output(),
			"  Claude usage (your vs agent messages, tokens) + git commits/files.")
		fs.PrintDefaults()
	}
	jsonOut := fs.Bool("json", false, "Emit JSON.")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	rest := fs.Args()
	if len(rest) != 1 {
		fmt.Fprintln(os.Stderr, "polaris: `polaris stats` requires a single project pattern.")
		return 2
	}
	cfg, code := resolveConfig(rest[0])
	if cfg == nil {
		return code
	}

	var st projectStats
	st.Project = cfg.Name

	cl, err := claude.Aggregate(cfg.WorkingDir)
	if err == nil {
		st.Claude = cl
	}

	if b := gitOut(cfg.WorkingDir, "rev-parse", "--is-inside-work-tree"); b == "true" {
		st.Git.IsRepo = true
		st.Git.Branch = gitOut(cfg.WorkingDir, "rev-parse", "--abbrev-ref", "HEAD")
		if n, e := strconv.Atoi(gitOut(cfg.WorkingDir, "rev-list", "--count", "HEAD")); e == nil {
			st.Git.Commits = n
		}
		if ls := gitOut(cfg.WorkingDir, "ls-files"); ls != "" {
			st.Git.TrackedFiles = len(strings.Split(ls, "\n"))
		}
	}

	if *jsonOut {
		return emitJSON(st)
	}
	c := st.Claude
	fmt.Printf("Stats for %s\n\n", cfg.Name)
	fmt.Println("  Claude")
	fmt.Printf("    sessions            %d\n", c.Sessions)
	fmt.Printf("    your messages       %d\n", c.UserMessages)
	fmt.Printf("    agent messages      %d\n", c.AssistantMessages)
	fmt.Printf("    input tokens        %s\n", commifyInt64(c.InputTokens))
	fmt.Printf("    output tokens       %s\n", commifyInt64(c.OutputTokens))
	if st.Git.IsRepo {
		fmt.Println("  Git")
		fmt.Printf("    branch              %s\n", st.Git.Branch)
		fmt.Printf("    commits             %d\n", st.Git.Commits)
		fmt.Printf("    tracked files       %d\n", st.Git.TrackedFiles)
	}
	return 0
}

// gitOut runs a git subcommand in dir and returns trimmed stdout, or
// "" on any error (non-repo, git missing) — callers treat "" as N/A.
func gitOut(dir string, args ...string) string {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// commifyInt64 groups thousands so large token counts stay readable.
func commifyInt64(n int64) string {
	s := strconv.FormatInt(n, 10)
	if len(s) <= 3 {
		return s
	}
	var b strings.Builder
	pre := len(s) % 3
	if pre > 0 {
		b.WriteString(s[:pre])
		if len(s) > pre {
			b.WriteByte(',')
		}
	}
	for i := pre; i < len(s); i += 3 {
		b.WriteString(s[i : i+3])
		if i+3 < len(s) {
			b.WriteByte(',')
		}
	}
	return b.String()
}
