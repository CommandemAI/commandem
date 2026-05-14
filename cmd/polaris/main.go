// Polaris CLI entry point.
//
// Subcommands so far:
//
//	polaris status [--json]   Cross-project status, currently sourced from
//	                          beacon (`beacon status --json`). Future sources
//	                          (git, gh, claude session state) will fold in
//	                          additively without changing the surface.
//
//	polaris open <pattern>    First dispatch verb. Resolves <pattern> against
//	                          beacon's project list and opens the project in
//	                          claude (default), VS Code (--code), or Terminal
//	                          (--terminal).
//
// Sources and dispatch actions are intentionally pluggable but not
// over-abstracted yet. The status-source registry lands when there is a
// second source to register; the action registry lands when polaris ships
// a second non-trivial dispatch verb beyond `open`.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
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

	attention, active, quiet := bucket(projects)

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

func bucket(projects []Project) (attention, active, quiet []Project) {
	for _, p := range projects {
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
