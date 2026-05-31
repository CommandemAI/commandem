package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/example-org/private-repo/internal/support"
)

// pluginDir returns the directory where polaris looks for plugin
// executables. Uses ~/.config/polaris/plugins/ (XDG-ish even on macOS;
// the application-support dir is for polaris's own state, plugins are
// user-installed extensions that belong in the config tree).
func pluginDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "polaris", "plugins")
}

// findPlugin checks whether a plugin named polaris-<name> exists in
// the plugins directory and is executable. Returns the full path or ""
// if not found. name must already be stripped of the "polaris-" prefix.
func findPlugin(name string) string {
	dir := pluginDir()
	if dir == "" {
		return ""
	}
	path := filepath.Join(dir, "polaris-"+name)
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return ""
	}
	if info.Mode()&0o111 == 0 {
		return ""
	}
	return path
}

// execPlugin runs a plugin executable, passing through stdin/stdout/
// stderr and setting plugin-contract environment variables. Returns
// the plugin's exit code.
func execPlugin(path string, args []string) int {
	cmd := exec.Command(path, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = append(os.Environ(),
		"POLARIS_PLUGIN=1",
		"POLARIS_SUPPORT_DIR="+support.Dir(),
		"POLARIS_REGISTRY_DIR="+support.Path("projects"),
		"POLARIS_BIN="+selfPath(),
	)
	if err := cmd.Run(); err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			return exitErr.ExitCode()
		}
		return 1
	}
	return 0
}

// selfPath returns the path to the currently running polaris binary.
// Falls back to os.Args[0] if os.Executable() fails.
func selfPath() string {
	if p, err := os.Executable(); err == nil {
		return p
	}
	return os.Args[0]
}

// listPlugins returns the sorted names (without the polaris- prefix)
// of all executable plugins in the plugins directory.
func listPlugins() []string {
	dir := pluginDir()
	if dir == "" {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if !strings.HasPrefix(e.Name(), "polaris-") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		if info.Mode()&0o111 == 0 {
			continue
		}
		name := strings.TrimPrefix(e.Name(), "polaris-")
		if name != "" {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

// cmdPlugins lists installed plugins or prints the plugins directory.
func cmdPlugins(args []string) int {
	for _, a := range args {
		if a == "--path" || a == "-path" {
			fmt.Println(pluginDir())
			return 0
		}
		if a == "-h" || a == "--help" || a == "-help" {
			fmt.Println("Usage: polaris plugins [--path]")
			fmt.Println()
			fmt.Println("  List installed plugins (executables in the plugins directory).")
			fmt.Println("  --path  Print the plugins directory path and exit.")
			fmt.Println()
			fmt.Printf("Plugins directory: %s\n", pluginDir())
			fmt.Println("Place executables named polaris-<name> there to extend polaris.")
			fmt.Println("Invoke as: polaris <name> [args...]")
			return 0
		}
	}

	plugins := listPlugins()
	dir := pluginDir()
	if len(plugins) == 0 {
		fmt.Printf("No plugins installed (%s).\n", dir)
		fmt.Println("Place executables named polaris-<name> there to extend polaris.")
		return 0
	}
	fmt.Printf("polaris: plugins (%s)\n\n", dir)
	for _, name := range plugins {
		fmt.Printf("  polaris %s\n", name)
	}
	fmt.Printf("\n%d plugin(s) installed.\n", len(plugins))
	return 0
}

// tryPluginDispatch checks whether args[0] matches a plugin and, if
// so, execs it with the remaining args. Returns (true, exitCode) if a
// plugin was found and run, (false, 0) otherwise. Called from execute()
// after cobra returns an unknown-command error.
func tryPluginDispatch(args []string) (bool, int) {
	if len(args) == 0 {
		return false, 0
	}
	// The first arg might be a flag (--version, --help) - only try
	// plugin dispatch for bare words (no leading dash).
	name := args[0]
	if strings.HasPrefix(name, "-") {
		return false, 0
	}
	path := findPlugin(name)
	if path == "" {
		return false, 0
	}
	code := execPlugin(path, args[1:])
	return true, code
}
