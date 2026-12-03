package main

import (
	"fmt"
	"os"

	"github.com/CommandemAI/commandem/internal/missionevidence"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/spf13/cobra"
)

func cmdMissionEvidence(cmd *cobra.Command, args []string) int {
	id, _ := cmd.Flags().GetString("mission")
	attach, _ := cmd.Flags().GetString("attach")
	if id == "" || len(args) != 1 || cmd.Flags().Changed("swarm") || cmd.Flags().Changed("output") ||
		(cmd.Flags().Changed("attach") && attach == "") {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem evidence --mission ID <project> [--attach PNG] [--json]")
		return 2
	}
	if _, err := missionevidence.Link(id, "check.json"); err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 2
	}
	cfg, code := resolveConfig(args[0])
	if cfg == nil {
		return code
	}
	manifest, err := registry.LoadManifest(cfg.WorkingDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: cannot load project Missions:", err)
		return 1
	}
	found := false
	for _, mission := range manifest.Missions {
		if mission.Id == id {
			found = true
			break
		}
	}
	if !found {
		fmt.Fprintf(os.Stderr, "commandem: project %q has no Mission %s\n", cfg.Name, id)
		return 1
	}
	store := missionevidence.Default()
	if attach != "" {
		if err := store.AttachScreenshot(id, attach); err != nil {
			fmt.Fprintln(os.Stderr, "commandem:", err)
			return 1
		}
	}
	shots, err := store.Screenshots(id)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 1
	}
	if jsonOut, _ := cmd.Flags().GetBool("json"); jsonOut {
		return emitJSON(map[string]any{"mission_evidence": struct {
			Mission string                       `json:"mission"`
			Files   []missionevidence.Screenshot `json:"files"`
		}{Mission: id, Files: shots}})
	}
	for _, shot := range shots {
		fmt.Println(shot.Link)
	}
	return 0
}
