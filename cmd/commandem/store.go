package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/playstore"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// cmdStore is the store-listing surface: `screenshots` measures, strips,
// rule-checks and records a capture (or checks it for staleness) and
// `play-upload` diffs and pushes the Play listing and `play-release`
// ships a signed bundle to the internal or alpha track. Logic lives in
// internal/playstore; this file only parses flags and prints.
func cmdStore(cmd *cobra.Command, args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: store <screenshots|play-upload|play-release> ...")
		return 2
	}
	switch args[0] {
	case "screenshots":
		return storeScreenshots(cmd, args[1:])
	case "play-upload":
		return storePlayUpload(cmd, args[1:])
	case "play-release":
		return storePlayRelease(cmd, args[1:])
	}
	fmt.Fprintf(os.Stderr, "commandem: unknown store subcommand %q (screenshots|play-upload|play-release).\n", args[0])
	return 2
}

func storeAssetsRoot() string {
	return filepath.Join(support.Dir(), "store-assets", "play")
}

func storeFail(jsonOut bool, key string, err error) int {
	fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
	return 1
}

func storeEmit(key string, v any) {
	b, _ := json.MarshalIndent(map[string]any{key: v}, "", "  ")
	fmt.Println(string(b))
}

func storeScreenshots(cmd *cobra.Command, args []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	check, _ := cmd.Flags().GetBool("check")
	if check {
		return storeScreenshotsCheck(cmd, jsonOut)
	}
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: store screenshots <dir> [--apply] | store screenshots --check")
		return 2
	}
	apply, _ := cmd.Flags().GetBool("apply")
	ver, _ := cmd.Flags().GetString("app-version")
	commit, _ := cmd.Flags().GetString("git-commit")
	dir := args[0]
	stripped := []string{}
	if apply {
		for _, set := range playstore.SetNames() {
			files, _ := filepath.Glob(filepath.Join(dir, set, "*.png"))
			for _, f := range files {
				changed, err := playstore.StripAlpha(f)
				if err != nil {
					return storeFail(jsonOut, "store_screenshots", err)
				}
				if changed {
					stripped = append(stripped, filepath.ToSlash(strings.TrimPrefix(f, dir+string(os.PathSeparator))))
				}
			}
		}
	}
	m, err := playstore.BuildManifest(dir, playstore.Meta{AppVersion: ver, GitCommit: commit})
	if err != nil {
		return storeFail(jsonOut, "store_screenshots", err)
	}
	wrote := ""
	if apply {
		b, _ := json.MarshalIndent(m, "", "  ")
		wrote = filepath.Join(dir, "manifest.json")
		if err := store.WriteAtomic(wrote, append(b, '\n'), 0o644); err != nil {
			return storeFail(jsonOut, "store_screenshots", err)
		}
	}
	if jsonOut {
		storeEmit("store_screenshots", map[string]any{"dir": dir, "applied": apply, "alpha_stripped": stripped,
			"manifest_written": wrote, "manifest": m})
	} else {
		for _, s := range m.Sets {
			state := "ok"
			if !s.OK {
				state = "FAIL"
			}
			fmt.Printf("%-24s %d image(s)  %s\n", s.Set, s.Count, state)
			for _, v := range s.Violations {
				fmt.Printf("  - %s\n", v)
			}
		}
		if len(stripped) > 0 {
			fmt.Printf("stripped alpha from %d file(s)\n", len(stripped))
		}
		if apply {
			fmt.Printf("wrote %s\n", wrote)
		} else {
			fmt.Println("dry run: pass --apply to strip alpha and write manifest.json")
		}
		fmt.Printf("rules: %s\n", playstore.RulesSource)
	}
	if !m.OK {
		return 1
	}
	return 0
}

// storeScreenshotsCheck reports whether the newest capture predates the
// latest change to the Android UI. Exit 1 means stale or no capture.
func storeScreenshotsCheck(cmd *cobra.Command, jsonOut bool) int {
	root, _ := cmd.Flags().GetString("root")
	if root == "" {
		root = storeAssetsRoot()
	}
	path, m, err := playstore.NewestManifest(root)
	if err != nil {
		return storeFail(jsonOut, "store_screenshots", err)
	}
	top, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return storeFail(jsonOut, "store_screenshots", fmt.Errorf("run this inside the Commandem checkout: %w", err))
	}
	r := playstore.CheckStale(strings.TrimSpace(string(top)), m.GitCommit)
	if jsonOut {
		storeEmit("store_screenshots", map[string]any{"manifest": path, "app_version": m.AppVersion, "check": r})
	} else {
		state := "current"
		if r.Stale {
			state = "STALE"
		}
		fmt.Printf("%s: %s (%s)\n", state, r.Reason, path)
		for _, c := range r.Changes {
			fmt.Printf("  %s\n", c)
		}
		if r.Stale {
			fmt.Println("rerun: make play-screenshots")
		}
	}
	if r.Stale {
		return 1
	}
	return 0
}
