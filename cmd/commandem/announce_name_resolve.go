package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/laneref"
	"github.com/CommandemAI/commandem/internal/support"
)

// cmdAnnounceNameResolve maps an @name, provider@UUID address or lane key to
// the project and tab key the app selects for commandem://chat/open?lane=REF.
// Read-only; an unknown reference exits 1 with a one-line error on stderr and
// nothing on stdout.
func cmdAnnounceNameResolve(cmd *cobra.Command, args []string) int {
	if len(args) != 1 || !announceNameFlagsOnlyJSON(cmd) {
		fmt.Fprintln(os.Stderr, "commandem: announce name resolve requires one <@name|provider@UUID|lane key> and accepts only --json; no state was changed.")
		return 2
	}
	bindings, err := announce.ListNames()
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: read lane names: invalid or unreadable source; no state was changed.")
		return 1
	}
	snap, err := chatlanes.Read(support.InspectionPath("chat_processes.json"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: read chat lane ledger: invalid or unreadable source; no state was changed.")
		return 1
	}
	lane, err := laneref.Resolve(args[0], bindings, snap.Lanes)
	if err != nil {
		if errors.Is(err, laneref.ErrNotFound) {
			fmt.Fprintf(os.Stderr, "commandem: lane %q not found; it may have been closed or renamed.\n", args[0])
		} else {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		}
		return 1
	}
	if jsonOut, _ := cmd.Flags().GetBool("json"); jsonOut {
		return emitJSON(map[string]any{"schema_version": 1, "lane": lane})
	}
	fmt.Printf("project=%q preference_key=%q kind=%s\n", lane.Project, lane.PreferenceKey, lane.Kind)
	return 0
}
