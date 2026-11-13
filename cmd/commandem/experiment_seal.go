package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/CommandemAI/commandem/internal/expseal"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/spf13/cobra"
)

// cmdExperimentSeal handles the --seal, --seal-verify and --seal-drop modes
// of `experiment`. It is a thin shell over internal/expseal: flags, path
// resolution and printing only. Returns handled=false for other modes.
func cmdExperimentSeal(cmd *cobra.Command, args []string) (code int, handled bool) {
	seal, _ := cmd.Flags().GetString("seal")
	verify, _ := cmd.Flags().GetString("seal-verify")
	drop, _ := cmd.Flags().GetString("seal-drop")
	if seal == "" && verify == "" && drop == "" {
		return 0, false
	}
	jsonOut, _ := cmd.Flags().GetBool("json")
	apply, _ := cmd.Flags().GetBool("apply")
	includeRecent, _ := cmd.Flags().GetBool("include-recent")
	anchor, _ := cmd.Flags().GetString("seal-anchor")
	ack, _ := cmd.Flags().GetStringSlice("ack-missing")
	reason, _ := cmd.Flags().GetString("reason")
	modes := 0
	for _, s := range []string{seal, verify, drop} {
		if s != "" {
			modes++
		}
	}
	if modes != 1 || len(args) != 0 {
		fmt.Fprintln(os.Stderr, "commandem: experiment takes exactly one of --seal, --seal-verify or --seal-drop")
		return 2, true
	}
	if drop != "" {
		fmt.Fprintln(os.Stderr, "commandem:", expseal.Drop(drop))
		return 1, true
	}
	base := support.Dir()
	if base == "" {
		fmt.Fprintln(os.Stderr, "commandem: cannot resolve the support directory")
		return 1, true
	}
	if anchor == "" {
		anchor = defaultSealAnchor()
	}
	sealedRoot := filepath.Join(base, "sealed")

	if verify != "" {
		dir := verify
		if !strings.Contains(verify, string(os.PathSeparator)) {
			dir = filepath.Join(sealedRoot, verify)
		}
		res, err := expseal.Verify(dir, anchor)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem:", err)
			return 1, true
		}
		if jsonOut {
			printSealJSON("verify", res)
		} else {
			printVerify(res)
		}
		if !res.OK {
			return 1, true
		}
		return 0, true
	}

	if apply && (os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1") {
		fmt.Fprintln(os.Stderr, "commandem: `experiment --seal --apply` is refused inside an unattended agent run or a plugin. Run it yourself.")
		return 1, true
	}
	study := seal
	if !strings.Contains(seal, string(os.PathSeparator)) {
		if _, err := os.Stat(seal); err != nil {
			study = filepath.Join(base, "research-archive", seal)
		}
	}
	study, _ = filepath.Abs(study)
	rep, err := expseal.Run(expseal.Options{
		StudyPath: study, SealedRoot: sealedRoot, AnchorDir: anchor, Apply: apply,
		IncludeRecent: includeRecent, AckMissing: ack, Reason: reason, SealerCommit: resolveVersion(),
	})
	if rep == nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 1, true
	}
	if jsonOut {
		printSealJSON("seal", rep)
	} else {
		printSealReport(rep, apply)
	}
	if err != nil {
		if !errors.Is(err, expseal.ErrRefused) {
			fmt.Fprintln(os.Stderr, "commandem:", err)
		}
		return 1, true
	}
	return 0, true
}

func defaultSealAnchor() string {
	if out, err := exec.Command("git", "rev-parse", "--show-toplevel").Output(); err == nil {
		return filepath.Join(strings.TrimSpace(string(out)), "docs", "seals")
	}
	return filepath.Join("docs", "seals")
}

func printSealJSON(key string, v any) {
	b, _ := json.MarshalIndent(map[string]any{key: v}, "", "  ")
	fmt.Println(string(b))
}

func printVerify(r *expseal.VerifyResult) {
	state := "OK"
	if !r.OK {
		state = "FAILED"
	}
	fmt.Printf("verify %s: %s (%d files checked)\n", r.ID, state, r.FilesChecked)
	fmt.Printf("  denominator source: %s; planned %d, attempts %d %v\n", r.DenominatorSource, r.Counts.Planned, r.Counts.Attempts, r.Counts.ByState)
	if len(r.AckedGaps) > 0 {
		fmt.Printf("  acknowledged gaps: %s\n", strings.Join(r.AckedGaps, ", "))
	}
	for _, f := range r.Failures {
		fmt.Printf("  FAIL %s: %s\n", f.Code, f.Message)
	}
	if r.OK {
		fmt.Printf("  cite as %s\n", r.Citation)
	}
}

func printSealReport(r *expseal.Report, apply bool) {
	mode := "DRY RUN (nothing written)"
	if apply {
		mode = "APPLY"
	}
	fmt.Printf("seal %s: %s\n", r.ID, mode)
	if r.KeptWhole {
		fmt.Printf("  kept whole: %s\n", r.KeptWholeBy)
	}
	fmt.Printf("  kept: %d files, %s %v\n", r.Kept.Files, sealHuman(r.Kept.Bytes), r.Kept.ByCategory)
	fmt.Printf("  would drop (later, owner-approved; not enabled): %d paths, %s %v\n", r.WouldDrop.Paths, sealHuman(r.WouldDrop.Bytes), r.WouldDrop.ByClass)
	for _, d := range r.WouldDrop.Largest {
		if len(r.WouldDrop.Largest) > 5 && d.Bytes == 0 {
			continue
		}
		fmt.Printf("    %-12s %10s  %s\n", d.Class, sealHuman(d.Bytes), d.Path)
	}
	c := r.Units
	fmt.Printf("  units: %s denominator, planned %d, attempts %d %v, transcripts %d present / %d missing\n", c.DenominatorSource, c.Planned, c.Attempts, c.ByState, c.TranscriptsPresent, c.TranscriptsMissing)
	cap, prob := 0, 0
	for _, k := range r.Checks {
		if k.Captured {
			cap++
		}
		if k.Dropped && k.Problem != "" {
			prob++
		}
	}
	fmt.Printf("  checkouts: %d (%d captured as patches, %d refused)\n", len(r.Checks), cap, prob)
	if r.UnclassifiedCount > 0 {
		fmt.Printf("  unclassified (kept): %d files, %s\n", r.UnclassifiedCount, sealHuman(r.UnclassifiedBytes))
	}
	fmt.Printf("  excluded, never opened (%d):\n", len(r.Excluded))
	for _, e := range r.Excluded {
		fmt.Printf("    %s (%s) %s\n", e.Path, sealHuman(e.Bytes), e.Reason)
	}
	for _, n := range r.Notes {
		fmt.Println("  note:", n)
	}
	for _, f := range r.Refusals {
		fmt.Println("  REFUSED:", f)
	}
	if r.Applied {
		fmt.Printf("  sealed at %s\n  cite as seal:%s@%.12s\n  commit the anchor copy under docs/seals/\n", r.SealedPath, r.ID, r.SealSHA)
	}
}

func sealHuman(n int64) string {
	f := float64(n)
	for _, u := range []string{"B", "KB", "MB", "GB", "TB"} {
		if f < 1024 || u == "TB" {
			if u == "B" {
				return fmt.Sprintf("%d B", n)
			}
			return fmt.Sprintf("%.1f %s", f, u)
		}
		f /= 1024
	}
	return ""
}
