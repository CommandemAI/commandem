package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/CommandemAI/commandem/internal/mergedriver"
)

// cmdMergeDriver is `commandem merge-driver roadmap %O %A %B %P` (what git
// runs) and `commandem merge-driver install [dir] [--dry-run]` (per-repo
// wiring; never global). Git reads only the exit code: 0 means the merge in
// %A is clean, non-zero leaves git's conflict output there.
func cmdMergeDriver(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem merge-driver roadmap %O %A %B %P | install [dir] [--dry-run]")
		return 2
	}
	switch args[0] {
	case "roadmap":
		if len(args) != 5 {
			fmt.Fprintln(os.Stderr, "commandem: usage: commandem merge-driver roadmap %O %A %B %P")
			return 2
		}
		merged, err := mergedriver.MergeRoadmap(args[1], args[2], args[3])
		if errors.Is(err, mergedriver.ErrPortRequired) {
			fmt.Fprintf(os.Stderr, "commandem: merge-driver: %s: %v\n", args[4], err)
			return 1
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: merge-driver: %v\n", err)
			return 2
		}
		if !merged {
			fmt.Fprintf(os.Stderr, "commandem: %s has a real conflict; git's conflict markers are in place\n", args[4])
			return 1
		}
		return 0
	case "install":
		dir, dry := ".", false
		for _, a := range args[1:] {
			if a == "--dry-run" {
				dry = true
			} else {
				dir = a
			}
		}
		abs, err := filepath.Abs(dir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		res, err := mergedriver.Install(abs, dry)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: merge-driver install: %v\n", err)
			return 1
		}
		verb := "installed"
		if dry {
			verb = "dry run"
		}
		fmt.Printf("commandem: merge driver %s for this repository only: .gitattributes %s, local git config %s\n", verb, res.Attributes, res.Config)
		return 0
	}
	fmt.Fprintf(os.Stderr, "commandem: unknown merge-driver action %q\n", args[0])
	return 2
}
