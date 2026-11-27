package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/privacy"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/teamboard"
	"github.com/CommandemAI/commandem/internal/teamclient"
	"github.com/spf13/cobra"
)

// orgBoardFor projects one registered project's Missions into the shared
// board. Titles are shared by default; `states` is the per-project opt-down.
// Only trusted local state goes in: Mission ids, status, task counts and the
// open owner steps. Notes, comments, designs and step excerpts never do.
// Runs come from the run record: its privacy field decides (teamboard omits
// incognito and unknown runs, and shares no spend from a strict one).
func orgBoardFor(workingDir string, level teamboard.Level, memberSpend bool, projectSpend *bool, runs []teamboard.RunInput) (teamboard.Board, []teamboard.OmittedTitle, error) {
	cfg, err := registry.LoadManifest(workingDir)
	if err != nil {
		return teamboard.Board{}, nil, fmt.Errorf("read the project's manifest: %w", err)
	}
	restricted := len(cfg.Privacy.RestrictedPaths) > 0
	switch cfg.Privacy.EffectiveClassification() {
	case privacy.ClassificationConfidential, privacy.ClassificationRestricted:
		restricted = true
	}
	in := teamboard.Input{Runs: runs}
	for _, m := range cfg.Missions {
		if m.Id == "" {
			continue // a Mission with no durable id has no stable identity to share
		}
		mi := teamboard.MissionInput{ID: m.Id, Status: m.Status, Title: m.Title, TasksTotal: len(m.Tasks)}
		for i, t := range m.Tasks {
			if t.Done {
				mi.TasksDone++
			}
			if t.State == "ask" {
				id := t.Id
				if id == "" {
					id = fmt.Sprintf("task-%d", i+1)
				}
				mi.Steps = append(mi.Steps, teamboard.StepInput{ID: id, Kind: t.StepKind, State: "ask", Title: t.Title, Asked: t.Asked, AnsweredAt: t.AnsweredAt})
			}
		}
		in.Missions = append(in.Missions, mi)
	}
	return teamboard.Project(in, teamboard.Options{Level: level, MemberSpend: memberSpend, ProjectSpend: projectSpend,
		RestrictedPaths: restricted, Now: time.Now().UTC(), Redact: secrets.Redact})
}

func parseOrgLevel(s string) (teamboard.Level, error) {
	switch s {
	case "":
		return teamboard.Titles, nil
	case "states":
		return teamboard.States, nil
	case "titles":
		return teamboard.Titles, nil
	case "refs":
		return teamboard.Refs, nil
	}
	return "", fmt.Errorf("--level must be states, titles or refs, got %q", s)
}

func orgShareVerbs(ctx context.Context, env *teamclient.Env, cmd *cobra.Command, verb string, args []string, jsonOut bool) int {
	apply, _ := cmd.Flags().GetBool("apply")
	if verb == "spend" {
		if member, _ := cmd.Flags().GetBool("member"); member {
			return orgMemberSpend(env, args, apply, jsonOut)
		}
		if len(args) != 3 {
			return orgUsage("usage: commandem org spend <project> <org> on|off|inherit [--apply]   (or: org spend --member <org> on|off)")
		}
	} else if len(args) != 2 {
		return orgUsage("usage: commandem org %s <project> <org>%s", verb, map[string]string{"share": " [--level states|titles|refs] [--apply]", "unshare": " [--apply]"}[verb])
	}
	p, code := resolveProject(args[0])
	if code != 0 {
		return code
	}
	label := args[1]
	cfg, err := env.Store.LoadConfig()
	if err != nil {
		return orgFail(err)
	}
	org := cfg.Orgs[label]
	if org == nil {
		return orgFail(fmt.Errorf("no organization named %q on this Mac (see `commandem org ls`)", label))
	}
	cur := org.Shares[p.Name]
	switch verb {
	case "share":
		levelFlag, _ := cmd.Flags().GetString("level")
		level, err := parseOrgLevel(levelFlag)
		if err != nil {
			return orgUsage("%v", err)
		}
		if levelFlag == "" && cur != nil && cur.Level != "" {
			level = teamboard.Level(cur.Level)
		}
		var spend *bool
		if cur != nil {
			spend = cur.Spend
		}
		board, omitted, err := orgBoardFor(p.WorkingDir, level, org.MemberSpend, spend, orgLoadRuns(p.Name))
		if err != nil {
			return orgFail(err)
		}
		pretty, _ := json.MarshalIndent(board, "", "  ")
		if !apply {
			if jsonOut {
				return orgJSON(map[string]any{"share": map[string]any{"project": p.Name, "org": label, "level": string(level), "dry_run": true,
					"omitted_titles": len(omitted), "board": board}})
			}
			fmt.Printf("Dry run: nothing was sent or written.\nSharing %s with %s at level %s would publish exactly this (encrypted to the organization's key):\n\n%s\n\n", p.Name, label, level, pretty)
			if len(omitted) > 0 {
				fmt.Printf("%d title(s) were left out because the secret scan flagged them.\n", len(omitted))
			}
			if level != teamboard.States {
				fmt.Println("Titles are shared by default. To share only states (no titles): --level states.")
			}
			fmt.Println("Apply with --apply, then publish with `commandem org push`.")
			return 0
		}
		sh, err := env.Share(ctx, label, p.Name, string(level), nil, false)
		if err != nil {
			return orgFail(err)
		}
		if jsonOut {
			return orgJSON(map[string]any{"share": map[string]any{"project": p.Name, "org": label, "level": sh.Level, "slot": sh.Slot, "dry_run": false}})
		}
		fmt.Printf("Sharing %s with %s at level %s. Publish with `commandem org push %s %s`.\n", p.Name, label, sh.Level, p.Name, label)
		return 0
	case "unshare":
		if cur == nil {
			return orgFail(fmt.Errorf("project %q is not shared with %q", p.Name, label))
		}
		if !apply {
			if jsonOut {
				return orgJSON(map[string]any{"share": map[string]any{"project": p.Name, "org": label, "dry_run": true, "would": "delete the board and the binding"}})
			}
			fmt.Printf("Dry run: nothing was sent or written.\nUnsharing %s would delete this Mac's board for it from the server and remove the binding. Apply with --apply.\n", p.Name)
			return 0
		}
		if err := env.Unshare(ctx, label, p.Name); err != nil {
			return orgFail(err)
		}
		if jsonOut {
			return orgJSON(map[string]any{"share": map[string]any{"project": p.Name, "org": label, "dry_run": false, "removed": true}})
		}
		fmt.Printf("Unshared %s from %s.\n", p.Name, label)
		return 0
	}
	// spend
	if cur == nil {
		return orgFail(fmt.Errorf("project %q is not shared with %q; share it first", p.Name, label))
	}
	var spend *bool
	switch args[2] {
	case "on":
		t := true
		spend = &t
	case "off":
		f := false
		spend = &f
	case "inherit":
	default:
		return orgUsage("spend must be on, off or inherit, got %q", args[2])
	}
	level := teamboard.Level(cur.Level)
	board, _, err := orgBoardFor(p.WorkingDir, level, org.MemberSpend, spend, orgLoadRuns(p.Name))
	if err != nil {
		return orgFail(err)
	}
	if !apply {
		var preview bytes.Buffer
		enc := json.NewEncoder(&preview)
		enc.SetIndent("", "  ")
		_ = enc.Encode(board)
		if jsonOut {
			return orgJSON(map[string]any{"share": map[string]any{"project": p.Name, "org": label, "spend": args[2], "dry_run": true, "board": board}})
		}
		fmt.Printf("Dry run: nothing was sent or written.\nSpend sharing for %s would be %s. The board would be exactly:\n\n%s\nApply with --apply.\n", p.Name, args[2], strings.TrimSpace(preview.String()))
		return 0
	}
	if _, err := env.Share(ctx, label, p.Name, "", spend, true); err != nil {
		return orgFail(err)
	}
	if jsonOut {
		return orgJSON(map[string]any{"share": map[string]any{"project": p.Name, "org": label, "spend": args[2], "dry_run": false}})
	}
	fmt.Printf("Spend sharing for %s is now %s. Publish with `commandem org push`.\n", p.Name, args[2])
	return 0
}

func orgMemberSpend(env *teamclient.Env, args []string, apply, jsonOut bool) int {
	if len(args) != 2 || (args[1] != "on" && args[1] != "off") {
		return orgUsage("usage: commandem org spend --member <org> on|off [--apply]")
	}
	if !apply {
		fmt.Printf("Dry run: nothing was written. Sharing your spend with %s by default would be %s (a project can override it). Apply with --apply.\n", args[0], args[1])
		return 0
	}
	err := env.Store.UpdateConfig(func(c *teamclient.Config) error {
		o := c.Orgs[args[0]]
		if o == nil {
			return fmt.Errorf("no organization named %q on this Mac", args[0])
		}
		o.MemberSpend = args[1] == "on"
		return nil
	})
	if err != nil {
		return orgFail(err)
	}
	if jsonOut {
		return orgJSON(map[string]any{"share": map[string]any{"org": args[0], "member_spend": args[1], "dry_run": false}})
	}
	fmt.Printf("Member spend sharing for %s is now %s.\n", args[0], args[1])
	return 0
}

func orgPush(ctx context.Context, env *teamclient.Env, cmd *cobra.Command, args []string, jsonOut bool) int {
	if len(args) < 1 || len(args) > 2 {
		return orgUsage("usage: commandem org push [<project>] <org> [--dry-run]")
	}
	label := args[len(args)-1]
	cfg, err := env.Store.LoadConfig()
	if err != nil {
		return orgFail(err)
	}
	org := cfg.Orgs[label]
	if org == nil {
		return orgFail(fmt.Errorf("no organization named %q on this Mac (see `commandem org ls`)", label))
	}
	names := sortedOrgKeys(org.Shares)
	if len(args) == 2 {
		p, code := resolveProject(args[0])
		if code != 0 {
			return code
		}
		names = []string{p.Name}
	}
	dry, _ := cmd.Flags().GetBool("dry-run")
	var items []teamclient.PushItem
	for _, name := range names {
		sh := org.Shares[name]
		if sh == nil {
			return orgFail(fmt.Errorf("project %q is not shared with %q; run `commandem org share %s %s --apply`", name, label, name, label))
		}
		p, code := resolveProject(name)
		if code != 0 {
			return code
		}
		board, _, err := orgBoardFor(p.WorkingDir, teamboard.Level(sh.Level), org.MemberSpend, sh.Spend, orgLoadRuns(p.Name))
		if err != nil {
			return orgFail(fmt.Errorf("project %s: %w", name, err))
		}
		items = append(items, teamclient.PushItem{Project: name, Board: board})
	}
	res, err := env.Push(ctx, label, items, dry)
	out := map[string]any{"org": label, "dry_run": dry}
	if res != nil {
		pubs := []map[string]any{}
		for _, b := range res.Published {
			pubs = append(pubs, map[string]any{"project": b.Project, "slot": b.Slot, "seq": b.Seq, "bytes": b.Bytes})
		}
		would := []map[string]any{}
		for _, b := range res.Would {
			would = append(would, map[string]any{"project": b.Project, "slot": b.Slot, "bytes": b.Bytes})
		}
		out["published"], out["would_publish"] = pubs, would
		out["unsent"] = append([]string{}, res.Unsent...)
		if res.RotationPendingSince != "" {
			out["rotation_pending_since"] = res.RotationPendingSince
		}
	}
	if err != nil {
		if jsonOut && res != nil {
			orgJSON(map[string]any{"push": out})
		}
		return orgFail(err)
	}
	if jsonOut {
		return orgJSON(map[string]any{"push": out})
	}
	if dry {
		fmt.Printf("Dry run: nothing was sent. %d board(s) would be published to %s.\n", len(res.Would), label)
		return 0
	}
	fmt.Printf("Published %d board(s) to %s.\n", len(res.Published), label)
	if res.RotationPendingSince != "" {
		fmt.Fprintf(os.Stderr, "commandem: note: key rotation has been pending since %s; the owner runs `commandem org rotate`.\n", res.RotationPendingSince)
	}
	return 0
}

// orgRunInputs maps this project's runs to board inputs. The run's own
// privacy field (contract run_privacy) is passed through unchanged; a run
// with none is "unknown" and teamboard omits it. Landed commit ids are not
// shared: they need verified remote evidence this client does not gather.
func orgRunInputs(runs []*agents.AgentRun, project string, costs map[string]float64) []teamboard.RunInput {
	var out []teamboard.RunInput
	for _, r := range runs {
		owner := r.BaseProject
		if owner == "" {
			owner = r.Project
		}
		if owner != project {
			continue
		}
		mode := r.Privacy
		if mode == "" {
			mode = agents.PrivacyUnknown
		}
		in := teamboard.RunInput{RunID: r.RunID, MissionRef: r.MissionID, Kind: r.Kind, State: string(r.Phase),
			Agent: r.Agent, Model: r.Model, PrivacyMode: mode, Started: r.StartedAt, Ended: r.EndedAt}
		if c, ok := costs[r.RunID]; ok {
			cost := c
			in.CostUSD = &cost
		}
		out = append(out, in)
	}
	return out
}

// orgLoadRuns reads the local run store and receipt costs for project.
func orgLoadRuns(project string) []teamboard.RunInput {
	store, err := agents.LoadStore()
	if err != nil {
		return nil
	}
	costs := map[string]float64{}
	if receipts, err := agents.RecentReceipts(5000); err == nil {
		for _, rc := range receipts {
			if rc.RunID != "" && rc.CostUSD > 0 {
				costs[rc.RunID] += rc.CostUSD
			}
		}
	}
	return orgRunInputs(store.ListRuns(), project, costs)
}
