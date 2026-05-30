package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
)

// parsedCommit is one conventional-commit entry from git log.
type parsedCommit struct {
	Hash        string `json:"hash"`
	Type        string `json:"type"`
	Scope       string `json:"scope,omitempty"`
	Description string `json:"description"`
	Breaking    bool   `json:"breaking,omitempty"`
	Date        string `json:"date"`
}

// conventionalRe matches "type(scope): desc" or "type: desc", with an
// optional "!" for breaking changes. The "!" may appear before the
// scope (type!(scope):) or after it (type(scope)!:), per Conventional
// Commits 1.0 examples.
var conventionalRe = regexp.MustCompile(
	`^([a-zA-Z]+)` + // type
		`(!)?` + // optional breaking marker (before scope)
		`(?:\(([^)]*)\))?` + // optional (scope)
		`(!)?` + // optional breaking marker (after scope)
		`:\s*(.+)$`) // description

// parseConventionalCommit extracts type, scope, description, and the
// breaking flag from a single commit subject line. Non-conventional
// subjects return type="other" with description set to the raw subject.
func parseConventionalCommit(subject string) (typ, scope, description string, breaking bool) {
	m := conventionalRe.FindStringSubmatch(subject)
	if m == nil {
		return "other", "", subject, false
	}
	typ = strings.ToLower(m[1])
	scope = m[3]
	breaking = m[2] == "!" || m[4] == "!"
	description = m[5]
	return
}

// groupCommits buckets parsed commits by their type. Order within each
// bucket matches the input order (newest first from git log).
func groupCommits(commits []parsedCommit) map[string][]parsedCommit {
	groups := make(map[string][]parsedCommit)
	for _, c := range commits {
		groups[c.Type] = append(groups[c.Type], c)
	}
	return groups
}

// typeLabel maps conventional-commit types to human-readable section
// headings, in the order they should appear in the changelog.
var typeOrder = []struct {
	typ   string
	label string
}{
	{"feat", "Features"},
	{"fix", "Fixes"},
	{"refactor", "Refactoring"},
	{"docs", "Documentation"},
	{"test", "Tests"},
	{"chore", "Chores"},
	{"style", "Style"},
	{"other", "Other"},
}

type changelogReport struct {
	Heading  string                    `json:"heading"`
	Sections map[string][]parsedCommit `json:"sections"`
	Breaking []parsedCommit            `json:"breaking"`
}

func cmdChangelog(args []string) int {
	fs := flag.NewFlagSet("changelog", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: polaris changelog [<pattern>] [--since <tag>] [--unreleased] [--json]")
		fmt.Fprintln(fs.Output(),
			"  Generate a changelog from conventional commits.")
		fmt.Fprintln(fs.Output(),
			"  Without a pattern, uses the current working directory.")
		fs.PrintDefaults()
	}
	since := fs.String("since", "", "Show commits since this tag.")
	unreleased := fs.Bool("unreleased", false, "Show only unreleased commits (since last tag).")
	jsonOut := fs.Bool("json", false, "Emit machine-readable JSON.")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	// Determine working directory: pattern arg -> registered project,
	// no arg -> cwd.
	var dir string
	positional := fs.Args()
	if len(positional) > 1 {
		fmt.Fprintln(os.Stderr, "polaris: `polaris changelog` accepts at most one positional argument (project pattern).")
		return 2
	}
	if len(positional) == 1 {
		proj, code := resolveProject(positional[0])
		if proj == nil {
			return code
		}
		dir = proj.WorkingDir
	} else {
		wd, err := os.Getwd()
		if err != nil {
			fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
			return 1
		}
		dir = wd
	}

	// Build the git log range.
	var rangeSpec string
	heading := "Unreleased"

	if *since != "" && *unreleased {
		fmt.Fprintln(os.Stderr, "polaris: --since and --unreleased are mutually exclusive.")
		return 2
	}

	if *since != "" {
		rangeSpec = *since + "..HEAD"
		heading = "Changes since " + *since
	} else if *unreleased {
		// Find the last tag.
		lastTag := gitOut(dir, "describe", "--tags", "--abbrev=0")
		if lastTag == "" {
			// No tags at all; show everything.
			rangeSpec = ""
			heading = "Unreleased (no prior tags)"
		} else {
			rangeSpec = lastTag + "..HEAD"
			heading = "Unreleased (since " + lastTag + ")"
		}
	}

	// Run git log.
	gitArgs := []string{"log", "--format=%H||%s||%aI"}
	if rangeSpec != "" {
		gitArgs = append(gitArgs, rangeSpec)
	}
	raw := gitOut(dir, gitArgs...)
	if raw == "" {
		if *jsonOut {
			return emitJSON(changelogReport{
				Heading:  heading,
				Sections: map[string][]parsedCommit{},
				Breaking: []parsedCommit{},
			})
		}
		fmt.Printf("## %s\n\nNo commits found.\n", heading)
		return 0
	}

	// Parse commits.
	var commits []parsedCommit
	var breaking []parsedCommit
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "||", 3)
		if len(parts) < 3 {
			continue
		}
		hash, subject, date := parts[0], parts[1], parts[2]

		typ, scope, desc, brk := parseConventionalCommit(subject)

		// Also check the commit body for BREAKING CHANGE: footer.
		if !brk {
			body := gitOut(dir, "log", "-1", "--format=%b", hash)
			if strings.Contains(body, "BREAKING CHANGE:") {
				brk = true
			}
		}

		pc := parsedCommit{
			Hash:        hash,
			Type:        typ,
			Scope:       scope,
			Description: desc,
			Breaking:    brk,
			Date:        date,
		}
		commits = append(commits, pc)
		if brk {
			breaking = append(breaking, pc)
		}
	}

	groups := groupCommits(commits)

	if *jsonOut {
		return emitJSON(changelogReport{
			Heading:  heading,
			Sections: groups,
			Breaking: breaking,
		})
	}

	// Render markdown.
	fmt.Printf("## %s\n", heading)

	// Breaking changes first if any.
	if len(breaking) > 0 {
		fmt.Printf("\n### Breaking Changes\n")
		for _, c := range breaking {
			printChangelogEntry(c)
		}
	}

	// Ordered sections.
	for _, to := range typeOrder {
		entries, ok := groups[to.typ]
		if !ok || len(entries) == 0 {
			continue
		}
		fmt.Printf("\n### %s\n", to.label)
		for _, c := range entries {
			printChangelogEntry(c)
		}
	}

	// Any types not in the canonical order (unlikely but safe).
	seen := make(map[string]bool)
	for _, to := range typeOrder {
		seen[to.typ] = true
	}
	var extras []string
	for typ := range groups {
		if !seen[typ] {
			extras = append(extras, typ)
		}
	}
	sort.Strings(extras)
	for _, typ := range extras {
		entries := groups[typ]
		label := typ
		if len(label) > 0 {
			label = strings.ToUpper(label[:1]) + label[1:]
		}
		fmt.Printf("\n### %s\n", label)
		for _, c := range entries {
			printChangelogEntry(c)
		}
	}

	fmt.Println()
	return 0
}

func printChangelogEntry(c parsedCommit) {
	if c.Scope != "" {
		fmt.Printf("- **%s:** %s\n", c.Scope, c.Description)
	} else {
		fmt.Printf("- %s\n", c.Description)
	}
}
