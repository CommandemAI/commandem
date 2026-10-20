package main

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/CommandemAI/commandem/internal/brief"
	"github.com/CommandemAI/commandem/internal/interactionevents"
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
	LastHash string `json:"last_hash"`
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

func recordDirectiveSyncActivity(projects []string, hash string) error {
	line := directiveSyncActivityLine{
		TS: time.Now().UTC().Format(time.RFC3339Nano), Outcome: "auto_applied",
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
	if mode == "off" {
		return nil
	}

	directives, _, err := brief.LoadOrScaffoldDirectives()
	if err != nil {
		return fmt.Errorf("load directives: %w", err)
	}
	hash := brief.ContentHash(directives, brief.LoadModuleConfig())

	state := loadDirectiveSyncState()
	if state.LastHash == hash {
		return nil // this exact directive state was already handled
	}

	configs, err := registry.Load()
	if err != nil {
		return fmt.Errorf("load registry: %w", err)
	}
	gmap, _ := registry.GroupMap() // best-effort: no groups is a valid, common state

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

	switch mode {
	case "auto":
		var applied []string
		for _, st := range statuses {
			if !st.OutOfDate {
				continue // conflicted-only: unattended auto cannot safely fix it either
			}
			for _, c := range configs {
				if c.Name != st.Project {
					continue
				}
				group, _ := groupDirectivesFor(gmap)(c.Name)
				n, aerr := brief.ApplyProject(c, directives, group, false)
				if aerr != nil {
					// A dirty target or unavailable write receipt is a disclosed
					// refusal, never a silently successful automatic refresh.
					fmt.Fprintf(os.Stderr, "commandem: directive-sync incomplete for %s (written=%d): %v\n", st.Project, n, aerr)
				}
				if aerr == nil && n > 0 {
					applied = append(applied, st.Project)
				}
			}
		}
		if len(applied) > 0 {
			if aerr := recordDirectiveSyncActivity(applied, hash); aerr != nil {
				fmt.Fprintf(os.Stderr, "commandem: directive-sync activity log: %v\n", aerr)
			}
		}
	default: // "ask"
		body := fmt.Sprintf("sync to %d project(s)? Run `commandem brief --apply`.", outOfDate)
		serr := send("Directives changed", body)
		interactionevents.RecordGoNotification(interactionevents.DefaultJournal(), "directive_sync", notificationSurface(), serr)
		if serr != nil {
			fmt.Fprintf(os.Stderr, "commandem: directive-sync notification failed: %v\n", serr)
		}
	}

	return saveDirectiveSyncState(next)
}
