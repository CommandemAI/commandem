package main

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/laneid"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/workbenchlane"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// withAnnounceNames adds the registry noun without changing legacy announce
// parsing. A name binds a full project/tab identity, not an observed process.
func withAnnounceNames(parent *cobra.Command) *cobra.Command {
	names := &cobra.Command{
		Use: "name", Short: "Manage permanent local names for exact chat tabs.",
		SilenceUsage: true, SilenceErrors: true,
	}
	flags := func(fs *pflag.FlagSet) { fs.Bool("json", false, "Emit a named JSON object.") }
	names.AddCommand(
		leafCobra("ensure <project> <agent> <preference-key>", "Assign a permanent name to an observed durable tab; preserve existing names.", flags, cmdAnnounceNameEnsure),
		leafCobra("rename <old> <new>", "Rename a tab while retaining old aliases and queued-note routing.", flags, cmdAnnounceNameRename),
		leafCobra("switch <project> <preference-key> <agent>", "After a tab's agent changes, rename a provider-named @name to the new provider and tell the project's live lanes.", switchFlags, cmdAnnounceNameSwitch),
		leafCobra("set <name> <provider@UUID>", "Bind a new name to one unique observed ledger tab; never silently rebind an existing name.", flags, cmdAnnounceNameSet),
		leafCobra("prune", "Free names of tabs whose project is no longer registered; hand-set names are never touched. Dry run unless --apply.", pruneFlags, cmdAnnounceNamePrune),
		leafCobra("resolve <ref>", "Resolve an @name, provider@UUID address or lane key to its project and tab key (the commandem://chat/open deep link); read-only.", flags, cmdAnnounceNameResolve),
		leafCobra("ls", "Inspect permanent tab names, including offline tabs; read-only and not a liveness check.", flags, cmdAnnounceNameList),
	)
	parent.AddCommand(names)
	return parent
}

func announceNameFlagsOnlyJSON(cmd *cobra.Command) bool {
	valid := true
	for current := cmd; current != nil; current = current.Parent() {
		for _, flags := range []*pflag.FlagSet{current.Flags(), current.InheritedFlags(), current.PersistentFlags()} {
			flags.Visit(func(flag *pflag.Flag) {
				if flag.Name != "json" {
					valid = false
				}
			})
		}
	}
	return valid
}

// This passive path is selected before dotenv, registry recovery, credentials
// or ordinary support migration. Operands of flags stay operands; merely
// containing the words name/ls in a message does not select inspection.
func tryAnnounceNameList(args []string) (bool, int) {
	potentialName, potentialList := false, false
	for _, arg := range args {
		potentialName = potentialName || arg == "name"
		potentialList = potentialList || arg == "ls"
	}
	if !potentialName || !potentialList {
		return false, 0
	}
	root := newRootCmd()
	parent, _, err := root.Find([]string{"announce"})
	if err != nil {
		return false, 0
	}
	resolved, global := announceLanesResolutionArgs(args, parent.Flags())
	remaining, selected := announceNameListArguments(resolved, parent.Flags())
	if !selected {
		return false, 0
	}
	cmd, _, err := root.Find([]string{"announce", "name", "ls"})
	if err != nil {
		return false, 0
	}
	if global {
		fmt.Fprintln(os.Stderr, "commandem: announce name ls accepts only --json; --all-workspaces is incompatible and no state was changed.")
		return true, 2
	}
	cmd.InitDefaultHelpFlag()
	if err := cmd.ParseFlags(remaining); err != nil {
		fmt.Fprintln(os.Stderr, "commandem: announce name ls: invalid flags; only --json is accepted and no state was changed.")
		return true, 2
	}
	if help, _ := cmd.Flags().GetBool("help"); help {
		_ = cmd.Help()
		return true, 0
	}
	return true, cmdAnnounceNameList(cmd, cmd.Flags().Args())
}

// Cobra's Find treats an unknown ancestor flag as value-taking; that can hide
// a selected read leaf behind a parent-only boolean flag. Select the actual
// three positionals using the registered announce arity, then let the strict
// leaf parser refuse every incompatible flag before ordinary startup.
func announceNameListArguments(args []string, flags *pflag.FlagSet) ([]string, bool) {
	var positions []int
	for i := 0; i < len(args); i++ {
		if args[i] == "--" {
			break
		}
		if strings.HasPrefix(args[i], "-") {
			if announceLaneFlagConsumesNext(args[i], flags) && i+1 < len(args) {
				i++
			}
			continue
		}
		positions = append(positions, i)
		if len(positions) == 3 {
			break
		}
	}
	if len(positions) != 3 || args[positions[0]] != "announce" || args[positions[1]] != "name" || args[positions[2]] != "ls" {
		return nil, false
	}
	remaining := make([]string, 0, len(args)-3)
	for i, arg := range args {
		if i != positions[0] && i != positions[1] && i != positions[2] {
			remaining = append(remaining, arg)
		}
	}
	return remaining, true
}

func cmdAnnounceNameList(cmd *cobra.Command, args []string) int {
	if len(args) != 0 || !announceNameFlagsOnlyJSON(cmd) {
		fmt.Fprintln(os.Stderr, "commandem: announce name ls accepts only --json, without arguments; no state was changed.")
		return 2
	}
	bindings, err := announce.ListNames()
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: read lane names: invalid or unreadable source; no state was changed.")
		return 1
	}
	// deferredPendingByName is a bounded, CONTENT-FREE count (no message
	// body, no live usage probe -- this path bypasses the ordinary
	// announce self-gate for every caller, so it must stay a cheap file
	// read; `announce --history` is where the live gate reason lives).
	deferredPendingByName := map[string]int{}
	if deferred, derr := announce.ListDeferred(); derr == nil {
		for _, d := range deferred {
			if d.Outcome == announce.DeferredPending {
				deferredPendingByName[d.Name]++
			}
		}
	}
	jsonOut, _ := cmd.Flags().GetBool("json")
	if jsonOut {
		return emitJSON(map[string]any{"schema_version": announce.NamedSchemaVersion, "bindings": bindings, "deferred_pending": deferredPendingByName})
	}
	if len(bindings) == 0 {
		fmt.Println("No permanent chat tab names are registered.")
	}
	for _, binding := range bindings {
		fmt.Printf("@%s  project=%q  preference_key=%q", binding.Name, binding.Project, binding.PreferenceKey)
		if n := deferredPendingByName[binding.Name]; n > 0 {
			fmt.Printf("  deferred_pending=%d", n)
		}
		fmt.Println()
	}
	fmt.Println("Names identify permanent tabs; current session liveness is not verified.")
	return 0
}

func cmdAnnounceNameSet(cmd *cobra.Command, args []string) int {
	if len(args) != 2 || !announceNameFlagsOnlyJSON(cmd) || !announce.ValidName(args[0]) {
		fmt.Fprintln(os.Stderr, "commandem: announce name set requires <name> <provider@UUID>; a name is lowercase letters/digits/hyphens, starts with a letter, and is at most 48 characters. No name was changed.")
		return 2
	}
	if args[0] == admiralRegisteredName {
		fmt.Fprintln(os.Stderr, "commandem: the name admiral is reserved for the Admiral chat; `commandem admiral register --chat ADDRESS` binds it. No name was changed.")
		return 2
	}
	address := normalizeAnnounceAddress(args[1])
	if !announce.ValidLaneAddress(address) {
		fmt.Fprintln(os.Stderr, "commandem: name set needs one exact provider@UUID ledger address; no name was changed.")
		return 2
	}
	ledger, err := chatlanes.Read(support.InspectionPath("chat_processes.json"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: read chat lane ledger: invalid or unreadable source; no name was changed.")
		return 1
	}
	var matches []chatlanes.Entry
	for _, lane := range ledger.Lanes {
		if lane.Address != nil && normalizeAnnounceAddress(*lane.Address) == address {
			matches = append(matches, lane)
		}
	}
	if len(matches) != 1 || matches[0].Project == nil || matches[0].PreferenceKey == nil || *matches[0].Project == "" || *matches[0].PreferenceKey == "" {
		fmt.Fprintln(os.Stderr, "commandem: exact ledger address must identify one unique tab with project and full preference key; refresh the app lane ledger before setting a name. No name was changed.")
		return 1
	}
	binding, err := announce.SetName(announce.NameBinding{Name: args[0], Project: *matches[0].Project, PreferenceKey: *matches[0].PreferenceKey})
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: set lane name: %v\n", err)
		return 1
	}
	jsonOut, _ := cmd.Flags().GetBool("json")
	if jsonOut {
		return emitJSON(map[string]any{"schema_version": announce.NamedSchemaVersion, "binding": binding})
	}
	fmt.Printf("@%s is permanently bound to project %q, tab %q.\n", binding.Name, binding.Project, binding.PreferenceKey)
	fmt.Println("This records an observed tab identity; it does not verify that its session is live.")
	return 0
}

// Named records use a separate durable queue. They must never become legacy
// broadcasts that an older app can skip or route to a preferred provider tab.
func cmdAnnounceNamed(cmd *cobra.Command, args []string, to, from, fromProject, fromName, role string, fromOwner bool, kind announce.Kind, bounce *announceBounce) int {
	name := strings.TrimPrefix(to, "@")
	if code, cause := announceNamedRefusal(cmd, to, from); code != "" {
		return announceRefuse(cmd, code, cause, to, from)
	}
	// --when defers delivery until the named agent's OWN usage frees up
	// (Mission m-62902978). It is independent of the ordinary stage path
	// below: a plain `--to @name` (no --when) is byte-for-byte unchanged.
	when, _ := cmd.Flags().GetString("when")
	deferAgent := ""
	if when != "" {
		matches := announceWhenAvailablePattern.FindStringSubmatch(when)
		if matches == nil {
			fmt.Fprintf(os.Stderr, "commandem: --when must be one of: %s; no note was stored.\n", strings.Join(announceWhenAvailableChoices(), ", "))
			return 2
		}
		deferAgent = matches[1]
	} else if cmd.Flags().Changed("threshold") {
		fmt.Fprintln(os.Stderr, "commandem: --threshold requires --when; no note was stored.")
		return 2
	}
	threshold := announce.DefaultGateThreshold
	if cmd.Flags().Changed("threshold") {
		threshold, _ = cmd.Flags().GetFloat64("threshold")
	}
	if deferAgent != "" && (threshold <= 0 || threshold > 100) {
		fmt.Fprintln(os.Stderr, "commandem: --threshold must be between 0 and 100; no note was stored.")
		return 2
	}
	binding, err := announce.LookupName(name)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: resolve named destination: %v\n", err)
		return 1
	}
	var message string
	fileMessage, hasFile, ferr := announceMessageFromFile(cmd)
	if ferr != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v; no note was stored.\n", ferr)
		return 2
	}
	switch {
	case hasFile:
		if len(args) > 1 || (len(args) == 1 && args[0] != binding.Project) {
			fmt.Fprintln(os.Stderr, "commandem: with --message-file, pass at most the exact bound project; no note was stored.")
			return 2
		}
		message = fileMessage
	case len(args) == 1:
		message = strings.TrimSpace(args[0])
	case len(args) >= 2:
		if args[0] != binding.Project {
			fmt.Fprintln(os.Stderr, "commandem: explicit project must exactly match the named tab's project; no note was stored.")
			return 2
		}
		message = strings.TrimSpace(strings.Join(args[1:], " "))
	default:
		fmt.Fprintln(os.Stderr, "commandem: named announce needs a quoted message, optionally preceded by the exact bound project; no note was stored.")
		return 2
	}
	if message == "" {
		fmt.Fprintln(os.Stderr, "commandem: named announce needs a nonempty message; no note was stored.")
		return 2
	}
	projects, err := selectExecProjectsList(false, "", "", "", binding.Project, nil)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: read registered project for named tab: %v\n", err)
		return 1
	}
	projects = announceExactFirst(projects, binding.Project)
	if len(projects) != 1 || projects[0].Name != binding.Project {
		fmt.Fprintln(os.Stderr, "commandem: named tab project is not registered exactly; re-register it before staging a note. No note was stored.")
		return 1
	}
	optionsRaw, _ := cmd.Flags().GetString("options")
	options := announceOptions(optionsRaw)
	idempotencyKey, _ := cmd.Flags().GetString("idempotency-key")
	now := time.Now().UTC()
	if dry, _ := cmd.Flags().GetBool("dry-run"); !dry {
		message = announceDoneReceipt(kind, message, binding.Project)
	}
	record := announce.Record{ID: newAnnounceID(), Project: binding.Project, Message: message, Kind: announce.ResolveKind(kind, message), To: to, From: from, FromProject: fromProject, FromName: fromName, Role: role, FromOwner: fromOwner, Options: options, IdempotencyKey: idempotencyKey}
	dryRun, _ := cmd.Flags().GetBool("dry-run")
	jsonOut, _ := cmd.Flags().GetBool("json")

	if deferAgent != "" {
		return cmdAnnounceNamedDeferred(cmd, binding, record, deferAgent, threshold, now, dryRun, jsonOut)
	}

	prospective := announce.NamedRecord{SchemaVersion: announce.NamedSchemaVersion, ID: record.ID, Name: binding.Name, Project: binding.Project, PreferenceKey: binding.PreferenceKey, Message: message, Kind: record.Kind, From: from, FromProject: fromProject, FromName: fromName, Role: role, FromOwner: fromOwner, Options: options, CreatedAt: now, ExpiresAt: now.Add(announce.NamedTTL), Outcome: announce.OutcomeStored, IdempotencyKey: idempotencyKey}
	if err := announce.ValidateNamedRecord(prospective); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: invalid named note: %v\n", err)
		return 2
	}
	if dryRun {
		if jsonOut {
			return emitJSON(map[string]any{"dry_run": true, "name": name, "to": to, "projects": []string{binding.Project}, "preference_key": binding.PreferenceKey})
		}
		fmt.Printf("Would store one note for @%s in project %q, tab %q; no note was stored.\n", name, binding.Project, binding.PreferenceKey)
		return 0
	}
	yes, _ := cmd.Flags().GetBool("yes")
	if !yes && !jsonOut {
		if ok, rc := announceConfirm(cmd, fmt.Sprintf("Store one local note for @%s? Delivery spends one future turn in that tab when live; it expires after seven days.\n  %q\n[y/N] ", name, message), to, from); !ok {
			return rc
		}
	}
	// This is an immediate send. Prove the durable lane still has one
	// live receiver after confirmation; the queue keeps only the exact
	// tab identity so an address reused after staging cannot claim it.
	resolved := laneid.ResolveLiveLaneKeyDetailed(binding.LaneKey)
	lane, live := resolved.Lane, resolved.OK
	if !live {
		fmt.Fprintln(os.Stderr, announceLaneKeyFailure(name, binding.LaneKey, resolved, announceOpenTabsForFailure()))
		return 1
	}
	if lane.Project == nil || *lane.Project != binding.Project || lane.PreferenceKey == nil || !announce.SameLaneKey(*lane.PreferenceKey, binding.PreferenceKey) {
		fmt.Fprintf(os.Stderr, "commandem: @%s lane key %q does not match its registered project and tab; no note was stored.\n", name, binding.LaneKey)
		return 1
	}
	stored, err := announce.StageNamedPinned(binding, record, now)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: store named note: %v\n", err)
		return 1
	}
	bounce.record(to, stored.Project)
	// A retry with the SAME --idempotency-key as an earlier send resolves to
	// that EXISTING note (a different id than the one this invocation
	// minted) instead of writing a second one; say so explicitly rather
	// than reporting it indistinguishably from a fresh store.
	deduped := idempotencyKey != "" && stored.ID != record.ID
	if jsonOut {
		return emitJSON(bounce.attach(withOptionalOwner(withOptionalRole(map[string]any{"message": message, "projects": []string{stored.Project}, "draft": false, "staged": 1, "ids": []string{stored.ID}, "to": to, "from": from, "from_project": fromProject, "options": options, "name": stored.Name, "outcome": stored.Outcome, "expires_at": stored.ExpiresAt, "idempotent_replay": deduped, "live_address": *lane.Address}, "role", role), fromOwner)))
	}
	if deduped {
		fmt.Printf("Note %s for @%s, project %q was already staged under idempotency key %q; not creating a second one.\n", stored.ID, stored.Name, stored.Project, idempotencyKey)
	} else {
		fmt.Printf("Stored note %s for @%s, project %q.\n", stored.ID, stored.Name, stored.Project)
	}
	if stored.Outcome == announce.OutcomeStored {
		fmt.Printf("Queued for delivery to @%s when the lane can accept it. Expires at %s.\n", stored.Name, stored.ExpiresAt.Format(time.RFC3339))
	} else {
		fmt.Printf("Recorded status: %s.\n", stored.Outcome)
	}
	fmt.Printf("Check delivery with `commandem announce --receipt %s`.\n", stored.ID)
	return 0
}

// Missing/unreadable optional aliases do not discard a valid legacy ledger.
// The additive status prevents an empty names projection implying true absence.
func attachAnnounceLaneNames(snapshot *chatlanes.Snapshot) string {
	path := support.InspectionPath("announce_names.json")
	if _, err := os.Lstat(path); os.IsNotExist(err) {
		return "missing"
	} else if err != nil {
		return "invalid"
	}
	bindings, err := announce.ListNames()
	if err != nil {
		return "invalid"
	}
	for i := range snapshot.Lanes {
		lane := &snapshot.Lanes[i]
		if lane.Project == nil || lane.PreferenceKey == nil {
			continue
		}
		for _, binding := range bindings {
			if binding.Project == *lane.Project && announce.SameLaneKey(binding.PreferenceKey, *lane.PreferenceKey) {
				lane.Names = append(lane.Names, binding.Name)
				if binding.AliasFor == "" && (lane.LaneName == "" || binding.Name < lane.LaneName) {
					lane.LaneName = binding.Name
				}
			}
		}
		sort.Strings(lane.Names)
		if id, ok := announceWorkbenchIdentity(*lane.Project); ok {
			lane.Workbench, lane.WorkbenchSlot = true, id.Slot
		}
	}
	return "available"
}

func cmdAnnounceNameEnsure(cmd *cobra.Command, args []string) int {
	if len(args) != 3 || !announceNameFlagsOnlyJSON(cmd) {
		fmt.Fprintln(os.Stderr, "commandem: announce name ensure requires project, agent and preference key; only --json is accepted")
		return 2
	}
	announce.NameReclaimProbe = announceReclaimInput
	announce.WorkbenchProbe = announceWorkbenchIdentity
	b, err := announce.EnsureName(args[0], args[1], args[2])
	if errors.Is(err, announce.ErrNameLimit) {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return announce.ExitNameLimit
	}
	return printAnnounceNameMutation(cmd, b, err)
}
func cmdAnnounceNameRename(cmd *cobra.Command, args []string) int {
	if len(args) != 2 || !announceNameFlagsOnlyJSON(cmd) {
		fmt.Fprintln(os.Stderr, "commandem: announce name rename requires old and new name; only --json is accepted")
		return 2
	}
	if strings.TrimPrefix(args[1], "@") == admiralRegisteredName {
		fmt.Fprintln(os.Stderr, "commandem: the name admiral is reserved for the Admiral chat; `commandem admiral register --chat ADDRESS` binds it. No name was changed.")
		return 2
	}
	b, err := announce.RenameName(strings.TrimPrefix(args[0], "@"), strings.TrimPrefix(args[1], "@"))
	return printAnnounceNameMutation(cmd, b, err)
}
func printAnnounceNameMutation(cmd *cobra.Command, b announce.NameBinding, err error) int {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	asJSON, _ := cmd.Flags().GetBool("json")
	if asJSON {
		return emitJSON(map[string]any{"schema_version": 1, "binding": b})
	}
	fmt.Printf("@%s names this tab; old aliases remain reachable.\n", b.Name)
	return 0
}

// announceWorkbenchIdentity decides from the project registry, by the
// workbench tag or the worktrees/ folder layout and the registered base
// project, never from how a name is spelled. ok is false for a main-checkout
// project, an unregistered one, or an unreadable registry.
func announceWorkbenchIdentity(project string) (announce.WorkbenchIdentity, bool) {
	configs, err := registry.Load()
	if err != nil {
		return announce.WorkbenchIdentity{}, false
	}
	var tags []string
	var dir string
	found := false
	bases := make([]string, 0, len(configs))
	for _, c := range configs {
		if c.Name == project {
			tags, dir, found = c.Tags, c.WorkingDir, true
			continue
		}
		if !workbenchlane.IsLaneProject(c.Tags, c.WorkingDir) {
			bases = append(bases, c.Name)
		}
	}
	if !found || !workbenchlane.IsLaneProject(tags, dir) {
		return announce.WorkbenchIdentity{}, false
	}
	// The folder layout can identify a lane whose tag is missing.
	base := workbenchlane.BaseOf(project, append(append([]string{}, tags...), workbenchlane.Tag), bases)
	if base == "" {
		return announce.WorkbenchIdentity{}, false
	}
	return announce.WorkbenchIdentity{Base: base, Slot: strings.TrimPrefix(project, base+"-")}, true
}
