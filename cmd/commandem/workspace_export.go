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
// entry (name/dir/tags/commands/icon) and full roadmap (Campaigns + Missions +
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
	Name            string              `json:"name"`
	WorkingDir      string              `json:"working_dir"`
	IconEmoji       string              `json:"icon_emoji,omitempty"`
	Tags            []string            `json:"tags,omitempty"`
	CheckCommand    string              `json:"check_command,omitempty"`
	RunCommand      string              `json:"run_command,omitempty"`
	DeployCommand   string              `json:"deploy_command,omitempty"`
	Campaigns       []registry.Campaign `json:"campaigns,omitempty"`
	Missions        []registry.Mission  `json:"missions,omitempty"`
	LegacyCampaigns []registry.Campaign `json:"milestones,omitempty"`
	LegacyMissions  []registry.Mission  `json:"phases,omitempty"`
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
			Campaigns: c.Campaigns, Missions: c.Missions,
		}
		// The registry entry may not carry the in-repo roadmap; the manifest is
		// authoritative for Missions + comment threads. Prefer it when readable.
		if m, mErr := registry.LoadManifest(c.WorkingDir); mErr == nil {
			if len(m.Missions) > 0 || len(m.Campaigns) > 0 {
				bp.Campaigns, bp.Missions = m.Campaigns, m.Missions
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

// workspaceImport merges a bundle back in. CONSERVATIVE by design: it upserts the
// workspace definition, registers member projects whose working_dir EXISTS on
// this machine (a missing path is skipped with a note -- clone the repo, re-import
// to restore its roadmap), writes a member's roadmap back ONLY when that project
// has no roadmap yet (never clobbering existing Missions/comments), and merges only
// memory lessons not already present (dedup by project+text). Mutating, so it
// confirms unless jsonOnly (the app path passes --yes).
func workspaceImport(file string, jsonOnly bool) int {
	raw, err := os.ReadFile(file)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	var bundle workspaceBundle
	if err := json.Unmarshal(raw, &bundle); err != nil || bundle.Format != workspaceBundleFormat {
		fmt.Fprintf(os.Stderr, "commandem: %s is not a commandem workspace bundle.\n", file)
		return 1
	}
	if bundle.Workspace == nil || bundle.Workspace.Name == "" {
		fmt.Fprintln(os.Stderr, "commandem: bundle has no workspace definition.")
		return 1
	}
	name := bundle.Workspace.Name

	// Upsert the workspace definition (delete-then-create; harmless if absent).
	_ = workspace.Delete(name)
	if err := workspace.Create(*bundle.Workspace); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: workspace: %v\n", err)
		return 1
	}

	existing := map[string]bool{}
	if configs, e := registry.Load(); e == nil {
		for _, c := range configs {
			existing[c.Name] = true
		}
	}
	var registered, roadmaps, skipped []string
	for _, p := range bundle.Projects {
		if len(p.Campaigns) == 0 {
			p.Campaigns = p.LegacyCampaigns
		}
		if len(p.Missions) == 0 {
			p.Missions = p.LegacyMissions
		}
		if p.WorkingDir == "" {
			continue
		}
		if fi, statErr := os.Stat(p.WorkingDir); statErr != nil || !fi.IsDir() {
			skipped = append(skipped, p.Name+" (path not found: "+p.WorkingDir+")")
			continue
		}
		if !existing[p.Name] {
			if _, e := registry.Register(registry.ProjectConfig{
				Name: p.Name, WorkingDir: p.WorkingDir, IconEmoji: p.IconEmoji,
				Tags: p.Tags, CheckCommand: p.CheckCommand,
				RunCommand: p.RunCommand, DeployCommand: p.DeployCommand,
			}); e == nil {
				registered = append(registered, p.Name)
			}
		}
		// Roadmap: restore ONLY into an empty roadmap, never clobber existing.
		if len(p.Missions) > 0 || len(p.Campaigns) > 0 {
			// The empty-check and the write are one read-modify-write: hold the
			// roadmap lock across both. A refused lock skips the restore.
			if release, lerr := registry.LockRoadmap(p.WorkingDir); lerr == nil {
				if cur, e := registry.LoadManifest(p.WorkingDir); e == nil && len(cur.Missions) == 0 && len(cur.Campaigns) == 0 {
					if e := registry.WriteRoadmap(p.WorkingDir, registry.Roadmap{Campaigns: p.Campaigns, Missions: p.Missions}); e == nil {
						roadmaps = append(roadmaps, p.Name)
					}
				}
				release()
			} else {
				skipped = append(skipped, p.Name+" (roadmap not restored: "+lerr.Error()+")")
			}
		}
	}

	// Memory: add only lessons not already present (dedup by project+text).
	memAdded := 0
	if len(bundle.Memory) > 0 {
		seen := map[string]bool{}
		if all, e := memory.All(); e == nil {
			for _, x := range all {
				seen[x.Project+"\x00"+x.Text] = true
			}
		}
		for _, e := range bundle.Memory {
			if seen[e.Project+"\x00"+e.Text] {
				continue
			}
			if _, addErr := memory.Add(e); addErr == nil {
				memAdded++
			}
		}
	}

	fmt.Printf("Imported workspace %q: %d project(s) registered, %d roadmap(s) restored, %d memory lesson(s) added.\n",
		name, len(registered), len(roadmaps), memAdded)
	if len(skipped) > 0 {
		fmt.Printf("Skipped (path not on this machine -- clone + re-import to restore its roadmap):\n")
		for _, s := range skipped {
			fmt.Printf("  - %s\n", s)
		}
	}
	return 0
}
