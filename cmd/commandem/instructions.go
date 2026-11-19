package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/instructions"
	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/spf13/cobra"
)

// cmdInstructions is `commandem instructions [check|trust|accept] ...`: the
// thin shell over internal/instructions (tracked files, fingerprints, and
// evidence-only attribution of outside edits to agent instruction files).
func cmdInstructions(cmd *cobra.Command, args []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	apply, _ := cmd.Flags().GetBool("apply")
	paths := instructions.DefaultPaths()
	if paths.Store == "" {
		fmt.Fprintln(os.Stderr, "commandem: cannot resolve the support directory.")
		return 1
	}
	sub := "list"
	if len(args) > 0 {
		switch args[0] {
		case "check", "trust", "accept", "list":
			sub, args = args[0], args[1:]
		}
	}
	switch sub {
	case "accept":
		if instructionsGateRefused("accept") {
			return 2
		}
		if len(args) != 1 {
			fmt.Fprintln(os.Stderr, "commandem: usage: commandem instructions accept <event-id> [--apply]")
			return 2
		}
		ev, err := instructions.Accept(paths, args[0], apply)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		if jsonOut {
			return printJSON(map[string]any{"accepted": ev, "applied": apply})
		}
		if !apply {
			fmt.Printf("dry run: would accept: %s\nre-run with --apply to clear it.\n", ev.Title)
			return 0
		}
		fmt.Printf("accepted: %s\n", ev.Title)
		return 0
	case "trust":
		if instructionsGateRefused("trust") {
			return 2
		}
		if len(args) != 2 {
			fmt.Fprintln(os.Stderr, "commandem: usage: commandem instructions trust <pattern> <file> [--apply]")
			return 2
		}
		targets, code := instructionTargets(args[0])
		if code != 0 {
			return code
		}
		for _, tr := range instructions.TrackedFiles(targets[0]) {
			if tr.Name == args[1] || tr.Path == args[1] {
				fp, err := instructions.MarkTrusted(paths, tr.Path, apply)
				if err != nil {
					fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
					return 1
				}
				if jsonOut {
					return printJSON(map[string]any{"trust": map[string]any{"path": tr.Path, "trust": fp.Trust, "applied": apply}})
				}
				if apply {
					fmt.Printf("marked %s as yours.\n", tr.Path)
				} else {
					fmt.Printf("dry run: %s is currently %s; re-run with --apply to mark it as yours.\n", tr.Path, fp.Trust)
				}
				return 0
			}
		}
		fmt.Fprintf(os.Stderr, "commandem: %s is not a tracked instruction file in %s.\n", args[1], targets[0].Project)
		return 1
	}

	pattern := ""
	if len(args) > 0 {
		pattern = args[0]
	}
	targets, code := instructionTargets(pattern)
	if code != 0 {
		return code
	}
	if sub == "check" {
		env := instructions.Env{Paths: paths, Now: time.Now(), Origin: instructions.OriginPoll,
			Runs: instructionRuns(), Apply: apply}
		res, err := instructions.Check(env, targets)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		if jsonOut {
			evs := res.Events
			if evs == nil {
				evs = []instructions.Event{}
			}
			return printJSON(map[string]any{"instruction_changes": evs})
		}
		if len(res.Events) == 0 {
			fmt.Println("no instruction file changes.")
		}
		for _, e := range res.Events {
			fmt.Println(e.Title)
			for _, ev := range e.Evidence {
				fmt.Println("  seen: " + ev)
			}
			for _, l := range strings.Split(e.Detail, "\n") {
				if l != "" {
					fmt.Println("  " + l)
				}
			}
		}
		if !apply && len(res.Events) > 0 {
			fmt.Println("dry run: re-run with --apply to record these.")
		}
		return 0
	}

	// list
	sf, _ := instructions.LoadStore(paths)
	last := map[string]instructions.Event{}
	for _, e := range instructions.ReadEvents(paths) {
		last[e.Path] = e
	}
	rows := []map[string]any{}
	for _, t := range targets {
		for _, tr := range instructions.TrackedFiles(t) {
			fi, err := os.Lstat(tr.Path)
			if err != nil || fi.IsDir() {
				continue
			}
			row := map[string]any{"project": tr.Project, "file": tr.Name, "path": tr.Path, "engine": tr.Engine,
				"kind": tr.Kind, "trust": string(instructions.TrustOwner)}
			if fp := sf.Files[tr.Path]; fp != nil {
				row["trust"] = string(fp.Trust)
				row["sha256"] = fp.SHA256
				row["fingerprinted_at"] = fp.SeenAt
			}
			if e, ok := last[tr.Path]; ok {
				row["last_change"] = map[string]any{"ts": e.TS, "writer": e.Writer, "title": e.Title, "id": e.ID}
			}
			rows = append(rows, row)
		}
	}
	if jsonOut {
		return printJSON(map[string]any{"instructions": rows})
	}
	for _, r := range rows {
		line := fmt.Sprintf("%-20s %-28s %s", r["project"], r["file"], r["trust"])
		if lc, ok := r["last_change"].(map[string]any); ok {
			line += "  last change: " + fmt.Sprint(lc["title"])
		}
		fmt.Println(line)
	}
	if len(rows) == 0 {
		fmt.Println("no instruction files found.")
	}
	return 0
}

func printJSON(v any) int {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	fmt.Println(string(b))
	return 0
}

// instructionsGateRefused refuses state-changing sub-verbs inside an unattended
// run or a plugin (best effort: the env is strippable, like the other gates).
func instructionsGateRefused(action string) bool {
	if os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1" {
		fmt.Fprintf(os.Stderr, "commandem: `instructions %s` is refused inside an unattended agent run: a run may not clear or trust changes to its own instructions. Run it yourself.\n", action)
		return true
	}
	return false
}

// instructionTargets resolves the registry (or one pattern) into targets.
func instructionTargets(pattern string) ([]instructions.Target, int) {
	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: load registry: %v\n", err)
		return nil, 1
	}
	if pattern != "" {
		ps := make([]project.Project, len(configs))
		for i, c := range configs {
			ps[i] = project.Project{Name: c.Name}
		}
		m := matchProject(pattern, ps)
		if m == nil {
			return nil, 1
		}
		for _, c := range configs {
			if c.Name == m.Name {
				configs = []registry.ProjectConfig{c}
				break
			}
		}
	}
	homes := instructionHomes()
	var out []instructions.Target
	for _, c := range configs {
		dir := support.ExpandHome(c.WorkingDir)
		if dir == "" {
			continue
		}
		out = append(out, instructions.Target{Project: c.Name, Dir: dir, Homes: homes})
	}
	return out, 0
}

// instructionHomes lists Claude's default home and every managed account home.
// Homes come from what agentaccount resolves, never from scanning the disk.
func instructionHomes() []instructions.Home {
	var homes []instructions.Home
	seen := map[string]bool{}
	add := func(d string) {
		if d != "" && !seen[d] {
			seen[d] = true
			homes = append(homes, instructions.Home{Engine: "claude", Dir: d})
		}
	}
	if d := strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR")); d != "" {
		add(d)
	} else if h, err := os.UserHomeDir(); err == nil {
		add(filepath.Join(h, ".claude"))
	}
	if profiles, err := agentaccount.List("claude"); err == nil {
		for _, p := range profiles {
			if !strings.EqualFold(p.Name, agentaccount.DefaultName) {
				add(p.RuntimeHome("claude"))
			}
		}
	}
	return homes
}

// instructionRuns converts recorded agent runs into classifier evidence.
func instructionRuns() []instructions.RunEvidence {
	st, err := agents.LoadStoreReadOnly()
	if err != nil || st == nil {
		return nil
	}
	var out []instructions.RunEvidence
	for _, r := range st.ListRuns() {
		if r.StartedAt.IsZero() {
			continue
		}
		eng := strings.ToLower(r.Agent)
		switch {
		case strings.Contains(eng, "codex"):
			eng = "codex"
		case strings.Contains(eng, "gemini"), strings.Contains(eng, "antigravity"):
			eng = "gemini"
		default:
			eng = "claude"
		}
		out = append(out, instructions.RunEvidence{ID: r.RunID, Project: r.Project, Engine: eng,
			Start: r.StartedAt, End: r.EndedAt, Unattended: r.Unattended})
	}
	return out
}

// instructionPoller is the process-wide, gap-throttled pass shared by every
// stream connection (spec: stat-only polling, at most once a minute).
var instructionPoller = &instructions.Poller{Gap: instructions.DefaultPollGap, Run: runInstructionPass}

// kickInstructionPoll is called once per stream tick. It never blocks the tick:
// the pass runs in its own goroutine and the poller drops a tick that arrives
// inside the gap or while a pass is still running.
func kickInstructionPoll() {
	if os.Getenv("COMMANDEM_NO_INSTRUCTION_POLL") == "1" {
		return
	}
	go instructionPoller.Tick(time.Now())
}

// runInstructionPass records outside edits to instruction files for every
// registered project. A pass slower than the 25 ms budget logs a timing line
// and does not shorten the gap.
func runInstructionPass() {
	paths := instructions.DefaultPaths()
	if paths.Store == "" {
		return
	}
	start := time.Now()
	targets, code := instructionTargets("")
	if code != 0 {
		return
	}
	env := instructions.Env{Paths: paths, Now: start, Origin: instructions.OriginPoll, Runs: instructionRuns(), Apply: true}
	res, err := instructions.Check(env, targets)
	if err != nil {
		log.Debugf("instructions: pass failed: %v", err)
		return
	}
	if d := time.Since(start); d > 25*time.Millisecond {
		log.Debugf("instructions: pass took %v (%d statted, %d hashed, %d events)", d, res.Statted, res.Hashed, len(res.Events))
	}
}
