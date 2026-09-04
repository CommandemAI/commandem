package main

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/CommandemAI/commandem/internal/memory"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/workspace"
)

// A workspace bundle is a portable, self-describing snapshot of ONE workspace's
// coordination state: the workspace definition, each member project's registry
// entry (name/dir/tags/commands/icon) and full roadmap (milestones + phases +
// comment threads), and the cross-project memory lessons scoped to those
// projects. It is JSON (git-friendly, diffable, small) -- the "hand a client
// their workspace / archive a finished set / move one workspace to another
// machine" artifact `backup` (all-or-nothing) could not produce.
//
// Chats/transcripts are DELIBERATELY out of this v1: they are large (GBs) and
// sensitive, so they belong in an opt-in tar.gz variant, tracked separately.
const workspaceBundleFormat = "commandem.workspace.bundle"

type workspaceBundle struct {
	Format     string               `json:"format"`
	Version    int                  `json:"version"`
	ExportedAt string               `json:"exported_at"`
	Workspace  *workspace.Workspace `json:"workspace"`
	Projects   []bundleProject      `json:"projects"`
	Memory     []memory.Entry       `json:"memory,omitempty"`
}

type bundleProject struct {
	Name          string               `json:"name"`
	WorkingDir    string               `json:"working_dir"`
	IconEmoji     string               `json:"icon_emoji,omitempty"`
	Tags          []string             `json:"tags,omitempty"`
	CheckCommand  string               `json:"check_command,omitempty"`
	RunCommand    string               `json:"run_command,omitempty"`
	DeployCommand string               `json:"deploy_command,omitempty"`
	Milestones    []registry.Milestone `json:"milestones,omitempty"`
	Phases        []registry.Phase     `json:"phases,omitempty"`
}

// workspaceExport gathers the bundle for the named workspace and writes it as
// JSON (to --output, else stdout). memInclude=false skips the memory section.
func workspaceExport(name, output string, memInclude, jsonOnly bool) int {
	ws, ok := workspace.Get(name)
	if !ok {
		fmt.Fprintf(os.Stderr, "commandem: no workspace named %q (see `commandem workspace ls`).\n", name)
		return 1
	}
	members := map[string]bool{}
	for _, p := range ws.Projects {
		members[p] = true
	}

	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	var projects []bundleProject
	for _, c := range configs {
		if !members[c.Name] {
			continue
		}
		bp := bundleProject{
			Name: c.Name, WorkingDir: c.WorkingDir, IconEmoji: c.IconEmoji,
			Tags: c.Tags, CheckCommand: c.CheckCommand,
			RunCommand: c.RunCommand, DeployCommand: c.DeployCommand,
			Milestones: c.Milestones, Phases: c.Phases,
		}
		// The registry entry may not carry the in-repo roadmap; the manifest is
		// authoritative for phases + comment threads. Prefer it when readable.
		if m, mErr := registry.LoadManifest(c.WorkingDir); mErr == nil {
			if len(m.Phases) > 0 || len(m.Milestones) > 0 {
				bp.Milestones, bp.Phases = m.Milestones, m.Phases
			}
		}
		projects = append(projects, bp)
	}

	bundle := workspaceBundle{
		Format:     workspaceBundleFormat,
		Version:    1,
		ExportedAt: time.Now().UTC().Format(time.RFC3339),
		Workspace:  ws,
		Projects:   projects,
	}
	if memInclude {
		if all, mErr := memory.All(); mErr == nil {
			for _, e := range all {
				if members[e.Project] {
					bundle.Memory = append(bundle.Memory, e)
				}
			}
		}
	}

	b, err := json.MarshalIndent(bundle, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if output == "" {
		fmt.Println(string(b))
		return 0
	}
	if err := os.WriteFile(output, append(b, '\n'), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if !jsonOnly {
		fmt.Fprintf(os.Stderr, "commandem: exported workspace %q (%d project(s), %d memory lesson(s)) -> %s\n",
			ws.Name, len(bundle.Projects), len(bundle.Memory), output)
	}
	return 0
}
