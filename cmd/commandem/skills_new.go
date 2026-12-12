package main

// `commandem skills new <name> [<pattern>]` -- the AUTHOR rung of the skills
// pillar. Scaffolds a `.claude/skills/<name>/` package: a SKILL.md with valid
// YAML frontmatter (name + description) plus a starter eval.toml
// `commandem measure --skill` can run immediately, so a scaffolded skill is
// measure-ready from creation, not just publish-ready (skill_registry.go's
// `skills publish` path already warns "no eval.toml -- this skill can't be
// measured" when one is absent -- this closes that gap at the source).
//
// Evidence for building this at all: Anthropic's own skill-creator plugin is
// the #5 most-installed plugin in the entire official Claude Code marketplace
// at 440,508 installs -- more than playwright (367,020) or github (354,371)
// -- yet commandem shipped observe (`skills`), distribute (`skills install`),
// and publish/search/measure with no scaffold anywhere in the surface (see
// the 2026 10 14 plugin demand note (internal)).
//
// Dry-run by default (prints the exact files it would write, like `brief`);
// `--apply` writes them. Target is a project (the trailing `<pattern>`
// positional, resolved via the shared matchProject) or, with `--user`, the
// USER level (~/.claude/skills/<name>/, applying to every session on this
// machine -- the same level `skills install` already supports with no
// project target). Refuses to overwrite an existing package by design (use
// `commandem skills install` to re-sync a drifted copy from a canonical one
// instead of silently clobbering it here). The name is VALIDATED, not
// silently renormalized (unlike `agents --create`'s normalizeAgentName): a
// typo in a skill name should surface immediately, since it becomes both a
// directory name and the frontmatter identity other tooling matches on.
//
// Cross-agent note: SKILL.md's YAML-frontmatter (name/description) + markdown
// body shape is the SAME shape community cross-tool catalogs list Codex and
// Gemini CLI as also consuming (VoltAgent/awesome-agent-skills, cited in
// the 2026 10 14 plugin demand note (internal) section B3) -- but each agent's own
// discovery PATH is a separate, agent-specific detail this scaffold does not
// attempt to mirror (unlike `brief --mirrors`'s CLAUDE.md/AGENTS.md/GEMINI.md
// trio, which writes three files by name). Point a non-Claude agent at this
// package's directory directly if its own convention expects a different
// location.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/match"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/skill"
	"github.com/CommandemAI/commandem/internal/store"
)

// skillNewFile is one scaffolded file, in both the dry-run preview and the
// --apply result -- Written distinguishes the two in --json without needing
// a separate top-level "applied" lookup per file.
type skillNewFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
	Written bool   `json:"written"`
}

// skillNewOutput is the --json object (never a bare array, per the CLI
// conventions for a new verb).
type skillNewOutput struct {
	SchemaVersion int            `json:"schema_version"`
	Name          string         `json:"name"`
	Dir           string         `json:"dir"`
	Applied       bool           `json:"applied"`
	Files         []skillNewFile `json:"files"`
}

func cmdSkillsNew(cmd *cobra.Command, args []string) int {
	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem skills new <name> [<pattern>] [--apply] [--user]")
		return 2
	}
	name := args[0]
	if !skill.ValidName(name) {
		msg := fmt.Sprintf("commandem: %q is not a valid skill name (need lowercase kebab-case: letters, digits, hyphens, starting with a letter or digit)", name)
		if suggestion := normalizeAgentName(name); suggestion != "" && suggestion != name {
			msg += fmt.Sprintf("; try %q", suggestion)
		}
		fmt.Fprintln(os.Stderr, msg+".")
		return 2
	}
	apply, _ := cmd.Flags().GetBool("apply")
	userLevel, _ := cmd.Flags().GetBool("user")
	description, _ := cmd.Flags().GetString("description")
	asJSON, _ := cmd.Flags().GetBool("json")

	var dir, label string
	switch {
	case userLevel:
		home, err := os.UserHomeDir()
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		dir = filepath.Join(home, ".claude", "skills", name)
		label = "user level (~/.claude/skills, every session)"
	case len(args) >= 2:
		projects, err := registry.Load()
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: load registry: %v\n", err)
			return 1
		}
		hit := matchProject(args[1], registry.ToProjects(projects))
		if hit == nil {
			fmt.Fprintln(os.Stderr, match.NoProjectLine(args[1]))
			return 1
		}
		dir = filepath.Join(hit.WorkingDir, ".claude", "skills", name)
		label = hit.Name
	default:
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem skills new <name> <pattern> (or --user for ~/.claude/skills)")
		return 2
	}

	if _, err := os.Stat(dir); err == nil {
		fmt.Fprintf(os.Stderr, "commandem: a skill named %q already exists at %s; refusing to overwrite (use `commandem skills install` to re-sync from a canonical copy).\n", name, dir)
		return 1
	} else if !os.IsNotExist(err) {
		fmt.Fprintf(os.Stderr, "commandem: stat %s: %v\n", dir, err)
		return 1
	}

	if strings.TrimSpace(description) == "" {
		description = fmt.Sprintf("TODO: describe exactly when Claude should use the %s skill, and what it does. A vague description is the #1 reason a skill never gets invoked.", name)
	}
	files := []skillNewFile{
		{Path: filepath.Join(dir, "SKILL.md"), Content: buildSkillMarkdown(name, description)},
		{Path: filepath.Join(dir, "eval.toml"), Content: buildSkillEvalTOML(name)},
	}

	if apply {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: create %s: %v\n", dir, err)
			return 1
		}
		for i := range files {
			if err := store.WriteAtomic(files[i].Path, []byte(files[i].Content), 0o644); err != nil {
				fmt.Fprintf(os.Stderr, "commandem: write %s: %v\n", files[i].Path, err)
				return 1
			}
			files[i].Written = true
		}
	}

	if asJSON {
		return emitJSON(skillNewOutput{SchemaVersion: 1, Name: name, Dir: dir, Applied: apply, Files: files})
	}

	if apply {
		fmt.Printf("Created skill %q in %s:\n", name, label)
		for _, f := range files {
			fmt.Printf("  wrote  %s\n", f.Path)
		}
		fmt.Printf("Run `commandem measure --skill %s --execute` once you've filled in SKILL.md and eval.toml.\n", dir)
	} else {
		fmt.Printf("DRY RUN -- would create skill %q in %s (pass --apply to write):\n\n", name, label)
		for _, f := range files {
			fmt.Printf("=== %s ===\n%s\n", f.Path, f.Content)
		}
	}
	return 0
}

// buildSkillMarkdown renders a starter SKILL.md shaped like the project's own
// builtin skills (internal/skill/builtin/*/SKILL.md): valid frontmatter
// (name/description, the two fields every skill-aware agent reads), then a
// title, a "when to use" section (the single biggest lever on whether a skill
// ever actually triggers -- per Anthropic's own skill-creator plugin, whose
// entire second half optimizes exactly this), a body, and an anti-patterns
// section the author fills in.
func buildSkillMarkdown(name, description string) string {
	var b strings.Builder
	b.WriteString("---\n")
	fmt.Fprintf(&b, "name: %s\n", name)
	b.WriteString("description: >-\n")
	for _, line := range strings.Split(strings.TrimRight(description, "\n"), "\n") {
		fmt.Fprintf(&b, "  %s\n", line)
	}
	b.WriteString("---\n\n")
	fmt.Fprintf(&b, "# %s\n\n", skillTitleCase(name))
	b.WriteString("TODO: one or two sentences on what this skill does.\n\n")
	b.WriteString("## When to use this skill\n\n")
	b.WriteString("TODO: the concrete situations that should trigger this skill. Be specific --\n")
	b.WriteString("a vague description is the most common reason a skill never gets invoked.\n\n")
	b.WriteString("## What to do\n\n")
	b.WriteString("TODO: the steps, rules, or reference material the agent should follow.\n\n")
	b.WriteString("## Anti-patterns\n\n")
	b.WriteString("TODO: what this skill should explicitly avoid, if relevant.\n")
	return b.String()
}

// buildSkillEvalTOML renders a starter eval.toml in the format
// internal/ctxeval/skilleval.go's LoadSkillTasks reads: a trivially-passing
// example case (so the file is immediately loadable by `commandem measure
// --skill`, proving the wiring), which the author replaces with a case that
// targets this skill's SPECIFIC prescriptions -- a case a base model already
// passes measures nothing (the same lesson the builtin skills' own eval.toml
// files are written against).
func buildSkillEvalTOML(name string) string {
	return fmt.Sprintf(`# Measurement contract for the %s skill (commandem measure --skill).
# Each [[case]] becomes one paired A/B task: the bare prompt vs this skill's
# full SKILL.md prepended. Target a SPECIFIC prescription this skill makes --
# a case a base model already passes measures nothing. See
# internal/ctxeval/skilleval.go for the full case format (expect_contains /
# forbid_contains / expect_regex).

[[case]]
prompt = "In one sentence, what does the %s skill say to do?"
expect_contains = ["%s"]
`, name, name, name)
}

// skillTitleCase renders a kebab-case skill name as a title: "my-skill-name"
// -> "My Skill Name".
func skillTitleCase(name string) string {
	parts := strings.Split(name, "-")
	for i, p := range parts {
		if p == "" {
			continue
		}
		parts[i] = strings.ToUpper(p[:1]) + p[1:]
	}
	return strings.Join(parts, " ")
}
