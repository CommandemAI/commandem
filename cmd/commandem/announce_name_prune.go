package main

import (
	"fmt"
	"os"
	"time"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

func pruneFlags(fs *pflag.FlagSet) {
	fs.Bool("apply", false, "Free the listed names (default: dry run, writes nothing).")
	fs.Bool("json", false, "Emit a named JSON object.")
}

// announceReclaimInput observes the registry, the lane ledger and the open-tab
// presence files. ok is false when a source is unreadable: no claim is made.
func announceReclaimInput() (announce.ReclaimInput, bool) {
	in, err := observeReclaimInput()
	return in, err == nil
}

func observeReclaimInput() (announce.ReclaimInput, error) {
	configs, err := registry.Load()
	if err != nil {
		return announce.ReclaimInput{}, fmt.Errorf("project registry: %w", err)
	}
	in := announce.ReclaimInput{Registered: map[string]bool{}, OpenTabs: map[string]bool{}}
	for _, c := range configs {
		in.Registered[c.Name] = true
	}
	ledger, err := chatlanes.Read(support.InspectionPath("chat_processes.json"))
	if err != nil {
		return announce.ReclaimInput{}, fmt.Errorf("lane ledger: %w", err)
	}
	for _, lane := range ledger.Lanes {
		if lane.Project != nil && lane.PreferenceKey != nil {
			in.OpenTabs[announce.OpenTabKey(*lane.Project, *lane.PreferenceKey)] = true
		}
	}
	open := chatlanes.ReadOpenTabs(support.InspectionPath("chat_open_tabs"), time.Now())
	// An invalid presence directory (for example more stale publisher files
	// than the reader accepts) only drops not-started tabs from the open set.
	// It cannot make a registered project reclaimable, and a tab of an
	// unregistered project is not shown by the app, so reclaim stays sound.
	for _, tab := range open.Tabs {
		in.OpenTabs[announce.OpenTabKey(tab.Project, tab.PreferenceKey)] = true
	}
	in.OpenKnown = true
	return in, nil
}

// cmdAnnounceNamePrune frees the names of tabs that belong to projects no
// longer registered, never hand-set names. Dry run unless --apply. It changes
// no dispatch, so it is allowed in an agent run.
func cmdAnnounceNamePrune(cmd *cobra.Command, args []string) int {
	if len(args) != 0 {
		fmt.Fprintln(os.Stderr, "commandem: announce name prune takes no arguments; use --apply and --json")
		return 2
	}
	apply, _ := cmd.Flags().GetBool("apply")
	jsonOut, _ := cmd.Flags().GetBool("json")
	in, err := observeReclaimInput()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: announce name prune: %v; no name was changed\n", err)
		return 1
	}
	groups, total, err := announce.PruneNames(in, apply)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: announce name prune: %v\n", err)
		return 1
	}
	if groups == nil {
		groups = []announce.PruneGroup{}
	}
	if jsonOut {
		return emitJSON(map[string]any{"prune": map[string]any{"applied": apply, "dry_run": !apply, "freed": total, "tabs": groups, "max_names": announce.MaxNames}})
	}
	verb := "Would free"
	if apply {
		verb = "Freed"
	}
	for _, g := range groups {
		fmt.Printf("%s project=%q tab=%q reason=%s names=%v\n", verb, g.Project, g.PreferenceKey, g.Reason, g.Names)
	}
	fmt.Printf("%s %d name(s) on %d tab(s). Hand-set names and names of registered projects are never touched.\n", verb, total, len(groups))
	if !apply && total > 0 {
		fmt.Println("Run again with --apply to write.")
	}
	return 0
}
