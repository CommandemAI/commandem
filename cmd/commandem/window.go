package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/laneid"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/workbench"
	"github.com/CommandemAI/commandem/internal/writewindow"
	"github.com/spf13/cobra"
)

const writeWindowHookProtocol = "commandem-write-window-preflight-v1"

func cmdWindow(cmd *cobra.Command, args []string) int {
	if len(args) < 1 || len(args) > 2 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem window show|check|open|hold|release [<project>]")
		return 2
	}
	action := args[0]
	if action != "show" && action != "check" && action != "open" && action != "hold" && action != "release" {
		fmt.Fprintf(os.Stderr, "commandem: unknown window action %q\n", action)
		return 2
	}
	flags := cmd.Flags()
	tokenize, _ := flags.GetBool("tokenize")
	tokenStdin, _ := flags.GetBool("hold-token-stdin")
	jsonOut, _ := flags.GetBool("json")
	if (tokenize && (action != "hold" || !jsonOut)) || (tokenStdin && action != "release") {
		fmt.Fprintln(os.Stderr, "commandem: --tokenize requires window hold --json, and --hold-token-stdin requires window release.")
		return 2
	}
	rawMission, _ := flags.GetString("mission")
	if flags.Changed("mission") && (action != "hold" || strings.TrimSpace(rawMission) == "") {
		fmt.Fprintln(os.Stderr, "commandem: --mission requires window hold and a nonempty Mission reference.")
		return 2
	}
	if action == "show" || action == "check" {
		if flags.Changed("reason") || flags.Changed("ttl") {
			fmt.Fprintln(os.Stderr, "commandem: --reason and --ttl are for write window changes.")
			return 2
		}
		project, code := requestedWindowProject(args[1:])
		if code != 0 {
			return code
		}
		return inspectWriteWindow(project, action, jsonOut)
	}
	reason, _ := flags.GetString("reason")
	if strings.TrimSpace(reason) == "" {
		fmt.Fprintln(os.Stderr, "commandem: --reason is required for window changes.")
		return 2
	}
	opts := writewindow.HoldOptions{}
	if flags.Changed("ttl") {
		value, _ := flags.GetString("ttl")
		duration, err := time.ParseDuration(value)
		if action != "hold" || err != nil || duration <= 0 {
			fmt.Fprintln(os.Stderr, "commandem: --ttl requires a positive duration and window hold.")
			return 2
		}
		opts.TTL = duration
	}

	project, code := requestedWindowProject(args[1:])
	if code != 0 {
		return code
	}
	store := writewindow.Default()
	var lease writewindow.Lease
	var err error
	var token string
	switch action {
	case "open":
		lease, err = store.Open(project, reason)
	case "hold":
		if rawMission != "" {
			base, ok := registeredProject(project)
			if !ok {
				fmt.Fprintf(os.Stderr, "commandem: cannot resolve Mission for base project %q.\n", project)
				return 1
			}
			opts.MissionRef, err = resolveMissionRefFlag(rawMission, base.Name, base.WorkingDir)
			if err != nil {
				break
			}
		}
		opts.HolderSession = writeWindowCallerSession()
		if tokenize {
			lease, token, err = store.HoldTokenized(project, reason, opts)
		} else {
			lease, err = store.HoldWithOptions(project, reason, opts)
		}
	case "release":
		if tokenStdin {
			var raw []byte
			raw, err = io.ReadAll(io.LimitReader(os.Stdin, 66))
			if err == nil {
				value := strings.TrimSuffix(string(raw), "\n")
				lease, err = store.ReleaseTokenized(project, reason, value)
			}
		} else {
			lease, err = store.Release(project, reason)
		}
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if jsonOut {
		out := map[string]any{"window": lease}
		if token != "" {
			out["hold_token"] = token
		}
		return emitJSON(out)
	}
	fmt.Printf("commandem: write window for %q is %s. %s\n", lease.Project, lease.State, lease.Reason)
	return 0
}

func inspectWriteWindow(project, action string, jsonOut bool) int {
	if action == "check" && !jsonOut {
		if err := checkWriteWindow(project); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		return 0
	}
	state := writewindow.New(support.InspectionPath("write-windows"))
	var lease writewindow.Lease
	var err error
	if action == "check" {
		lease, err = state.Check(project, writeWindowCallerSession())
	} else {
		lease, err = state.Read(project)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if lease.Project == "" {
		lease = writewindow.Lease{Project: project, State: writewindow.Open}
	}
	if jsonOut {
		return emitJSON(map[string]any{"window": lease})
	}
	status := string(lease.State)
	if lease.Expired {
		status = "open (previous hold expired)"
	}
	fmt.Printf("Write window for %q is %s.\n", project, status)
	if lease.HolderSession != "" {
		fmt.Printf("Holder session %s\n", lease.HolderSession)
	}
	if lease.MissionRef != "" {
		fmt.Printf("Mission %s\n", lease.MissionRef)
	}
	if lease.Reason != "" {
		fmt.Printf("Reason %s\n", lease.Reason)
	}
	if !lease.ExpiresAt.IsZero() {
		fmt.Printf("Expires %s\n", lease.ExpiresAt.UTC().Format(time.RFC3339))
	}
	return 0
}

// The Git hooks use the no-argument check from the checkout root.
func gitLocalWriteWindowCheck() int {
	dir, err := os.Getwd()
	var project string
	if err == nil {
		project, err = registeredWindowRepo(dir)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: cannot check write window: %v\n", err)
		return 1
	}
	return inspectWriteWindow(project, "check", false)
}

func requestedWindowProject(args []string) (string, int) {
	if len(args) == 1 {
		cfg, code := resolveConfig(args[0])
		if code != 0 {
			return "", code
		}
		project, err := workbenchWindowProject(cfg)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return "", 1
		}
		return project, 0
	}
	cwd, err := os.Getwd()
	if err == nil {
		var project string
		project, err = registeredWindowRepo(cwd)
		if project != "" {
			return project, 0
		}
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: cannot resolve write window project: %v\n", err)
		return "", 1
	}
	fmt.Fprintln(os.Stderr, "commandem: pass a registered project or run inside its Git checkout.")
	return "", 2
}

func workbenchWindowProject(cfg *registry.ProjectConfig) (string, error) {
	project, err := registeredWindowRepo(cfg.WorkingDir)
	if err != nil {
		return "", err
	}
	if project != "" {
		return project, nil
	}
	return cfg.Name, nil
}

// Resolve an exact Git primary checkout so all its linked worktrees share
// one lease. A nested repository does not inherit its parent's window.
func registeredWindowRepo(dir string) (string, error) {
	configs, err := registry.LoadFrom(support.InspectionPath("projects"))
	if err != nil || len(configs) == 0 {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	primary, err := workbench.PrimaryDirContext(ctx, dir)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(primary)
	if err != nil {
		return "", err
	}
	var project string
	for _, cfg := range configs {
		other, err := os.Stat(cfg.WorkingDir)
		if err != nil || !os.SameFile(info, other) {
			continue
		}
		if project != "" && project != cfg.Name {
			return "", fmt.Errorf("multiple registered projects match the Git primary checkout")
		}
		project = cfg.Name
	}
	return project, nil
}

func checkWriteWindow(project string) error {
	if project == "" {
		return nil
	}
	// Inspection follows the existing support root without migrating or
	// creating unrelated startup state in an installed Git hook.
	store := writewindow.New(support.InspectionPath("write-windows"))
	lease, err := store.Check(project, writeWindowCallerSession())
	if err != nil {
		return fmt.Errorf("write window check for %s: %w", project, err)
	}
	if lease.Expired {
		fmt.Fprintf(os.Stderr, "commandem: previous write window hold for %q expired at %s. Proceeding. Hold reason was %s\n",
			project, lease.ExpiresAt.UTC().Format(time.RFC3339), lease.Reason)
	}
	return nil
}

func gitPushWriteWindowPreflight() int {
	// The installed hook uses this marker to distinguish an older binary
	// from a supported preflight that returned a normal Git refusal.
	fmt.Println(writeWindowHookProtocol)
	dir, err := os.Getwd()
	if err == nil {
		var project string
		project, err = registeredWindowRepo(dir)
		if err == nil {
			err = checkWriteWindow(project)
		}
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: push refused: %v\n", err)
		return 1
	}
	return 0
}

// Resolve the same identity used when holding a window; an address alone is not identity.
func writeWindowCallerSession() string { return laneid.Caller().SessionID }
