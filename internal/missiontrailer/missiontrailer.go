// Package missiontrailer decides which `Mission:` trailer a commit needs and
// writes it into the message. The rule is the owner's ("Pushes need a Mission:
// trailer", CLAUDE.md Hard rules > Commits); the commit-msg hook and the
// pre-push hook enforce it. This package is the fill side: agents hand-typed
// the trailer and forgot it, so `commandem commit` resolves it instead.
package missiontrailer

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Rule is the quoted owner rule every refusal names.
const Rule = `"Pushes need a Mission: trailer" (CLAUDE.md, Hard rules > Commits)`

var idRe = regexp.MustCompile(`m-[0-9a-f]+`)

// Inputs are the places a Mission can come from, strongest first.
type Inputs struct {
	Explicit []string // --mission values: m-id, Project@m-id
	Staged   []string // Mission ids whose files this commit adds or edits
	Squadron string   // the lane's squadron Mission ref (COMMANDEM_SQUADRON)
}

// Result names the trailers to write and where each came from.
type Result struct {
	IDs    []string
	Source string
}

// ID extracts a Mission id from `m-id`, `Project@m-id` or a path.
func ID(ref string) string { return idRe.FindString(ref) }

// Resolve returns every Mission the commit must name. Explicit values win and
// are added to any staged Mission files (the hook requires one trailer per
// staged file). With neither, the squadron's linked Mission is used. An
// explicit value that is not a Mission id is an error, never guessed.
func Resolve(in Inputs) (Result, error) {
	seen := map[string]bool{}
	var ids []string
	add := func(id string) {
		if id != "" && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	var sources []string
	for _, e := range in.Explicit {
		id := ID(e)
		if id == "" {
			return Result{}, fmt.Errorf("--mission %q is not a Mission id (expected m-<hex> or Project@m-<hex>)", e)
		}
		add(id)
	}
	if len(ids) > 0 {
		sources = append(sources, "--mission")
	}
	for _, s := range in.Staged {
		add(s)
	}
	if len(in.Staged) > 0 {
		sources = append(sources, "staged Mission files")
	}
	if len(ids) == 0 {
		if id := ID(in.Squadron); id != "" {
			add(id)
			sources = append(sources, "squadron Mission")
		}
	}
	if len(ids) == 0 {
		return Result{}, ErrNone
	}
	sort.Strings(ids)
	return Result{IDs: ids, Source: strings.Join(sources, " + ")}, nil
}

// ErrNone is returned when no Mission can be resolved.
var ErrNone = fmt.Errorf("no Mission could be resolved for the trailer")

// Refusal is the full stderr text for an unresolved Mission: the rule, what
// was tried, and the exact fix.
func Refusal(project string, in Inputs, err error) string {
	var b strings.Builder
	fmt.Fprintf(&b, "commandem: commit refused: %v.\n", err)
	fmt.Fprintf(&b, "  rule: %s\n", Rule)
	if err == ErrNone {
		sq := "COMMANDEM_SQUADRON unset or its squadron links no Mission"
		if in.Squadron != "" {
			sq = "squadron Mission ref " + in.Squadron + " holds no Mission id"
		}
		fmt.Fprintf(&b, "  tried: --mission (not given), staged Mission files (none), %s\n", sq)
	}
	fmt.Fprintf(&b, "  fix: commandem commit %s -m \"<subject>\" --mission m-<id>\n", project)
	fmt.Fprintf(&b, "       (list Mission ids with: commandem roadmap %s)\n", project)
	return b.String()
}

// Apply returns msg with a `Mission: <id>` line for each id not already named
// in a Mission trailer. Existing trailers are kept as written.
func Apply(msg string, ids []string) string {
	msg = strings.TrimRight(msg, "\n \t")
	have := map[string]bool{}
	for _, l := range strings.Split(msg, "\n") {
		if t := strings.TrimSpace(l); strings.HasPrefix(t, "Mission:") || strings.HasPrefix(t, "Mission-ID:") {
			for _, id := range idRe.FindAllString(t, -1) {
				have[id] = true
			}
		}
	}
	var add []string
	for _, id := range ids {
		if !have[id] {
			add = append(add, "Mission: "+id)
		}
	}
	if len(add) == 0 {
		return msg + "\n"
	}
	lines := strings.Split(msg, "\n")
	last := strings.TrimSpace(lines[len(lines)-1])
	sep := "\n\n"
	if strings.HasPrefix(last, "Mission:") || strings.HasPrefix(last, "Mission-ID:") {
		sep = "\n" // extend the existing trailer block
	}
	return msg + sep + strings.Join(add, "\n") + "\n"
}
