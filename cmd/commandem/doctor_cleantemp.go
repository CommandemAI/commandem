package main

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/CommandemAI/commandem/internal/tempclean"
)

// cmdDoctorCleanTemp lists, and with --apply removes, build and test leftovers
// older than a day: private test homes and scratch folders in the temp folder
// and stale Chrome code_sign_clone folders (the newest clone is never touched).
// It reads the Go build cache size but never clears it: `go clean -cache` does
// that, and a warm cache is worth keeping.
func cmdDoctorCleanTemp(apply, asJSON bool) int {
	env := tempclean.DefaultEnv()
	plan := tempclean.CleanTemp(env, 24*time.Hour, apply, time.Now())
	rep := tempclean.Scan(env)
	if asJSON {
		out, _ := json.MarshalIndent(map[string]any{"clean_temp": map[string]any{
			"applied":           apply,
			"items":             nonNil(plan.Items),
			"failed":            nonNil(plan.Failed),
			"temp_entries":      rep.TmpEntries,
			"clones":            rep.Clones,
			"go_build_bytes":    rep.GoBuildBytes,
			"go_build_estimate": rep.GoBuildEstimated,
		}}, "", "  ")
		fmt.Println(string(out))
	} else {
		verb := "would remove"
		if apply {
			verb = "removed"
		}
		fmt.Printf("commandem: doctor --clean-temp: %s %d item(s) older than a day (%s)\n", verb, len(plan.Items), env.TmpDir)
		for _, it := range plan.Items {
			fmt.Println("  " + it)
		}
		for _, f := range plan.Failed {
			fmt.Fprintln(os.Stderr, "commandem: could not remove "+f)
		}
		if !apply {
			fmt.Println("commandem: dry run. Re-run with --apply to delete these.")
		}
		for _, f := range rep.Findings(tempclean.Default) {
			fmt.Println("  still over a limit: " + f)
		}
		fmt.Println("  Go build cache: clear with `go clean -cache` (not touched here).")
	}
	if len(plan.Failed) > 0 {
		return 1
	}
	return 0
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
