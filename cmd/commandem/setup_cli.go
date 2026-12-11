package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/CommandemAI/commandem/internal/clinstall"
	"github.com/spf13/cobra"
)

// cmdSetupCLI implements `setup cli --status|--install|--uninstall`. The app's
// menu and Settings row run this verb, so the decision logic lives only in
// internal/clinstall. Never needs root: it only writes a directory the user
// can already write.
func cmdSetupCLI(cmd *cobra.Command) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	install, _ := cmd.Flags().GetBool("install")
	uninstall, _ := cmd.Flags().GetBool("uninstall")
	status, _ := cmd.Flags().GetBool("status")
	dirFlag, _ := cmd.Flags().GetString("dir")
	srcFlag, _ := cmd.Flags().GetString("source")
	n := 0
	for _, b := range []bool{install, uninstall, status} {
		if b {
			n++
		}
	}
	if n != 1 {
		fmt.Fprintln(os.Stderr, "commandem: usage: setup cli --install|--uninstall|--status [--json] [--dir DIR]")
		return 2
	}
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 1
	}
	pathDirs := clinstall.LoginPath(cmd.Context(), 5*time.Second)
	linkDirs := clinstall.Candidates(home)
	if dirFlag != "" {
		linkDirs = []string{filepath.Clean(dirFlag)}
	}
	source := srcFlag
	if source == "" {
		if source, err = os.Executable(); err == nil {
			if r, e := filepath.EvalSymlinks(source); e == nil {
				source = r
			}
		}
	}
	out := map[string]any{}
	fail := func(err error) int {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 1
	}
	switch {
	case install:
		target := clinstall.ChooseTarget(pathDirs, home, clinstall.Writable)
		if dirFlag != "" {
			target = clinstall.Target{Dir: linkDirs[0], OnPath: containsDir(pathDirs, linkDirs[0])}
		}
		if plan, _ := cmd.Flags().GetBool("plan"); plan {
			link := filepath.Join(target.Dir, clinstall.LinkName)
			out["cli"] = map[string]any{"action": "plan", "path": link, "target": source,
				"on_path": target.OnPath, "shell_line": target.ShellLine}
			if !jsonOut {
				fmt.Printf("Would link %s -> %s\n", link, source)
			}
			return finishCLI(jsonOut, out)
		}
		link, err := clinstall.Install(target.Dir, source)
		if err != nil {
			return fail(err)
		}
		out["cli"] = map[string]any{"action": "installed", "path": link, "target": source,
			"on_path": target.OnPath, "shell_line": target.ShellLine}
		if !jsonOut {
			fmt.Printf("Installed %s -> %s\n", link, source)
			if !target.OnPath {
				fmt.Printf("%s is not on your PATH. Add this line to ~/.zshrc:\n  %s\n", target.Dir, shellLineFor(target))
			}
		}
	case uninstall:
		removed := false
		for _, d := range linkDirs {
			ok, err := clinstall.Uninstall(d)
			if err != nil {
				return fail(err)
			}
			removed = removed || ok
		}
		out["cli"] = map[string]any{"action": "uninstalled", "removed": removed}
		if !jsonOut {
			if removed {
				fmt.Println("Removed the commandem link.")
			} else {
				fmt.Println("Nothing to remove: no Commandem-owned commandem link found.")
			}
		}
	default:
		// Include ~/.local/bin and any PATH dir so a shadowing copy is found.
		st := clinstall.Resolve(pathDirs, linkDirs)
		st = clinstall.Assess(st, clinstall.FirstOnPath(pathDirs), source, resolveVersion(), cliBuildOf)
		out["cli"] = st
		if !jsonOut {
			fmt.Println(st.Detail)
		}
	}
	return finishCLI(jsonOut, out)
}

func finishCLI(jsonOut bool, out map[string]any) int {
	if jsonOut {
		return emitJSON(out)
	}
	return 0
}

func containsDir(dirs []string, d string) bool {
	for _, x := range dirs {
		if filepath.Clean(x) == filepath.Clean(d) {
			return true
		}
	}
	return false
}

func shellLineFor(t clinstall.Target) string {
	if t.ShellLine != "" {
		return t.ShellLine
	}
	return `export PATH="` + t.Dir + `:$PATH"`
}

// cliBuildOf asks another commandem binary for its build string, bounded.
func cliBuildOf(path string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "version", "--json").Output()
	if err != nil {
		return ""
	}
	var v struct {
		Version string `json:"version"`
	}
	if json.Unmarshal(out, &v) != nil {
		return ""
	}
	return v.Version
}
