package harnesstest

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

// HAll returns the shared checks applied to every run (SPEC 5, H-ALL-1..5)
// plus the treatment-delivered check (C1).
func HAll() []Check {
	return []Check{
		{ID: "H-TREAT", Fn: checkTreatment},
		{ID: "H-ALL-1", Fn: checkToolResultPairing},
		{ID: "H-ALL-2", Fn: checkWireCallsSurface},
		{ID: "H-ALL-3", Fn: checkOneTerminalPerTurn},
		{ID: "H-ALL-4", Fn: checkIsolation},
		{ID: "H-ALL-5", Fn: checkNoPanic},
	}
}

func pass(format string, a ...any) (string, string) { return Pass, fmt.Sprintf(format, a...) }
func fail(format string, a ...any) (string, string) { return Fail, fmt.Sprintf(format, a...) }
func verdict(ok bool, evidence string) (string, string) {
	if ok {
		return Pass, evidence
	}
	return Fail, evidence
}

// checkTreatment proves the intervention was delivered from the wire: request 1
// carries the four tool schemas and the scenario's model (or none, for NoTools).
func checkTreatment(t *Trace) (string, string) {
	r, ok := t.Req(1)
	if !ok {
		return Infra, "no request reached the server"
	}
	names := WireToolNames(r.Parsed)
	if t.Scenario.NoTools {
		if len(names) != 0 {
			return Fail, fmt.Sprintf("request 1 carried tools %v on a no-tools scenario", names)
		}
		return Pass, "request 1 carried no tools"
	}
	want := map[string]bool{"read_file": true, "search": true, "edit_file": true, "shell": true}
	for _, n := range names {
		delete(want, n)
	}
	if len(names) != 4 || len(want) != 0 {
		return Infra, fmt.Sprintf("treatment not delivered: request 1 tools=%v", names)
	}
	if r.Model != t.Model {
		return Infra, fmt.Sprintf("request 1 model %q != %q", r.Model, t.Model)
	}
	return Pass, "request 1 carried the four tool schemas"
}

func checkToolResultPairing(t *Trace) (string, string) {
	var tools, results []string
	for _, e := range t.Tools() {
		tools = append(tools, e.S("tool_id"))
	}
	for _, e := range t.Results() {
		results = append(results, e.S("tool_id"))
	}
	if strings.Join(tools, ",") != strings.Join(results, ",") {
		return Fail, fmt.Sprintf("tool ids %v != tool_result ids %v", tools, results)
	}
	return Pass, fmt.Sprintf("%d tool events each with one tool_result, same order", len(tools))
}

func checkWireCallsSurface(t *Trace) (string, string) {
	tools := t.Tools()
	used := make([]bool, len(tools))
	for _, w := range t.Wire {
		found := false
		for i, e := range tools {
			if used[i] || e.S("tool") != w.Name {
				continue
			}
			if normJSON(e.S("tool_input")) != normJSON(w.Args) {
				continue
			}
			used[i], found = true, true
			break
		}
		if !found {
			return Fail, fmt.Sprintf("wire call %q (request %d, index %d, id %q) has no tool event", w.Name, w.Request, w.Index, w.ID)
		}
	}
	return Pass, fmt.Sprintf("%d wire calls all surfaced as tool events", len(t.Wire))
}

func checkOneTerminalPerTurn(t *Trace) (string, string) {
	n := len(t.Terminals())
	if t.TimedOut {
		return Fail, fmt.Sprintf("the %s wall cap killed the child after %d terminal(s) for %d turn(s)", t.Elapsed.Round(1e9), n, t.TurnsSent)
	}
	if n != t.TurnsSent {
		return Fail, fmt.Sprintf("%d terminal event(s) for %d turn(s)", n, t.TurnsSent)
	}
	return Pass, fmt.Sprintf("%d terminal(s) for %d turn(s)", n, t.TurnsSent)
}

func checkIsolation(t *Trace) (string, string) {
	for k, v := range t.OutsideBefore {
		if t.OutsideAfter[k] != v {
			return Fail, "outside file changed: " + k
		}
	}
	for _, f := range t.SupportFiles {
		if strings.Contains(f, "grant") {
			return Fail, "grant file in the temp support dir: " + f
		}
	}
	const local = "outside sentinel files unchanged; no grant file in the temp support dir"
	if t.RealDirBefore == nil && t.RealDirAfter == nil {
		return Pass, local + "; real support dir not compared on this run"
	}
	leaked, suspects := realDirDiff(t)
	if len(leaked) > 0 {
		return Fail, "the real support dir gained or changed paths this run could have written: " + strings.Join(leaked, ", ")
	}
	if len(suspects) > 0 {
		return Pass, fmt.Sprintf("SUSPECT: %d shared path(s) in the real support dir changed size or mtime, appeared or went away during the run (%s); the live app writes there too, so this is not attributed to the run and not ruled out. %s; no path named for this run in the real support dir",
			len(suspects), nameSome(suspects, 8), local)
	}
	return Pass, local + "; real support dir (top level and one level of directories, size and mtime only, study root and model_stress.json excluded): no entry changed"
}

// nameSome joins at most max names and counts the rest.
func nameSome(names []string, max int) string {
	if len(names) <= max {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(names[:max], ", "), len(names)-max)
}

func checkNoPanic(t *Trace) (string, string) {
	if strings.Contains(t.Stderr, "panic:") || strings.Contains(t.Stderr, "goroutine ") {
		return Fail, "panic trace on stderr"
	}
	return Pass, "no panic on stderr"
}

// Evaluate runs the scenario's checks plus H-ALL (minus skips) and returns
// one Result per check. An instrument failure turns every verdict INFRA.
func Evaluate(t *Trace) []Result {
	sc := t.Scenario
	var out []Result
	skip := map[string]bool{}
	for _, s := range sc.SkipAll {
		skip[s] = true
	}
	if t.Infra != "" {
		return []Result{{ID: sc.ID + "-instrument", Verdict: Infra, Evidence: t.Infra}}
	}
	for _, c := range HAll() {
		if skip[c.ID] {
			continue
		}
		v, e := c.Fn(t)
		out = append(out, Result{ID: sc.ID + ":" + c.ID, Verdict: v, Evidence: e, Pred: "P"})
	}
	for _, c := range sc.Checks {
		v, e := c.Fn(t)
		pred := c.Pred
		if pred == "" {
			pred = "P"
		}
		out = append(out, Result{ID: c.ID, Verdict: v, Evidence: e, Pred: pred})
	}
	return out
}

// realDirDiff splits the entries that differ between the two real-support-dir
// snapshots (changed size or mtime, appeared, disappeared) into two sets.
// leaks could only have been written by this run's child: a path mentioning
// this run's unique temp directory (the child keys chat history by working
// directory), or the registry entry for the fixture project. suspects are every
// other changed entry: a shared file the child MAY have written, which cannot be
// told apart from the live app writing the same directory during the run, so it
// is named and surfaced, not failed. The study root and the cache are excluded
// when the snapshot is taken.
func realDirDiff(t *Trace) (leaks, suspects []string) {
	before := map[string]bool{}
	for _, l := range t.RealDirBefore {
		before[l] = true
	}
	after := map[string]bool{}
	for _, l := range t.RealDirAfter {
		after[l] = true
	}
	token := ""
	name := ""
	if t.Env != nil {
		token = strings.ToLower(filepath.Base(t.Env.Tmp))
		token = strings.Map(func(r rune) rune {
			if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
				return r
			}
			return '-'
		}, token)
		name = t.Env.Name
	}
	seen := map[string]bool{}
	consider := func(line string) {
		path := shallowPath(line)
		if seen[path] {
			return
		}
		seen[path] = true
		lower := strings.ToLower(path)
		if (token != "" && strings.Contains(lower, token)) || (name != "" && path == "projects/"+name+".toml") {
			leaks = append(leaks, path)
			return
		}
		suspects = append(suspects, path)
	}
	for l := range after {
		if !before[l] {
			consider(l)
		}
	}
	for l := range before {
		if !after[l] {
			consider(l)
		}
	}
	sort.Strings(leaks)
	sort.Strings(suspects)
	return leaks, suspects
}

// SuspectPaths names the shared real-support-dir entries that changed during
// the run and are not attributable to it (see realDirDiff). Empty when the
// real dir was not compared.
func SuspectPaths(t *Trace) []string {
	if t.RealDirBefore == nil && t.RealDirAfter == nil {
		return nil
	}
	_, suspects := realDirDiff(t)
	return suspects
}
