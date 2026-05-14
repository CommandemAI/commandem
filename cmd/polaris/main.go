// Polaris CLI entry point.
//
// Subcommands so far:
//
//	polaris status [--json]    Cross-project status, currently sourced from
//	                           beacon (`beacon status --json`). Future sources
//	                           (git, gh, claude session state) will fold in
//	                           additively without changing the surface.
//
//	polaris open <pattern>     First dispatch verb. Resolves <pattern> against
//	                           beacon's project list and opens the project in
//	                           claude (default), VS Code (--code), or Terminal
//	                           (--terminal).
//
//	polaris ack <pattern>      Mute a project from the attention bucket until
//	                           its underlying state changes (hash mismatch).
//	                           --clear removes an existing ack.
//
//	polaris snooze <pattern>   Defer a project from the attention bucket for a
//	                           duration (default 24h, Go syntax via --for).
//	                           --clear removes an existing snooze.
//
//	polaris log <pattern>      Tail the most recent log file for the matched
//	                           project. --lines N (default 50), --follow for
//	                           live tail.
//
// Sources and dispatch actions are intentionally pluggable but not
// over-abstracted yet. The status-source registry lands when there is a
// second source to register; the action registry lands when polaris ships
// a second non-trivial dispatch verb beyond `open`. State (ack/snooze)
// lives inline until it grows beyond two maps.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const version = "0.1.0"

// Project is the polaris-typed view of a beacon project row. Optional
// fields use pointer types so "not present" is distinct from zero/false.
// Unknown fields beacon may add are dropped here but preserved verbatim
// in the --json passthrough path (which never unmarshals).
type Project struct {
	Name           string        `json:"name"`
	WorkingDir     string        `json:"working_dir"`
	IsPeriodic     bool          `json:"is_periodic"`
	CheckOK        *bool         `json:"check_ok"`
	CheckResults   []CheckResult `json:"check_results"`
	Error          string        `json:"error"`
	RunningPID     *int          `json:"running_pid"`
	RunningElapsed string        `json:"running_elapsed"`
	ProgressDone   *int          `json:"progress_done"`
	ProgressTotal  *int          `json:"progress_total"`
	LastCompletion string        `json:"last_completion"`
}

type CheckResult struct {
	Name string `json:"name"`
	OK   bool   `json:"ok"`
}

// State is persisted in ~/Library/Application Support/polaris/state.json.
// Acked entries suppress a project from the attention bucket as long as
// its attention-relevant state is unchanged (hash match). Snoozed entries
// suppress until a timestamp passes.
type State struct {
	SchemaVersion int                    `json:"schema_version"`
	Acked         map[string]AckEntry    `json:"acked"`
	Snoozed       map[string]SnoozeEntry `json:"snoozed"`
}

type AckEntry struct {
	TS   time.Time `json:"ts"`
	Hash string    `json:"hash"`
}

type SnoozeEntry struct {
	Until time.Time `json:"until"`
}

const stateSchemaVersion = 1

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 {
		printRootHelp()
		return 0
	}
	switch args[0] {
	case "-h", "--help":
		printRootHelp()
		return 0
	case "--version":
		fmt.Printf("polaris %s\n", version)
		return 0
	case "status":
		return cmdStatus(args[1:])
	case "open":
		return cmdOpen(args[1:])
	case "ack":
		return cmdAck(args[1:])
	case "snooze":
		return cmdSnooze(args[1:])
	case "log":
		return cmdLog(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "polaris: unknown command %q\n", args[0])
		printRootHelp()
		return 2
	}
}

func printRootHelp() {
	fmt.Print(`polaris - Personal command center for coordinating coding work across projects.

Usage: polaris [--version] <command> [options]

Commands:
  status    Cross-project status (currently sourced from beacon).
  open      Open a project in claude (default), VS Code, or Terminal.
  ack       Mute a project from the attention bucket until its state changes.
  snooze    Defer a project from the attention bucket for a duration.
  log       Tail the most recent log file for a project.

Run "polaris <command> -h" for command-specific usage.
`)
}

// ----- status -------------------------------------------------------

func cmdStatus(args []string) int {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: polaris status [--json]")
		fs.PrintDefaults()
	}
	jsonOut := fs.Bool("json", false, "Emit machine-readable JSON instead of a human summary.")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	if _, err := exec.LookPath("beacon"); err != nil {
		fmt.Fprintln(os.Stderr,
			"polaris: `beacon` is not on PATH - status currently depends on it.\n"+
				"Install with: pipx install --editable ~/Documents/Shared/beacon")
		return 1
	}

	raw, err := runBeacon("status", "--json")
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}

	if *jsonOut {
		out, err := wrapBeaconJSON(raw)
		if err != nil {
			fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
			return 1
		}
		fmt.Println(string(out))
		return 0
	}

	var projects []Project
	if err := json.Unmarshal(raw, &projects); err != nil {
		fmt.Fprintf(os.Stderr, "polaris: beacon emitted unparseable JSON: %v\n", err)
		return 1
	}

	if len(projects) == 0 {
		fmt.Println("No projects tracked by beacon yet.")
		return 0
	}

	state, err := loadState()
	if err != nil {
		// Non-fatal: status still works without state, just no muting.
		fmt.Fprintf(os.Stderr, "polaris: warning: %v\n", err)
		state = &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}
	}

	attention, active, quiet, mutedAcked, mutedSnoozed := bucket(projects, state, time.Now())

	fmt.Printf("Needs attention (%d):\n", len(attention))
	if len(attention) > 0 {
		for _, p := range attention {
			fmt.Printf("  %-28s  %s\n", p.Name, projectStateSummary(p))
			fmt.Printf("  %-28s  → %s\n", "", suggestedAction(p))
		}
	} else {
		fmt.Println("  (none)")
	}

	fmt.Println()
	fmt.Printf("Active (%d):\n", len(active))
	if len(active) > 0 {
		for _, p := range active {
			fmt.Printf("  %-28s  %s\n", p.Name, projectStateSummary(p))
		}
	} else {
		fmt.Println("  (none)")
	}

	if len(quiet) > 0 {
		names := make([]string, 0, len(quiet))
		for _, p := range quiet {
			names = append(names, p.Name)
		}
		fmt.Println()
		fmt.Printf("Quiet (%d): %s\n", len(quiet), strings.Join(names, ", "))
	}
	if mutedAcked > 0 || mutedSnoozed > 0 {
		var parts []string
		if mutedAcked > 0 {
			parts = append(parts, fmt.Sprintf("%d acked", mutedAcked))
		}
		if mutedSnoozed > 0 {
			parts = append(parts, fmt.Sprintf("%d snoozed", mutedSnoozed))
		}
		fmt.Println()
		fmt.Printf("Muted: %s\n", strings.Join(parts, ", "))
	}
	return 0
}

func runBeacon(args ...string) ([]byte, error) {
	cmd := exec.Command("beacon", args...)
	out, err := cmd.Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return nil, fmt.Errorf("`beacon %s` failed (exit %d): %s",
				strings.Join(args, " "), exitErr.ExitCode(),
				strings.TrimSpace(string(exitErr.Stderr)))
		}
		return nil, fmt.Errorf("`beacon %s` failed: %v", strings.Join(args, " "), err)
	}
	return out, nil
}

func wrapBeaconJSON(beaconOut []byte) ([]byte, error) {
	wrapper := map[string]map[string]json.RawMessage{
		"sources": {"beacon": json.RawMessage(beaconOut)},
	}
	return json.MarshalIndent(wrapper, "", "  ")
}

func bucket(projects []Project, state *State, now time.Time) (
	attention, active, quiet []Project, mutedAcked, mutedSnoozed int,
) {
	for _, p := range projects {
		if muted, reason := isMuted(p, state, now); muted {
			switch reason {
			case "acked":
				mutedAcked++
			case "snoozed":
				mutedSnoozed++
			}
			continue
		}
		switch attentionBucket(p) {
		case "attention":
			attention = append(attention, p)
		case "active":
			active = append(active, p)
		default:
			quiet = append(quiet, p)
		}
	}
	return
}

func attentionBucket(p Project) string {
	if p.Error != "" {
		return "attention"
	}
	if p.IsPeriodic {
		if p.CheckOK != nil && !*p.CheckOK {
			return "attention"
		}
		return "quiet"
	}
	if p.RunningPID != nil {
		return "active"
	}
	if p.LastCompletion != "" {
		return "attention"
	}
	return "quiet"
}

func projectStateSummary(p Project) string {
	if p.IsPeriodic {
		if p.CheckOK == nil {
			return "(no check yet)"
		}
		if *p.CheckOK {
			return fmt.Sprintf("OK (%d checks)", len(p.CheckResults))
		}
		var failNames []string
		for _, c := range p.CheckResults {
			if !c.OK {
				failNames = append(failNames, c.Name)
			}
		}
		return fmt.Sprintf("FAILING %d/%d: %s",
			len(failNames), len(p.CheckResults), strings.Join(failNames, ", "))
	}
	if p.Error != "" {
		return fmt.Sprintf("ERROR: %s", p.Error)
	}
	if p.RunningPID != nil {
		tag := fmt.Sprintf("running pid=%d", *p.RunningPID)
		if p.ProgressTotal != nil && *p.ProgressTotal > 0 && p.ProgressDone != nil {
			tag += fmt.Sprintf("  %d/%d", *p.ProgressDone, *p.ProgressTotal)
		}
		if p.RunningElapsed != "" {
			tag += fmt.Sprintf("  elapsed=%s", p.RunningElapsed)
		}
		return tag
	}
	if p.LastCompletion != "" {
		return fmt.Sprintf("finished: %s", p.LastCompletion)
	}
	return "idle"
}

func suggestedAction(p Project) string {
	if p.Error != "" {
		return fmt.Sprintf("debug the error in %s", p.Name)
	}
	if p.IsPeriodic && p.CheckOK != nil && !*p.CheckOK {
		fails := 0
		for _, c := range p.CheckResults {
			if !c.OK {
				fails++
			}
		}
		return fmt.Sprintf("investigate %d failing check(s) in %s", fails, p.WorkingDir)
	}
	if p.LastCompletion != "" && p.RunningPID == nil {
		return fmt.Sprintf("review results, then queue next run (working dir: %s)", p.WorkingDir)
	}
	return "no action suggested"
}

// ----- open ---------------------------------------------------------

func cmdOpen(args []string) int {
	fs := flag.NewFlagSet("open", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(),
			"Usage: polaris open <pattern> [--claude | --code | --terminal]")
		fmt.Fprintln(fs.Output(),
			"  <pattern> resolves as: exact match, then unique prefix (case-insensitive),")
		fmt.Fprintln(fs.Output(),
			"  then unique substring (case-insensitive). Ambiguity errors with candidates.")
		fs.PrintDefaults()
	}
	useClaude := fs.Bool("claude", false, "Open a claude session in the project working_dir (default).")
	useCode := fs.Bool("code", false, "Open the project in VS Code.")
	useTerminal := fs.Bool("terminal", false, "Open a Terminal window in the project working_dir.")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	count := 0
	for _, b := range []bool{*useClaude, *useCode, *useTerminal} {
		if b {
			count++
		}
	}
	if count > 1 {
		fmt.Fprintln(os.Stderr, "polaris: --claude, --code, --terminal are mutually exclusive.")
		return 2
	}

	positional := fs.Args()
	if len(positional) < 1 {
		fmt.Fprintln(os.Stderr, "polaris: `polaris open` requires a project pattern.")
		return 2
	}
	if len(positional) > 1 {
		fmt.Fprintln(os.Stderr, "polaris: `polaris open` takes a single pattern argument.")
		return 2
	}
	pattern := positional[0]

	if _, err := exec.LookPath("beacon"); err != nil {
		fmt.Fprintln(os.Stderr,
			"polaris: `beacon` is not on PATH. `polaris open` currently looks up projects via beacon.\n"+
				"Install with: pipx install --editable ~/Documents/Shared/beacon")
		return 1
	}

	raw, err := runBeacon("projects", "--json")
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}

	var projects []Project
	if err := json.Unmarshal(raw, &projects); err != nil {
		fmt.Fprintf(os.Stderr, "polaris: beacon emitted unparseable JSON: %v\n", err)
		return 1
	}

	match := matchProject(pattern, projects)
	if match == nil {
		return 1
	}

	switch {
	case *useCode:
		return dispatchOpenCode(match.WorkingDir, match.Name)
	case *useTerminal:
		return dispatchOpenTerminal(match.WorkingDir, match.Name)
	default:
		return dispatchOpenClaude(match.WorkingDir, match.Name)
	}
}

func matchProject(pattern string, projects []Project) *Project {
	if len(projects) == 0 {
		fmt.Fprintln(os.Stderr, "polaris: no projects known to beacon.")
		return nil
	}

	for i := range projects {
		if projects[i].Name == pattern {
			return &projects[i]
		}
	}

	patternLower := strings.ToLower(pattern)

	var prefix []*Project
	for i := range projects {
		if strings.HasPrefix(strings.ToLower(projects[i].Name), patternLower) {
			prefix = append(prefix, &projects[i])
		}
	}
	if len(prefix) == 1 {
		return prefix[0]
	}
	if len(prefix) > 1 {
		printAmbiguous(pattern, "prefix", prefix)
		return nil
	}

	var substr []*Project
	for i := range projects {
		if strings.Contains(strings.ToLower(projects[i].Name), patternLower) {
			substr = append(substr, &projects[i])
		}
	}
	if len(substr) == 1 {
		return substr[0]
	}
	if len(substr) > 1 {
		printAmbiguous(pattern, "substring", substr)
		return nil
	}

	names := make([]string, 0, len(projects))
	for _, p := range projects {
		names = append(names, p.Name)
	}
	sort.Strings(names)
	fmt.Fprintf(os.Stderr, "polaris: no project matches '%s'.\n", pattern)
	fmt.Fprintf(os.Stderr, "polaris: known projects: %s\n", strings.Join(names, ", "))
	return nil
}

func printAmbiguous(pattern, kind string, matches []*Project) {
	fmt.Fprintf(os.Stderr,
		"polaris: pattern '%s' matches multiple projects by %s:\n", pattern, kind)
	for _, p := range matches {
		fmt.Fprintf(os.Stderr, "  %s\n", p.Name)
	}
	fmt.Fprintln(os.Stderr, "polaris: be more specific.")
}

func dispatchOpenClaude(workingDir, name string) int {
	if _, err := exec.LookPath("claude"); err != nil {
		fmt.Fprintln(os.Stderr, "polaris: `claude` is not on PATH. Install Claude Code first.")
		return 1
	}
	shellCmd := fmt.Sprintf("cd %s && claude", shellQuote(workingDir))
	script := fmt.Sprintf(`tell application "Terminal"
    activate
    do script "%s"
end tell`, escapeForAppleScript(shellCmd))
	out, err := exec.Command("osascript", "-e", script).CombinedOutput()
	if err != nil {
		fmt.Fprintf(os.Stderr,
			"polaris: failed to open claude in %s.\nstderr: %s\n",
			name, strings.TrimSpace(string(out)))
		return 1
	}
	fmt.Printf("polaris: opened claude in %s (%s).\n", name, workingDir)
	return 0
}

func dispatchOpenCode(workingDir, name string) int {
	if _, err := exec.LookPath("code"); err != nil {
		fmt.Fprintln(os.Stderr,
			"polaris: `code` CLI not on PATH. In VS Code, run the command "+
				`'Shell Command: Install "code" command in PATH'.`)
		return 1
	}
	if err := exec.Command("code", workingDir).Start(); err != nil {
		fmt.Fprintf(os.Stderr, "polaris: failed to open VS Code: %v\n", err)
		return 1
	}
	fmt.Printf("polaris: opened VS Code in %s (%s).\n", name, workingDir)
	return 0
}

func dispatchOpenTerminal(workingDir, name string) int {
	out, err := exec.Command("open", "-a", "Terminal", workingDir).CombinedOutput()
	if err != nil {
		fmt.Fprintf(os.Stderr,
			"polaris: failed to open Terminal in %s.\nstderr: %s\n",
			name, strings.TrimSpace(string(out)))
		return 1
	}
	fmt.Printf("polaris: opened Terminal in %s (%s).\n", name, workingDir)
	return 0
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func escapeForAppleScript(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return s
}

// ----- state (ack / snooze) -----------------------------------------

func stateDir() string {
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, "Library", "Application Support", "polaris")
	}
	return ""
}

func statePath() string {
	return filepath.Join(stateDir(), "state.json")
}

func loadState() (*State, error) {
	s := &State{
		SchemaVersion: stateSchemaVersion,
		Acked:         map[string]AckEntry{},
		Snoozed:       map[string]SnoozeEntry{},
	}
	data, err := os.ReadFile(statePath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return s, nil
		}
		return nil, fmt.Errorf("read state: %w", err)
	}
	if err := json.Unmarshal(data, s); err != nil {
		return nil, fmt.Errorf("parse state: %w", err)
	}
	if s.Acked == nil {
		s.Acked = map[string]AckEntry{}
	}
	if s.Snoozed == nil {
		s.Snoozed = map[string]SnoozeEntry{}
	}
	return s, nil
}

func saveState(s *State) error {
	s.SchemaVersion = stateSchemaVersion
	dir := stateDir()
	if dir == "" {
		return errors.New("could not determine state directory (UserHomeDir failed)")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create state dir: %w", err)
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal state: %w", err)
	}
	tmp := statePath() + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("write state: %w", err)
	}
	if err := os.Rename(tmp, statePath()); err != nil {
		return fmt.Errorf("rename state: %w", err)
	}
	return nil
}

// attentionHash captures the attention-relevant fields of a project so
// that an ack auto-invalidates if any of them change. Sorted to be order-
// independent against beacon's response shape.
func attentionHash(p Project) string {
	h := sha256.New()
	if p.IsPeriodic {
		fmt.Fprint(h, "periodic\n")
		names := make([]string, 0, len(p.CheckResults))
		ok := make(map[string]bool, len(p.CheckResults))
		for _, c := range p.CheckResults {
			names = append(names, c.Name)
			ok[c.Name] = c.OK
		}
		sort.Strings(names)
		for _, n := range names {
			fmt.Fprintf(h, "%s:%t\n", n, ok[n])
		}
	} else {
		fmt.Fprint(h, "longrun\n")
		fmt.Fprintf(h, "last_completion=%s\n", p.LastCompletion)
		fmt.Fprintf(h, "error=%s\n", p.Error)
		if p.RunningPID != nil {
			fmt.Fprintf(h, "running_pid=%d\n", *p.RunningPID)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// isMuted reports whether a project should be suppressed from buckets due
// to an active ack (hash still matches) or snooze (until not yet passed).
func isMuted(p Project, s *State, now time.Time) (muted bool, reason string) {
	if snz, ok := s.Snoozed[p.Name]; ok && now.Before(snz.Until) {
		return true, "snoozed"
	}
	if ack, ok := s.Acked[p.Name]; ok {
		if attentionHash(p) == ack.Hash {
			return true, "acked"
		}
	}
	return false, ""
}

// resolveProjectViaBeacon resolves a project pattern via beacon. Pass
// "status" when you need attention-state fields for hashing, or
// "projects" when only name/working_dir is needed.
func resolveProjectViaBeacon(pattern, beaconSubcmd string) (*Project, int) {
	if _, err := exec.LookPath("beacon"); err != nil {
		fmt.Fprintln(os.Stderr,
			"polaris: `beacon` is not on PATH. polaris currently looks up projects via beacon.")
		return nil, 1
	}
	raw, err := runBeacon(beaconSubcmd, "--json")
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return nil, 1
	}
	var projects []Project
	if err := json.Unmarshal(raw, &projects); err != nil {
		fmt.Fprintf(os.Stderr, "polaris: beacon emitted unparseable JSON: %v\n", err)
		return nil, 1
	}
	match := matchProject(pattern, projects)
	if match == nil {
		return nil, 1
	}
	return match, 0
}

// ----- ack ----------------------------------------------------------

func cmdAck(args []string) int {
	fs := flag.NewFlagSet("ack", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: polaris ack <pattern> [--clear]")
		fmt.Fprintln(fs.Output(),
			"  Marks the matched project as acked. It will not appear in the")
		fmt.Fprintln(fs.Output(),
			"  attention bucket until its underlying state changes.")
		fs.PrintDefaults()
	}
	clear := fs.Bool("clear", false, "Remove existing ack instead of adding one.")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	positional := fs.Args()
	if len(positional) != 1 {
		fmt.Fprintln(os.Stderr, "polaris: `polaris ack` requires a single project pattern.")
		return 2
	}
	pattern := positional[0]

	match, code := resolveProjectViaBeacon(pattern, "status")
	if match == nil {
		return code
	}

	state, err := loadState()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	if *clear {
		if _, existed := state.Acked[match.Name]; !existed {
			fmt.Printf("polaris: %s was not acked.\n", match.Name)
			return 0
		}
		delete(state.Acked, match.Name)
		if err := saveState(state); err != nil {
			fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
			return 1
		}
		fmt.Printf("polaris: cleared ack for %s.\n", match.Name)
		return 0
	}
	state.Acked[match.Name] = AckEntry{
		TS:   time.Now().UTC(),
		Hash: attentionHash(*match),
	}
	if err := saveState(state); err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	fmt.Printf("polaris: acked %s (state: %s).\n",
		match.Name, projectStateSummary(*match))
	return 0
}

// ----- snooze -------------------------------------------------------

func cmdSnooze(args []string) int {
	fs := flag.NewFlagSet("snooze", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(),
			"Usage: polaris snooze <pattern> [--for <duration>] [--clear]")
		fmt.Fprintln(fs.Output(),
			"  Duration uses Go syntax: 1h, 30m, 24h, etc. Default 24h.")
		fs.PrintDefaults()
	}
	forStr := fs.String("for", "24h", "Snooze duration (Go syntax: 1h, 30m, 24h).")
	clear := fs.Bool("clear", false, "Remove existing snooze instead of adding one.")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	positional := fs.Args()
	if len(positional) != 1 {
		fmt.Fprintln(os.Stderr, "polaris: `polaris snooze` requires a single project pattern.")
		return 2
	}
	pattern := positional[0]

	// Validate duration up front so a bad value isn't masked by a beacon
	// lookup failure further down. Skipped for --clear, which doesn't use it.
	var dur time.Duration
	if !*clear {
		var err error
		dur, err = time.ParseDuration(*forStr)
		if err != nil {
			fmt.Fprintf(os.Stderr, "polaris: invalid duration '%s': %v\n", *forStr, err)
			return 2
		}
	}

	match, code := resolveProjectViaBeacon(pattern, "projects")
	if match == nil {
		return code
	}

	state, err := loadState()
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	if *clear {
		if _, existed := state.Snoozed[match.Name]; !existed {
			fmt.Printf("polaris: %s was not snoozed.\n", match.Name)
			return 0
		}
		delete(state.Snoozed, match.Name)
		if err := saveState(state); err != nil {
			fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
			return 1
		}
		fmt.Printf("polaris: cleared snooze for %s.\n", match.Name)
		return 0
	}
	until := time.Now().Add(dur).UTC()
	state.Snoozed[match.Name] = SnoozeEntry{Until: until}
	if err := saveState(state); err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	fmt.Printf("polaris: snoozed %s until %s.\n",
		match.Name, until.Local().Format(time.RFC1123))
	return 0
}

// ----- log ----------------------------------------------------------

func cmdLog(args []string) int {
	fs := flag.NewFlagSet("log", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(),
			"Usage: polaris log <pattern> [--lines N] [--follow]")
		fmt.Fprintln(fs.Output(),
			"  Tails the most recent log file for the matched project.")
		fmt.Fprintln(fs.Output(),
			"  Log basename comes from beacon's last_completion; path is")
		fmt.Fprintln(fs.Output(),
			"  resolved by walking the project's working_dir.")
		fs.PrintDefaults()
	}
	lines := fs.Int("lines", 50, "Number of trailing lines to show.")
	follow := fs.Bool("follow", false, "Tail live (Ctrl-C to exit).")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	positional := fs.Args()
	if len(positional) != 1 {
		fmt.Fprintln(os.Stderr,
			"polaris: `polaris log` requires a single project pattern.")
		return 2
	}
	pattern := positional[0]

	match, code := resolveProjectViaBeacon(pattern, "status")
	if match == nil {
		return code
	}

	if match.LastCompletion == "" {
		fmt.Fprintf(os.Stderr,
			"polaris: no log file recorded for %s yet (beacon's last_completion is empty).\n",
			match.Name)
		return 1
	}

	logPath, err := findLogFile(match.WorkingDir, match.LastCompletion)
	if err != nil {
		fmt.Fprintf(os.Stderr,
			"polaris: could not locate log file '%s' under %s: %v\n",
			match.LastCompletion, match.WorkingDir, err)
		return 1
	}

	fmt.Fprintf(os.Stderr, "polaris: tailing %s\n", logPath)

	tailArgs := []string{"-n", fmt.Sprintf("%d", *lines)}
	if *follow {
		tailArgs = append(tailArgs, "-f")
	}
	tailArgs = append(tailArgs, logPath)
	cmd := exec.Command("tail", tailArgs...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			// Ctrl-C on tail -f returns non-zero; propagate the code.
			return exitErr.ExitCode()
		}
		fmt.Fprintf(os.Stderr, "polaris: tail failed: %v\n", err)
		return 1
	}
	return 0
}

// findLogFile locates a file by basename under workingDir, preferring
// the direct path and falling back to a depth-bounded WalkDir. Hidden
// dirs (.git, .venv, etc.) are skipped to keep the walk cheap. If
// multiple files share the basename, the most-recently-modified is
// returned.
func findLogFile(workingDir, basename string) (string, error) {
	direct := filepath.Join(workingDir, basename)
	if _, err := os.Stat(direct); err == nil {
		return direct, nil
	}

	var matches []string
	walkErr := filepath.WalkDir(workingDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // skip unreadable entries
		}
		if d.IsDir() {
			name := d.Name()
			if path != workingDir && (strings.HasPrefix(name, ".") ||
				name == "node_modules" || name == "__pycache__") {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Name() == basename {
			matches = append(matches, path)
		}
		return nil
	})
	if walkErr != nil && !errors.Is(walkErr, fs.ErrNotExist) {
		return "", walkErr
	}
	if len(matches) == 0 {
		return "", errors.New("file not found")
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	var best string
	var bestTime time.Time
	for _, p := range matches {
		info, err := os.Stat(p)
		if err != nil {
			continue
		}
		if info.ModTime().After(bestTime) {
			bestTime = info.ModTime()
			best = p
		}
	}
	if best == "" {
		return "", errors.New("multiple matches found but none readable")
	}
	return best, nil
}
