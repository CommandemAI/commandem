package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/CommandemAI/commandem/internal/missiontrailer"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/spf13/cobra"
)

// missionInputs gathers where a commit's Mission can come from: --mission,
// the staged Mission files, and the lane's squadron Mission.
func missionInputs(cmd *cobra.Command, dir string) missiontrailer.Inputs {
	in := missiontrailer.Inputs{}
	in.Explicit, _ = cmd.Flags().GetStringArray("mission")
	out := gitCapture(dir, "diff", "--cached", "--name-only", "--no-renames", "--diff-filter=AM",
		"--", ".commandem/roadmap/missions")
	for _, f := range strings.Fields(out) {
		f = strings.TrimSuffix(strings.TrimPrefix(f, ".commandem/roadmap/missions/"), ".toml")
		if id := missiontrailer.ID(f); id != "" && id == f {
			in.Staged = append(in.Staged, id)
		}
	}
	if ref := os.Getenv("COMMANDEM_SQUADRON"); ref != "" {
		if sq, err := squadron.Open().Resolve(ref); err == nil {
			in.Squadron = sq.MissionRef
		}
	}
	return in
}

// cmdCommitWithMessage commits a caller-written message with the Mission
// trailer filled in (no model call). Refuses, quoting the rule and the exact
// fix, when no Mission resolves.
func cmdCommitWithMessage(cmd *cobra.Command, project, dir, msg string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	dry, _ := cmd.Flags().GetBool("dry-run")
	in := missionInputs(cmd, dir)
	res, err := missiontrailer.Resolve(in)
	if err != nil {
		fmt.Fprint(os.Stderr, missiontrailer.Refusal(project, in, err))
		return 1
	}
	// With a configured roadmap store the Mission files are not in this
	// repository's diff, so a named id is checked against the store (and the
	// in-tree copy). Fail closed: an id found nowhere refuses the commit. The
	// default (no store) path is unchanged.
	if registry.RoadmapStoreActive(dir) {
		for _, id := range res.IDs {
			src := registry.MissionIDSource(dir, id)
			if src == "" {
				fmt.Fprintf(os.Stderr, "commandem: Mission %s is in neither the roadmap store (%s) nor the in-tree roadmap; refusing to commit.\n", id, registry.RoadmapStoreDir(dir))
				return 1
			}
			if src == "store" {
				fmt.Fprintf(os.Stderr, "commandem: Mission %s resolved only through the roadmap store (%s), not the in-tree roadmap.\n", id, registry.RoadmapStoreDir(dir))
			}
		}
	}
	final := missiontrailer.Apply(msg, res.IDs)
	if !dry {
		c := exec.Command("git", "-C", dir, "commit", "-F", "-")
		c.Stdin = strings.NewReader(final)
		c.Stdout = os.Stderr
		c.Stderr = os.Stderr
		if err := c.Run(); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: git commit failed: %v\n", err)
			return 1
		}
	}
	if jsonOut {
		return emitJSON(map[string]any{"commit": map[string]any{
			"project": project, "message": final, "missions": res.IDs,
			"source": res.Source, "committed": !dry,
		}})
	}
	if dry {
		fmt.Print(final)
	} else {
		fmt.Fprintf(os.Stderr, "commandem: Mission trailer from %s: %s\n", res.Source, strings.Join(res.IDs, ", "))
	}
	return 0
}
