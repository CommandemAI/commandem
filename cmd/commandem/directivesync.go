package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/brief"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// directiveSyncStateFile persists the content hash of the LAST directive
// state this check has already handled (notified about, or found nothing
// to do, or auto-applied). Its own small file -- never state.json/
// agents.json -- so a parse failure here can never affect ack/snooze or
// the agent runtime; a corrupt/missing file just means "never handled",
// which is the safe default (worst case: one redundant notification).
const directiveSyncStateFile = "directive_sync_state.json"

type directiveSyncState struct {
	LastHash    string                         `json:"last_hash"`
	AutoResults map[string]directiveSyncResult `json:"project_results"`
}

type directiveSyncResult struct {
	Status  string `json:"status"`
	Reason  string `json:"reason,omitempty"`
	Written int    `json:"written,omitempty"`
}

func loadDirectiveSyncState() *directiveSyncState {
	data, err := os.ReadFile(support.Path(directiveSyncStateFile))
	if err != nil {
		return &directiveSyncState{}
	}
	var s directiveSyncState
	if json.Unmarshal(data, &s) != nil {
		return &directiveSyncState{}
	}
	return &s
}

func saveDirectiveSyncState(s *directiveSyncState) error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return store.WriteAtomic(support.Path(directiveSyncStateFile), data, 0o644)
}

// directiveSyncActivityLine is one line of directive_sync.jsonl -- the
// Go-side twin of internal/activity's directiveSyncLine (that package
// cannot import cmd/commandem, so the JSON SHAPE is the shared contract;
// a field renamed here without renaming there silently stops showing up
// in the activity feed, so keep the two in sync by hand).
type directiveSyncActivityLine struct {
	TS          string   `json:"ts"`
	Outcome     string   `json:"outcome"`
	Projects    []string `json:"projects"`
	ContentHash string   `json:"content_hash"`
}

func recordDirectiveSyncActivity(projects []string, hash, outcome string) error {
	line := directiveSyncActivityLine{
		TS: time.Now().UTC().Format(time.RFC3339Nano), Outcome: outcome,
		Projects: projects, ContentHash: hash,
	}
	data, err := json.Marshal(line)
	if err != nil {
		return err
	}
	return store.AppendLine(support.Path("directive_sync.jsonl"), data, 0o644)
}

// groupDirectivesFor builds the groupDirectives callback OutOfDateProjects/
// cmdBrief share conceptually: resolve a project's group name, then its
// group's directives text (empty group name = no group section).
func groupDirectivesFor(gmap map[string]string) func(project string) (string, string) {
	return func(project string) (string, string) {
		name := gmap[project]
		if name == "" {
			return "", ""
		}
		return name, brief.LoadGroupDirectives(name)
	}
}

// checkDirectiveSync is the one-shot, best-effort directive-sync tick:
// resolve the `directive_sync` preference, compute the current directives
// content hash, compare it against the last-handled episode, and act per
// the ask/auto/off contract documented on support.Preferences.DirectiveSync
// -- raise ONE notification ("ask", the default), apply immediately and
// log an informational activity event ("auto"), or do nothing ("off").
// send is the SAME notifySender `commandem notify` already uses for
// attention notifications, injected so this is testable without spawning
// osascript/notify-send. Errors are the caller's to decide whether to log
// and continue (see runDirectiveSyncWatcher) -- this function itself never
// partially applies: a failed registry/directives load returns before any
// state is touched.
func checkDirectiveSync(send notifySender) error {
	prefs, err := support.LoadPreferences()
	if err != nil {
		return fmt.Errorf("load preferences: %w", err)
	}
	mode := support.DirectiveSyncOrDefault(prefs.DirectiveSync)
	if mode == "off" || mode == "auto" && (os.Getenv("COMMANDEM_AGENT_RUN") != "" || os.Getenv("COMMANDEM_PLUGIN") != "") {
		return nil
	}

	directives, _, err := brief.LoadOrScaffoldDirectives()
	if err != nil {
		return fmt.Errorf("load directives: %w", err)
	}
	hash := brief.ContentHash(directives, brief.LoadModuleConfig())

	state := loadDirectiveSyncState()
	if state.LastHash == hash && (mode == "auto") == (state.AutoResults != nil) {
		return nil // this exact directive state was already handled
	}

	configs, err := registry.Load()
	if err != nil {
		return fmt.Errorf("load registry: %w", err)
	}
	gmap, _ := registry.GroupMap() // best-effort: no groups is a valid, common state

	if mode == "auto" {
		return autoSyncDirectives(send, configs, directives, hash, gmap)
	}

	statuses, err := brief.OutOfDateProjects(configs, directives, false, groupDirectivesFor(gmap))
	if err != nil {
		return fmt.Errorf("compute out-of-date projects: %w", err)
	}

	next := &directiveSyncState{LastHash: hash}
	outOfDate := 0
	for _, st := range statuses {
		if st.OutOfDate {
			outOfDate++
		}
	}
	if outOfDate == 0 {
		return saveDirectiveSyncState(next)
	}

	body := fmt.Sprintf("sync to %d project(s)? Run `commandem brief --apply`.", outOfDate)
	if err := send("Directives changed", body); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: directive-sync notification failed: %v\n", err)
	}
	return saveDirectiveSyncState(next)
}

func autoSyncDirectives(send notifySender, configs []registry.ProjectConfig, directives, hash string, groups map[string]string) error {
	next := &directiveSyncState{LastHash: hash, AutoResults: make(map[string]directiveSyncResult)}
	var updated, dirty []string
	for _, config := range configs {
		if brief.IsAgentWorkbenchConfig(config) {
			continue
		}
		if info, err := os.Stat(config.WorkingDir); err != nil || !info.IsDir() {
			next.AutoResults[config.Name] = directiveSyncResult{Status: "unavailable"}
			continue
		}
		drift, written, err := brief.ApplyStaleProject(config, directives, groups[config.Name])
		result := directiveSyncResult{Status: string(drift.State), Reason: drift.Reason, Written: written}
		if written > 0 {
			result.Status = "auto_applied"
			updated = append(updated, config.Name)
			if err := recordDirectiveSyncActivity([]string{config.Name}, hash, "auto_applied"); err != nil {
				fmt.Fprintf(os.Stderr, "commandem: directive-sync activity for %s: %v\n", config.Name, err)
			}
		}
		if err != nil {
			result.Status, result.Reason = "deferred", brief.GuidanceWriteReason(err)
			if result.Reason == "" {
				result.Reason = "write_failed"
			}
			fmt.Fprintf(os.Stderr, "commandem: directive-sync incomplete for %s (written=%d): %v\n", config.Name, written, err)
		}
		switch result.Reason {
		case "public_remote", "unverified_remote_visibility":
			if err := recordDirectiveSyncActivity([]string{config.Name}, hash, "skipped ("+result.Reason+")"); err != nil {
				fmt.Fprintf(os.Stderr, "commandem: directive-sync activity for %s: %v\n", config.Name, err)
			}
		}
		if result.Reason == "dirty_tracked_guidance" {
			dirty = append(dirty, config.Name)
		}
		next.AutoResults[config.Name] = result
	}
	if len(updated) > 0 {
		if err := send("Directives updated", strings.Join(updated, ", ")); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: directive-sync summary failed: %v\n", err)
		}
	}
	// Persist the sweep before asking for review; a failing state write
	// must not make the same dirty projects notify on every tick.
	if err := saveDirectiveSyncState(next); err != nil {
		return err
	}
	if len(dirty) > 0 {
		body := fmt.Sprintf("%s have local guidance edits (dirty_tracked_guidance). Review them before running `commandem brief --apply`.", strings.Join(dirty, ", "))
		if err := send("Directive sync needs review", body); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: directive-sync notification failed: %v\n", err)
		}
	}
	return nil
}
