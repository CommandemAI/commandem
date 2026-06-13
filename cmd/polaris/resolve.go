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
	"sort"
	"strings"

	"github.com/example-org/private-repo/internal/match"
	"github.com/example-org/private-repo/internal/project"
	polarisSrc "github.com/example-org/private-repo/internal/sources/polaris"
)

func matchProject(pattern string, projects []project.Project) *project.Project {
	if len(projects) == 0 {
		fmt.Fprintln(os.Stderr, "polaris: no projects known (empty registry).")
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
				"polaris: pattern '%s' matches multiple projects by %s:\n",
				ae.Pattern, ae.Kind)
			for _, c := range ae.Candidates {
				fmt.Fprintf(os.Stderr, "  %s\n", c)
			}
			fmt.Fprintln(os.Stderr, "polaris: be more specific.")
			fmt.Fprintln(os.Stderr, "polaris: patterns match by: exact name, unique prefix, or unique substring (case-insensitive).")
		} else {
			sort.Strings(names)
			fmt.Fprintf(os.Stderr, "polaris: no project matches '%s'.\n", pattern)
			fmt.Fprintf(os.Stderr, "polaris: known projects: %s\n", strings.Join(names, ", "))
			fmt.Fprintln(os.Stderr, "polaris: patterns match by: exact name, unique prefix, or unique substring (case-insensitive).")
		}
		return nil
	}
	return &projects[idx]
}

// resolveProject resolves a project pattern against the polaris registry
// (the same source `snapshot.Fetch` uses). Dispatch (open/ack/snooze/log)
// shares status's source-of-record; the beacon project source is retired
// (steps 2-4) so there is no fallback -- an empty/unavailable registry is
// a clear error. matchProject prints its own no-match / ambiguity
// messages, so this stays thin.
func resolveProject(pattern string) (*project.Project, int) {
	if !polarisSrc.Available() {
		fmt.Fprintln(os.Stderr,
			"polaris: no project source available - populate polaris's "+
				"registry (`polaris add <path>` or `polaris migrate`).")
		return nil, 1
	}
	projects, err := polarisSrc.Fetch(context.Background())
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return nil, 1
	}
	match := matchProject(pattern, projects)
	if match == nil {
		return nil, 1
	}
	return match, 0
}
