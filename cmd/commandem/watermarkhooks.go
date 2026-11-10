package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/watermarkhook"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// Test seams for the live-human factor.
var (
	watermarkStdinIsTerminal           = func() bool { return term.IsTerminal(int(os.Stdin.Fd())) }
	watermarkConfirmInput    io.Reader = os.Stdin
)

// watermarkHumanConfirmed is the human factor for arming. It passes for the
// app's own confirmed dialog (--app-confirmed) or a typed "yes" on an
// interactive terminal. --yes never substitutes, and a non-terminal stdin is
// refused. BEST EFFORT: a same-user process can pass --app-confirmed or
// allocate a pty, exactly like the other env-marker guards.
func watermarkHumanConfirmed(cmd *cobra.Command, what string) bool {
	if app, _ := cmd.Flags().GetBool("app-confirmed"); app {
		return true
	}
	if !watermarkStdinIsTerminal() {
		fmt.Fprintln(os.Stderr, "commandem: arming the watermark hook needs a live human: run it from an interactive terminal or the app's confirmed dialog (--yes does not bypass this)")
		return false
	}
	fmt.Fprintf(os.Stderr, "This will %s and run pinned local code on files agents write. Type yes to continue: ", what)
	line, _ := bufio.NewReader(watermarkConfirmInput).ReadString('\n')
	if strings.TrimSpace(line) != "yes" {
		fmt.Fprintln(os.Stderr, "commandem: not confirmed; no state changed")
		return false
	}
	return true
}

// watermarkInsideRegisteredProject reports whether path lies within any
// registered project's working dir (agent-writable by construction).
func watermarkInsideRegisteredProject(path string) bool {
	projects, _ := registry.Load()
	for _, p := range projects {
		if p.WorkingDir == "" {
			continue
		}
		wd, err := watermarkPhysicalPath(p.WorkingDir)
		if err != nil {
			continue
		}
		if rel, err := filepath.Rel(wd, path); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// The named optional hook is configured by the owner, never by a plugin or
// unattended run. It is distinct from marketplace executable invocation.
func pluginsWatermarkHook(cmd *cobra.Command, args []string) int {
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "commandem: use plugins hook status PROJECT, bind PROJECT BUNDLE_DIR PYTHON, or mode PROJECT off|check|clean")
		return 2
	}
	action := args[0]
	if action != "status" && action != "bind" && action != "mode" {
		fmt.Fprintln(os.Stderr, "commandem: unknown watermark hook action")
		return 2
	}
	expected := map[string]int{"status": 2, "bind": 4, "mode": 3}[action]
	if len(args) != expected {
		fmt.Fprintln(os.Stderr, "commandem: watermark hook action has incorrect argument count")
		return 2
	}
	if action != "status" && (os.Getenv("COMMANDEM_PLUGIN") == "1" || os.Getenv("COMMANDEM_AGENT_RUN") == "1") {
		fmt.Fprintln(os.Stderr, "commandem: watermark hook configuration is owner-only; plugins and unattended agents cannot arm or change it")
		return 1
	}
	project, code := resolveProject(args[1])
	if code != 0 {
		return code
	}
	if action == "bind" && !watermarkHumanConfirmed(cmd, "bind a script bundle and interpreter") {
		return 1
	}
	if action == "mode" && args[2] == "clean" && !watermarkHumanConfirmed(cmd, "enable Clean mode, which rewrites files in place") {
		return 1
	}
	var status watermarkhook.Status
	var err error
	root, err := watermarkPhysicalPath(project.WorkingDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: watermark hook project folder is unavailable")
		return 1
	}
	switch action {
	case "status":
		status = watermarkhook.Inspect(root)
	case "bind":
		bundle, bundleErr := watermarkPhysicalPath(args[2])
		python, pythonErr := watermarkPhysicalPath(args[3])
		if bundleErr != nil || pythonErr != nil {
			fmt.Fprintln(os.Stderr, "commandem: watermark hook requires an existing local checkout directory and Python executable")
			return 1
		}
		if watermarkInsideRegisteredProject(bundle) || watermarkInsideRegisteredProject(python) {
			fmt.Fprintln(os.Stderr, "commandem: watermark hook bundle and interpreter must not live inside a registered project folder (agents can write there)")
			return 1
		}
		status, err = watermarkhook.Bind(root, bundle, python)
	case "mode":
		status, err = watermarkhook.SetMode(root, args[2])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: watermark hook configuration refused; "+status.Reason)
		return 1
	}
	if outputJSON, _ := cmd.Flags().GetBool("json"); outputJSON {
		return emitJSON(status)
	}
	fmt.Printf("Watermark hook: %s (%s)\n%s\n%s\n", status.Mode, status.State, status.Reason, status.CoverageNote)
	return 0
}

// Resolve the literal existing path before cleaning: link/../x follows the
// link before its parent component, just as the operating system does.
func watermarkPhysicalPath(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("absolute path required")
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	return filepath.Abs(real)
}

func cmdWatermarkFileHook(args []string) int {
	fs := flag.NewFlagSet("__watermark-file-hook", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	root := fs.String("project", "", "")
	config := fs.String("config", "", "")
	generation := fs.String("generation", "", "")
	if fs.Parse(args) != nil || fs.NArg() != 0 || *root == "" || *config == "" || *generation == "" ||
		os.Getenv("COMMANDEM_PLUGIN") == "1" || os.Getenv("COMMANDEM_AGENT_RUN") == "1" {
		fmt.Fprintln(os.Stderr, "commandem: watermark hook unavailable; invalid or unsupported invocation")
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	// Handle enforces its own payload cap and must retain stdin's Closer so a
	// stalled real hook input can be released when that deadline expires.
	result := watermarkhook.Handle(ctx, *root, *config, *generation, os.Stdin)
	_, _ = io.WriteString(os.Stdout, result.Stdout)
	if result.Stderr != "" {
		_, _ = io.WriteString(os.Stderr, strings.TrimRight(result.Stderr, "\n")+"\n")
	}
	return result.ExitCode
}

// watermarkHookMutationArgs accepts both the raw main-entry argv and the
// positional handler shape. Skip the existing plugins flags with values so
// their payload cannot become a command. The handler repeats the owner check.
func watermarkHookMutationArgs(args []string) bool {
	var positional []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") {
			flagName := strings.SplitN(a, "=", 2)[0]
			if !strings.Contains(a, "=") {
				switch flagName {
				case "--registry", "--submitter", "--version", "--expect-sha":
					i++
				}
			}
			continue
		}
		if a != "" {
			positional = append(positional, a)
		}
	}
	if len(positional) > 0 && positional[0] == "plugins" {
		positional = positional[1:]
	}
	return len(positional) >= 2 && positional[0] == "hook" && (positional[1] == "bind" || positional[1] == "mode")
}
