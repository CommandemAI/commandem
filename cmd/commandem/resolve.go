package main

// Project-pattern resolution shared by the ~16 dispatch/observation verbs
// that take a <pattern> positional. Lives in its own file (not buried in
// verbs.go) because it is THE load-bearing helper for the pattern-verb
// surface -- one match policy, one set of error messages, used everywhere.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/match"
	"github.com/CommandemAI/commandem/internal/project"
	registrySrc "github.com/CommandemAI/commandem/internal/sources/registrysrc"
	"github.com/CommandemAI/commandem/internal/workbench"
)

func matchProject(pattern string, projects []project.Project) *project.Project {
	if len(projects) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: no projects known (empty registry).")
		return nil
	}
	names := make([]string, len(projects))
	for i, p := range projects {
		names[i] = p.Name
	}
	idx, err := match.Match(pattern, names)
	if err != nil {
		var ae *match.AmbiguousError
		if errors.As(err, &ae) {
			fmt.Fprintf(os.Stderr,
				"commandem: pattern '%s' matches multiple projects by %s:\n",
				ae.Pattern, ae.Kind)
			for _, c := range ae.Candidates {
				fmt.Fprintf(os.Stderr, "  %s\n", c)
			}
			fmt.Fprintln(os.Stderr, "commandem: be more specific.")
			fmt.Fprintln(os.Stderr, "commandem: patterns match by: exact name, unique prefix, or unique substring (case-insensitive).")
		} else {
			fmt.Fprintf(os.Stderr, "commandem: no project matches '%s'.\n", pattern)
			// Point at the nearest names (typo/abbreviation), then give an
			// actionable next command instead of dumping the whole registry.
			if sugg := match.Suggest(pattern, names, 5); len(sugg) > 0 {
				fmt.Fprintf(os.Stderr, "commandem: did you mean: %s?\n", strings.Join(sugg, ", "))
			}
			fmt.Fprintf(os.Stderr, "commandem: run `commandem projects` to list all %d.\n", len(names))
			fmt.Fprintln(os.Stderr, "commandem: patterns match by: exact name, unique prefix, or unique substring (case-insensitive).")
		}
		return nil
	}
	return &projects[idx]
}

// resolveProject resolves a project pattern against the commandem registry
// (the same source `snapshot.Fetch` uses). Dispatch (open/ack/snooze/log)
// shares status's source-of-record; the beacon project source is retired
// (steps 2-4) so there is no fallback -- an empty/unavailable registry is
// a clear error. matchProject prints its own no-match / ambiguity
// messages, so this stays thin.
func resolveProject(pattern string) (*project.Project, int) {
	if !registrySrc.Available() {
		fmt.Fprintln(os.Stderr,
			"commandem: no project source available - populate Commandem's "+
				"registry (`commandem scan` or `commandem import`).")
		return nil, 1
	}
	projects, err := registrySrc.Fetch(context.Background())
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return nil, 1
	}
	match := matchProject(pattern, projects)
	if match == nil {
		return nil, 1
	}
	return match, 0
}

// guardWriteTarget is the single shared choke point for the roadmap/
// manifest-write footgun (trigger, 2026-10-20 23:10-23:35): three
// coordinator-dispatched lanes, each working in its own `commandem
// workbench` (a linked git worktree registered as a DISTINCT project),
// ran `commandem roadmap Commandem --add ...`. resolveProject correctly
// resolved "Commandem" to the PRIMARY checkout's registered working_dir,
// and the verb silently wrote THAT directory's commandem.toml -- not the
// workbench the lane's cwd actually sat in. A pattern names a project by
// NAME; resolution has no way to notice cwd disagrees with the resolved
// target, and nothing refused the write.
//
// Call this once, right after resolveProject, from every verb that WRITES
// into workingDir (roadmap mutations, `manifest --write`, `policy add/rm`
// on a project, `roles set`/`limits set`/`prefs --set` with a trailing
// project pattern, ...) -- never from a read-only path, which this guard
// must not touch. override is the verb's own --primary flag: an operator
// who genuinely means to write a different worktree than the one their
// cwd sits in says so explicitly, and the write proceeds, disclosed on
// stderr so it is never silent either way.
//
// Returns 0 when the write may proceed. A nonzero return means the
// refusal is ALREADY printed to stderr; the caller just propagates the
// exit code.
func guardWriteTarget(workingDir, projectName string, override bool) int {
	if override {
		fmt.Fprintf(os.Stderr,
			"commandem: --primary given; writing %s for %s even though cwd may be a different git worktree.\n",
			workingDir, projectName)
		return 0
	}
	cwd, err := os.Getwd()
	if err != nil {
		// Can't determine cwd at all; this guard has nothing to compare
		// against, so fail open (same posture as DetectCrossWorktreeWrite
		// itself) rather than block a write over an unrelated failure.
		return 0
	}
	v := workbench.DetectCrossWorktreeWrite(cwd, workingDir)
	if v == nil {
		return 0
	}
	fmt.Fprintf(os.Stderr, "commandem: refusing to write %s (project %q).\n", v.TargetDir, projectName)
	if v.CallerProject != "" {
		fmt.Fprintf(os.Stderr,
			"commandem: you are in workbench %s (%s); this would edit a DIFFERENT worktree of the same repository.\n",
			v.CallerProject, v.CallerDir)
		fmt.Fprintf(os.Stderr, "commandem: target your own workbench instead, e.g. with %q in place of %q.\n",
			v.CallerProject, projectName)
	} else {
		fmt.Fprintf(os.Stderr,
			"commandem: your cwd (%s) is a DIFFERENT git worktree of the same repository as %s.\n",
			v.CallerDir, v.TargetDir)
	}
	fmt.Fprintln(os.Stderr, "commandem: pass --primary if you really mean to write that worktree from here.")
	return 1
}
