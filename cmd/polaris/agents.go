package main

// `polaris agents` lists the `.claude/agents/*.md` files registered
// across polaris-tracked projects. Observation-only by design: the
// ROADMAP's agent-customization pillar is adoption-gated (no
// `.claude/agents` in any tracked repo today), so v1 SCAFFOLDS the
// surface without propagating. Once a project starts authoring
// agents -- the shared-core sample in examples/agents/reviewer.md
// is the documented starting point -- this verb already enumerates
// them; a later `polaris brief`-style propagation can land then,
// not before.
//
// Format we accept is the documented shared-core: YAML frontmatter
// with `name` + `description` required; `tools` + `model` optional.
// VS Code-specific superset keys (handoffs / target / mcp-servers
// / hooks / argument-hint / user-invocable) are accepted but not
// surfaced -- per the doctrine, claude ignores unknown frontmatter
// and the contract is author-to-shared-core.

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/example-org/private-repo/internal/registry"
)

type agentFile struct {
	Path        string `json:"path"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Model       string `json:"model,omitempty"`
}

type agentsProject struct {
	Project string      `json:"project"`
	Dir     string      `json:"dir"`
	Agents  []agentFile `json:"agents"`
}

func cmdAgents(args []string) int {
	flagSet := flag.NewFlagSet("agents", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(),
			"Usage: polaris agents [<pattern>] [--json]")
		fmt.Fprintln(flagSet.Output(),
			"  Lists `.claude/agents/*.md` files across polaris-tracked projects.")
		fmt.Fprintln(flagSet.Output(),
			"  No <pattern>: every registered project; with <pattern>: that one.")
		flagSet.PrintDefaults()
	}
	asJSON := flagSet.Bool("json", false, "Emit machine-readable JSON.")
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	projects, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: load registry: %v\n", err)
		return 1
	}

	// Filter to one project if a pattern was supplied. matchProject
	// is the shared resolver in main.go; reuse so `polaris agents`
	// and `polaris open` agree on the same fuzzy lookup rules.
	if rest := flagSet.Args(); len(rest) > 0 {
		ps := registry.ToProjects(projects)
		hit := matchProject(rest[0], ps)
		if hit == nil {
			fmt.Fprintf(os.Stderr, "polaris: no project matched %q\n", rest[0])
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
		files, err := loadAgentFiles(p.WorkingDir)
		if err != nil {
			fmt.Fprintf(os.Stderr,
				"polaris: %s: %v\n", p.Name, err)
			continue
		}
		out = append(out, agentsProject{
			Project: p.Name, Dir: p.WorkingDir, Agents: files,
		})
	}

	if *asJSON {
		return writeJSON(out)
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
	dir := filepath.Join(workingDir, ".claude", "agents")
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

// parseAgentFrontmatter pulls the YAML-ish frontmatter from one
// agent file. The format is documented as YAML, but polaris's
// reader stays minimal -- it pulls `name`, `description`, and
// `model` line-by-line so we don't take a yaml dep for one verb's
// listing surface. Description may be multi-line via "key: |"; we
// fold those into one line for the listing view.
//
// The fallback name is the filename without `.md` so a missing-name
// file still lists usefully (and is an obvious frontmatter mistake
// the user can fix).
func parseAgentFrontmatter(path string, data []byte) agentFile {
	af := agentFile{Path: path, Name: strings.TrimSuffix(filepath.Base(path), ".md")}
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
	for _, line := range strings.Split(fm, "\n") {
		trim := strings.TrimSpace(line)
		if inDescBlock {
			if strings.HasPrefix(line, "  ") || strings.HasPrefix(line, "\t") {
				if descBlock.Len() > 0 {
					descBlock.WriteString(" ")
				}
				descBlock.WriteString(strings.TrimSpace(line))
				continue
			}
			inDescBlock = false
		}
		switch {
		case strings.HasPrefix(trim, "name:"):
			af.Name = strings.TrimSpace(strings.TrimPrefix(trim, "name:"))
		case strings.HasPrefix(trim, "description:"):
			v := strings.TrimSpace(strings.TrimPrefix(trim, "description:"))
			if v == "|" || v == ">" {
				inDescBlock = true
				continue
			}
			af.Description = v
		case strings.HasPrefix(trim, "model:"):
			af.Model = strings.TrimSpace(strings.TrimPrefix(trim, "model:"))
		}
	}
	if af.Description == "" && descBlock.Len() > 0 {
		af.Description = descBlock.String()
	}
	return af
}

func writeAgentsTable(rows []agentsProject) int {
	if len(rows) == 0 {
		fmt.Println("(no projects in the polaris registry)")
		return 0
	}
	total := 0
	for _, p := range rows {
		fmt.Printf("=== %s (%s) ===\n", p.Project, p.Dir)
		if len(p.Agents) == 0 {
			fmt.Println("  (no .claude/agents/*.md yet)")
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
			fmt.Println()
		}
		total += len(p.Agents)
		fmt.Println()
	}
	fmt.Printf("%d agent file(s) across %d project(s).\n", total, len(rows))
	fmt.Println("To author a new one, see examples/agents/reviewer.md " +
		"in the polaris repo for the documented shared-core shape.")
	return 0
}

func oneLine(s string) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) > 80 {
		s = s[:77] + "..."
	}
	return s
}

// writeJSON renders v to stdout as one JSON document. Stays local
// to the agents verb so it doesn't compete with the more specialized
// JSON encoders other verbs already have.
func writeJSON(v any) int {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		fmt.Fprintf(os.Stderr, "polaris: encode json: %v\n", err)
		return 1
	}
	return 0
}
