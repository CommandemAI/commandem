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
		// UI pressure belongs here for the same reason CPU pressure does: this
		// verb answers "why is it laggy?". An attached accessibility client is
		// the measured dominant amplifier of the freeze class (5/6 arms vs 1/6,
		// p=0.04) and its reads are serviced on the app's MAIN THREAD -- so it
		// is compute pressure on the UI, just not visible in %CPU.
		ax := sysmon.ScanAXClients(cmd.Context())
		if jsonOut {
			return emitJSON(map[string]any{"pressure": snap, "accessibility_clients": ax})
		}
		printPressure(snap)
		printAXClients(ax)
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

// printAXClients reports which apps CAN read this machine's UI.
//
// Wording is load-bearing and must not drift toward accusation: macOS records
// who holds the accessibility grant, never who is using it, so every line says
// "can read" / "may add". The measured traversal cost is printed alongside so
// the user can judge the magnitude rather than trust an adjective. A skip is
// always DISCLOSED -- a silent empty result is the failure mode this whole
// diagnostic exists to correct.
func printAXClients(ax sysmon.AXClients) {
	if !ax.Supported {
		return // clean no-op off macOS
	}
	fmt.Println()
	if ax.SkipReason != "" {
		fmt.Printf("Accessibility clients: skipped (%s)\n", ax.SkipReason)
		return
	}
	running := ax.RunningClients()
	if len(running) == 0 {
		fmt.Printf("Accessibility clients: %d hold the grant, none running.\n", len(ax.Granted))
		return
	}
	fmt.Printf("Accessibility clients: %d running and able to read this app's UI\n", len(running))
	for _, c := range running {
		pid := ""
		if len(c.PIDs) > 0 {
			pid = fmt.Sprintf("  pid %d", c.PIDs[0])
		}
		fmt.Printf("  %-24s %s%s\n", c.Name, c.ID, pid)
	}
	if n := len(ax.Granted) - len(running); n > 0 {
		fmt.Printf("  (+%d granted but not running)\n", n)
	}
	fmt.Printf("\n  %s\n", ax.Note)
	fmt.Println("  If the window freezes, quitting these one at a time is the fastest test.")
}
