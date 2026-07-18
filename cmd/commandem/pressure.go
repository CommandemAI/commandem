package main

// `commandem pressure` -- the "why is it laggy?" question answered in code.
//
// Three times in 2026-07 the user hit lag and the answer was compute pressure
// that had to be diagnosed by hand: a training job pinning a core, parallel
// rebuild bursts, orphaned proxies holding RAM. This is the tool telling you
// itself: load, memory, and the heaviest processes -- each attributed to the
// project it belongs to when commandem can tell.
//
//	commandem pressure           # load/core, memory, top consumers (+ project)
//	commandem pressure --json
//	commandem pressure --watch   # re-read every 2s
//
// A one-line saturation banner also folds into `commandem status` (the
// attention view) when the machine is under pressure.

import (
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/sysmon"
)

func cmdPressure(cmd *cobra.Command, _ []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	watch, _ := cmd.Flags().GetBool("watch")

	render := func() int {
		snap := sysmon.Read(8)
		if jsonOut {
			return emitJSON(map[string]any{"pressure": snap})
		}
		printPressure(snap)
		return 0
	}

	if !watch {
		return render()
	}
	for {
		fmt.Print("\033[H\033[2J") // clear
		render()
		time.Sleep(2 * time.Second)
	}
}

func printPressure(s sysmon.Snapshot) {
	state := "comfortable"
	if s.Saturated {
		state = "UNDER PRESSURE"
	}
	fmt.Printf("Machine: %s -- load %.2f on %d cores (%.2f/core)",
		state, s.Load1, s.Cores, s.LoadPerCore)
	if s.MemUsedPct > 0 {
		fmt.Printf(", memory %.0f%% used", s.MemUsedPct)
	}
	fmt.Println()
	if len(s.Top) == 0 {
		return
	}
	fmt.Println("\nHeaviest processes:")
	for _, p := range s.Top {
		tag := ""
		if p.Project != "" {
			tag = "  [" + p.Project + "]"
		} else if p.Ours {
			tag = "  [commandem]"
		}
		mem := ""
		if p.RSSMB >= 100 {
			mem = fmt.Sprintf("  %.1fGB", p.RSSMB/1024)
		}
		fmt.Printf("  %6.0f%%  %-24s%s%s\n", p.CPU, trunc(p.Command, 24), mem, tag)
	}
	if s.Saturated {
		fmt.Println("\nThe machine is contended. Local model inference will be slow;")
		fmt.Println("freeing the top consumer(s) above will help everything.")
	}
}

func trunc(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n-1] + "…"
}

// pressureBanner is the one-liner folded into `commandem status` when the
// machine is saturated -- so the attention view surfaces compute pressure, not
// just repo state. Empty when the machine is comfortable (the common case
// costs one ps call). Stderr-free: returns the string for status to print.
func pressureBanner() string {
	s := sysmon.Read(3)
	if !s.Saturated {
		return ""
	}
	msg := fmt.Sprintf("Machine under pressure: load %.1f/core", s.LoadPerCore)
	if len(s.Top) > 0 {
		p := s.Top[0]
		who := p.Command
		if p.Project != "" {
			who += " [" + p.Project + "]"
		}
		msg += fmt.Sprintf(" -- %s at %.0f%%", who, p.CPU)
	}
	return msg
}

// (kept out of the hot path: status only calls pressureBanner, which is one ps)
var _ = os.Stdout
