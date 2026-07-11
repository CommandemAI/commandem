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
			"commandem: no project source available - populate polaris's "+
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
