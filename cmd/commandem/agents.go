package main

// `commandem agents` lists the `.claude/agents/*.md` files registered
// across commandem-tracked projects. Observation-only by design: the
// ROADMAP's agent-customization pillar is adoption-gated (no
// `.claude/agents` in any tracked repo today), so v1 SCAFFOLDS the
// surface without propagating. Once a project starts authoring
// agents -- the shared-core sample in examples/agents/reviewer.md
// is the documented starting point -- this verb already enumerates
// them; a later `commandem brief`-style propagation can land then,
// not before.
//
// Format we accept is the documented shared-core: YAML frontmatter
// with `name` + `description` required; `tools` + `model` optional.
// VS Code-specific superset keys (handoffs / target / mcp-servers
// / hooks / argument-hint / user-invocable) are accepted but not
// surfaced -- per the doctrine, claude ignores unknown frontmatter
// and the contract is author-to-shared-core.

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agentdef"
	"github.com/CommandemAI/commandem/internal/match"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/strutil"
)

type agentFile struct {
	Path        string   `json:"path"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Model       string   `json:"model,omitempty"`
	Tools       []string `json:"tools,omitempty"`
	// Source is "github" for a VS Code .github/agents/*.agent.md file; empty
	// means the editable .claude/agents/*.md set. ReadOnly mirrors it so a
	// consumer needs no knowledge of the source vocabulary.
	Source   string `json:"source,omitempty"`
	ReadOnly bool   `json:"read_only,omitempty"`
	// PersonaRole is the declared persona.role of the portable definition
	// (.commandem/agents/<stem>.*) this file was compiled from, matched by
	// file stem; empty when there is no such definition or it declares none.
	PersonaRole string `json:"persona_role,omitempty"`
}

// agentDefinitionRow is one portable commandem.agent definition of a project
// (.commandem/agents). Listed beside the engine files so a consumer (the
// operator-note cards) can read a tab's declared role without a second verb.
type agentDefinitionRow struct {
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	PersonaRole string `json:"persona_role,omitempty"`
	// PersonaLoadout is the optional persona.loadout default, "" when none.
	PersonaLoadout string `json:"persona_loadout,omitempty"`
	// RoutingRole is the model binding (`commandem roles`), NOT the persona.
	RoutingRole string `json:"routing_role,omitempty"`
	Engine      string `json:"engine,omitempty"`
}

type agentsProject struct {
	Project     string               `json:"project"`
	Dir         string               `json:"dir"`
	Agents      []agentFile          `json:"agents"`
	Definitions []agentDefinitionRow `json:"definitions,omitempty"`
}

// loadAgentDefinitionRows reads (never writes) the project's portable
// definitions. An unreadable or invalid definition is skipped, not fatal:
// the listing is a display surface and `agents --validate` owns diagnosis.
func loadAgentDefinitionRows(workingDir string) []agentDefinitionRow {
	if workingDir == "" {
		return nil
	}
	store := agentdef.OpenProject(workingDir)
	slugs, err := listProjectAgentSlugs(store.Dir())
	if err != nil {
		return nil
	}
	var rows []agentDefinitionRow
	for _, slug := range slugs {
		doc, err := store.LoadProject(slug)
		if err != nil {
			continue
		}
		d := doc.Definition
		rows = append(rows, agentDefinitionRow{
			Slug: d.Slug, Name: d.Name,
			PersonaRole:    string(agentdef.PersonaRoleOf(d)),
			PersonaLoadout: agentdef.PersonaLoadoutOf(d),
			RoutingRole:    d.Routing.Role,
			Engine:         string(d.Routing.Engine),
		})
	}
	return rows
}

func cmdAgents(cmd *cobra.Command, args []string) int {
	asJSON, _ := cmd.Flags().GetBool("json")

	if shared, _ := cmd.Flags().GetBool("shared"); shared {
		return cmdAgentsShared(cmd, args, asJSON)
	}

	// Rename mode: `commandem agents <project> --rename <old> --to <new>` renames
	// a subagent (its .md file + `name:` frontmatter) in one step -- how the
	// master orchestrator agent (Commander) gets a name of your choosing.
	if renameOld, _ := cmd.Flags().GetString("rename"); renameOld != "" {
		renameTo, _ := cmd.Flags().GetString("to")
		return renameAgent(args, renameOld, renameTo)
	}

	// Author modes for the Agents center (menubar Settings): create, edit,
	// delete a .claude/agents/*.md file. The menubar shells these rather than
	// writing markdown itself -- "the shell owns no business logic" holds for
	// agent authoring same as everything else; this is the one write path.
	// Read-only: print just the instructions body of one agent. The --json
	// listing never carries the body (it's the listing shape, name/
	// description/model/tools only), so the Agents-center edit sheet needs
	// this to pre-populate the instructions field without guessing at a
	// filesystem path the menubar shouldn't read directly.
	if showName, _ := cmd.Flags().GetString("show"); showName != "" {
		return showAgentInstructions(args, showName)
	}
	if createName, _ := cmd.Flags().GetString("create"); createName != "" {
		return createAgent(cmd, args, createName)
	}
	if editName, _ := cmd.Flags().GetString("edit"); editName != "" {
		return editAgent(cmd, args, editName)
	}
	if deleteName, _ := cmd.Flags().GetString("delete"); deleteName != "" {
		return deleteAgent(args, deleteName)
	}

	projects, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: load registry: %v\n", err)
		return 1
	}

	// Filter to one project if a pattern was supplied. matchProject
	// is the shared resolver in main.go; reuse so `commandem agents`
	// and `commandem open` agree on the same fuzzy lookup rules.
	if len(args) > 0 {
		ps := registry.ToProjects(projects)
		hit := matchProject(args[0], ps)
		if hit == nil {
			fmt.Fprintln(os.Stderr, match.NoProjectLine(args[0]))
			return 1
		}
		one := []registry.ProjectConfig{}
		for _, p := range projects {
			if p.Name == hit.Name {
				one = append(one, p)
				break
			}
		}
		projects = one
	}

	out := make([]agentsProject, 0, len(projects))
	for _, p := range projects {
		files, err := listAgentFiles(p.WorkingDir)
		if err != nil {
			fmt.Fprintf(os.Stderr,
				"commandem: %s: %v\n", p.Name, err)
			continue
		}
		defs := loadAgentDefinitionRows(p.WorkingDir)
		roleBySlug := make(map[string]string, len(defs))
		for _, d := range defs {
			roleBySlug[d.Slug] = d.PersonaRole
		}
		for i := range files {
			stem := strings.TrimSuffix(strings.TrimSuffix(filepath.Base(files[i].Path), ".md"), ".agent")
			files[i].PersonaRole = roleBySlug[stem]
		}
		if withShared, _ := cmd.Flags().GetBool("with-shared"); withShared {
			files = mergeSharedAgents(files)
		}
		out = append(out, agentsProject{
			Project: p.Name, Dir: p.WorkingDir, Agents: files, Definitions: defs,
		})
	}

	if asJSON {
		return emitJSON(out)
	}
	return writeAgentsTable(out)
}

// loadAgentFiles enumerates <workingDir>/.claude/agents/*.md and
// parses the shared-core frontmatter (name, description, model).
// Missing dir is not an error -- it just yields an empty slice,
// which is the common case while adoption is in progress.
func loadAgentFiles(workingDir string) ([]agentFile, error) {
	if workingDir == "" {
		return nil, nil
	}
	return loadAgentFilesDir(filepath.Join(workingDir, ".claude", "agents"))
}

// loadAgentFilesDir is loadAgentFiles for one explicit directory (a project's
// .claude/agents or the shared persona library). A missing directory is empty.
func loadAgentFilesDir(dir string) ([]agentFile, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read %s: %w", dir, err)
	}
	var out []agentFile
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		full := filepath.Join(dir, e.Name())
		data, err := os.ReadFile(full)
		if err != nil {
			continue
		}
		out = append(out, parseAgentFrontmatter(full, data))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// loadGitHubAgentFiles enumerates VS Code's workspace custom agents,
// <workingDir>/.github/agents/*.agent.md. They share the frontmatter shape
// parseAgentFrontmatter reads (VS Code also reads .claude/agents directly),
// so they list alongside ours, but they are READ-ONLY here: every write path
// resolves through loadAgentFiles, which never sees this directory.
func loadGitHubAgentFiles(workingDir string) ([]agentFile, error) {
	if workingDir == "" {
		return nil, nil
	}
	dir := filepath.Join(workingDir, ".github", "agents")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read %s: %w", dir, err)
	}
	var out []agentFile
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".agent.md") {
			continue
		}
		full := filepath.Join(dir, e.Name())
		data, err := os.ReadFile(full)
		if err != nil {
			continue
		}
		af := parseAgentFrontmatter(full, data)
		af.Source, af.ReadOnly = "github", true
		out = append(out, af)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// listAgentFiles is the listing set: the editable .claude agents, then any
// .github agent whose name no .claude agent already uses. A .claude file of
// the same name wins, so creating one is how a VS Code agent becomes editable.
func listAgentFiles(workingDir string) ([]agentFile, error) {
	own, err := loadAgentFiles(workingDir)
	if err != nil {
		return nil, err
	}
	gh, err := loadGitHubAgentFiles(workingDir)
	if err != nil {
		return own, err
	}
	taken := make(map[string]bool, len(own))
	for _, a := range own {
		taken[strings.ToLower(a.Name)] = true
	}
	for _, a := range gh {
		if !taken[strings.ToLower(a.Name)] {
			own = append(own, a)
		}
	}
	return own, nil
}

// parseAgentFrontmatter pulls the YAML-ish frontmatter from one
// agent file. The format is documented as YAML, but commandem's
// reader stays minimal -- it pulls `name`, `description`, and
// `model` line-by-line so we don't take a yaml dep for one verb's
// listing surface. Description may be multi-line via "key: |"; we
// fold those into one line for the listing view.
//
// The fallback name is the filename without `.md` so a missing-name
// file still lists usefully (and is an obvious frontmatter mistake
// the user can fix).
func parseAgentFrontmatter(path string, data []byte) agentFile {
	base := filepath.Base(path)
	stem := strings.TrimSuffix(strings.TrimSuffix(base, ".md"), ".agent")
	af := agentFile{Path: path, Name: stem}
	s := string(data)
	if !strings.HasPrefix(s, "---") {
		return af
	}
	rest := s[3:]
	// Trim a leading newline so we can split on the closing "---".
	rest = strings.TrimLeft(rest, "\r\n")
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return af
	}
	fm := rest[:end]
	var descBlock strings.Builder
	inDescBlock := false
	inToolsList := false
	for _, line := range strings.Split(fm, "\n") {
		trim := strings.TrimSpace(line)
		if inDescBlock {
			if trim == "" {
				continue // a paragraph break inside the block, not its end
			}
			if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
				if descBlock.Len() > 0 {
					descBlock.WriteString(" ")
				}
				descBlock.WriteString(strings.TrimSpace(line))
				continue
			}
			inDescBlock = false
		}
		if inToolsList {
			if strings.HasPrefix(trim, "- ") {
				if t := unquoteScalar(strings.TrimPrefix(trim, "-")); t != "" {
					af.Tools = append(af.Tools, t)
				}
				continue
			}
			inToolsList = false
		}
		switch {
		case strings.HasPrefix(trim, "name:"):
			af.Name = strings.TrimSpace(strings.TrimPrefix(trim, "name:"))
		case strings.HasPrefix(trim, "description:"):
			v := strings.TrimSpace(strings.TrimPrefix(trim, "description:"))
			// "-" is YAML's strip-chomping indicator (>- / |-), used by
			// internal/skill/skill.go's own builtin frontmatter parser and by
			// this verb's `skills new` scaffold (buildSkillMarkdown) -- without
			// it, a scaffolded skill's own description silently listed as the
			// literal "-" indicator instead of its text.
			if v == "|" || v == ">" || v == "|-" || v == ">-" {
				inDescBlock = true
				continue
			}
			af.Description = unquoteScalar(v)
		case strings.HasPrefix(trim, "model:"):
			af.Model = unquoteScalar(strings.TrimPrefix(trim, "model:"))
		case strings.HasPrefix(trim, "tools:"):
			v := strings.TrimSpace(strings.TrimPrefix(trim, "tools:"))
			if v == "" {
				// Block list form: tools:\n  - Read\n  - Edit
				inToolsList = true
			} else {
				// Inline form: tools: Read, Edit, Bash -- or VS Code's flow
				// sequence, tools: ['search', 'fetch'].
				v = strings.TrimSuffix(strings.TrimPrefix(v, "["), "]")
				for _, t := range strings.Split(v, ",") {
					if t = unquoteScalar(t); t != "" {
						af.Tools = append(af.Tools, t)
					}
				}
			}
		}
	}
	if af.Description == "" && descBlock.Len() > 0 {
		af.Description = descBlock.String()
	}
	return af
}

// normalizeAgentName lowercases and kebab-cases a display name into a valid
// subagent identifier (the invocation name + the filename stem): [a-z0-9-],
// collapsed dashes, no leading/trailing dash. "Commander" -> "commander",
// "My Helper!" -> "my-helper".
func normalizeAgentName(s string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			prevDash = false
		case r == ' ' || r == '-' || r == '_':
			if !prevDash && b.Len() > 0 {
				b.WriteByte('-')
				prevDash = true
			}
		}
	}
	return strings.Trim(b.String(), "-")
}

// renameAgent renames a subagent in <project>/.claude/agents: it finds the file
// by its old name (filename stem or `name:` frontmatter), rewrites the `name:`
// line to the normalized new name, and moves the file to <new>.md. Prose is left
// untouched. Refuses if the target already exists.
func renameAgent(args []string, old, to string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem agents <project> --rename <old> --to <new>")
		return 2
	}
	if strings.TrimSpace(to) == "" {
		fmt.Fprintln(os.Stderr, "commandem: --rename requires --to <new-name>.")
		return 2
	}
	newName := normalizeAgentName(to)
	if newName == "" {
		fmt.Fprintf(os.Stderr, "commandem: %q is not a usable agent name (need letters/digits).\n", to)
		return 2
	}

	projects, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: load registry: %v\n", err)
		return 1
	}
	hit := matchProject(args[0], registry.ToProjects(projects))
	if hit == nil {
		return 1
	}
	// A commandem.agent definition is renamed together with its generated
	// files; the legacy frontmatter-only path below only knows .claude/agents.
	if slug, backed, err := definitionBacked(hit.WorkingDir, old); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	} else if backed {
		return renameDefinitionBacked(hit, slug, to)
	}
	dir := filepath.Join(hit.WorkingDir, ".claude", "agents")

	// Locate the agent: exact <old>.md first, else a file whose frontmatter
	// name matches old.
	oldSlug := normalizeAgentName(old)
	oldPath := filepath.Join(dir, oldSlug+".md")
	if _, err := os.Stat(oldPath); err != nil {
		files, _ := loadAgentFiles(hit.WorkingDir)
		oldPath = ""
		for _, f := range files {
			if strings.EqualFold(f.Name, old) || strings.EqualFold(f.Name, oldSlug) {
				oldPath = f.Path
				break
			}
		}
		if oldPath == "" {
			fmt.Fprintf(os.Stderr, "commandem: no agent %q in %s/.claude/agents.\n", old, hit.Name)
			return 1
		}
	}

	newPath := filepath.Join(dir, newName+".md")
	if newPath != oldPath {
		if _, err := os.Stat(newPath); err == nil {
			fmt.Fprintf(os.Stderr, "commandem: an agent named %q already exists; pick another name.\n", newName)
			return 1
		}
	}

	data, err := os.ReadFile(oldPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: read %s: %v\n", oldPath, err)
		return 1
	}
	updated, changed := rewriteAgentNameField(string(data), newName)
	if !changed {
		fmt.Fprintf(os.Stderr, "commandem: %s has no `name:` frontmatter to rewrite.\n", filepath.Base(oldPath))
		return 1
	}
	if err := store.WriteAtomic(newPath, []byte(updated), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: write %s: %v\n", newPath, err)
		return 1
	}
	if newPath != oldPath {
		if err := os.Remove(oldPath); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: warning: wrote %s but could not remove old %s: %v\n",
				filepath.Base(newPath), filepath.Base(oldPath), err)
		}
	}
	fmt.Printf("Renamed agent to %q in %s (invoke it as `%s`).\n", newName, hit.Name, newName)
	return 0
}

// rewriteAgentNameField replaces the value of the first top-level `name:` line
// in the YAML frontmatter with newName, preserving everything else byte for
// byte. Returns whether a name line was found.
func rewriteAgentNameField(content, newName string) (string, bool) {
	lines := strings.Split(content, "\n")
	inFront := false
	for i, line := range lines {
		if strings.TrimSpace(line) == "---" {
			if !inFront {
				inFront = true
				continue
			}
			break // end of frontmatter without a name line
		}
		if inFront && strings.HasPrefix(line, "name:") {
			lines[i] = "name: " + newName
			return strings.Join(lines, "\n"), true
		}
	}
	return content, false
}

// buildAgentMarkdown renders a new .claude/agents/*.md file: YAML frontmatter
// (name, description as a "|" block so multi-line descriptions are never
// truncated, optional tools list, optional model) followed by the free-form
// instructions body. Pure and tested so the Agents-center UI's "create" and
// "duplicate" actions share one byte-exact writer with no drift between them.
func buildAgentMarkdown(name, description, model string, tools []string, instructions string) string {
	var b strings.Builder
	b.WriteString("---\n")
	fmt.Fprintf(&b, "name: %s\n", name)
	b.WriteString("description: |\n")
	for _, line := range strings.Split(strings.TrimRight(description, "\n"), "\n") {
		fmt.Fprintf(&b, "  %s\n", line)
	}
	if len(tools) > 0 {
		b.WriteString("tools:\n")
		for _, t := range tools {
			fmt.Fprintf(&b, "  - %s\n", t)
		}
	}
	if model != "" {
		fmt.Fprintf(&b, "model: %s\n", model)
	}
	b.WriteString("---\n\n")
	b.WriteString(strings.TrimRight(instructions, "\n"))
	b.WriteString("\n")
	return b.String()
}

// createAgent writes a new .claude/agents/<name>.md. Refuses if an agent by
// that name already exists in the project (use --edit to change one).
func createAgent(cmd *cobra.Command, args []string, rawName string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem agents <project> --create <name> [flags]")
		return 2
	}
	name := normalizeAgentName(rawName)
	if name == "" {
		fmt.Fprintf(os.Stderr, "commandem: %q is not a usable agent name (need letters/digits).\n", rawName)
		return 2
	}
	projects, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: load registry: %v\n", err)
		return 1
	}
	hit := matchProject(args[0], registry.ToProjects(projects))
	if hit == nil {
		return 1
	}
	dir := filepath.Join(hit.WorkingDir, ".claude", "agents")
	path := filepath.Join(dir, name+".md")
	if taken, _ := agentNameTaken(hit.WorkingDir, name); taken {
		fmt.Fprintf(os.Stderr, "commandem: an agent named %q already exists in %s; use --edit to change it.\n", name, hit.Name)
		return 1
	}
	description, _ := cmd.Flags().GetString("description")
	model, _ := cmd.Flags().GetString("model")
	toolsRaw, _ := cmd.Flags().GetString("tools")
	instructions, _ := cmd.Flags().GetString("instructions")
	content := buildAgentMarkdown(name, description, model, splitTools(toolsRaw), instructions)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: create %s: %v\n", dir, err)
		return 1
	}
	if err := store.WriteAtomic(path, []byte(content), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: write %s: %v\n", path, err)
		return 1
	}
	fmt.Printf("Created agent %q in %s (invoke it as `%s`).\n", name, hit.Name, name)
	return 0
}

// editAgent rewrites the frontmatter fields the caller supplied (flags left
// empty leave that field unchanged) and, if --instructions is given, replaces
// the body. Unlike createAgent this only touches what was asked for, so a UI
// that wants to change just the model doesn't need to resend the whole file.
func editAgent(cmd *cobra.Command, args []string, rawName string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem agents <project> --edit <name> [flags]")
		return 2
	}
	projects, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: load registry: %v\n", err)
		return 1
	}
	hit := matchProject(args[0], registry.ToProjects(projects))
	if hit == nil {
		return 1
	}
	path, existing, err := findEditableAgentFile(hit.WorkingDir, rawName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: read %s: %v\n", path, err)
		return 1
	}
	content := applyAgentEditFlags(cmd, string(raw))
	if err := store.WriteAtomic(path, []byte(content), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: write %s: %v\n", path, err)
		return 1
	}
	fmt.Printf("Updated agent %q in %s.\n", existing.Name, hit.Name)
	return 0
}

// applyAgentEditFlags applies the --description/--model/--tools/--instructions
// flags the caller actually set to an agent file's content; unset flags leave
// their field alone. Shared by the project and the shared-library edit paths.
func applyAgentEditFlags(cmd *cobra.Command, content string) string {
	if cmd.Flags().Changed("description") {
		v, _ := cmd.Flags().GetString("description")
		content = replaceFrontmatterField(content, "description", descriptionFieldLines(v))
	}
	if cmd.Flags().Changed("model") {
		v, _ := cmd.Flags().GetString("model")
		content = replaceFrontmatterField(content, "model", scalarFieldLines("model", v))
	}
	if cmd.Flags().Changed("tools") {
		v, _ := cmd.Flags().GetString("tools")
		content = replaceFrontmatterField(content, "tools", toolsFieldLines(splitTools(v)))
	}
	if cmd.Flags().Changed("instructions") {
		v, _ := cmd.Flags().GetString("instructions")
		content = replaceAgentBody(content, v)
	}
	return content
}

// frontmatterFieldBounds returns the [start, end) line range key's entry
// occupies within the frontmatter (exclusive of the "---" delimiters bounded
// by frontStart/frontEnd): the top-level "key:" line plus its continuation.
// Continuation is every following line that is indented, blank lines that
// sit BETWEEN indented lines (a "|" block keeps its paragraph breaks), and,
// when the key has no inline value, column-0 "- item" lines -- the YAML
// block-sequence form parseAgentFrontmatter also accepts. Missing either of
// the last two left stale lines behind on an edit: an orphaned paragraph
// joined the new description, and stale "- Read" lines re-parsed into the
// new tools list, silently keeping tools the edit meant to remove.
// Trailing blank lines before the next key are not consumed. Returns
// (-1, -1) if key has no top-level entry.
func frontmatterFieldBounds(lines []string, frontStart, frontEnd int, key string) (int, int) {
	prefix := key + ":"
	for i := frontStart; i < frontEnd; i++ {
		if !strings.HasPrefix(lines[i], prefix) {
			continue
		}
		blockSeq := strings.TrimSpace(strings.TrimPrefix(lines[i], prefix)) == ""
		end := i + 1
		for j := i + 1; j < frontEnd; j++ {
			line := lines[j]
			switch {
			case strings.TrimSpace(line) == "":
				continue // provisional; kept only if more continuation follows
			case strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t"):
				end = j + 1
				continue
			case blockSeq && (line == "-" || strings.HasPrefix(line, "- ")):
				end = j + 1
				continue
			}
			break
		}
		return i, end
	}
	return -1, -1
}

// replaceFrontmatterField splices newLines in place of key's existing entry
// (found via frontmatterFieldBounds), or inserts them just before the
// closing "---" if key is absent, or removes the entry entirely if newLines
// is empty. Lines outside that span -- including keys this parser never
// surfaces, like VS Code's handoffs/target/mcp-servers -- are left as they
// were. This is not a YAML parser: the span rule covers the subset agent
// files use (scalars, "|"/">" blocks, block lists, indented mappings), and
// an exotic construct outside it could still be mis-bounded.
// A file with no closed frontmatter block is returned unchanged -- refusing
// to guess at one rather than corrupting a hand-edited file.
func replaceFrontmatterField(content, key string, newLines []string) string {
	lines := strings.Split(content, "\n")
	frontStart, frontEnd := -1, -1
	inFront := false
	for i, line := range lines {
		if strings.TrimSpace(line) != "---" {
			continue
		}
		if !inFront {
			inFront = true
			frontStart = i + 1
			continue
		}
		frontEnd = i
		break
	}
	if frontEnd < 0 {
		return content
	}
	start, end := frontmatterFieldBounds(lines, frontStart, frontEnd, key)
	var out []string
	if start >= 0 {
		out = append(out, lines[:start]...)
		out = append(out, newLines...)
		out = append(out, lines[end:]...)
	} else {
		out = append(out, lines[:frontEnd]...)
		out = append(out, newLines...)
		out = append(out, lines[frontEnd:]...)
	}
	return strings.Join(out, "\n")
}

// descriptionFieldLines renders the "|" block form createAgent already uses,
// so an edited description stays byte-structurally consistent with a
// freshly created one. An empty value removes the field (newLines == nil).
func descriptionFieldLines(value string) []string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	out := []string{"description: |"}
	for _, line := range strings.Split(strings.TrimRight(value, "\n"), "\n") {
		out = append(out, "  "+line)
	}
	return out
}

// scalarFieldLines renders "key: value" as one line, or removes the field
// (nil) if value is empty.
func scalarFieldLines(key, value string) []string {
	if value == "" {
		return nil
	}
	return []string{key + ": " + value}
}

// toolsFieldLines renders the list form examples/agents/reviewer.md
// documents, or removes the field (nil) if tools is empty.
func toolsFieldLines(tools []string) []string {
	if len(tools) == 0 {
		return nil
	}
	out := []string{"tools:"}
	for _, t := range tools {
		out = append(out, "  - "+t)
	}
	return out
}

// replaceAgentBody swaps everything after the closing "---" for newBody,
// leaving the entire frontmatter block -- known fields, unknown fields,
// comments, whatever a hand-author put there -- completely untouched. A
// file with no closed frontmatter block is returned unchanged.
func replaceAgentBody(content, newBody string) string {
	if !strings.HasPrefix(content, "---") {
		return content
	}
	rest := strings.TrimLeft(content[3:], "\r\n")
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return content
	}
	head := content[:len(content)-len(rest)+end+4] // up through the closing "---"
	return head + "\n\n" + strings.TrimRight(newBody, "\n") + "\n"
}

// showAgentInstructions prints ONLY the instructions body (everything after
// the frontmatter) to stdout -- no frontmatter, no trailing newline noise
// beyond what the file itself has. Read-only; writes nothing.
func showAgentInstructions(args []string, rawName string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem agents <project> --show <name>")
		return 2
	}
	projects, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: load registry: %v\n", err)
		return 1
	}
	hit := matchProject(args[0], registry.ToProjects(projects))
	if hit == nil {
		return 1
	}
	path, _, err := findAgentFileForRead(hit.WorkingDir, rawName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: read %s: %v\n", path, err)
		return 1
	}
	fmt.Print(bodyAfterFrontmatter(string(raw)))
	return 0
}

// deleteAgent removes an agent's .md file.
func deleteAgent(args []string, rawName string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem agents <project> --delete <name>")
		return 2
	}
	projects, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: load registry: %v\n", err)
		return 1
	}
	hit := matchProject(args[0], registry.ToProjects(projects))
	if hit == nil {
		return 1
	}
	if slug, backed, err := definitionBacked(hit.WorkingDir, rawName); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	} else if backed {
		return deleteDefinitionBacked(hit, slug)
	}
	path, existing, err := findEditableAgentFile(hit.WorkingDir, rawName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if err := os.Remove(path); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: delete %s: %v\n", path, err)
		return 1
	}
	fmt.Printf("Deleted agent %q from %s.\n", existing.Name, hit.Name)
	return 0
}

// findAgentFile locates an agent by filename stem or frontmatter name,
// the same lookup renameAgent already uses -- factored out so create/edit/
// delete/rename agree on what "an agent named X" means.
func findAgentFile(workingDir, name string) (string, agentFile, error) {
	slug := normalizeAgentName(name)
	path := filepath.Join(workingDir, ".claude", "agents", slug+".md")
	if _, err := os.Stat(path); err == nil {
		data, err := os.ReadFile(path)
		if err != nil {
			return "", agentFile{}, err
		}
		return path, parseAgentFrontmatter(path, data), nil
	}
	files, _ := loadAgentFiles(workingDir)
	for _, f := range files {
		if strings.EqualFold(f.Name, name) || strings.EqualFold(f.Name, slug) {
			return f.Path, f, nil
		}
	}
	return "", agentFile{}, fmt.Errorf("no agent %q found", name)
}

// findEditableAgentFile is findAgentFile for the write paths, with an error
// that names the cause when the target exists but is a read-only VS Code
// agent: the listing shows it, so "not found" would contradict what the
// user just saw.
func findEditableAgentFile(workingDir, name string) (string, agentFile, error) {
	path, af, err := findAgentFile(workingDir, name)
	if err == nil {
		return path, af, nil
	}
	if p, ro, rerr := findAgentFileForRead(workingDir, name); rerr == nil && ro.ReadOnly {
		rel, relErr := filepath.Rel(workingDir, p)
		if relErr != nil {
			rel = p
		}
		return "", agentFile{}, fmt.Errorf("agent %q is a read-only VS Code agent (%s); "+
			"create a .claude/agents copy to edit it (commandem agents <project> --create <name>)", ro.Name, rel)
	}
	return "", agentFile{}, err
}

// findAgentFileForRead is findAgentFile plus the read-only .github agents,
// for --show only. Edit, delete and rename keep using findAgentFile, so a
// VS Code agent can be viewed but never rewritten through this verb.
func findAgentFileForRead(workingDir, name string) (string, agentFile, error) {
	path, af, err := findAgentFile(workingDir, name)
	if err == nil {
		return path, af, nil
	}
	gh, _ := loadGitHubAgentFiles(workingDir)
	slug := normalizeAgentName(name)
	for _, f := range gh {
		if strings.EqualFold(f.Name, name) || strings.EqualFold(f.Name, slug) {
			return f.Path, f, nil
		}
	}
	return "", agentFile{}, err
}

// unquoteScalar trims whitespace and one layer of matching YAML quotes.
func unquoteScalar(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		s = s[1 : len(s)-1]
	}
	return strings.TrimSpace(s)
}

// splitTools parses a comma-separated --tools flag value into a clean list.
func splitTools(raw string) []string {
	var out []string
	for _, t := range strings.Split(raw, ",") {
		if t = strings.TrimSpace(t); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// bodyAfterFrontmatter returns everything after the closing "---" of the
// frontmatter block, trimmed of leading blank lines -- i.e. the instructions
// text editAgent should preserve when the caller didn't pass --instructions.
func bodyAfterFrontmatter(content string) string {
	if !strings.HasPrefix(content, "---") {
		return strings.TrimSpace(content)
	}
	rest := strings.TrimLeft(content[3:], "\r\n")
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return strings.TrimSpace(content)
	}
	after := rest[end+4:]
	return strings.TrimLeft(after, "\r\n")
}

func writeAgentsTable(rows []agentsProject) int {
	if len(rows) == 0 {
		fmt.Println("(no projects in the commandem registry)")
		return 0
	}
	total := 0
	for _, p := range rows {
		fmt.Printf("=== %s (%s) ===\n", p.Project, p.Dir)
		if len(p.Agents) == 0 {
			fmt.Println("  (no .claude/agents/*.md or .github/agents/*.agent.md yet)")
			fmt.Println()
			continue
		}
		for _, a := range p.Agents {
			fmt.Printf("  %-20s  %s\n", a.Name, oneLine(a.Description))
			rel, err := filepath.Rel(p.Dir, a.Path)
			if err == nil {
				fmt.Printf("    %s", rel)
			} else {
				fmt.Printf("    %s", a.Path)
			}
			if a.Model != "" {
				fmt.Printf("  (model: %s)", a.Model)
			}
			if len(a.Tools) > 0 {
				fmt.Printf("  (tools: %s)", strings.Join(a.Tools, ", "))
			}
			if a.ReadOnly {
				fmt.Print("  (read-only, VS Code)")
			}
			fmt.Println()
		}
		total += len(p.Agents)
		fmt.Println()
	}
	fmt.Printf("%d agent file(s) across %d project(s).\n", total, len(rows))
	fmt.Println("To author a new one, see examples/agents/reviewer.md " +
		"in the commandem repo for the documented shared-core shape.")
	return 0
}

func oneLine(s string) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) > 80 {
		s = strutil.Ellipsis(s, 77)
	}
	return s
}
