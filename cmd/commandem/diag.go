package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/CommandemAI/commandem/internal/diag"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/spf13/cobra"
)

// execRunner is the real diag.Runner: one external tool, combined output.
type execRunner struct{}

func (execRunner) Run(name string, args ...string) ([]byte, error) {
	return exec.Command(name, args...).CombinedOutput()
}

// diagRunner is swapped by tests so no real process is sampled.
var diagRunner diag.Runner = execRunner{}

// cmdDiag is `commandem diag memory|lag`: the app-lag and app-memory
// instruments (Mission m-25de40da), dev mode only (support.DevMode). Read-only against the app; it records
// evidence and fixes nothing.
func cmdDiag(cmd *cobra.Command, args []string) int {
	if !support.DevMode() {
		fmt.Fprintln(os.Stderr, "commandem: diag is dev mode only. Set COMMANDEM_DEV=1 or `commandem prefs dev_mode true` (off by default, not for normal use).")
		return 1
	}
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: diag needs a subcommand: memory or lag.")
		return 2
	}
	switch args[0] {
	case "memory":
		return cmdDiagMemory(cmd, args[1:])
	case "lag":
		return cmdDiagLag(cmd, args[1:])
	}
	fmt.Fprintf(os.Stderr, "commandem: unknown diag subcommand %q (memory or lag).\n", args[0])
	return 2
}

func diagDir() string { return support.Path("diagnostics") }

func cmdDiagMemory(cmd *cobra.Command, args []string) int {
	if len(args) != 0 {
		fmt.Fprintln(os.Stderr, "commandem: diag memory takes no arguments.")
		return 2
	}
	jsonOut, _ := cmd.Flags().GetBool("json")
	path := filepath.Join(diagDir(), "memory.jsonl")
	samples, err := diag.ReadSamples(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	tr := diag.Analyze(samples, diag.Options{})
	check, _ := cmd.Flags().GetBool("check")
	exit := 0
	if check && tr.Rising {
		exit = 1
	}
	if jsonOut {
		if code := emitJSON(map[string]any{"memory": tr}); code != 0 {
			return code
		}
		return exit
	}
	if len(samples) == 0 {
		fmt.Println("no memory samples yet; the app writes one every 5 minutes to " + path)
		return 0
	}
	verdict := "steady"
	if tr.Rising {
		verdict = "RISING"
	}
	fmt.Printf("memory: %s (%d samples, %s to %s)\n", verdict, tr.Samples, tr.FirstTS, tr.LastTS)
	fmt.Printf("  footprint now %d MiB, rise %+d MiB, slope %+.0f MiB/h, up-steps %.0f%%\n",
		tr.LastFootprint>>20, tr.RiseBytes>>20, tr.SlopePerHour/(1<<20), tr.UpFraction*100)
	fmt.Println("  " + tr.Reason)
	return exit
}

func cmdDiagLag(cmd *cobra.Command, args []string) int {
	if len(args) != 0 {
		fmt.Fprintln(os.Stderr, "commandem: diag lag takes no arguments.")
		return 2
	}
	jsonOut, _ := cmd.Flags().GetBool("json")
	secs, _ := cmd.Flags().GetInt("seconds")
	pid, _ := cmd.Flags().GetInt("pid")
	dry, _ := cmd.Flags().GetBool("dry-run")
	if secs < 0 || secs > 120 {
		fmt.Fprintln(os.Stderr, "commandem: --seconds must be between 1 and 120.")
		return 2
	}
	opts := diag.LagOptions{Dir: filepath.Join(diagDir(), "lag"), PID: pid, Seconds: secs, Run: diagRunner}
	if dry {
		out, err := diagRunner.Run("ps", "-axo", "pid=,command=")
		if err == nil && pid == 0 {
			pid, err = diag.FindAppPID(string(out))
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		if secs == 0 {
			secs = 10
		}
		if jsonOut {
			return emitJSON(map[string]any{"lag": map[string]any{"dry_run": true, "pid": pid, "seconds": secs, "dir": opts.Dir}})
		}
		fmt.Printf("would sample pid %d for %ds into %s\n", pid, secs, opts.Dir)
		return 0
	}
	res, err := diag.CaptureLag(opts)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if jsonOut {
		return emitJSON(map[string]any{"lag": res})
	}
	fmt.Printf("sampled pid %d for %ds\n  %s\n  %s\n", res.PID, res.Seconds, res.Sample, res.Snapshot)
	if len(res.Notes) > 0 {
		fmt.Println("  notes: " + strings.Join(res.Notes, "; "))
	}
	return 0
}
