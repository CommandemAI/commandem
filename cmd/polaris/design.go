package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/example-org/private-repo/internal/agents"
	"github.com/example-org/private-repo/internal/store"
)

// cmdDesign is the design->code intake: hand polaris a DESIGN (a Figma link, a
// claude.ai published artifact, or a local mockup file) and it stages an
// implement-this-design agent task with the design context wired up -- the
// first rung of the design->code pipeline (guided mode is the shell that will
// sit on top). Three sources:
//
//   - Figma URL: the repo's .mcp.json gains Figma's REMOTE MCP server
//     (https://mcp.figma.com/mcp) so the agent reads the actual frames,
//     variables, and code hints -- not a description of them. One-time OAuth
//     via /mcp inside claude.
//   - claude.ai artifact URL (claude.ai/public/artifacts/...): the published
//     HTML mockup is downloaded into design/ -- the "design it in claude.ai,
//     implement it here" hand-off.
//   - Local file (.html or an image): copied into design/ so the mockup is
//     versioned next to the code it specifies.
//
// Staging follows the enqueue doctrine: a durable queued AgentRun, mode plan
// by default, NOTHING executes until the runner starts or you approve -- the
// same "stage work, never silently run it" contract as every other intake.
func cmdDesign(cmd *cobra.Command, args []string) int {
	goal, _ := cmd.Flags().GetString("goal")
	force, _ := cmd.Flags().GetBool("force")
	dryRun, _ := cmd.Flags().GetBool("dry-run")
	jsonOut, _ := cmd.Flags().GetBool("json")
	verifyCmd, _ := cmd.Flags().GetString("verify")
	mode := resolveModeCobra(cmd, "plan")
	if !agents.ValidModes[mode] {
		fmt.Fprintf(os.Stderr, "polaris: invalid --mode %q (%s).\n", mode, agents.ModesHelp())
		return 2
	}

	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "polaris: usage: polaris design <pattern> <figma-url | claude-artifact-url | mockup.html | mockup.png> [--goal \"...\"]")
		return 2
	}
	cfg, code := resolveConfig(args[0])
	if cfg == nil {
		return code
	}
	ref := args[1]
	kind, kerr := classifyDesignRef(ref)
	if kerr != "" {
		fmt.Fprintf(os.Stderr, "polaris: %s\n", kerr)
		return 2
	}
	if err := checkHealthy(cfg.Name, force); err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		return 1
	}

	if dryRun {
		fmt.Printf("polaris: dry run -- would stage a %s design task for %s:\n", kind, cfg.Name)
		switch kind {
		case designFigma:
			fmt.Println("  - ensure .mcp.json wires Figma's remote MCP (https://mcp.figma.com/mcp)")
		case designArtifactURL:
			fmt.Println("  - download the published artifact HTML into design/")
		default:
			fmt.Printf("  - copy %s into design/\n", filepath.Base(ref))
		}
		fmt.Println("  - enqueue the implement-this-design task (plan-only; runner executes)")
		return 0
	}

	// Materialize the design context.
	var stagedPath string // repo-relative, when a file lands in design/
	var mcpWired bool
	switch kind {
	case designFigma:
		changed, err := ensureFigmaMCP(cfg.WorkingDir, force)
		if err != nil {
			fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
			return 1
		}
		mcpWired = changed
		if changed {
			fmt.Println("polaris: wired Figma's remote MCP into .mcp.json (one-time: run /mcp inside claude to authenticate).")
		}
	case designArtifactURL:
		p, err := downloadArtifact(cfg.WorkingDir, ref, force)
		if err != nil {
			fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
			return 1
		}
		stagedPath = p
		fmt.Printf("polaris: downloaded the claude.ai artifact to %s.\n", p)
	default: // local html / image
		p, err := copyDesignFile(cfg.WorkingDir, ref, force)
		if err != nil {
			fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
			return 1
		}
		stagedPath = p
		fmt.Printf("polaris: copied the mockup to %s.\n", p)
	}

	task := designTask(kind, ref, stagedPath, goal)

	// Stage exactly like enqueue: durable queued run, nothing executes.
	agentStore, err := agents.LoadStore()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	if rerr := agents.ReconcileStaleRuns(agentStore); rerr != nil {
		fmt.Fprintf(os.Stderr, "polaris: reconcile warning: %v\n", rerr)
	}
	r := &agents.AgentRun{
		RunID:      agents.NewRunID(),
		Project:    cfg.Name,
		Task:       task,
		Kind:       "design",
		Mode:       mode,
		Phase:      agents.Queued,
		Unattended: true,
		EnqueuedAt: time.Now().UTC(),
		VerifyCmd:  verifyCmd,
	}
	if err := agentStore.PutRun(r); err != nil {
		fmt.Fprintf(os.Stderr, "polaris: stage failed: %v\n", err)
		return 1
	}

	if jsonOut {
		return emitJSON(map[string]any{
			"design": map[string]any{
				"kind": kind, "ref": ref,
				"staged_path": stagedPath, "mcp_wired": mcpWired,
			},
			"run_id": r.RunID, "project": cfg.Name, "mode": mode,
		})
	}
	fmt.Printf("polaris: staged the design task for %s (mode %s, run %s).\n", cfg.Name, mode, r.RunID)
	fmt.Println("polaris: inspect with `polaris queue`; nothing runs until `polaris runner` (or approve it from the app).")
	return 0
}

const (
	designFigma       = "figma"
	designArtifactURL = "claude-artifact"
	designHTML        = "html"
	designImage       = "image"
)

// classifyDesignRef decides what kind of design reference this is. Pure; the
// local-file existence check happens at copy time.
func classifyDesignRef(ref string) (kind, errMsg string) {
	if u, err := url.Parse(ref); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
		host := strings.TrimPrefix(strings.ToLower(u.Host), "www.")
		switch {
		case host == "figma.com" &&
			(strings.HasPrefix(u.Path, "/design/") || strings.HasPrefix(u.Path, "/file/") ||
				strings.HasPrefix(u.Path, "/proto/") || strings.HasPrefix(u.Path, "/board/")):
			return designFigma, ""
		case host == "claude.ai" && strings.HasPrefix(u.Path, "/public/artifacts/"):
			return designArtifactURL, ""
		default:
			return "", fmt.Sprintf("unsupported design URL %q (supported: figma.com/design|file links, claude.ai/public/artifacts links)", ref)
		}
	}
	switch strings.ToLower(filepath.Ext(ref)) {
	case ".html", ".htm":
		return designHTML, ""
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".pdf":
		return designImage, ""
	}
	return "", fmt.Sprintf("unsupported design ref %q (a Figma link, a claude.ai artifact link, or a local .html/.png/.jpg mockup)", ref)
}

// figmaMCPURL is Figma's hosted remote MCP endpoint (free in beta as of
// mid-2026; auth is per-user OAuth via /mcp inside claude).
const figmaMCPURL = "https://mcp.figma.com/mcp"

// ensureFigmaMCP additively merges the Figma remote MCP server into the
// repo's .mcp.json (claude's project-scoped MCP config). Returns whether it
// wrote. A corrupt existing file is refused, never clobbered (mirrors the
// brief marker discipline).
func ensureFigmaMCP(workDir string, force bool) (bool, error) {
	path := filepath.Join(workDir, ".mcp.json")
	root := map[string]any{}
	if b, err := os.ReadFile(path); err == nil {
		if jerr := json.Unmarshal(b, &root); jerr != nil {
			return false, fmt.Errorf(".mcp.json exists but is not valid JSON; refusing to modify it (fix it or remove it first): %v", jerr)
		}
	} else if !os.IsNotExist(err) {
		return false, err
	}
	servers, _ := root["mcpServers"].(map[string]any)
	if servers == nil {
		servers = map[string]any{}
	}
	if _, ok := servers["figma"]; ok && !force {
		return false, nil // already wired; leave the user's config alone
	}
	servers["figma"] = map[string]any{"type": "http", "url": figmaMCPURL}
	root["mcpServers"] = servers
	out, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return false, err
	}
	return true, store.WriteAtomic(path, append(out, '\n'), 0o644)
}

// designDir returns <repo>/design, creating it. The mockup is VERSIONED next
// to the code it specifies -- the design is part of the change, not a
// side-channel.
func designDir(workDir string) (string, error) {
	d := filepath.Join(workDir, "design")
	return d, os.MkdirAll(d, 0o755)
}

func copyDesignFile(workDir, src string, force bool) (string, error) {
	b, err := os.ReadFile(src)
	if err != nil {
		return "", fmt.Errorf("read mockup: %w", err)
	}
	d, err := designDir(workDir)
	if err != nil {
		return "", err
	}
	dst := filepath.Join(d, filepath.Base(src))
	if _, serr := os.Stat(dst); serr == nil && !force {
		return "", fmt.Errorf("%s already exists (use --force to overwrite)", dst)
	}
	if err := store.WriteAtomic(dst, b, 0o644); err != nil {
		return "", err
	}
	return filepath.Join("design", filepath.Base(src)), nil
}

// downloadArtifact fetches a PUBLISHED claude.ai artifact (a public share
// link the user created) into design/. User-invoked with a user-supplied
// URL -- the same egress class as `version --check`. Bounded read.
func downloadArtifact(workDir, ref string, force bool) (string, error) {
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Get(ref)
	if err != nil {
		return "", fmt.Errorf("download artifact: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download artifact: HTTP %d (is the artifact published/public?)", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 5<<20))
	if err != nil {
		return "", err
	}
	u, _ := url.Parse(ref)
	name := "artifact-" + filepath.Base(u.Path) + ".html"
	d, derr := designDir(workDir)
	if derr != nil {
		return "", derr
	}
	dst := filepath.Join(d, name)
	if _, serr := os.Stat(dst); serr == nil && !force {
		return "", fmt.Errorf("%s already exists (use --force to overwrite)", dst)
	}
	if err := store.WriteAtomic(dst, b, 0o644); err != nil {
		return "", err
	}
	return filepath.Join("design", name), nil
}

// designTask composes the implement-this-design task the agent receives.
func designTask(kind, ref, stagedPath, goal string) string {
	var b strings.Builder
	switch kind {
	case designFigma:
		fmt.Fprintf(&b, "Implement this Figma design in this project: %s\n\n", ref)
		b.WriteString("Read the design through the Figma MCP tools (get the selected frame's code, screenshot, and variable definitions). ")
	case designArtifactURL:
		fmt.Fprintf(&b, "Implement the design mocked up at %s (an HTML mockup exported from a claude.ai artifact; treat it as the source of truth).\n\n", stagedPath)
	case designHTML:
		fmt.Fprintf(&b, "Implement the design mocked up at %s (a static HTML mockup; treat it as the source of truth).\n\n", stagedPath)
	default:
		fmt.Fprintf(&b, "Implement the design shown in %s (a design image; treat it as the source of truth).\n\n", stagedPath)
	}
	b.WriteString("Match layout, spacing, typography, and colors faithfully. Reuse the project's existing components and design tokens where they exist instead of inventing parallel ones. ")
	b.WriteString("If the project has a visual test or snapshot harness, add or update a case for the new UI.")
	if strings.TrimSpace(goal) != "" {
		fmt.Fprintf(&b, "\n\nGoal / constraints from the user: %s", strings.TrimSpace(goal))
	}
	return b.String()
}
