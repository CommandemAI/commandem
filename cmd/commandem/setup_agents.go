package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/CommandemAI/commandem/internal/acpagent"
	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agentinstall"
	"github.com/CommandemAI/commandem/internal/agentsignin"
	"github.com/CommandemAI/commandem/internal/agentspec"
	"github.com/CommandemAI/commandem/internal/clitracking"
	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/spf13/cobra"
)

// setupAgentsSchema is the `setup agents --json` envelope version.
const setupAgentsSchema = 1

type setupAgentRow struct {
	ID               string `json:"id"`
	Label            string `json:"label"`
	Support          string `json:"support"`
	SupportNote      string `json:"support_note"`
	DocsURL          string `json:"docs_url"`
	Method           string `json:"install_method"`
	Installed        bool   `json:"installed"`
	Binary           string `json:"binary,omitempty"`
	OnPath           bool   `json:"on_path"`
	Version          string `json:"version,omitempty"`
	VersionState     string `json:"version_state"`
	AccountState     string `json:"account_state"`
	AccountDetail    string `json:"account_detail,omitempty"`
	ExpectedLocation string `json:"expected_location,omitempty"`
	InstallSource    string `json:"install_source,omitempty"`
	SignInCommand    string `json:"sign_in_command,omitempty"`
	// Prerequisite names a tool this agent's install needs and the machine
	// lacks ("npm"), so a client can say so before any install is tried.
	// Additive: empty (omitted) when nothing is missing or the agent is
	// already installed.
	Prerequisite string `json:"prerequisite,omitempty"`
	// ScriptReviewed is true when a script installer carries a reviewed hash,
	// so a client may drive it; false routes stay a link handoff. Additive.
	ScriptReviewed bool `json:"script_reviewed,omitempty"`
}

type setupAgentInstallResult struct {
	Agent         string         `json:"agent"`
	Method        string         `json:"method"`
	Source        string         `json:"source"`
	Version       string         `json:"version,omitempty"`
	SHA256        string         `json:"sha256,omitempty"`
	SizeBytes     int64          `json:"size_bytes,omitempty"`
	Command       []string       `json:"command,omitempty"`
	Rollback      []string       `json:"rollback,omitempty"`
	Publisher     string         `json:"publisher_note,omitempty"`
	Result        string         `json:"result"`
	FailureDetail string         `json:"failure_detail,omitempty"`
	Binary        string         `json:"binary,omitempty"`
	PathNote      string         `json:"path_note,omitempty"`
	ReceiptRef    string         `json:"receipt,omitempty"`
	SignIn        string         `json:"sign_in_command,omitempty"`
	Smoke         *setupAgentRow `json:"smoke_check,omitempty"`
}

type setupAgentsReport struct {
	SchemaVersion int                      `json:"schema_version"`
	Agents        []setupAgentRow          `json:"agents"`
	Install       *setupAgentInstallResult `json:"install,omitempty"`
}

// setupAgentsEnv names the test/mirror seams. They change only WHERE bytes are
// fetched from, and the chosen source is always printed before anything runs.
const (
	setupAgentsRegistryEnv  = "COMMANDEM_AGENT_INSTALL_REGISTRY_URL"  // full URL of the "latest" document
	setupAgentsScriptEnvFmt = "COMMANDEM_AGENT_INSTALL_SCRIPT_URL_%s" // per agent id, upper-case
)

func setupAgentsCallerAllowed() bool { return cliUpdateCallerAllowed() }

func cmdSetupAgents(cmd *cobra.Command, only string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	install, _ := cmd.Flags().GetBool("install")
	yes, _ := cmd.Flags().GetBool("yes")
	pinned, _ := cmd.Flags().GetString("sha256")
	plan, _ := cmd.Flags().GetBool("plan")
	if only != "" {
		if _, ok := agentinstall.Lookup(only); !ok {
			fmt.Fprintf(os.Stderr, "commandem: unknown agent %q; known: %s\n", only, strings.Join(setupAgentIDs(), ", "))
			return 2
		}
	}
	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	if !install {
		if yes || pinned != "" || plan {
			fmt.Fprintln(os.Stderr, "commandem: --yes, --sha256 and --plan apply only with --install.")
			return 2
		}
		report := setupAgentsReport{SchemaVersion: setupAgentsSchema, Agents: collectSetupAgentRows(ctx, only)}
		if jsonOut {
			return emitJSON(report)
		}
		fmt.Print(setupAgentsText(report.Agents))
		return 0
	}
	// Everything below installs an executable: refuse before any lookup,
	// network or write.
	if !setupAgentsCallerAllowed() {
		fmt.Fprintln(os.Stderr, "commandem: installing agent software is refused inside an unattended agent run or a plugin-invoked commandem. Run it yourself.")
		return 1
	}
	if only == "" {
		fmt.Fprintln(os.Stderr, "commandem: --install needs --agent <id>; it installs exactly one agent per call.")
		return 2
	}
	if plan && (yes || pinned != "") {
		fmt.Fprintln(os.Stderr, "commandem: --plan only previews; it cannot be combined with --yes or --sha256.")
		return 2
	}
	if jsonOut && !yes && !plan {
		fmt.Fprintln(os.Stderr, "commandem: --json with --install needs --yes: there is no prompt to confirm in machine mode, so nothing was installed.")
		return 2
	}
	return runSetupAgentInstall(ctx, only, jsonOut, yes, plan, strings.ToLower(strings.TrimSpace(pinned)))
}

func setupAgentIDs() []string {
	var ids []string
	for _, e := range agentinstall.Catalog() {
		ids = append(ids, e.ID)
	}
	return ids
}

func collectSetupAgentRows(ctx context.Context, only string) []setupAgentRow {
	var rows []setupAgentRow
	for _, e := range agentinstall.Catalog() {
		if only != "" && e.ID != only {
			continue
		}
		rows = append(rows, setupAgentRowFor(ctx, e, ""))
	}
	return rows
}

// resolveSetupAgentBinary finds an installed binary without running it. A
// tracked CLI uses the same resolver clis does; others fall back to PATH and
// then the catalog's expected home-relative location (an installer that was
// told not to edit shell profiles leaves exactly that situation).
func resolveSetupAgentBinary(e agentinstall.Entry, extra string) (path string, onPath bool) {
	if _, err := exec.LookPath(e.Binary); err == nil {
		onPath = true
	}
	if extra != "" && executableFile(extra) {
		return extra, onPath
	}
	if _, ok := agentspec.LookupACPPreset(e.ID); ok {
		return (acpagent.Profile{Command: e.Binary}).Path(), onPath
	}
	if target, ok := clitracking.Lookup(e.ID); ok {
		return resolveCLITrackingBinary(target), onPath
	}
	if p, err := exec.LookPath(e.Binary); err == nil {
		return p, true
	}
	if e.ExpectedHomeBinary != "" {
		if home, err := os.UserHomeDir(); err == nil {
			if p := filepath.Join(home, e.ExpectedHomeBinary); executableFile(p) {
				return p, false
			}
		}
	}
	return "", onPath
}

func executableFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular() && st.Mode().Perm()&0111 != 0
}

func setupAgentRowFor(ctx context.Context, e agentinstall.Entry, knownBinary string) setupAgentRow {
	row := setupAgentRow{ID: e.ID, Label: e.Label, Support: string(e.Support), SupportNote: e.SupportNote, DocsURL: e.DocsURL,
		Method: string(e.Method), VersionState: "not_applicable", AccountState: "not_applicable"}
	switch e.Method {
	case agentinstall.MethodNPM:
		row.InstallSource = "npm package " + e.NPMPackage
	case agentinstall.MethodScript:
		row.InstallSource = e.ScriptURL
		row.ScriptReviewed = e.ScriptReviewed()
		if e.ExpectedHomeBinary != "" {
			row.ExpectedLocation = "~/" + e.ExpectedHomeBinary
		}
	case agentinstall.MethodManual:
		row.InstallSource = e.ManualHint
	}
	if claim, ok := agentsignin.For(e.ID); ok && (claim.SignIn == agentsignin.Supported || claim.SignIn == agentsignin.Degraded) {
		row.SignInCommand = "commandem model --agent " + e.ID + " --sign-in"
	}
	bin, onPath := resolveSetupAgentBinary(e, knownBinary)
	row.Binary, row.OnPath, row.Installed = bin, onPath, bin != ""
	if !row.Installed {
		row.VersionState, row.AccountState = "missing", "not_applicable"
		if e.Method == agentinstall.MethodNPM {
			if _, _, err := agentinstall.OwningNPM(exec.LookPath); err != nil {
				row.Prerequisite = "npm"
			}
		}
		return row
	}
	if _, ok := clitracking.Lookup(e.ID); ok {
		probe := probeCLIInstalledVersion(ctx, e.ID, bin, nil)
		row.Version, row.VersionState = probe.Version, probe.State
		if probe.Reason != "" {
			row.VersionState = probe.State + ":" + probe.Reason
		}
	} else {
		row.VersionState = "not_probed"
	}
	row.AccountState, row.AccountDetail = setupAgentAccount(ctx, e.ID)
	return row
}

// setupAgentAccount reuses the free, existing account evidence. Unknown stays
// unknown; nothing here signs in, sends a prompt or reads a credential value.
func setupAgentAccount(ctx context.Context, id string) (string, string) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	switch id {
	case "claude", "codex":
		report, err := collectSetupAgentInventory(ctx, id)
		if err != nil || !setupAgentReportCurrent(report) {
			return "unknown", "profile status unavailable"
		}
		state := "unknown"
		for _, item := range report.Items {
			if item.Kind != "agent" || item.Vendor != id {
				continue
			}
			state = item.State
			if item.State != "ok" && item.State != "not_used" {
				break
			}
		}
		return state, "native account status (commandem model --agent " + id + " --check-account)"
	case "gemini":
		s := agentaccount.GeminiStatus("")
		if s.Configured != nil && *s.Configured {
			return "configured", "local account settings only; sign-in itself is unverified"
		}
		return "unknown", "no local sign-in configuration found"
	case "muse":
		s, err := museAccountStatus(ctx)
		switch {
		case err != nil:
			return "unknown", "experimental: usage probe unavailable"
		case s.LoggedIn != nil && *s.LoggedIn:
			return "signed_in", "experimental: `muse usage` answered; body discarded"
		case s.LoggedIn != nil:
			return "signed_out", "experimental: `muse usage` reports not logged in; run commandem model --agent muse --sign-in"
		}
		return "unknown", "experimental: usage probe was inconclusive"
	case "grok":
		s := agentaccount.GrokStatus("")
		if s.LoggedIn != nil && *s.LoggedIn {
			return "credential_cache_present", "experimental: credential file exists; content never read"
		}
		return "unknown", "experimental: no credential cache found or status unavailable"
	}
	return setupAgentAccountFallback(id)
}

// setupAgentAccountFallback is the honest answer for an agent with no free
// status signal. The ACP preview agents have a sign-in but no status command,
// so the state is "unverified" (never "signed_in"): the UI says the sign-in is
// not verified and offers the sign-in button instead.
func setupAgentAccountFallback(id string) (string, string) {
	if c, ok := agentsignin.For(id); ok && c.SignIn == agentsignin.Supported && c.AccountCheck == agentsignin.Unavailable {
		return "unverified", "sign-in not verified: " + c.AccountCheckDetail
	}
	return "unknown", "no free account status for this agent"
}

func setupAgentsText(rows []setupAgentRow) string {
	var b strings.Builder
	for _, r := range rows {
		state := "missing"
		if r.Installed {
			state = "installed"
			if r.Version != "" {
				state += " " + r.Version
			}
			if !r.OnPath {
				state += " (not on PATH)"
			}
		}
		fmt.Fprintf(&b, "%-12s %-12s %s\n", r.ID, r.Support, state)
		fmt.Fprintf(&b, "  %s\n", r.SupportNote)
		if r.Installed {
			fmt.Fprintf(&b, "  account: %s\n", r.AccountState)
		} else {
			fmt.Fprintf(&b, "  install: %s  (commandem setup agents --agent %s --install)\n", r.InstallSource, r.ID)
		}
	}
	return b.String()
}

func setupAgentsConfirm(yes bool, prompt string) bool {
	if yes {
		return true
	}
	fmt.Fprint(os.Stderr, prompt+" [y/N] ")
	return confirmYes()
}

func runSetupAgentInstall(ctx context.Context, id string, jsonOut, yes, plan bool, pinnedSHA string) int {
	e, _ := agentinstall.Lookup(id)
	// Human narration goes to stderr in machine mode so stdout stays one object.
	say := func(format string, a ...any) {
		if jsonOut {
			fmt.Fprintf(os.Stderr, format+"\n", a...)
		} else {
			fmt.Printf(format+"\n", a...)
		}
	}
	if existing, _ := resolveSetupAgentBinary(e, ""); existing != "" {
		if _, ok := agentspec.LookupACPPreset(id); ok {
			if jsonOut {
				row := setupAgentRowFor(ctx, e, existing)
				return emitJSON(setupAgentsReport{SchemaVersion: setupAgentsSchema, Agents: []setupAgentRow{row}})
			}
			say("%s is already installed at %s.", e.Label, existing)
			return 0
		}
		fmt.Fprintf(os.Stderr, "commandem: %s is already installed at %s. Update it with `commandem clis --update %s`.\n", e.Label, existing, e.ID)
		return 2
	}
	if pinnedSHA != "" && e.Method != agentinstall.MethodScript {
		fmt.Fprintln(os.Stderr, "commandem: --sha256 applies only to script installers.")
		return 2
	}
	var res *setupAgentInstallResult
	var code int
	switch e.Method {
	case agentinstall.MethodNPM:
		res, code = installAgentViaNPM(ctx, e, yes, plan, say)
	case agentinstall.MethodScript:
		res, code = installAgentViaScript(ctx, e, yes, plan, pinnedSHA, say)
	default:
		fmt.Fprintf(os.Stderr, "commandem: Commandem has no vetted automated installer for %s. Vendor route: %s\n  Docs: %s\n", e.Label, e.ManualHint, e.DocsURL)
		return 2
	}
	if res == nil {
		return code
	}
	report := setupAgentsReport{SchemaVersion: setupAgentsSchema, Install: res}
	report.Agents = []setupAgentRow{}
	if res.Result == "installed" {
		row := setupAgentRowFor(ctx, e, res.Binary)
		res.Smoke = &row
		report.Agents = []setupAgentRow{row}
		if row.SignInCommand != "" {
			res.SignIn = row.SignInCommand
		}
	}
	if jsonOut {
		if c := emitJSON(report); c != 0 {
			return c
		}
		return code
	}
	if res.Result == "installed" {
		fmt.Printf("Installed %s (%s).\n", e.Label, res.Method)
		if res.PathNote != "" {
			fmt.Println(res.PathNote)
		}
		fmt.Printf("Receipt: %s\n", res.ReceiptRef)
		if len(res.Rollback) > 0 {
			fmt.Printf("Undo: %s\n", formatCLICommand(res.Rollback))
		}
		smoke := res.Smoke
		fmt.Printf("Smoke check (free): version %s [%s]; account %s\n", smoke.Version, smoke.VersionState, smoke.AccountState)
		if res.SignIn != "" {
			fmt.Printf("Next, sign in: %s\n", res.SignIn)
		} else {
			fmt.Printf("Sign in with the vendor's own flow; Commandem has no sign-in for %s. Docs: %s\n", e.Label, e.DocsURL)
		}
		fmt.Printf("Support: %s. %s\n", e.Support, e.SupportNote)
	}
	return code
}

func setupAgentsReceipt(r agentinstall.Receipt) (string, error) {
	r.SchemaVersion = 1
	r.Time = time.Now().UTC().Format(time.RFC3339)
	data, err := json.Marshal(r)
	if err != nil {
		return "", err
	}
	path := agentinstall.ReceiptPath(support.Dir())
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return "", err
	}
	return path, store.AppendLine(path, data, 0600)
}

func pathContainsDir(dir string) bool {
	for _, p := range filepath.SplitList(os.Getenv("PATH")) {
		if filepath.Clean(p) == filepath.Clean(dir) {
			return true
		}
	}
	return false
}

func installAgentViaNPM(ctx context.Context, e agentinstall.Entry, yes, plan bool, say func(string, ...any)) (*setupAgentInstallResult, int) {
	npm, _, err := agentinstall.OwningNPM(exec.LookPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v. Install Node.js/npm first, or follow the vendor docs: %s\n", err, e.DocsURL)
		return nil, 1
	}
	prefix, err := userAgentNPMInstallPrefix()
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: cannot use ~/.local as the install destination. Check that it is an accessible directory in your home folder.")
		return nil, 1
	}
	registry := agentinstall.RegistryURL(e.NPMPackage)
	override := strings.TrimSpace(os.Getenv(setupAgentsRegistryEnv))
	if override != "" {
		registry = override
	}
	// The one read-only network request: the registry's current version.
	rel, err := agentinstall.FetchRelease(ctx, registry, override != "")
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: could not read the current %s version from %s (%v). Nothing was installed.\n", e.NPMPackage, registry, err)
		return nil, 1
	}
	argv := agentinstall.NPMInstallArgv(npm, prefix, e.NPMPackage, rel.Version)
	rollback := agentinstall.NPMUninstallArgv(npm, prefix, e.NPMPackage)
	note := agentinstall.PublisherNote(e.NPMPublisher, rel.Publisher)
	say("Install %s", e.Label)
	say("  Source:    npm package %s, version %s (registry: %s)", e.NPMPackage, rel.Version, rel.SourceURL)
	say("  Publisher: %s", note)
	say("  Command:   %s", formatCLICommand(argv))
	say("  Prefix:    %s (in your home folder). No shell profile is edited.", prefix)
	say("  Docs:      %s", e.DocsURL)
	res := &setupAgentInstallResult{Agent: e.ID, Method: "npm", Source: rel.SourceURL, Version: rel.Version, Command: argv, Rollback: rollback, Publisher: note, Result: "cancelled"}
	if plan {
		res.Result = "planned"
		return res, 0
	}
	if !setupAgentsConfirm(yes, "Run this command?") {
		fmt.Fprintln(os.Stderr, "Cancelled. Nothing was installed.")
		return res, 1
	}
	if run := runSetupNPMProcess(ctx, e.ID, argv); run.Reason != "" {
		reason := run.Reason
		res.Result = "failed"
		res.FailureDetail = run.Diagnostic
		if res.FailureDetail != "" {
			fmt.Fprintf(os.Stderr, "commandem: npm reported: %s\n", res.FailureDetail)
		}
		fmt.Fprintf(os.Stderr, "commandem: install did not complete (%s). Check %s for a partial install.\n", reason, filepath.Join(prefix, "bin"))
		_, _ = setupAgentsReceipt(agentinstall.Receipt{Agent: e.ID, Method: "npm", Source: rel.SourceURL, Version: rel.Version, Command: argv, Rollback: rollback, Result: "failed:" + reason})
		return res, 1
	}
	return finishInstall(e, res, filepath.Join(prefix, "bin", e.Binary), "npm", rel.SourceURL, "")
}

func finishInstall(e agentinstall.Entry, res *setupAgentInstallResult, expectedBinary, method, source, sha string) (*setupAgentInstallResult, int) {
	if !executableFile(expectedBinary) {
		res.Result = "failed"
		fmt.Fprintf(os.Stderr, "commandem: the installer finished but %s is not an executable file. Check the installer output above.\n", expectedBinary)
		_, _ = setupAgentsReceipt(agentinstall.Receipt{Agent: e.ID, Method: method, Source: source, Version: res.Version, SHA256: sha, Command: res.Command, Rollback: res.Rollback, Result: "failed:binary_missing"})
		return res, 1
	}
	res.Binary, res.Result = expectedBinary, "installed"
	dir := filepath.Dir(expectedBinary)
	if !pathContainsDir(dir) {
		res.PathNote = fmt.Sprintf("Note: %s is not on your PATH. Commandem resolves this binary itself and edits no shell profile; to run `%s` in a terminal, add it to PATH yourself.", dir, e.Binary)
	}
	path, err := setupAgentsReceipt(agentinstall.Receipt{Agent: e.ID, Method: method, Source: source, Version: res.Version, SHA256: sha, Command: res.Command, Rollback: res.Rollback, Binary: expectedBinary, Result: "installed"})
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: installed, but the receipt could not be written: %v\n", err)
		return res, 1
	}
	res.ReceiptRef = path
	return res, 0
}

// setupScriptProfileNote is the disclosure for a vendor script that edits the
// shell profile. The file comes from $SHELL; an unknown shell is not guessed.
func setupScriptProfileNote(e agentinstall.Entry) string {
	where := ""
	if file := agentinstall.ShellProfile(os.Getenv("SHELL")); strings.HasPrefix(file, "~") {
		where = " (" + file + ")"
	}
	return "The vendor script edits your shell profile" + where + " to add the install folder to PATH, and may remove old agy or antigravity aliases."
}

func installAgentViaScript(ctx context.Context, e agentinstall.Entry, yes, plan bool, pinnedSHA string, say func(string, ...any)) (*setupAgentInstallResult, int) {
	address := e.ScriptURL
	override := strings.TrimSpace(os.Getenv(fmt.Sprintf(setupAgentsScriptEnvFmt, strings.ToUpper(e.ID))))
	if override != "" {
		address = override
	}
	say("Install %s", e.Label)
	say("  Source:  %s (vendor install script)", address)
	say("  Step 1:  download it to a private temp directory and show its size and sha256 (nothing runs)")
	say("  Step 2:  after you confirm, run it with /bin/sh; environment: %s", strings.Join(e.ScriptEnv, " "))
	say("  Docs:    %s", e.DocsURL)
	if e.EditsShellProfile {
		say("  Profile: %s", setupScriptProfileNote(e))
	}
	res := &setupAgentInstallResult{Agent: e.ID, Method: "script", Source: address, Result: "cancelled"}
	// A plan carries the destination and profile disclosure before anything is
	// downloaded, so a refused plan (a changed vendor script) still says it.
	if plan && e.ExpectedHomeBinary != "" {
		if e.EditsShellProfile {
			res.PathNote = "Installs to ~/" + e.ExpectedHomeBinary + ". " + setupScriptProfileNote(e)
		} else {
			res.PathNote = "Installs to ~/" + e.ExpectedHomeBinary + "; no shell profile is edited."
		}
	}
	home, _ := os.UserHomeDir()
	expected := ""
	if home != "" && e.ExpectedHomeBinary != "" {
		expected = filepath.Join(home, e.ExpectedHomeBinary)
	}
	// The destination is proven user-writable before anything is downloaded
	// or run, so the script never reaches a step that wants sudo.
	if expected != "" {
		if err := agentinstall.CheckWritableDestination(filepath.Dir(expected)); err != nil {
			res.Result = "refused"
			res.FailureDetail = "Cannot install without elevated rights: " + err.Error() + ". Nothing was run. Use the official installer: " + e.DocsURL
			fmt.Fprintf(os.Stderr, "commandem: %s\n", res.FailureDetail)
			return res, 1
		}
	}
	// A reviewed hash in the catalog is the pin; a caller's pin must agree.
	if e.ScriptSHA256 != "" {
		if pinnedSHA != "" && pinnedSHA != e.ScriptSHA256 {
			res.Result = "refused"
			res.FailureDetail = "The installer pin does not match the reviewed one. Nothing was run. Use the official installer: " + e.DocsURL
			fmt.Fprintf(os.Stderr, "commandem: %s\n", res.FailureDetail)
			return res, 1
		}
		pinnedSHA = e.ScriptSHA256
	}
	// A plan is the owner's explicit request to inspect, so it downloads
	// without a second prompt; it still never runs the file.
	if !plan && !setupAgentsConfirm(yes, "Download the installer to inspect it?") {
		fmt.Fprintln(os.Stderr, "Cancelled. Nothing was downloaded or installed.")
		return res, 1
	}
	s, err := agentinstall.DownloadScript(ctx, address, override != "")
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: could not download %s (%v). Nothing was installed.\n", address, err)
		return nil, 1
	}
	defer os.RemoveAll(s.Dir)
	res.SHA256, res.SizeBytes = s.SHA256, s.Size
	say("  Downloaded: %d bytes, sha256 %s", s.Size, s.SHA256)
	say("  File:       %s (inspect it before confirming)", s.Path)
	if pinnedSHA != "" && pinnedSHA != s.SHA256 {
		res.Result = "refused"
		res.FailureDetail = fmt.Sprintf("sha256 mismatch: expected %s, downloaded %s. Nothing was run.", pinnedSHA, s.SHA256)
		if e.ScriptSHA256 != "" {
			res.FailureDetail += " The vendor installer changed since it was reviewed; use the official installer: " + e.DocsURL
		}
		fmt.Fprintf(os.Stderr, "commandem: %s\n", res.FailureDetail)
		return res, 1
	}
	if plan {
		res.Result = "planned"
		res.Command = []string{"/bin/sh", "<downloaded " + address + ">"}
		return res, 0
	}
	res.Command = []string{"/bin/sh", s.Path}
	if !setupAgentsConfirm(yes, "Run the downloaded installer?") {
		fmt.Fprintln(os.Stderr, "Cancelled. The installer was not run.")
		return res, 1
	}
	shims, err := agentinstall.NoSudoShims(s.Dir)
	if err != nil {
		res.Result = "refused"
		res.FailureDetail = "Could not prepare the no-sudo guard. Nothing was run."
		fmt.Fprintf(os.Stderr, "commandem: %s\n", res.FailureDetail)
		return res, 1
	}
	runCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(runCtx, "/bin/sh", s.Path)
	cmd.Env = append([]string{"HOME=" + home, "PATH=" + shims + string(os.PathListSeparator) + os.Getenv("PATH"), "TERM=" + os.Getenv("TERM")}, e.ScriptEnv...)
	// No stdin and no controlling terminal: a password prompt cannot appear.
	cmd.Stdin = nil
	detachFromTerminal(cmd)
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	if err := cmd.Run(); err != nil {
		res.Result = "failed"
		var ee *exec.ExitError
		reason := "installer_error"
		if errors.As(err, &ee) {
			reason = fmt.Sprintf("exit_%d", ee.ExitCode())
		}
		res.FailureDetail = fmt.Sprintf("The installer failed (%s). Use the official installer: %s", reason, e.DocsURL)
		fmt.Fprintf(os.Stderr, "commandem: the installer failed (%s).\n", reason)
		_, _ = setupAgentsReceipt(agentinstall.Receipt{Agent: e.ID, Method: "script", Source: address, SHA256: s.SHA256, Command: res.Command, Result: "failed:" + reason})
		return res, 1
	}
	res.Rollback = []string{"rm", expected}
	res.Command = []string{"/bin/sh", "<downloaded " + address + ">"}
	return finishInstall(e, res, expected, "script", address, s.SHA256)
}

// userAgentNPMInstallPrefix is independent of the npm executable's location.
func userAgentNPMInstallPrefix() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) {
		return "", errors.New("no absolute home directory")
	}
	prefix := filepath.Join(home, ".local")
	info, err := os.Lstat(prefix)
	if errors.Is(err, os.ErrNotExist) {
		return prefix, nil
	}
	if err != nil || !info.IsDir() {
		return "", errors.New("invalid per-user npm prefix")
	}
	return prefix, nil
}

// Terminal control sequences: CSI (ESC [ ... final), OSC (ESC ] ... BEL or ST)
// and two-byte ESC sequences. Any other user's home path is private too.
var (
	setupNPMEscapeSeq = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b[@-Z\\-_]`)
	setupNPMHomePath  = regexp.MustCompile(`(?:/Users|/home)/[^/\s:'"]+`)
)

func scrubSetupNPMError(raw string) string {
	raw = setupNPMEscapeSeq.ReplaceAllString(raw, "")
	clean, _ := secrets.Redact(raw)
	clean = setupNPMHomePath.ReplaceAllString(clean, "~")
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		clean = strings.ReplaceAll(clean, home, "~")
	}
	clean = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, clean)
	runes := []rune(strings.Join(strings.Fields(clean), " "))
	if len(runes) > 400 {
		runes = runes[:400]
	}
	return string(runes)
}
