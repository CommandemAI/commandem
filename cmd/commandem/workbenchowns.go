package main

// `commandem workbench owns [--dir <tree>] [--json]` answers one question for
// a guard (the git shim): may the caller work in this tree? It is read-only
// and cheap: no registry load, no network, no git. Mission m-8d15bb06.

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/laneid"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/wblease"
	"github.com/CommandemAI/commandem/internal/workbench"
	"github.com/spf13/cobra"
)

// slotFolderRE splits a pool folder name: "<base-slug>-<provider>-<n>".
var slotFolderRE = regexp.MustCompile(`^(.+)-([a-z][a-z0-9]*-[0-9]+)$`)

type ownsResult struct {
	Dir    string `json:"dir"`
	Owns   bool   `json:"owns"`
	Slot   string `json:"slot,omitempty"`
	Holder string `json:"holder,omitempty"`
	Reason string `json:"reason"`
}

// poolSlotOf finds the pool slot folder containing dir, walking up its
// ancestors. A pool folder is <parent>/worktrees/<base>-<provider>-<n>.
func poolSlotOf(dir string) (baseSlug, slot string, ok bool) {
	for d, i := filepath.Clean(dir), 0; i < 64; i++ {
		if filepath.Base(filepath.Dir(d)) == workbench.DirName {
			if m := slotFolderRE.FindStringSubmatch(filepath.Base(d)); m != nil {
				return m[1], m[2], true
			}
		}
		parent := filepath.Dir(d)
		if parent == d {
			break
		}
		d = parent
	}
	return "", "", false
}

func workbenchOwns(cmd *cobra.Command, jsonOut bool) int {
	dir, _ := cmd.Flags().GetString("dir")
	if dir == "" {
		wd, err := os.Getwd()
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 2
		}
		dir = wd
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	res := ownsResult{Dir: dir, Owns: true}
	code := 0
	check := func() {
		baseSlug, slot, ok := poolSlotOf(dir)
		if !ok {
			res.Reason = "not a pool slot"
			return
		}
		res.Slot = slot
		lease := wblease.Default().Peek(baseSlug, slot)
		if lease == nil || (lease.Owner.SessionID == "" && lease.Owner.LaneKey == "" && lease.Owner.ParentSession == "") {
			res.Reason = "no lease names a holder"
			return
		}
		id := laneid.Caller()
		if !id.Resolved() {
			res.Reason = "caller identity unresolved"
			if os.Getenv("COMMANDEM_CHAT_AGENT") != "" {
				logOwnsUnresolved(dir, slot)
			}
			return
		}
		if laneid.SameHolder(leaseHolder(lease.Owner), id) {
			res.Reason = "caller holds the slot"
			return
		}
		res.Owns, res.Holder = false, leaseHolderLabel(lease)
		res.Reason = "held by another lane"
		code = 1
	}
	check()
	if jsonOut {
		emitJSON(map[string]any{"owns": res})
		return code
	}
	if code != 0 {
		fmt.Fprintf(os.Stderr, "commandem: workbench %s is held by %s; run `commandem workbench claim %s` only if that lane is gone, or take your own slot with `commandem workbench take <provider>`.\n", res.Slot, res.Holder, res.Slot)
	}
	return code
}

// logOwnsUnresolved records that an agent lane passed the owns check only
// because its identity could not be resolved, so the gap is visible later.
func logOwnsUnresolved(dir, slot string) {
	line := fmt.Sprintf("%s owns: unresolved agent lane passed (agent=%s slot=%s dir=%s)",
		time.Now().UTC().Format(time.RFC3339), strings.TrimSpace(os.Getenv("COMMANDEM_CHAT_AGENT")), slot, dir)
	_ = store.AppendLine(filepath.Join(support.Dir(), "workbench-guard.log"), []byte(line+"\n"), 0o600)
}

func init() {
	laneid.Defaults.ProcessMatches = admiralProcessMatches
	laneid.Defaults.Ancestry = workbench.DiscoverOwner
}
