package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agentdef"
	"github.com/CommandemAI/commandem/internal/agentdef/compile"
	"github.com/CommandemAI/commandem/internal/project"
)

// sortCompileTargets keeps compile output in the canonical engine order even
// when skipped engines were appended after the compiled ones.
func sortCompileTargets(targets []agentCompileTarget) {
	order := map[string]int{}
	for i, t := range compile.EngineTargets() {
		order[string(t)] = i
	}
	sort.SliceStable(targets, func(i, j int) bool { return order[targets[i].Target] < order[targets[j].Target] })
}

// agentNameTaken reports whether slug already names an agent in the project:
// a commandem.agent definition (any encoding) or a .claude/agents file. kind
// is "definition" or "legacy" when taken. The slug is expected normalized.
func agentNameTaken(workingDir, slug string) (taken bool, kind string) {
	if !agentdef.IsSlug(slug) {
		return false, ""
	}
	if _, _, err := agentdef.ResolveSource(agentdef.OpenProject(workingDir).Dir(), slug); err == nil || !errors.Is(err, os.ErrNotExist) {
		return true, "definition"
	}
	if _, err := os.Stat(filepath.Join(workingDir, ".claude", "agents", slug+".md")); err == nil {
		return true, "legacy"
	}
	return false, ""
}

// --- --check-name ---------------------------------------------------------

type agentNameCheck struct {
	Name   string `json:"name"`
	Slug   string `json:"slug"`
	Valid  bool   `json:"valid"`
	Exists bool   `json:"exists"`
	// Kind is "definition" or "legacy" when Exists.
	Kind string `json:"kind,omitempty"`
}

// cmdAgentsCheckName answers "would this typed name collide?" with the same
// normalization --create uses ("My Reviewer" and my-reviewer are one agent),
// so the app does not have to re-implement the slug rules.
func cmdAgentsCheckName(cmd *cobra.Command, args []string, name string) int {
	asJSON, _ := cmd.Flags().GetBool("json")
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem agents <project> --check-name <name> [--json]")
		return 2
	}
	hit, code := resolveAgentDefProject(args[0])
	if hit == nil {
		return code
	}
	slug := agentdef.NormalizeSlug(name)
	res := agentNameCheck{Name: name, Slug: slug, Valid: agentdef.IsSlug(slug)}
	if res.Valid {
		res.Exists, res.Kind = agentNameTaken(hit.WorkingDir, slug)
	}
	if asJSON {
		return emitJSON(map[string]any{"name_check": res})
	}
	switch {
	case !res.Valid:
		fmt.Printf("%q is not a usable agent name (need letters or digits).\n", name)
	case res.Exists:
		fmt.Printf("%q is taken: an agent named %s already exists.\n", name, slug)
	default:
		fmt.Printf("%q is available (invoked as %s).\n", name, slug)
	}
	return 0
}

// --- definition-backed rename / delete ---------------------------------

// definitionBacked reports whether raw names a commandem.agent definition.
func definitionBacked(workingDir, raw string) (slug string, backed bool, err error) {
	slug = agentdef.NormalizeSlug(raw)
	if !agentdef.IsSlug(slug) {
		return slug, false, nil
	}
	_, _, rerr := agentdef.ResolveSource(agentdef.OpenProject(workingDir).Dir(), slug)
	switch {
	case rerr == nil:
		return slug, true, nil
	case errors.Is(rerr, os.ErrNotExist):
		return slug, false, nil
	default:
		return slug, false, rerr
	}
}

// compiledPaths lists the project-relative files every compatible engine
// target would generate for def (skipped engines have none).
func compiledPaths(def agentdef.Definition, workingDir string) (map[string]compile.File, error) {
	plans, _, err := compile.CompileTolerant(def, nil, workingDir)
	if err != nil {
		return nil, err
	}
	out := map[string]compile.File{}
	for _, p := range plans {
		for _, f := range p.Files {
			out[string(p.Target)] = f
		}
	}
	return out, nil
}

// ownedCompiled classifies the on-disk file at rel: found, and whether it
// carries a commandem marker naming slug (so it is ours to move or remove).
func ownedCompiled(workingDir, rel, slug string) (found, owned, drifted bool) {
	data, err := os.ReadFile(filepath.Join(workingDir, rel))
	if err != nil {
		return false, false, false
	}
	mslug, _, ok := compile.ParseMarker(data)
	if !ok || mslug != slug {
		return true, false, false
	}
	return true, true, compile.ClassifyExisting(data, true) == compile.StatusDrifted
}

func removeDefinitionFiles(workingDir, slug string) error {
	dir := agentdef.OpenProject(workingDir).Dir()
	path, _, err := agentdef.ResolveSource(dir, slug)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		return err
	}
	_ = os.Remove(path + ".lck")
	return nil
}

// deleteDefinitionBacked removes a definition and every compiled file that
// carries its own marker. Unmarked (hand-authored) files at those paths are
// never touched; they are reported so the owner knows they remain.
func deleteDefinitionBacked(hit *project.Project, slug string) int {
	defStore := agentdef.OpenProject(hit.WorkingDir)
	doc, err := defStore.LoadProject(slug)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	paths, err := compiledPaths(doc.Definition, hit.WorkingDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: can't work out which files %s generated: %v\n", slug, err)
		return 1
	}
	var removed, kept []string
	targets := make([]string, 0, len(paths))
	for t := range paths {
		targets = append(targets, t)
	}
	sort.Strings(targets)
	for _, t := range targets {
		rel := paths[t].Path
		found, owned, _ := ownedCompiled(hit.WorkingDir, rel, slug)
		switch {
		case !found:
		case owned:
			if err := os.Remove(filepath.Join(hit.WorkingDir, rel)); err != nil {
				fmt.Fprintf(os.Stderr, "commandem: delete %s: %v\n", rel, err)
				return 1
			}
			removed = append(removed, rel)
		default:
			kept = append(kept, rel)
		}
	}
	if err := removeDefinitionFiles(hit.WorkingDir, slug); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: delete definition %s: %v\n", slug, err)
		return 1
	}
	fmt.Printf("Deleted agent %q from %s (its definition and %d generated file(s)).\n", doc.Definition.Name, hit.Name, len(removed))
	for _, rel := range kept {
		fmt.Printf("Left %s in place: it was written by hand, not generated by Commandem.\n", rel)
	}
	return 0
}

// renameDefinitionBacked renames a definition and moves each marked compiled
// file with it. Everything that could refuse is checked before anything is
// written, so a refusal changes nothing.
func renameDefinitionBacked(hit *project.Project, oldSlug, to string) int {
	newSlug := agentdef.NormalizeSlug(to)
	if !agentdef.IsSlug(newSlug) {
		fmt.Fprintf(os.Stderr, "commandem: %q is not a usable agent name (need letters/digits).\n", to)
		return 2
	}
	if newSlug == oldSlug {
		fmt.Fprintf(os.Stderr, "commandem: the agent is already named %q.\n", oldSlug)
		return 1
	}
	if taken, _ := agentNameTaken(hit.WorkingDir, newSlug); taken {
		fmt.Fprintf(os.Stderr, "commandem: an agent named %q already exists in %s; pick another name.\n", newSlug, hit.Name)
		return 1
	}
	defStore := agentdef.OpenProject(hit.WorkingDir)
	doc, err := defStore.LoadProject(oldSlug)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	_, format, err := agentdef.ResolveSource(defStore.Dir(), oldSlug)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	oldPaths, err := compiledPaths(doc.Definition, hit.WorkingDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: can't work out which files %s generated: %v\n", oldSlug, err)
		return 1
	}
	renamed := doc.Definition
	renamed.Slug = newSlug
	if n := strings.TrimSpace(to); n != "" {
		renamed.Name = n
	}
	if err := agentdef.Validate(renamed); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	newPaths, err := compiledPaths(renamed, hit.WorkingDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	type move struct {
		oldRel string
		file   compile.File
	}
	var moves []move
	var kept []string
	targets := make([]string, 0, len(oldPaths))
	for t := range oldPaths {
		targets = append(targets, t)
	}
	sort.Strings(targets)
	for _, t := range targets {
		oldRel := oldPaths[t].Path
		found, owned, drifted := ownedCompiled(hit.WorkingDir, oldRel, oldSlug)
		switch {
		case !found:
		case owned && !drifted:
			nf, ok := newPaths[t]
			if !ok {
				continue
			}
			if _, err := os.Stat(filepath.Join(hit.WorkingDir, nf.Path)); err == nil {
				fmt.Fprintf(os.Stderr, "commandem: %s already exists; remove or rename it first.\n", nf.Path)
				return 1
			}
			moves = append(moves, move{oldRel: oldRel, file: nf})
		default:
			kept = append(kept, oldRel)
		}
	}
	data, err := agentdef.EncodeWithSchemaRef(renamed, format)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: encode %s: %v\n", newSlug, err)
		return 1
	}
	if err := defStore.SaveProjectFormat(newSlug, data, format); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: save %s: %v\n", newSlug, err)
		return 1
	}
	for _, m := range moves {
		if err := writeAgentDefFile(filepath.Join(hit.WorkingDir, m.file.Path), m.file.Data); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: write %s: %v (the new definition %s is saved; run --compile --apply to finish)\n", m.file.Path, err, newSlug)
			return 1
		}
	}
	for _, m := range moves {
		if err := os.Remove(filepath.Join(hit.WorkingDir, m.oldRel)); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: warning: could not remove old %s: %v\n", m.oldRel, err)
		}
	}
	if err := removeDefinitionFiles(hit.WorkingDir, oldSlug); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: warning: could not remove the old definition %s: %v\n", oldSlug, err)
	}
	fmt.Printf("Renamed agent to %q in %s (invoke it as `%s`).\n", renamed.Name, hit.Name, newSlug)
	for _, rel := range kept {
		fmt.Printf("Left %s in place: it was edited by hand since it was generated; run --compile --apply to regenerate under the new name.\n", rel)
	}
	return 0
}

// --- plain-language Managed refusals --------------------------------------

// plainManagedError turns the Managed export/deploy refusals, which carry
// internal decision ids and field paths, into a sentence that says what is
// missing and what to do. The underlying error text is deliberately dropped.
func plainManagedError(def agentdef.Definition, deploy bool, err error) string {
	msg := err.Error()
	name := def.Slug
	switch {
	case errors.Is(err, agentdef.ErrManagedPermissionPolicy):
		return fmt.Sprintf("%s: its permission settings differ from the Managed agent it was imported from, and Commandem cannot translate that change to Managed Agents yet. Put the permissions back as they were, or change them in the Claude Console.", name)
	case strings.Contains(msg, "lacks an explicit modeled configuration"):
		return fmt.Sprintf("%s was created in Commandem, not imported from Managed Agents, and only imported agents can be exported this way. To publish it as a new Managed agent, use --deploy.", name)
	case strings.Contains(msg, "has no model.id"):
		return fmt.Sprintf("%s can't be deployed yet: it doesn't name a specific model (it picks one by role, which Managed Agents can't read). Set a model on the agent and try again.", name)
	case strings.Contains(msg, "multiagent.advisor.model"):
		return fmt.Sprintf("%s can't be deployed yet: its advisor doesn't name a specific model (it picks one by role, which Managed Agents can't read). Set a model on the advisor and try again.", name)
	case strings.Contains(msg, "custom-tool"):
		return fmt.Sprintf("%s uses custom tools, which Managed Agents can't run for a local agent. Remove them or keep this agent local.", name)
	case strings.Contains(msg, "skills require"):
		return fmt.Sprintf("%s lists skills that are not linked to Managed Agents skills yet, so they can't be sent. Remove them or link them in the Claude Console.", name)
	case errors.Is(err, agentdef.ErrManagedUnsupportedEdit):
		return fmt.Sprintf("%s has a change Commandem cannot yet translate to Managed Agents, so nothing was exported.", name)
	}
	verb := "export"
	if deploy {
		verb = "deploy"
	}
	return fmt.Sprintf("can't %s %s: %v", verb, name, err)
}
