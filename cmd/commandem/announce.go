package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
)

// cmdAnnounce broadcasts an OPERATOR NOTE into live chat sessions -- the
// missing third broadcast alongside `exec --all` (a command across repos) and
// `orchestrate --all` (a new run per repo). Where those two act on repos and
// spawn fresh work, `announce` speaks into OPEN conversations: the note lands
// in each app-owned live chat as the next turn, clearly marked "[operator]"
// so the agent treats it as an instruction from the human.
//
// STAGE-ONLY by design (the IPC crux): the CLI cannot reach into the menubar
// app's live claude stdin, and only the app knows which sessions are live
// (ChatRegistry is in-memory, app-side). So `announce` resolves the target set
// and WRITES one announce.Record per project to the cross-process store
// (internal/announce), executing nothing and spending nothing. The app's
// background watcher drains the store and does the delivery: a "[operator]"
// write-through into each LIVE session, a pendingDraft tee for a non-live
// project when --draft is set, else a counted skip.
//
// Because each delivery SPENDS A TURN in that live session, a multi-project
// announce confirms once (blast radius + quota) unless --yes. The CLI shows
// the number of projects TARGETED; the live/non-live split is resolved by the
// app at delivery, so the confirm is an upper bound (only live sessions cost a
// turn).
//
// It is deliberately NOT for hook/infra changes that self-teach at the gate.
func cmdAnnounce(cmd *cobra.Command, args []string) int {
	if cmd.Flags().Changed("receipt") {
		return cmdAnnounceReceipt(cmd, args)
	}
	if cmd.Flags().Changed("ack") {
		return cmdAnnounceAck(cmd, args)
	}
	rawKind, _ := cmd.Flags().GetString("kind")
	kind := announce.Kind(rawKind)
	if cmd.Flags().Changed("kind") && !announce.ValidKind(kind) {
		fmt.Fprintln(os.Stderr, "commandem: --kind must be one of status, ready, failure, decision, question, or bounce. No note was staged.")
		return 2
	}
	bounce, brc := announceBounceFlags(cmd, kind)
	if brc != 0 {
		return brc
	}
	squadronCoordinatorBeat() // the coordinator talking is alive; best-effort, silent
	lanes, _ := cmd.Flags().GetBool("lanes")
	if lanes {
		return cmdAnnounceLanes(cmd, args)
	}
	history, _ := cmd.Flags().GetBool("history")
	historyN, _ := cmd.Flags().GetInt("n")
	jsonOut, _ := cmd.Flags().GetBool("json")
	if history {
		if cmd.Flags().Changed("mission") {
			fmt.Fprintln(os.Stderr, "commandem: --mission is only for staging a note.")
			return 2
		}
		if kind != "" {
			fmt.Fprintln(os.Stderr, "commandem: --kind is only for staging a note.")
			return 2
		}
		to, _ := cmd.Flags().GetString("to")
		if strings.HasPrefix(normalizeAnnounceAddress(to), "@") {
			fmt.Fprintln(os.Stderr, "commandem: named announce and --history are incompatible; no note was stored.")
			return 2
		}
		if len(args) != 0 {
			fmt.Fprintln(os.Stderr, "commandem: announce --history does not take a project or message.")
			return 2
		}
		if historyN < 0 {
			fmt.Fprintln(os.Stderr, "commandem: announce --history -n must be zero or greater.")
			return 2
		}
		archived, _ := cmd.Flags().GetBool("archived")
		return showAnnounceHistory(cmd.Context(), historyN, jsonOut, archived)
	}
	if archived, _ := cmd.Flags().GetBool("archived"); archived {
		fmt.Fprintln(os.Stderr, "commandem: announce --archived requires --history.")
		return 2
	}

	all, _ := cmd.Flags().GetBool("all")
	group, _ := cmd.Flags().GetString("group")
	tag, _ := cmd.Flags().GetString("tag")
	theater, _ := cmd.Flags().GetString("theater")
	projectsCSV, _ := cmd.Flags().GetString("projects")
	draft, _ := cmd.Flags().GetBool("draft")
	dryRun, _ := cmd.Flags().GetBool("dry-run")
	yes, _ := cmd.Flags().GetBool("yes")
	to, _ := cmd.Flags().GetString("to")
	from, _ := cmd.Flags().GetString("from")
	optionsRaw, _ := cmd.Flags().GetString("options")
	inferredSender := from == ""
	if inferredSender {
		// A chat proxy sets COMMANDEM_CHAT_AGENT for its agent, and the
		// agent's own shell commands inherit it -- so an agent running
		// `commandem announce` is identified as the sender without a flag.
		from = os.Getenv("COMMANDEM_CHAT_AGENT")
	}
	to, from = normalizeAnnounceAddress(to), normalizeAnnounceAddress(from)
	if addr := strings.TrimPrefix(to, "@"); addr != to && announce.ValidLaneAddress(addr) {
		return announceRefuse(cmd, "invalid_address", fmt.Sprintf("exact lane addresses use --to %s without a leading @", addr), to, from)
	}
	if cmd.Flags().Changed("command") {
		return cmdAnnounceCommand(cmd, args, to, from)
	}
	missionRaw, _ := cmd.Flags().GetString("mission")
	if cmd.Flags().Changed("mission") && (strings.TrimSpace(missionRaw) == "" ||
		!announce.ValidLaneAddress(to) || draft || cmd.Flags().Changed("when")) {
		fmt.Fprintln(os.Stderr, "commandem: --mission requires an exact live --to provider@UUID; no note staged.")
		return 2
	}
	fromProject := ""
	fromName := ""
	if inferredSender {
		address := normalizeAnnounceAddress(os.Getenv("COMMANDEM_CHAT_ADDRESS"))
		if address != "" {
			if !announce.ValidLaneAddress(address) || !strings.HasPrefix(address, from+"@") {
				return announceRefuse(cmd, "inherited_address_mismatch", "inherited chat address does not match its provider", to, from)
			}
			from = address
			// COMMANDEM_CHAT_PROJECT is the live chat pane's own project
			// identity, set ambiently by the app -- never an explicit
			// address the caller typed. When that pane is a workbench's own
			// chat, normalize to the BASE project: fromProject only ever
			// feeds AnnounceWatch.composed()'s suggested reply command (the
			// project a reply addresses), and a reply must open the base
			// project's main chat, not a workbench lane that may not even
			// be live by the time someone replies.
			fromProject, _ = normalizeWorkbenchSender(strings.TrimSpace(os.Getenv("COMMANDEM_CHAT_PROJECT")))
			// The sender tab's permanent @name (announce name ls), resolved
			// here so the app only renders it. COMMANDEM_CHAT_PREFERENCE_KEY
			// is exported by the app at proxy spawn; an older app omits it and
			// the note keeps naming the exact address.
			fromName = announce.NameForPreferenceKey(strings.TrimSpace(os.Getenv("COMMANDEM_CHAT_PREFERENCE_KEY")))
		}
	}
	role, rc := resolveAnnounceRole(cmd, from, inferredSender)
	if rc != 0 {
		return rc
	}
	asOwner, _ := cmd.Flags().GetBool("as-owner")
	notOwner, _ := cmd.Flags().GetBool("not-owner")
	fromOwner, err := announceOwnerDecision(asOwner, notOwner, from, role, os.Getenv, announceStdinIsTerminal())
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v. No note staged.\n", err)
		return 2
	}
	if strings.HasPrefix(to, "@") {
		return cmdAnnounceNamed(cmd, args, to, from, fromProject, fromName, role, fromOwner, kind, bounce)
	}
	for _, address := range []string{to, from} {
		if strings.Contains(address, "@") && !announce.ValidLaneAddress(address) {
			return announceRefuse(cmd, "invalid_address", fmt.Sprintf("exact chat address %q must have the form provider@UUID", address), to, from)
		}
	}
	if announce.ValidLaneAddress(from) && (to == "" || to == strings.SplitN(from, "@", 2)[0]) &&
		normalizeAnnounceAddress(os.Getenv("COMMANDEM_CHAT_ADDRESS")) != from {
		// Exact sender exclusion needs the upgraded app that exported the
		// address. An explicit address from an ordinary terminal is not proof
		// that an older watcher can exclude this lane during a broadcast.
		fmt.Fprintln(os.Stderr, "commandem: provider broadcasts from an exact lane require its inherited chat address; use an exact --to address instead.")
		return 2
	}
	if announce.ValidLaneAddress(to) && draft {
		// Older apps do not understand exact addresses and can route an unknown
		// draft agent into the preferred pane. Never stage that fallback.
		// Instance addresses also expire on relaunch; they are not persisted IDs.
		return announceRefuse(cmd, "draft_exact_address", "exact chat addresses require a live destination; omit --draft and inspect announce --history", to, from)
	}
	if to != "" && to == from {
		return announceRefuse(cmd, "sender_is_destination", fmt.Sprintf("--to %s is the sender itself; nothing would be delivered", to), to, from)
	}
	options := announceOptions(optionsRaw)

	explicit := splitProjectsList(projectsCSV)
	broadcast := all || group != "" || tag != "" || theater != "" || len(explicit) > 0
	if missionRaw != "" && broadcast {
		fmt.Fprintln(os.Stderr, "commandem: --mission requires one exact destination project; no note staged.")
		return 2
	}
	fileMessage, hasFile, ferr := announceMessageFromFile(cmd)
	if ferr != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v. No note staged.\n", ferr)
		return 2
	}
	var pattern string
	var msgArgs []string
	if hasFile {
		// The brief comes from the file or stdin, so no word on the command
		// line is message text: only the project pattern may remain.
		if (broadcast && len(args) != 0) || (!broadcast && len(args) != 1) {
			fmt.Fprintln(os.Stderr, "commandem: with --message-file, pass only the project pattern (none for a broadcast); the message comes from the file. No note staged.")
			return 2
		}
		if !broadcast {
			pattern = args[0]
		}
	} else if broadcast {
		msgArgs = args
	} else {
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "commandem: usage: commandem announce [--all|--group G|--tag T|--theater N] \"<message>\"  (or `commandem announce <pattern> \"<message>\"`)")
			return 2
		}
		pattern = args[0]
		addr := normalizeAnnounceAddress(strings.TrimPrefix(pattern, "@"))
		if to == "" && strings.HasPrefix(pattern, "@") && announce.ValidLaneAddress(addr) {
			return announceRefuse(cmd, "invalid_address", fmt.Sprintf("use --to %s followed by its project and message", addr), pattern, from)
		}
		msgArgs = args[1:]
	}
	message := strings.TrimSpace(strings.Join(msgArgs, " "))
	if hasFile {
		message = fileMessage
	}
	if message == "" {
		fmt.Fprintln(os.Stderr, "commandem: announce needs a message, e.g. `commandem announce --all \"pausing pushes, hold\"`.")
		return 2
	}
	kind = announce.ResolveKind(kind, message)

	projects, err := selectExecProjectsList(all, tag, group, theater, pattern, explicit)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	projects = announceExactFirst(projects, pattern)
	if len(projects) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: no matching projects.")
		return 1
	}
	sort.Slice(projects, func(i, j int) bool { return projects[i].Name < projects[j].Name })
	if announce.ValidLaneAddress(to) {
		if project := announceLaneProject(to); project != "" {
			for _, selected := range projects {
				if selected.Name != project {
					return announceRefuse(cmd, "lane_project_mismatch", fmt.Sprintf("lane %s belongs to project %q, not %q", to, project, selected.Name), to, from)
				}
			}
		}
	}
	var missionRef string
	if missionRaw != "" {
		if len(projects) != 1 || pattern != projects[0].Name {
			fmt.Fprintln(os.Stderr, "commandem: --mission requires one exact destination project; no note staged.")
			return 2
		}
		missionRef, err = resolveMissionRefFlag(missionRaw, projects[0].Name, projects[0].WorkingDir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v. No note staged.\n", err)
			return 2
		}
	}

	if dryRun {
		if jsonOut {
			return emitJSON(bounce.attach(withOptionalOwner(withOptionalRole(map[string]any{
				"message": message, "projects": projectNames(projects),
				"draft": draft, "dry_run": true,
				"to": to, "from": from, "from_project": fromProject, "options": options,
			}, "role", role), fromOwner)))
		}
		fmt.Printf("Would stage an operator note for %d project(s):\n  %q\n", len(projects), message)
		for _, p := range projects {
			fmt.Printf("  - %s\n", p.Name)
		}
		return 0
	}

	message = announceDoneReceipt(kind, message, projects[0].Name)

	// COST DISCLOSURE + blast-radius confirm (quota doctrine): each delivery
	// into a LIVE session spends one turn. The CLI can't know the live count
	// (the app resolves it), so it discloses the upper bound -- the targeted
	// set -- before staging. --yes skips for scripts; --json is machine mode
	// (no interactive confirm), like exec/conduct.
	if !yes && !jsonOut {
		disp := "each currently-live chat spends one turn; non-live are skipped"
		if draft {
			disp = "each currently-live chat spends one turn; non-live get a draft for next open"
		}
		if ok, rc := announceConfirm(cmd, fmt.Sprintf("Announce to %d project(s) (%s)?\n  %q\n[y/N] ", len(projects), disp, message), to, from); !ok {
			return rc
		}
	}

	var ids []string
	for _, p := range projects {
		rec := announce.Record{
			ID:          newAnnounceID(),
			Project:     p.Name,
			Message:     message,
			Kind:        kind,
			Draft:       draft,
			CreatedAt:   time.Now().UTC(),
			To:          to,
			From:        from,
			FromProject: fromProject,
			FromName:    fromName,
			Role:        role,
			FromOwner:   fromOwner,
			Options:     options,
		}
		if missionRef != "" {
			err = announce.WriteMissionNote(rec, missionRef)
		} else {
			err = announce.Write(rec)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: stage %s: %v\n", p.Name, err)
			return 1
		}
		ids = append(ids, rec.ID)
	}
	bounce.record(to, projects[0].Name)

	if jsonOut {
		return emitJSON(bounce.attach(withOptionalOwner(withOptionalRole(map[string]any{
			"message":      message,
			"projects":     projectNames(projects),
			"draft":        draft,
			"staged":       len(ids),
			"ids":          ids,
			"to":           to,
			"from":         from,
			"from_project": fromProject,
			"options":      options,
		}, "role", role), fromOwner)))
	}
	fmt.Printf("Staged an operator note for %d project(s).\n", len(ids))
	for i, id := range ids {
		fmt.Printf("  %s  %s\n", projects[i].Name, id)
	}
	fmt.Println("The menubar app attempts handoff to each LIVE chat (marked \"[operator]\"); provider acceptance is not confirmed here.")
	if draft {
		fmt.Println("A non-live project gets the note as a draft, picked up next time its chat opens.")
	} else {
		fmt.Println("A non-live project is skipped (add --draft to tee it into the composer for next open).")
	}
	fmt.Println("Delivery is asynchronous. Inspect the durable outcome with `commandem announce --history`.")
	return 0
}

// resolveAnnounceRole returns the sender role id for a note. An explicit
// --role is validated against announce.Roles (a typo is an error, never
// dropped). Without the flag, an inferred agent sender inherits the role its
// tab exported as COMMANDEM_CHAT_ROLE; a missing or unrecognised value yields
// no role (never a guess). A role needs a sending agent to attach to.
func resolveAnnounceRole(cmd *cobra.Command, from string, inferredSender bool) (string, int) {
	explicit, _ := cmd.Flags().GetString("role")
	explicit = strings.ToLower(strings.TrimSpace(explicit))
	if explicit != "" {
		if !announce.ValidRole(explicit) {
			fmt.Fprintf(os.Stderr, "commandem: --role must be one of: %s. No note staged.\n", strings.Join(announce.Roles, ", "))
			return "", 2
		}
		if from == "" {
			fmt.Fprintln(os.Stderr, "commandem: --role needs a sending agent (--from or an inherited chat sender). No note staged.")
			return "", 2
		}
		return explicit, 0
	}
	if inferredSender && from != "" {
		if env := strings.ToLower(strings.TrimSpace(os.Getenv("COMMANDEM_CHAT_ROLE"))); announce.ValidRole(env) {
			return env, 0
		}
	}
	return "", 0
}

// announceStdinIsTerminal is the "a person is at a terminal" half of owner
// detection. A var so tests can pin it; forgeable like any tty check, which is
// why it is never the only condition (see announceOwnerDecision).
var announceStdinIsTerminal = func() bool { return term.IsTerminal(int(os.Stdin.Fd())) }

// announceOwnerEnv lists the environment markers of a non-owner sender: an
// unattended run or plugin, and every variable a chat tab exports to its agent
// (the agent's shell commands inherit them). Any one present means the sender
// is not a confirmed human.
var announceOwnerEnv = []string{
	"COMMANDEM_CHAT_AGENT", "COMMANDEM_CHAT_ADDRESS", "COMMANDEM_CHAT_PROJECT",
	"COMMANDEM_CHAT_PREFERENCE_KEY", "COMMANDEM_CHAT_ROLE",
}

// announceOwnerDecision decides whether a note is stamped from_owner.
//
// Rule: automatic ONLY when a person is confirmed: stdin is a terminal AND no
// agent identity is present (no --from/inherited sender, no role, not inside
// COMMANDEM_AGENT_RUN / COMMANDEM_PLUGIN, no COMMANDEM_CHAT_* tab variable).
// Triggers, daemons, cron and scripts have no tty and so stay unsigned.
// --as-owner states it explicitly (the app's own UI sends with it, since the
// app has no tty) but is REFUSED where an agent identity is present, because
// the sender cannot be confirmed there; --not-owner forces unsigned.
func announceOwnerDecision(asOwner, notOwner bool, from, role string, getenv func(string) string, interactive bool) (bool, error) {
	if asOwner && notOwner {
		return false, errors.New("--as-owner and --not-owner are mutually exclusive")
	}
	agentContext := from != "" || role != "" ||
		getenv("COMMANDEM_AGENT_RUN") == "1" || getenv("POLARIS_AGENT_RUN") == "1" || getenv("COMMANDEM_PLUGIN") == "1"
	for _, k := range announceOwnerEnv {
		if strings.TrimSpace(getenv(k)) != "" {
			agentContext = true
		}
	}
	if notOwner {
		return false, nil
	}
	if asOwner {
		if agentContext {
			return false, errors.New("--as-owner cannot be confirmed from an agent, plugin or chat-tab context (or with --from/--role)")
		}
		return true, nil
	}
	return !agentContext && interactive, nil
}

// withOptionalOwner adds "from_owner" to machine output only when set, so an
// unmarked note leaves the JSON byte-identical to before.
func withOptionalOwner(m map[string]any, owner bool) map[string]any {
	if owner {
		m["from_owner"] = true
	}
	return m
}

// withOptionalRole adds "role" to machine output only when one is set, so an
// absent role leaves the JSON byte-identical to before.
func withOptionalRole(m map[string]any, key, role string) map[string]any {
	if role != "" {
		m[key] = role
	}
	return m
}

// Built-in providers keep their legacy case-insensitive spelling. API profile
// names are case-sensitive store keys, including within an exact lane address;
// folding the suffix can redirect a note or vouch for a different sender.
func normalizeAnnounceAddress(value string) string {
	value = strings.TrimSpace(value)
	parts := strings.SplitN(value, "@", 2)
	identity := strings.ToLower(parts[0])
	if strings.HasPrefix(identity, "api:") {
		identity = "api:" + parts[0][len("api:"):]
	}
	if len(parts) == 2 {
		return identity + "@" + strings.ToLower(parts[1])
	}
	return identity
}

// showAnnounceHistory is the cross-process inspection seam: staging happens in
// the CLI, but only the app can resolve matching live lanes. Its receipts make
// that later decision visible without retaining the message body.
func showAnnounceHistory(ctx context.Context, limit int, jsonOut bool, archived bool) int {
	receipts, err := announce.ListReceipts(0)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: read announce receipts: %v\n", err)
		return 1
	}
	now := time.Now().UTC()
	stagedExact, stagedExactSource := announce.PendingExactReceipts(now, limit)
	named, err := announce.NamedReceipts(now)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: read named announce outcomes: %v\n", err)
		return 1
	}
	receipts = append(receipts, named...)
	sort.SliceStable(receipts, func(i, j int) bool {
		if receipts[i].ResolvedAt.Equal(receipts[j].ResolvedAt) {
			return receipts[i].ID < receipts[j].ID
		}
		return receipts[i].ResolvedAt.After(receipts[j].ResolvedAt)
	})
	if limit > 0 && len(receipts) > limit {
		receipts = receipts[:limit]
	}
	if receipts == nil {
		receipts = []announce.Receipt{}
	}
	// Deferred (`--when <agent>-available`) notes are a SEPARATE, additive
	// surface: content-free (no message/options -- see DeferredStatus),
	// and the gate is re-evaluated live for every still-pending note so the
	// shown reason is never a stale cached line.
	deferred, err := announce.DeferredStatuses(ctx, defaultDeferredGateReader, now)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: read deferred announce notes: %v\n", err)
		return 1
	}
	if deferred == nil {
		deferred = []announce.DeferredStatus{}
	}
	refused, err := announce.ListRefusals(limit)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: read refused announce attempts: %v\n", err)
		return 1
	}
	// Auxiliary reports explain waiting without rewriting receipt evidence or
	// granting delivery/startup authority. Missing/invalid reports remain unknown.
	openTabs := chatlanes.ReadOpenTabs(support.InspectionPath("chat_open_tabs"), now)
	bindings, _ := announce.ListNames() // Failure produces unavailable identity, not an inferred target.
	waitingTabs := announceWaitingTabs(receipts, bindings, openTabs)
	deliveryStatuses, deliverySource := announce.DeliveryStatuses(receipts, now)
	// Archived records are additive and only read behind --archived; entries
	// are content-free (note text stays in the 0600 archive file).
	var archivedRows []archivedHistoryRow
	archivedSkipped := 0
	var archiveWarnings []string
	if archived {
		entries, skipped, aerr := announce.ReadArchive()
		if aerr != nil {
			var partial *announce.ArchiveReadWarning
			if !errors.As(aerr, &partial) {
				fmt.Fprintf(os.Stderr, "commandem: read announce archive: %v\n", aerr)
				return 1
			}
			archiveWarnings = partial.Messages
		}
		archivedRows, archivedSkipped = archivedHistoryRows(entries), skipped
	}
	if jsonOut {
		payload := map[string]any{
			"staged_exact":               stagedExact,
			"staged_exact_source_status": stagedExactSource,
			"delivery_statuses":          deliveryStatuses,
			"delivery_source_status":     deliverySource,
			"waiting_tabs":               waitingTabs,
			"open_tabs_source_status":    openTabs.SourceStatus,
			"open_tabs_warnings":         openTabs.Warnings,
			"schema_version":             announce.ReceiptSchemaVersion,
			"receipts":                   receipts,
			"deferred":                   deferred,
			"refused":                    refused,
		}
		if archived {
			payload["archived"] = archivedRows
			payload["archived_skipped"] = archivedSkipped
			if len(archiveWarnings) > 0 {
				payload["archived_warnings"] = archiveWarnings
			}
		}
		return emitJSON(payload)
	}
	if archived {
		defer func() {
			printArchivedHistory(archivedRows, archivedSkipped)
			for _, warning := range archiveWarnings {
				fmt.Printf("  [archive warning] %s\n", warning)
			}
		}()
	}
	if len(stagedExact) > 0 {
		fmt.Println("Staged exact-lane notes (provider acceptance is not confirmed):")
		for _, note := range stagedExact {
			fmt.Printf("  %s  staged  %s  id=%s\n", note.StagedAt.Format(time.RFC3339), note.Project, note.ID)
		}
	}
	if stagedExactSource != "available" {
		fmt.Printf("Staged exact-lane observation: %s.\n", stagedExactSource)
	}
	if len(refused) > 0 {
		fmt.Println("Refused attempts (nothing was stored):")
		for _, r := range refused {
			fmt.Printf("  %s  refused  %s  %s\n", r.At.Format(time.RFC3339), r.Code, r.Cause)
		}
	}
	if len(receipts) == 0 && len(deferred) == 0 && len(stagedExact) == 0 && len(refused) == 0 && !archived {
		fmt.Println("No announce outcome receipts recorded yet.")
		return 0
	}
	if len(receipts) > 0 {
		fmt.Println("Recent announce outcomes:")
		for i, r := range receipts {
			target := ""
			if r.To != "" {
				target = " to=" + r.To
			}
			status := deliveryStatuses[i]
			fmt.Printf("  %s  %s  %s%s  id=%s\n", r.ResolvedAt.Format(time.RFC3339), announce.DeliveryStatusLabel(status), r.Project, target, r.ID)
			fmt.Printf("    %s\n", announce.ReceiptSummary(r))
			if status.SourceStatus != "available" {
				fmt.Printf("    Observation source: %s; provider acceptance is unknown.\n", status.SourceStatus)
			}
			for _, receiver := range status.Receivers {
				fmt.Printf("    %s: %s; last stage: %s\n", receiver.Lane, receiver.Label, receiver.LastStage)
				if receiver.Status == "routing_unobserved" {
					fmt.Println("    The selected lane entered asynchronous session routing. The session routing continued without a write observer, so provider acceptance is unknown.")
				}
			}
			if status.Incomplete {
				if status.OverflowCount > 0 {
					fmt.Printf("    Observation is incomplete; %d additional receiver(s) were omitted.\n", status.OverflowCount)
				} else {
					fmt.Println("    Observation coverage is incomplete; provider acceptance is unknown.")
				}
			}
			for _, waiting := range waitingTabs {
				if waiting.ID == r.ID && waiting.Project == r.Project && waiting.Name == r.LaneName {
					fmt.Printf("    %s\n", waiting.Detail)
				}
			}
		}
	}
	if len(deferred) > 0 {
		fmt.Println("Deferred notes (`--when <agent>-available`):")
		for _, d := range deferred {
			fmt.Printf("  %-9s  %s  @%s  %s\n", d.Outcome, d.Project, d.Name, d.Reason)
		}
	}
	return 0
}

// projectNames extracts the sorted-input names for JSON output.
func projectNames(projects []registry.ProjectConfig) []string {
	names := make([]string, len(projects))
	for i, p := range projects {
		names[i] = p.Name
	}
	return names
}

// newAnnounceID mints a collision-resistant record id (unix seconds + random),
// the same shape as the agent-run ids.
func newAnnounceID() string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return fmt.Sprintf("%d-%s", time.Now().Unix(), hex.EncodeToString(b[:]))
}

// announceExactFirst narrows a pattern match to the one project whose name
// equals the pattern (case-insensitive), when such a project exists. exec's
// substring match is deliberately multi-project, but announce SPENDS A TURN
// in every live session it reaches: `announce Commandem "..."` matched all
// thirteen Commandem-* workbench projects on 2026-09-25 and interrupted
// their chats. An exact name now means exactly that project, matching the
// CLI's pattern convention (exact -> prefix -> substring); a non-exact
// pattern keeps the multi-project substring broadcast.
func announceExactFirst(projects []registry.ProjectConfig, pattern string) []registry.ProjectConfig {
	if pattern == "" {
		return projects
	}
	for _, p := range projects {
		if strings.EqualFold(p.Name, pattern) {
			return []registry.ProjectConfig{p}
		}
	}
	return projects
}

// announceOptions splits a "yes|no|later" --options value into trimmed,
// non-empty choices.
func announceOptions(raw string) []string {
	var out []string
	for _, o := range strings.Split(raw, "|") {
		if o = strings.TrimSpace(o); o != "" {
			out = append(out, o)
		}
	}
	return out
}

// archivedHistoryRow is the content-free view of one archived record.
type archivedHistoryRow struct {
	ArchivedAt time.Time `json:"archived_at"`
	Kind       string    `json:"kind"`
	Reason     string    `json:"reason"`
	ID         string    `json:"id"`
	Project    string    `json:"project,omitempty"`
	Archived   bool      `json:"archived"`
}

func archivedHistoryRows(entries []announce.ArchiveEntry) []archivedHistoryRow {
	rows := make([]archivedHistoryRow, 0, len(entries))
	for _, e := range entries {
		var meta struct {
			ID      string `json:"id"`
			Project string `json:"project"`
		}
		_ = json.Unmarshal(e.Record, &meta) // id/project only; never the text
		rows = append(rows, archivedHistoryRow{ArchivedAt: e.ArchivedAt, Kind: string(e.Kind),
			Reason: string(e.Reason), ID: meta.ID, Project: meta.Project, Archived: true})
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].ArchivedAt.After(rows[j].ArchivedAt) })
	return rows
}

func printArchivedHistory(rows []archivedHistoryRow, skipped int) {
	fmt.Println("Archived note records (no longer in the live stores):")
	if len(rows) == 0 {
		fmt.Println("  none")
	}
	for _, r := range rows {
		fmt.Printf("  [archived] %s  %s/%s  %s  id=%s\n", r.ArchivedAt.Format(time.RFC3339), r.Kind, r.Reason, r.Project, r.ID)
	}
	if skipped > 0 {
		fmt.Printf("  %d corrupt archive line(s) were skipped and left untouched.\n", skipped)
	}
}

// announceMessageMaxBytes bounds a --message-file brief. Long briefs belong in
// a file so they never sit on a command line the shell floor must read.
const announceMessageMaxBytes = 256 * 1024

// announceMessageFromFile reads the --message-file brief: a path, or "-" for
// stdin. The text is data: it is never parsed as a command.
func announceMessageFromFile(cmd *cobra.Command) (string, bool, error) {
	if !cmd.Flags().Changed("message-file") {
		return "", false, nil
	}
	path, _ := cmd.Flags().GetString("message-file")
	if strings.TrimSpace(path) == "" {
		return "", false, fmt.Errorf("--message-file needs a path, or - for stdin")
	}
	var r io.Reader = os.Stdin
	if path != "-" {
		f, err := os.Open(path)
		if err != nil {
			return "", false, fmt.Errorf("read --message-file: %v", err)
		}
		defer f.Close()
		r = f
	}
	raw, err := io.ReadAll(io.LimitReader(r, announceMessageMaxBytes+1))
	if err != nil {
		return "", false, fmt.Errorf("read --message-file: %v", err)
	}
	if len(raw) > announceMessageMaxBytes {
		return "", false, fmt.Errorf("--message-file is larger than %d bytes", announceMessageMaxBytes)
	}
	return strings.TrimSpace(string(raw)), true, nil
}
