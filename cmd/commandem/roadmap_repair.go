package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/manifestfix"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/store"
)

// cmdRoadmapRepair is `commandem roadmap repair <pattern> --keep-both
// [--apply]`: it names why a project's commandem.toml does not parse and, for
// the one safe case (a merge where both sides appended complete Mission or
// Campaign blocks), keeps both. Audit-shaped: dry run unless --apply.
//
// Trigger: merge conflict markers in the roadmap stalled every lane in a
// project on 2026-11-18 and 2026-11-19. Everything else is refused with the
// cause named; nothing is guessed.
func cmdRoadmapRepair(cmd *cobra.Command, args []string) int {
	asJSON, _ := cmd.Flags().GetBool("json")
	apply, _ := cmd.Flags().GetBool("apply")
	keepBoth, _ := cmd.Flags().GetBool("keep-both")
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem roadmap repair <pattern> [--keep-both] [--apply]")
		return 2
	}
	p, code := resolveProject(args[0])
	if p == nil {
		return code
	}
	wd := p.WorkingDir
	path := registry.ManifestPath(wd)
	if apply {
		primary, _ := cmd.Flags().GetBool("primary")
		if code := guardWriteTarget(wd, p.Name, primary); code != 0 {
			return code
		}
		release, err := registry.LockRoadmap(wd)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: lock roadmap: %v\n", err)
			return 1
		}
		defer release()
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: read %s: %v\n", path, err)
		return 1
	}
	d := manifestfix.Diagnose(raw)
	merging := manifestfix.MergeInProgress(wd)
	report := map[string]any{
		"project": p.Name, "path": path, "kind": d.Kind,
		"message": d.Message(filepath.Base(path)), "fix": d.Fix(p.Name, merging),
		"merge_in_progress": merging, "applied": false,
	}
	if d.Kind == manifestfix.KindConflict {
		report["regions"] = d.Regions
	}
	emit := func(code int, errText string) int {
		if errText != "" {
			report["refused"] = errText
		}
		if asJSON {
			b, _ := json.MarshalIndent(map[string]any{"repair": report}, "", "  ")
			fmt.Println(string(b))
			if errText != "" {
				fmt.Fprintf(os.Stderr, "commandem: %s\n", errText)
			}
			return code
		}
		if errText != "" {
			fmt.Fprintf(os.Stderr, "commandem: %s\n", errText)
		}
		return code
	}
	switch d.Kind {
	case manifestfix.KindOK:
		report["message"] = filepath.Base(path) + " parses; nothing to repair"
		if !asJSON {
			fmt.Println(report["message"])
		}
		return emit(0, "")
	case manifestfix.KindInvalid:
		if !asJSON {
			fmt.Println(report["message"])
		}
		return emit(1, "this is not a merge conflict, so there is no safe automatic repair; fix the TOML at the line named above")
	}
	if !asJSON {
		fmt.Println(report["message"])
		for _, r := range d.Regions {
			fmt.Printf("  region lines %d-%d (separator at %d)\n", r.Start, r.End, r.Sep)
		}
		if merging {
			fmt.Println("a merge is in progress: `git merge --abort` undoes it")
		}
	}
	if !keepBoth {
		return emit(1, "pass --keep-both to keep both sides when each only appended Mission or Campaign blocks; otherwise resolve by hand")
	}
	out, n, err := manifestfix.RepairKeepBoth(raw)
	if err != nil {
		return emit(1, "refusing to repair: "+err.Error())
	}
	report["regions_repaired"] = n
	if !apply {
		if !asJSON {
			fmt.Printf("dry run: would keep both sides of %d region(s) and write %s; pass --apply to write\n", n, path)
		}
		return emit(0, "")
	}
	if err := store.WriteAtomic(path, out, 0o644); err != nil {
		return emit(1, fmt.Sprintf("write %s: %v", path, err))
	}
	report["applied"] = true
	if !asJSON {
		fmt.Printf("repaired %d region(s) in %s; both sides kept and the file parses\n", n, path)
	}
	return emit(0, "")
}
