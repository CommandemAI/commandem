package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agentdef"
	"github.com/CommandemAI/commandem/internal/agentreminders"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/spf13/cobra"
)

func cmdOwnedReminders(cmd *cobra.Command, args []string) (bool, int) {
	add, _ := cmd.Flags().GetString("add")
	owner, _ := cmd.Flags().GetString("owner")
	mission, _ := cmd.Flags().GetString("mission")
	at, _ := cmd.Flags().GetString("at")
	disable, _ := cmd.Flags().GetString("disable")
	include, _ := cmd.Flags().GetBool("include-owned")
	adding := cmd.Flags().Changed("add")
	invalid := func(message string) (bool, int) {
		fmt.Fprintln(os.Stderr, "commandem: "+message)
		return true, 2
	}
	if !adding {
		if len(args) != 0 || cmd.Flags().Changed("owner") || cmd.Flags().Changed("mission") || cmd.Flags().Changed("at") {
			return invalid("owned reminder creation requires Project --add TEXT --owner SLUG --at RFC3339")
		}
		if disable != "" && include {
			return invalid("choose --disable or --include-owned, not both")
		}
		return false, 0
	}
	if len(args) != 1 || owner == "" || at == "" || disable != "" || include {
		return invalid("use reminders Project --add TEXT --owner SLUG [--mission m-id] --at RFC3339")
	}
	due, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return invalid("--at must be an RFC3339 timestamp with timezone")
	}
	hit, code := resolveAgentDefProject(args[0])
	if code != 0 {
		return true, code
	}
	root, err := ownedProjectRoot(hit.WorkingDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: owned reminder project root is unavailable")
		return true, 1
	}
	r := agentreminders.Reminder{Project: hit.Name, ProjectRoot: root, Owner: owner, Mission: mission, Text: add, DueAt: due}
	if reason := ownedReminderOwnership(r); reason != "" {
		fmt.Fprintf(os.Stderr, "commandem: owned reminder reference refused: %s\n", reason)
		return true, 1
	}
	r, err = agentreminders.Default().Add(r, time.Now())
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return true, 1
	}
	next := "commandem reminders --include-owned --json"
	jsonOut, _ := cmd.Flags().GetBool("json")
	if jsonOut {
		return true, emitJSON(map[string]any{"reminder": ownedReminderRow(r, time.Now()), "next": next, "delivery": "Requires commandem notify or daemon --notify; no watcher was started."})
	}
	fmt.Printf("commandem: created %s for %s/%s, due %s.\n", r.ID, r.Project, r.Owner, r.DueAt.Format(time.RFC3339))
	fmt.Printf("List every owned reminder state: %s\n", next)
	fmt.Println("Delivery requires commandem notify or daemon --notify; no watcher was started.")
	return true, 0
}

func ownedProjectRoot(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(absolute)
}

// Ownership is checked at ingress and after a durable claim, immediately before
// delivery. Reasons are fixed identifiers, never agent-source or system stderr.
func ownedReminderOwnership(r agentreminders.Reminder) string {
	configs, err := registry.Load()
	if err != nil {
		return "registry_unavailable"
	}
	found := false
	for _, cfg := range configs {
		if cfg.Name != r.Project {
			continue
		}
		root, err := ownedProjectRoot(cfg.WorkingDir)
		if err != nil || root != r.ProjectRoot {
			return "project_changed_or_missing"
		}
		found = true
		break
	}
	if !found {
		return "project_changed_or_missing"
	}
	if _, err := agentdef.OpenProject(r.ProjectRoot).LoadProject(r.Owner); err != nil {
		return "owner_missing_or_invalid"
	}
	if r.Mission != "" {
		cfg, err := registry.LoadManifest(r.ProjectRoot)
		if err != nil {
			return "mission_missing_or_invalid"
		}
		for _, m := range cfg.Missions {
			if m.Id == r.Mission {
				return ""
			}
		}
		return "mission_missing_or_invalid"
	}
	return ""
}

func ownedReminderRows(s *agentreminders.Store, now time.Time) ([]Reminder, error) {
	rows, err := s.List()
	if err != nil {
		return nil, err
	}
	out := make([]Reminder, 0, len(rows))
	for _, r := range rows {
		out = append(out, ownedReminderRow(r, now))
	}
	return out, nil
}

func ownedReminderRow(r agentreminders.Reminder, now time.Time) Reminder {
	remaining := r.State
	if r.State == agentreminders.Pending {
		remaining = "due"
		if r.DueAt.After(now) {
			remaining = formatDuration(r.DueAt.Sub(now))
		}
	}
	return Reminder{ID: r.ID, Kind: "agent", Label: r.Text, Project: r.Project, FiresAt: r.DueAt, Remaining: remaining, Owner: r.Owner, Mission: r.Mission, State: r.State, Reason: r.Reason}
}

func ownedReminderBody(r agentreminders.Reminder) string {
	context := "Reminder from " + r.Owner
	if r.Mission != "" {
		context += " (" + r.Mission + ")"
	}
	return strings.Join([]string{context, r.Text}, ": ")
}
