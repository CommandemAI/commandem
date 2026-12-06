package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/store"
)

const tierHookMarker = "__chat-permission-hook --tier-only"

type tierHookReport struct {
	Path      string `json:"path"`
	Installed bool   `json:"installed"`
	Command   string `json:"command,omitempty"`
}

func claudeSettingsPath() (string, error) {
	if dir := strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR")); dir != "" {
		return filepath.Join(dir, "settings.json"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".claude", "settings.json"), nil
}

func tierHookCommand(exe string) string {
	return "'" + strings.ReplaceAll(exe, "'", "'\"'\"'") + "' " + tierHookMarker
}

func tierHookEntry(command string) map[string]any {
	return map[string]any{
		"matcher": "Read|Edit|Write|MultiEdit|NotebookEdit|Bash",
		"hooks": []any{map[string]any{
			"type": "command", "command": command, "timeout": float64(30),
		}},
	}
}

func tierHookCommandIn(entry any) string {
	m, _ := entry.(map[string]any)
	hooks, _ := m["hooks"].([]any)
	for _, raw := range hooks {
		h, _ := raw.(map[string]any)
		command, _ := h["command"].(string)
		if strings.Contains(command, tierHookMarker) {
			return command
		}
	}
	return ""
}

// reconcileTierHook preserves every unrelated Claude setting and hook. Install
// replaces stale Commandem tier-hook entries with one current executable path;
// uninstall removes only entries carrying our private hook verb.
func reconcileTierHook(raw []byte, command string, install bool) ([]byte, tierHookReport, error) {
	cfg := map[string]any{}
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &cfg); err != nil {
			return nil, tierHookReport{}, fmt.Errorf("parse Claude settings: %w", err)
		}
	}
	hooks, ok := cfg["hooks"].(map[string]any)
	if !ok {
		if _, exists := cfg["hooks"]; exists {
			return nil, tierHookReport{}, fmt.Errorf("Claude settings hooks must be an object")
		}
		hooks = map[string]any{}
		cfg["hooks"] = hooks
	}
	existing, ok := hooks["PreToolUse"].([]any)
	if !ok {
		if _, exists := hooks["PreToolUse"]; exists {
			return nil, tierHookReport{}, fmt.Errorf("Claude settings hooks.PreToolUse must be an array")
		}
		existing = []any{}
	}
	kept := make([]any, 0, len(existing)+1)
	for _, entry := range existing {
		if tierHookCommandIn(entry) == "" {
			kept = append(kept, entry)
		}
	}
	if install {
		kept = append([]any{tierHookEntry(command)}, kept...)
	}
	hooks["PreToolUse"] = kept
	for _, event := range directiveHookEvents {
		if err := reconcileDirectiveEvent(hooks, event, directiveHookCommandFor(command), install); err != nil {
			return nil, tierHookReport{}, err
		}
	}
	out, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return nil, tierHookReport{}, err
	}
	out = append(out, '\n')
	report := tierHookReport{Installed: install}
	if install {
		report.Command = command
	}
	return out, report, nil
}

func inspectTierHook(raw []byte) (bool, string, error) {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return false, "", nil
	}
	var cfg map[string]any
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return false, "", err
	}
	hooks, _ := cfg["hooks"].(map[string]any)
	entries, _ := hooks["PreToolUse"].([]any)
	for _, entry := range entries {
		if command := tierHookCommandIn(entry); command != "" {
			return true, command, nil
		}
	}
	return false, "", nil
}

func cmdHooks(cmd *cobra.Command, args []string) int {
	install, _ := cmd.Flags().GetBool("install")
	uninstall, _ := cmd.Flags().GetBool("uninstall")
	status, _ := cmd.Flags().GetBool("status")
	jsonOut, _ := cmd.Flags().GetBool("json")
	installCommitMsg, _ := cmd.Flags().GetBool("install-commit-msg")
	actions := 0
	for _, selected := range []bool{install, uninstall, status, installCommitMsg} {
		if selected {
			actions++
		}
	}
	if len(args) != 0 || actions > 1 {
		fmt.Fprintln(os.Stderr, "commandem: use `hooks --install`, `hooks --uninstall`, `hooks --status`, or `hooks --install-commit-msg`.")
		return 2
	}
	if installCommitMsg {
		apply, _ := cmd.Flags().GetBool("apply")
		return installCommitMessageHooks(jsonOut, apply)
	}
	path, err := claudeSettingsPath()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: hooks: %v\n", err)
		return 1
	}
	raw, readErr := os.ReadFile(path)
	if readErr != nil && !os.IsNotExist(readErr) {
		fmt.Fprintf(os.Stderr, "commandem: hooks: read %s: %v\n", path, readErr)
		return 1
	}
	if !install && !uninstall {
		installed, command, parseErr := inspectTierHook(raw)
		if parseErr != nil {
			fmt.Fprintf(os.Stderr, "commandem: hooks: parse %s: %v\n", path, parseErr)
			return 1
		}
		report := tierHookReport{Path: path, Installed: installed, Command: command}
		if jsonOut {
			return emitJSON(report)
		}
		if installed {
			fmt.Printf("commandem: raw Claude token-tiering hook installed at %s.\n", path)
			fmt.Printf("commandem: command: %s\n", command)
		} else {
			fmt.Printf("commandem: raw Claude token-tiering hook is not installed (%s).\n", path)
		}
		return 0
	}
	if uninstall && os.IsNotExist(readErr) {
		fmt.Printf("commandem: raw Claude token-tiering hook is already absent (%s).\n", path)
		return 0
	}
	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: hooks: executable: %v\n", err)
		return 1
	}
	next, report, err := reconcileTierHook(raw, tierHookCommand(exe), install)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: hooks: %v; refusing to overwrite %s\n", err, path)
		return 1
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: hooks: %v\n", err)
		return 1
	}
	if err := store.WriteAtomic(path, next, 0o600); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: hooks: write %s: %v\n", path, err)
		return 1
	}
	report.Path = path
	if jsonOut {
		return emitJSON(report)
	}
	if install {
		fmt.Printf("commandem: installed raw Claude token tiering in %s.\n", path)
		fmt.Println("commandem: it enforces projects where Roles > Super agent delegates edits is enabled.")
	} else {
		fmt.Printf("commandem: removed the Commandem token-tiering hook from %s; unrelated hooks were preserved.\n", path)
	}
	return 0
}

// directiveHookCommandFor derives the directive hook command from the tier
// hook command: same executable, the --directives mode.
func directiveHookCommandFor(tierCommand string) string {
	return strings.Replace(tierCommand, tierHookMarker, directiveHookMarker, 1)
}

func directiveEntryCommand(entry any) bool {
	m, _ := entry.(map[string]any)
	hooks, _ := m["hooks"].([]any)
	for _, raw := range hooks {
		h, _ := raw.(map[string]any)
		if command, _ := h["command"].(string); strings.Contains(command, directiveHookMarker) {
			return true
		}
	}
	return false
}

// reconcileDirectiveEvent installs or removes the Commandem directive hook on
// one event, keeping every other hook on it. Uninstall passes an empty command.
func reconcileDirectiveEvent(hooks map[string]any, event, command string, install bool) error {
	existing, ok := hooks[event].([]any)
	if !ok {
		if _, exists := hooks[event]; exists {
			return fmt.Errorf("Claude settings hooks.%s must be an array", event)
		}
	}
	kept := make([]any, 0, len(existing)+1)
	for _, entry := range existing {
		if !directiveEntryCommand(entry) {
			kept = append(kept, entry)
		}
	}
	if install {
		kept = append([]any{map[string]any{"hooks": []any{map[string]any{
			"type": "command", "command": command, "timeout": float64(10),
		}}}}, kept...)
	}
	if len(kept) == 0 {
		delete(hooks, event)
		return nil
	}
	hooks[event] = kept
	return nil
}
