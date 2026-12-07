package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/supportbundle"
)

// cmdSupport is `commandem support bundle`: a local, scrubbed, 0600 archive of
// versions, project names, a doctor report and recent log tails for a bug
// report. Dry-run by default (lists what it would include); --apply writes. It
// never uploads or sends anything.
func cmdSupport(cmd *cobra.Command, args []string) int {
	if len(args) != 1 || args[0] != "bundle" {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem support bundle [--out DIR] [--since 24h] [--apply] [--json]")
		return 2
	}
	jsonOut, _ := cmd.Flags().GetBool("json")
	apply, _ := cmd.Flags().GetBool("apply")
	out, _ := cmd.Flags().GetString("out")
	since, _ := cmd.Flags().GetDuration("since")
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: support bundle: cannot resolve the home folder: %v\n", err)
		return 1
	}
	if out == "" {
		out = home
		if st, serr := os.Stat(filepath.Join(home, "Desktop")); serr == nil && st.IsDir() {
			out = filepath.Join(home, "Desktop")
		}
	}
	var projects []string
	if configs, rerr := registry.Load(); rerr == nil {
		for _, c := range configs {
			projects = append(projects, c.Name)
		}
		sort.Strings(projects)
	}
	files, err := supportbundle.Build(supportbundle.Options{
		Home:     home,
		LogDirs:  []string{filepath.Join(home, "Library", "Logs", "Commandem"), support.Path("diagnostics")},
		Since:    since,
		Now:      time.Now(),
		Version:  resolveVersion(),
		Projects: projects,
		Extra:    map[string]func() (string, error){"doctor.json": doctorJSON},
		NoScrub:  os.Getenv("COMMANDEM_SUPPORT_BUNDLE_NO_SCRUB") == "1", // test control: the post-scan must refuse
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	path := filepath.Join(out, "commandem-support-"+time.Now().Format("20060102-150405")+".zip")
	if apply {
		if err := supportbundle.WriteZip(path, files); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: support bundle: %v\n", err)
			return 1
		}
	}
	type fileInfo struct {
		Name       string `json:"name"`
		Bytes      int    `json:"bytes"`
		Redactions int    `json:"redactions"`
	}
	infos := make([]fileInfo, 0, len(files))
	total := 0
	for _, f := range files {
		infos = append(infos, fileInfo{f.Name, len(f.Data), f.Redactions})
		total += f.Redactions
	}
	if jsonOut {
		return emitJSON(map[string]any{"bundle": map[string]any{"path": path, "written": apply, "files": infos, "redactions": total}})
	}
	verb := "would write"
	if apply {
		verb = "wrote"
	}
	fmt.Printf("%s %s (%d files, %d redactions; local file only, mode 0600)\n", verb, path, len(files), total)
	for _, i := range infos {
		fmt.Printf("  %s  %d bytes  %d redactions\n", i.Name, i.Bytes, i.Redactions)
	}
	if !apply {
		fmt.Println("dry run: nothing was written. Re-run with --apply to write the archive.")
	}
	return 0
}

// doctorJSON runs this binary's own read-only `doctor --json`, bounded.
func doctorJSON() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	b, err := exec.CommandContext(ctx, exe, "doctor", "--json").Output()
	if err != nil && len(b) == 0 {
		return "", err
	}
	if !json.Valid(b) {
		return "", fmt.Errorf("doctor did not return JSON")
	}
	return string(b), nil
}
