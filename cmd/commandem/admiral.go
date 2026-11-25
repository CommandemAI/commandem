package main

import (
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/admiral"
	"github.com/CommandemAI/commandem/internal/buildslot"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/sysmon"
)

// cmdAdmiral is the thin verb: wiring only. Gathering and the triggers live
// in internal/admiral and internal/rules.
func cmdAdmiral(cmd *cobra.Command, args []string) int {
	action := "status"
	if len(args) > 0 {
		action = args[0]
	}
	if action != "status" || len(args) > 1 {
		fmt.Fprintf(os.Stderr, "commandem: unknown %s action %q (status)\n", admiral.Label, action)
		return 2
	}
	jsonOut, _ := cmd.Flags().GetBool("json")
	st := admiral.Gather(admiralSources())
	if jsonOut {
		return emitJSON(map[string]any{"admiral": st})
	}
	fmt.Print(admiral.Text(st))
	return 0
}

func admiralSources() admiral.Sources {
	return admiral.Sources{
		SupportDir: support.Dir(),
		Squadrons: func() ([]rules.AdmSquadron, error) {
			all, skipped, err := squadron.Open().ListReadOnly()
			if err != nil {
				return nil, err
			}
			deps, now := squadronDepsFor(true), time.Now()
			var out []rules.AdmSquadron
			for _, sq := range all {
				if sq.Closed() {
					continue
				}
				out = append(out, admiral.FromView(squadron.Derive(sq, now, deps)))
			}
			if skipped > 0 {
				return out, fmt.Errorf("%d squadron file(s) unreadable and skipped", skipped)
			}
			return out, nil
		},
		Usage: func() ([]rules.AdmAccount, error) {
			var out []rules.AdmAccount
			for _, r := range readFleetUsageNoProbe(time.Now()).Rows {
				if r.Kind == "subscription" && r.Account != "" && r.LimitState == fleetLimitAt {
					out = append(out, rules.AdmAccount{Agent: r.Provider, Account: r.Account})
				}
			}
			return out, nil
		},
		Load: func() (float64, int, error) {
			snap := sysmon.Read(0)
			n, _ := resolveBuildSlots()
			states, err := buildslot.Status(n)
			if err != nil {
				return snap.LoadPerCore, 0, err
			}
			busy := 0
			for _, s := range states {
				if s.Busy {
					busy++
				}
			}
			return snap.LoadPerCore, busy, nil
		},
		Unavailable: map[string]string{
			"verifier":            "verifier records have no readable store yet (journal stage); T4 and T8 cannot fire",
			"landing_policy":      "landing policy is slice S4; T9 cannot fire",
			"owner_step_delivery": "answered-step delivery is not tracked yet (slice S10); T11 cannot fire",
		},
	}
}
