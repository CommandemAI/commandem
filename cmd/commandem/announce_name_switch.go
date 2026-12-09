package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// `announce name switch` runs when the app records an agent switch for a tab.
// A tab's @name is bound to the durable tab, so a provider-named tab such as
// @project1-codex-4 would keep naming the old provider. This verb renames it to
// the new provider (old names stay as aliases and keep routing), tells the
// renamed tab once at its next turn, and tells every OTHER lane the app sees as
// live in the same project once. Lanes in other projects and tabs that are not
// live get nothing. It acts on invocation, takes --dry-run, and is refused
// inside an unattended agent run or a plugin because it changes routing and
// posts to other lanes.

// liveLane is one tab the app currently sees open, by durable identity.
type liveLane struct{ Project, PreferenceKey string }

// announceLiveLanes lists the lanes the app reports as live: the chat lane
// ledger plus open tabs whose chat has not started. A variable so tests can
// supply a fake lane set.
var announceLiveLanes = readAnnounceLiveLanes

func readAnnounceLiveLanes() []liveLane {
	var out []liveLane
	if snapshot, err := chatlanes.Read(support.InspectionPath("chat_processes.json")); err == nil {
		for _, lane := range snapshot.Lanes {
			if live := laneIsAlive(lane); live != nil && !*live {
				continue // routing never targets a lane whose process is gone
			}
			if lane.Project != nil && lane.PreferenceKey != nil {
				out = append(out, liveLane{*lane.Project, *lane.PreferenceKey})
			}
		}
	}
	for _, tab := range chatlanes.ReadOpenTabs(support.InspectionPath("chat_open_tabs"), time.Now()).Tabs {
		out = append(out, liveLane{tab.Project, tab.PreferenceKey})
	}
	return out
}

func switchFlags(fs *pflag.FlagSet) {
	fs.Bool("json", false, "Emit a named JSON object (key: switch).")
	fs.Bool("dry-run", false, "Show the rename and the notices without writing anything.")
}

type nameSwitchResult struct {
	Renamed  bool     `json:"renamed"`
	DryRun   bool     `json:"dry_run"`
	Reason   string   `json:"reason,omitempty"`
	Project  string   `json:"project"`
	Old      string   `json:"old,omitempty"`
	New      string   `json:"new,omitempty"`
	Notified []string `json:"notified,omitempty"`
}

func cmdAnnounceNameSwitch(cmd *cobra.Command, args []string) int {
	if os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1" {
		fmt.Fprintln(os.Stderr, "commandem: `announce name switch` is refused inside an unattended agent run or a plugin: it renames a tab and posts to other lanes. Run it yourself.")
		return 2
	}
	if len(args) != 3 {
		fmt.Fprintln(os.Stderr, "commandem: announce name switch requires project, preference key and the new agent")
		return 2
	}
	project, key, agent := args[0], args[1], strings.ToLower(strings.TrimSpace(args[2]))
	dryRun, _ := cmd.Flags().GetBool("dry-run")
	jsonOut, _ := cmd.Flags().GetBool("json")
	result := nameSwitchResult{DryRun: dryRun, Project: project}
	emit := func(code int) int {
		if jsonOut {
			if rc := emitJSON(map[string]any{"schema_version": 1, "switch": result}); rc != 0 {
				return rc
			}
		} else if result.Renamed {
			verb := "Renamed"
			if dryRun {
				verb = "Would rename"
			}
			fmt.Printf("%s @%s to @%s; @%s still reaches it. Notes for %d other live lane(s).\n", verb, result.Old, result.New, result.Old, len(result.Notified))
		} else {
			fmt.Printf("No rename (%s).\n", result.Reason)
		}
		return code
	}
	bindings, err := announce.ListNames()
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: read lane names:", err)
		return 1
	}
	used := map[string]bool{}
	active := map[string]string{} // preference key -> current name, this project
	for _, b := range bindings {
		used[b.Name] = true
		if b.AliasFor == "" && b.Project == project {
			active[announce.CanonicalLaneKey(b.PreferenceKey)] = b.Name
		}
	}
	old, ok := active[announce.CanonicalLaneKey(key)]
	if !ok {
		result.Reason = "this tab has no name"
		return emit(0)
	}
	next, ok := announce.SwitchedName(old, agent, used)
	if !ok {
		result.Reason = "the name has no provider word to swap, or it already names " + agent
		result.Old = old
		return emit(0)
	}
	result.Renamed, result.Old, result.New = true, old, next
	seen := map[string]bool{}
	for _, lane := range announceLiveLanes() {
		if lane.Project != project || announce.SameLaneKey(lane.PreferenceKey, key) {
			continue
		}
		if name, named := active[announce.CanonicalLaneKey(lane.PreferenceKey)]; named && !seen[name] {
			seen[name] = true
			result.Notified = append(result.Notified, name)
		}
	}
	sort.Strings(result.Notified)
	if dryRun {
		return emit(0)
	}
	if _, err := announce.RenameName(old, next); err != nil {
		fmt.Fprintln(os.Stderr, "commandem: rename:", err)
		return 1
	}
	now := time.Now().UTC()
	stage := func(name, message, who string) error {
		_, err := announce.StageNamed(name, announce.Record{ID: newAnnounceID(), Project: project, Message: message,
			To: "@" + name, IdempotencyKey: renameNoticeKey(old, next, who)}, now)
		return err
	}
	if err := stage(next, announce.RenameNoticeSelf(old, next), "self"); err != nil {
		fmt.Fprintln(os.Stderr, "commandem: note for the renamed tab:", err)
		return 1
	}
	for _, name := range result.Notified {
		if err := stage(name, announce.RenameNoticeOthers(old, next), name); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: note for @%s: %v\n", name, err)
			return 1
		}
	}
	return emit(0)
}

// renameNoticeKey is one stable key per lane per rename, so a retry never
// posts a second note. Idempotency keys allow only [A-Za-z0-9._-], so the
// names are hashed rather than joined.
func renameNoticeKey(old, next, who string) string {
	sum := sha256.Sum256([]byte(old + "\x00" + next + "\x00" + who))
	return "rename-" + hex.EncodeToString(sum[:16])
}
