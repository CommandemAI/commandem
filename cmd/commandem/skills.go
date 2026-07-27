package main

// `commandem skills` lists Claude Code SKILLS -- `.claude/skills/<name>/
// SKILL.md` capability packages the agent loads on demand -- across every
// commandem-tracked project, plus the user-level set (~/.claude/skills)
// every session sees. Observation-only v1, the `commandem agents` pattern:
// ROUTE-NEVER-REBUILD means commandem never runs skills (claude/codex load
// them natively); the layer-above value is the CROSS-FLEET view a
// single-repo agent structurally cannot have -- which repos carry which
// skills, where the fleet has drifted -- and, next, distribution
// (brief-style install/sync) and measurement (`commandem measure` A/Bs a
// skill's actual lift per model; "measured, not stockpiled").
//
// Skills vs recipes, precisely: a recipe is a TASK commandem dispatches (a
// prompt template rendered once with project context); a skill is a
// CAPABILITY the agent carries in-repo and loads when relevant. The two
// libraries are complementary; neither replaces the other.
//
// Frontmatter contract: SKILL.md carries YAML frontmatter with `name` +
// `description` (the same shared-core shape as agents; claude ignores
// unknown keys). The agents verb's minimal line-based reader is reused --
// no yaml dep for a listing surface.

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/registry"
)

type skillFile struct {
	Path        string `json:"path"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// Resources counts bundled files beside SKILL.md (scripts, references)
	// -- a quick signal that a skill is a package, not just instructions.
	Resources int `json:"resources"`
}

type skillsProject struct {
	Project string      `json:"project"`
	Dir     string      `json:"dir"`
	Skills  []skillFile `json:"skills"`
}

type skillsOutput struct {
	// User-level skills (~/.claude/skills) apply to EVERY session on this
	// machine, so they are their own section, not attributed to a project.
	User     []skillFile     `json:"user"`
	Projects []skillsProject `json:"projects"`
}

func cmdSkills(cmd *cobra.Command, args []string) int {
	asJSON, _ := cmd.Flags().GetBool("json")

	projects, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: load registry: %v\n", err)
		return 1
	}
	if len(args) > 0 {
		ps := registry.ToProjects(projects)
		hit := matchProject(args[0], ps)
		if hit == nil {
			fmt.Fprintf(os.Stderr, "commandem: no project matched %q\n", args[0])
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

	var out skillsOutput
	if home, err := os.UserHomeDir(); err == nil {
		out.User, _ = loadSkillDirs(filepath.Join(home, ".claude", "skills"))
	}
	for _, p := range projects {
		files, err := loadSkillDirs(filepath.Join(p.WorkingDir, ".claude", "skills"))
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %s: %v\n", p.Name, err)
			continue
		}
		out.Projects = append(out.Projects, skillsProject{
			Project: p.Name, Dir: p.WorkingDir, Skills: files,
		})
	}

	if asJSON {
		return emitJSON(out)
	}
	return writeSkillsTable(out)
}

// loadSkillDirs enumerates <dir>/<name>/SKILL.md packages. A missing dir is
// the common case, not an error.
func loadSkillDirs(dir string) ([]skillFile, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read %s: %w", dir, err)
	}
	var out []skillFile
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		skillDir := filepath.Join(dir, e.Name())
		md := filepath.Join(skillDir, "SKILL.md")
		data, err := os.ReadFile(md)
		if err != nil {
			continue // a dir without SKILL.md is not a skill
		}
		af := parseAgentFrontmatter(md, data)
		if af.Name == "SKILL" { // filename fallback fired; use the dir name
			af.Name = e.Name()
		}
		res := 0
		if inner, err := os.ReadDir(skillDir); err == nil {
			for _, f := range inner {
				if f.Name() != "SKILL.md" {
					res++
				}
			}
		}
		out = append(out, skillFile{
			Path: md, Name: af.Name, Description: af.Description, Resources: res,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func writeSkillsTable(out skillsOutput) int {
	if len(out.User) > 0 {
		fmt.Println("=== User skills (~/.claude/skills, every session) ===")
		for _, s := range out.User {
			printSkillRow(s, "")
		}
		fmt.Println()
	}
	total := len(out.User)
	for _, p := range out.Projects {
		fmt.Printf("=== %s (%s) ===\n", p.Project, p.Dir)
		if len(p.Skills) == 0 {
			fmt.Println("  (no .claude/skills yet)")
			fmt.Println()
			continue
		}
		for _, s := range p.Skills {
			printSkillRow(s, p.Dir)
		}
		total += len(p.Skills)
		fmt.Println()
	}
	fmt.Printf("%d skill(s) across %d project(s) + user level.\n",
		total, len(out.Projects))
	return 0
}

func printSkillRow(s skillFile, baseDir string) {
	fmt.Printf("  %-24s  %s\n", s.Name, oneLine(s.Description))
	loc := s.Path
	if baseDir != "" {
		if rel, err := filepath.Rel(baseDir, s.Path); err == nil {
			loc = rel
		}
	}
	if s.Resources > 0 {
		fmt.Printf("    %s  (+%d bundled file(s))\n", loc, s.Resources)
	} else {
		fmt.Printf("    %s\n", loc)
	}
}
