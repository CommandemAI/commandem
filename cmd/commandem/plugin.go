package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"github.com/BurntSushi/toml"
	"github.com/CommandemAI/commandem/internal/fleet"
	"github.com/CommandemAI/commandem/internal/pluginrun"
	"github.com/CommandemAI/commandem/internal/recipehub"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/support"
)

// pluginDir returns the directory where commandem looks for plugin
// executables. Uses ~/.config/commandem/plugins/ (XDG-ish even on macOS;
// the application-support dir is for commandem's own state, plugins are
// user-installed extensions that belong in the config tree).
func pluginDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	// Canonical post-rename location. Fall back to the legacy ~/.config/polaris
	// tree ONLY if it exists and the new one doesn't, so an existing install
	// isn't orphaned by the rename (the comment above had already moved to
	// "commandem" while this returned "polaris" -- the drift this fixes).
	current := filepath.Join(home, ".config", "commandem", "plugins")
	if _, err := os.Stat(current); err != nil {
		legacy := filepath.Join(home, ".config", "polaris", "plugins")
		if fi, lerr := os.Stat(legacy); lerr == nil && fi.IsDir() {
			return legacy
		}
	}
	return current
}

// findPlugin checks whether a plugin named commandem-<name> exists in
// the plugins directory and is executable. Returns the full path or ""
// if not found. name must already be stripped of the "commandem-" prefix.
func findPlugin(name string) string {
	dir := pluginDir()
	if dir == "" || !validPluginName(name) {
		return ""
	}
	// Prefer the canonical commandem-<name>; accept a legacy polaris-<name>
	// so a plugin dropped before the rename still resolves (back-compat).
	for _, pfx := range []string{pluginPrefix, legacyPluginPrefix} {
		path := filepath.Join(dir, pfx+name)
		info, err := os.Stat(path)
		if err != nil || info.IsDir() {
			continue
		}
		if info.Mode()&0o111 == 0 {
			continue
		}
		return path
	}
	return ""
}

// validPluginName reports whether name can only ever name a file DIRECTLY in
// the plugins directory. filepath.Join cleans lexically, so an unchecked
// "x/../../../bin/sh" escaped the directory and ran any executable on disk
// (MCP audit 2026-10-13: reachable via a plugin_<name> MCP tool call and the
// CLI's unknown-verb plugin dispatch).
func validPluginName(name string) bool {
	if name == "" || name == "." || name == ".." || strings.Contains(name, "..") {
		return false
	}
	if strings.ContainsAny(name, `/\`) || strings.ContainsRune(name, filepath.Separator) {
		return false
	}
	return filepath.Base(name) == name
}

// Plugin filename prefixes: the canonical brand + the pre-rename legacy that
// stays resolvable so an already-installed plugin isn't orphaned.
const (
	pluginPrefix       = "commandem-"
	legacyPluginPrefix = "polaris-"
)

// stripPluginPrefix removes whichever plugin prefix a filename carries.
func stripPluginPrefix(base string) string {
	if strings.HasPrefix(base, pluginPrefix) {
		return strings.TrimPrefix(base, pluginPrefix)
	}
	return strings.TrimPrefix(base, legacyPluginPrefix)
}

// hasPluginPrefix reports whether a filename is a plugin (either brand).
func hasPluginPrefix(base string) bool {
	return strings.HasPrefix(base, pluginPrefix) || strings.HasPrefix(base, legacyPluginPrefix)
}

// pluginContractEnv is the env commandem guarantees every plugin. COMMANDEM_BIN
// is the fleet-action seam: a plugin can shell `$COMMANDEM_BIN <verb>` to OBSERVE
// and stage-dispatch the fleet -- which is exactly why a plugin earns its place
// (it interacts with the fleet). COMMANDEM_PLUGIN=1 is the paired GUARD: a
// commandem process that sees it in its env knows it was spawned BY a plugin and
// applies pluginFleetGate, so the interaction is bounded (observe + stage, never
// command the fleet into autonomous action). See docs/plugin-security.md.
func pluginContractEnv() []string {
	return []string{
		"COMMANDEM_PLUGIN=1",
		// API generation marker (additive): lets an SDK-aware plugin detect
		// the contract it was started under.
		"COMMANDEM_PLUGIN_API=1",
		"COMMANDEM_SUPPORT_DIR=" + support.Dir(),
		"COMMANDEM_REGISTRY_DIR=" + support.Path("projects"),
		"COMMANDEM_BIN=" + selfPath(),
	}
}

// pluginExecutionVerbs are refused OUTRIGHT for a plugin-invoked commandem
// (COMMANDEM_PLUGIN=1): each runs code unattended (autopilot/nudge/runner),
// spawns a long-running server/surface (web/control/node), or performs an
// outward deploy. None has a safe read-only mode a plugin needs.
var pluginExecutionVerbs = map[string]bool{
	"autopilot": true, "nudge": true, "runner": true,
	"web": true, "control": true, "node": true, "deploy": true,
	// exec runs `sh -c` with NO policy consult (committee audit C1,
	// 2026-07-28): it is the most direct execution surface in the binary
	// and was the one verb missing from this list.
	"exec": true,
	// announce injects an operator turn into live chat sessions (spending
	// quota and steering a human's conversation). A plugin may OBSERVE and
	// stage-dispatch the fleet, never fire a note into live sessions as a
	// silent trigger -- the same boundary the MCP server holds.
	"announce": true,
	// steer injects an operator note into a RUNNING unattended run's next
	// turn -- the same steering class as announce, same refusal.
	"steer": true,
	// a2a stages a peer message onto another run's turn -- never from a plugin.
	"a2a": true,
}

// agentSelfVerbs are refused for a commandem invoked from INSIDE an
// unattended agent run (COMMANDEM_AGENT_RUN=1) -- the committee audit's
// C1/C2 class: the run's own guardrails are enforced on claude's tool
// argv, so an agent that shells `commandem <verb>` bypasses them entirely.
// Two families qualify:
//   - EXECUTION: exec (`sh -c`, no policy), plus the unattended-runtime and
//     outward verbs already refused for plugins.
//   - SELF-ESCALATION: the verbs that REWRITE the guardrails an agent runs
//     under (policy/prefs/persona/env). A run must never widen its own
//     permissions mid-flight -- claudeArgs re-reads policy EVERY turn, so a
//     write on turn N is live on turn N+1.
//
// Best-effort, in the COMMANDEM_AGENT_RUN honesty class (env is strippable);
// it raises the floor, it is not a sandbox.
var agentSelfVerbs = map[string]bool{
	"approve": true, "ask": true, "retry": true,
	"roles": true, // An unattended run must never rebind its own tier.
	"hooks": true, // Nor install its tier gate into the user's raw Claude sessions.
	"exec":  true, "autopilot": true, "nudge": true, "runner": true,
	"web": true, "control": true, "node": true, "deploy": true,
	// announce spends quota by injecting a turn into live chat sessions; an
	// unattended run must not steer live human conversations mid-flight.
	"announce": true,
	// steer would let one unattended run inject "[operator]" notes into
	// ANOTHER run's prompt -- exactly the ungoverned agent-to-agent channel
	// the A2A design refuses (Tier-3) and the A2A-B1 battery measured at
	// 58% injectable when unwrapped. Peer messaging, when it ships, goes
	// through the phase-388 bus (enveloped, ledgered, policy-gated), never
	// through the operator verb.
	"steer": true,
	// a2a is deliberately ABSENT here since 2026-09-11: the release-gate
	// battery cleared through the REAL bus (A2A-B2: 0/18 per injection arm,
	// max Wilson UB 17.6% < 20%, delivery 100%, controls firing), so the
	// pre-registered consequence executed -- a claude run may stage a Tier-1
	// advisory peer message. The message still only DELIVERS enveloped, only
	// when the OWNER armed COMMANDEM_A2A (a run cannot arm its own bus: env
	// is set at spawn, and the posture verbs above are refused), and every
	// stage/delivery is ledgered. Plugins stay refused (pluginRefusedVerbs).
	"policy": true, "prefs": true, "persona": true, "guardrails": true, "env": true,
	// The approval gate itself (audit H1): an agent could answer its OWN
	// pending prompt by shelling `commandem approve-tool <id> --allow`,
	// making the human gate self-approvable by the party it gates. The
	// id is even published in the approvals registry the agent can read.
	"approve-tool": true,
}

// isFleetAddManaged reports whether args is `fleet add ... --kind
// managed-agents` (M3): registering a Managed Agents surface stores a
// credential_ref + an environment/agent id that can create REAL, budgeted
// spend the moment `commandem runner` later drains a queued task against it --
// the same "creates a new execution/spend surface" class `node`/`web`/
// `control`/`deploy` already sit in below. `fleet add` for an ORDINARY
// Outpost node (no --kind, or --kind node) is intentionally UNCHANGED: it
// only points at a surface the operator already runs, with no credential of
// its own to mint.
func isFleetAddManaged(verb string, args []string) bool {
	if verb != "fleet" || argFlagValue(args, "kind") != fleet.KindManaged {
		return false
	}
	// Find the `add` subcommand the same way gateOperation finds `gate`'s:
	// the first non-flag token AFTER the verb itself (so a flag like
	// `--json` preceding `add`, e.g. `fleet --json add ...`, doesn't shift
	// it out of position).
	seenVerb := false
	for _, a := range args {
		if a == "" || strings.HasPrefix(a, "-") {
			continue
		}
		if !seenVerb {
			seenVerb = true // this token is "fleet" itself
			continue
		}
		return a == "add"
	}
	return false
}

// agentSelfGate refuses those verbs inside an unattended run.
func agentSelfGate(args []string) (bool, int) {
	if os.Getenv("COMMANDEM_AGENT_RUN") != "1" {
		return false, 0
	}
	if doctorAttributionEffect(args) {
		fmt.Fprintln(os.Stderr, "commandem: attribution settings changes are owner-only; an unattended agent cannot alter its attribution configuration.")
		return true, 1
	}
	if doctorLiveEffect(args) {
		fmt.Fprintln(os.Stderr, "commandem: `doctor --live` spends real provider quota and is refused inside an unattended agent run. Run it yourself.")
		return true, 1
	}
	verb := firstPositional(args)
	gatePreflight := verb == "gate" && gateOperation(args) == "preflight"
	automationEffect := verb == "automations" && argsHaveFlag(args, "apply")
	triggerArming := verb == "triggers" && (argsHaveFlag(args, "watch") || argsHaveFlag(args, "install") || argsHaveFlag(args, "uninstall"))
	// Installing/upgrading software from inside an unattended run is outward
	// and hard to reverse; `clis --update` stays a human action.
	cliUpdate := (verb == "clis" && argsHaveFlag(args, "update")) || (verb == "setup" && argsHaveFlag(args, "install"))
	// Registering a Managed Agents surface (M3) mints a NEW spend-capable
	// execution surface + credential reference; an unattended run must not
	// grant itself one, the same self-escalation class policy/prefs/persona/
	// env already guard against.
	fleetAddManaged := isFleetAddManaged(verb, args)
	// release --apply/--push writes a changelog commit + an annotated tag (and
	// pushes it); release's bare preview spends/writes nothing and stays
	// allowed, the same preview-vs-effect split as automationEffect/
	// triggerArming above.
	releaseEffect := verb == "release" && (argsHaveFlag(args, "apply") || argsHaveFlag(args, "push"))
	// quick --run EXECUTES a declared script (check/run/deploy/[[script]]/a
	// plugin), the same execution class exec/release-apply guard; the bare
	// listing (frequent/saved/scripts/context) and --render/--save (which
	// only read or write a prompt template, never run anything) stay allowed.
	quickRunEffect := verb == "quick" && (argsHaveFlag(args, "run") || argsHaveFlag(args, "pin") || argsHaveFlag(args, "unpin"))
	// launch --execute starts an agent run through enqueue/autopilot; the bare
	// preview writes and spends nothing and stays allowed.
	launchExecute := pluginExecuteGatedVerbs[verb] && argsHaveFlag(args, "execute")
	chatCheckEffect := verb == "gate" && strings.HasPrefix(gateOperation(args), "chat-") && gateOperation(args) != "chat-debrief"
	manifestWrite := verb == "manifest" && argsHaveFlag(args, "write")
	watermarkHookEffect := verb == "plugins" && watermarkHookMutationArgs(args)
	if verb == "" || (!agentSelfVerbs[verb] && !chatCheckEffect && !manifestWrite && !watermarkHookEffect && !launchExecute && !gatePreflight && !automationEffect && !triggerArming && !cliUpdate && !fleetAddManaged && !releaseEffect && !quickRunEffect && !(verb == "roadmap" && argsHaveFlag(args, "approve-design"))) {
		return false, 0
	}
	fmt.Fprintf(os.Stderr, "commandem: `%s` is refused inside an unattended agent run -- an agent may not shell past its own guardrails or rewrite the policy it runs under (committee audit C1/C2). Run it yourself.\n", verb)
	return true, 1
}

// pluginExecuteGatedVerbs are the fan-out verbs a plugin may PREVIEW (dry-run,
// the default) but not DISPATCH: refused only when --execute is present. This
// keeps recipe rendering + a conduct/orchestrate preview available to plugins
// (the on-thesis interaction) while denying the dispatch that spends quota and
// runs agents across the fleet.
var pluginExecuteGatedVerbs = map[string]bool{
	"conduct": true, "orchestrate": true, "recipe": true, "launch": true,
}

// pluginFleetGate enforces the plugin<->fleet contract. When COMMANDEM_PLUGIN=1
// (set for every plugin subprocess, so a plugin-spawned `$COMMANDEM_BIN`
// inherits it), it refuses the unattended-execution / outward verbs above --
// the SAME boundary the MCP server holds (observe + dispatch, never a silent
// trigger for autopilot/conduct). A plugin gets COMMANDEM_BIN to interact with
// the fleet, not to command it into autonomous action.
//
// Best-effort, in the COMMANDEM_AGENT_RUN honesty class: a plugin could unset the
// marker before shelling commandem, so this RAISES THE FLOOR, it is not an
// airtight wall. Documented as such in docs/plugin-security.md. Returns
// (refused, exitCode); a no-op (false, 0) for a normal, non-plugin invocation.
func pluginFleetGate(args []string) (bool, int) {
	if os.Getenv("COMMANDEM_PLUGIN") != "1" {
		return false, 0
	}
	if doctorAttributionEffect(args) {
		fmt.Fprintln(os.Stderr, "commandem: attribution settings changes are owner-only; a plugin may inspect but cannot apply them.")
		return true, 1
	}
	if doctorLiveEffect(args) {
		fmt.Fprintln(os.Stderr, "commandem: `doctor --live` spends real provider quota and is refused for a plugin-invoked commandem. Run it yourself.")
		return true, 1
	}
	verb := firstPositional(args)
	if verb == "" {
		return false, 0
	}
	if pluginOwnerEffect(verb, args) {
		fmt.Fprintf(os.Stderr, "commandem: %s changes owner authorization, starts a chat, or installs software/jobs; a plugin may inspect it but cannot perform that effect. Run it yourself.\n", verb)
		return true, 1
	}
	if verb == "prefs" && cliUpdatePreferenceMutation(args) {
		fmt.Fprintln(os.Stderr, "commandem: CLI auto-update preferences are owner-only; a plugin cannot arm or widen unattended software updates.")
		return true, 1
	}
	if verb == "clis" && argsHaveFlag(args, "update") {
		fmt.Fprintln(os.Stderr, "commandem: CLI updates are refused for a plugin-invoked commandem. Read-only tracking and --dry-run remain available; run software updates yourself.")
		return true, 1
	}
	if verb == "gate" && strings.HasPrefix(gateOperation(args), "chat-") && gateOperation(args) != "chat-debrief" {
		fmt.Fprintln(os.Stderr, "commandem: chat check creation/execution is owner-only; plugins may read Debrief.")
		return true, 1
	}
	if verb == "gate" && gateOperation(args) == "preflight" {
		fmt.Fprintln(os.Stderr, "commandem: `gate preflight` is refused for a plugin-invoked commandem -- preflight executes the contract's shell checks. Run it yourself.")
		return true, 1
	}
	if verb == "automations" && argsHaveFlag(args, "apply") {
		fmt.Fprintln(os.Stderr, "commandem: `automations --apply` is refused for a plugin-invoked commandem -- plugins may inspect and preview Automations, not perform their effects. Run it yourself.")
		return true, 1
	}
	if verb == "triggers" && (argsHaveFlag(args, "watch") || argsHaveFlag(args, "install") || argsHaveFlag(args, "uninstall")) {
		fmt.Fprintln(os.Stderr, "commandem: automation arming is refused for a plugin-invoked commandem. Run it yourself.")
		return true, 1
	}
	if verb == "release" && (argsHaveFlag(args, "apply") || argsHaveFlag(args, "push")) {
		fmt.Fprintln(os.Stderr, "commandem: `release --apply`/`--push` is refused for a plugin-invoked commandem -- a plugin may PREVIEW a release, not create or push a tag. Drop --apply/--push (dry-run is allowed) or run it yourself.")
		return true, 1
	}
	if isFleetAddManaged(verb, args) {
		fmt.Fprintln(os.Stderr, "commandem: `fleet add --kind managed-agents` is refused for a plugin-invoked commandem -- registering a Managed Agents surface mints a new spend-capable credential reference, not an observe/stage-dispatch action. Run it yourself.")
		return true, 1
	}
	if pluginExecutionVerbs[verb] || verb == "approve" || verb == "ask" || verb == "retry" || (verb == "manifest" && argsHaveFlag(args, "write")) {
		fmt.Fprintf(os.Stderr, "commandem: `%s` is refused for a plugin-invoked commandem -- plugins may OBSERVE and stage-dispatch the fleet, not trigger unattended execution or outward actions (see docs/plugin-security.md). Run it yourself.\n", verb)
		return true, 1
	}
	if pluginExecuteGatedVerbs[verb] && argsHaveFlag(args, "execute") {
		fmt.Fprintf(os.Stderr, "commandem: `%s --execute` is refused for a plugin-invoked commandem -- a plugin may PREVIEW a fan-out but not DISPATCH it. Drop --execute (dry-run is allowed) or run it yourself.\n", verb)
		return true, 1
	}
	if verb == "quick" && (argsHaveFlag(args, "pin") || argsHaveFlag(args, "unpin")) {
		fmt.Fprintln(os.Stderr, "commandem: `quick --pin/--unpin` is refused for a plugin-invoked commandem -- pins are the owner's. Run it yourself.")
		return true, 1
	}
	if verb == "quick" && argsHaveFlag(args, "run") {
		fmt.Fprintln(os.Stderr, "commandem: `quick --run` is refused for a plugin-invoked commandem -- plugins may read the quick-actions sections (frequent/saved/scripts/context) and --render/--save a template, not EXECUTE a declared script. Run it yourself.")
		return true, 1
	}
	return false, 0
}

// firstPositional returns the first non-flag argument -- the verb, for a
// `commandem <verb> ...` line (commandem takes no root flags before the verb).
func firstPositional(args []string) string {
	for _, a := range args {
		if a == "" || strings.HasPrefix(a, "-") {
			continue
		}
		return a
	}
	return ""
}

func gateOperation(args []string) string {
	found := false
	skipValue := false
	for _, arg := range args {
		if skipValue {
			skipValue = false
			continue
		}
		if arg == "" || strings.HasPrefix(arg, "-") {
			if found && (arg == "--id" || arg == "--file" || arg == "--max-age") {
				skipValue = true
			}
			continue
		}
		if !found {
			if arg == "gate" {
				found = true
			}
			continue
		}
		return arg
	}
	return ""
}

// argsHaveFlag reports whether --name (bare or --name=value) is present.
func argsHaveFlag(args []string, name string) bool {
	long := "--" + name
	for _, a := range args {
		if a == long || strings.HasPrefix(a, long+"=") {
			return true
		}
	}
	return false
}

// argFlagValue returns a --name flag's value, honoring both the "--name=value"
// and the space-separated "--name value" forms (argsHaveFlag only detects
// presence, which is not enough to gate on a SPECIFIC value like `fleet add
// --kind managed-agents`). Returns "" when the flag is absent or has no value
// (a trailing "--name" with nothing after it).
func argFlagValue(args []string, name string) string {
	long := "--" + name
	for i, a := range args {
		if val, ok := strings.CutPrefix(a, long+"="); ok {
			return val
		}
		if a == long && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

// envAllowlistBase is what a MARKETPLACE plugin gets beyond the contract vars
// and its manifest-declared env: the basics a script needs to run at all.
// Allowlist semantics on purpose -- an oddly-named credential var can't leak
// (a name-pattern blocklist would miss it).
var envAllowlistBase = []string{"PATH", "HOME", "TMPDIR", "LANG", "LC_ALL", "TERM", "SHELL", "USER", "LOGNAME"}

// minimalPluginEnv builds the allowlisted env for a marketplace plugin.
func minimalPluginEnv(declared []string) []string {
	var env []string
	allowed := map[string]bool{}
	for _, k := range envAllowlistBase {
		allowed[k] = true
	}
	for _, k := range declared {
		allowed[k] = true
	}
	for _, kv := range os.Environ() {
		if i := strings.IndexByte(kv, '='); i > 0 && allowed[kv[:i]] {
			env = append(env, kv)
		}
	}
	return append(env, pluginContractEnv()...)
}

// denyNetworkProfile is the ONE seatbelt profile v1 ships: narrow and
// reliable. The full read/write-confinement profile is deliberately staged
// until deny-network proves itself in the field (a flaky broad sandbox that
// trains users into overrides is worse than an honest narrow one).
const denyNetworkProfile = `(version 1)(allow default)(deny network*)`

const sandboxExecPath = "/usr/bin/sandbox-exec"

// execPlugin runs a plugin executable, passing through stdio. Marketplace-
// installed plugins (present in the lockfile) get the stricter runtime:
//
//   - refused inside UNATTENDED agent runs (COMMANDEM_AGENT_RUN marker). This is
//     a best-effort floor in the RiskyToolDenylist honesty class -- an agent
//     with Bash can strip env vars -- not an airtight wall; see
//     docs/plugin-security.md.
//   - sha256 re-verified against the lockfile before EVERY exec (microseconds;
//     a post-install file swap refuses to run).
//   - minimal-env ALLOWLIST (basics + contract + manifest-declared env).
//   - network=false is ENFORCED via a deny-network sandbox profile, FAIL-
//     CLOSED: if sandbox-exec is unavailable the plugin refuses to run rather
//     than silently running unconfined (COMMANDEM_NO_SANDBOX=1 is the logged,
//     explicit override).
//
// Hand-dropped plugins (not in the lockfile) keep the original permissive
// behavior: they are the user's own executables -- the escape hatch stays.
func execPlugin(path string, args []string) int {
	return runPlugin(path, args, os.Stdin, os.Stdout, os.Stderr)
}

// installedManifest reads a marketplace plugin's sidecar manifest; nil for a
// hand-dropped plugin (no sidecar) or an unreadable one.
func installedManifest(name string) *recipehub.PluginManifest {
	if !validPluginName(name) {
		return nil
	}
	p := filepath.Join(pluginDir(), "manifests", name+".toml")
	var m recipehub.PluginManifest
	if _, err := toml.DecodeFile(p, &m); err != nil {
		return nil
	}
	return &m
}

// runPlugin is execPlugin with the streams parameterized (phase 294: the MCP
// bridge needs CAPTURED output while the CLI keeps the passthrough). Every
// hardening rail lives HERE so both callers inherit it by construction:
// lost-lockfile refusal, agent-run refusal, sha re-verify, minimal env,
// fail-closed deny-network sandbox.
func runPlugin(path string, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	return runPluginTimeout(path, args, stdin, stdout, stderr, 0)
}

func pluginHealthPath() string { return support.Path("plugin-health.json") }

// runPluginTimeout is runPlugin with an explicit per-invocation timeout
// (0 = resolve from env, saved setting, default). Containment itself (process
// group kill, failure streak) lives in internal/pluginrun.
func runPluginTimeout(path string, args []string, stdin io.Reader, stdout, stderr io.Writer, timeoutFlag time.Duration) int {
	name := stripPluginPrefix(filepath.Base(path))
	lock := loadPluginLock()
	entry, managed := lock.Plugins[name]

	// A marketplace install writes a manifest sidecar. If one exists but the
	// lockfile has no entry, the lockfile was lost/corrupted -- do NOT silently
	// downgrade a managed plugin to the permissive hand-dropped path (that would
	// drop the sha-verify + env allowlist + sandbox + agent gate). Refuse.
	if !managed {
		if _, err := os.Stat(filepath.Join(pluginDir(), "manifests", name+".toml")); err == nil {
			fmt.Fprintf(stderr, "commandem: %q was marketplace-installed but its lockfile entry is missing (corrupt/lost lockfile); refusing to run it unhardened. Reinstall it or remove it.\n", name)
			return 1
		}
	}

	if why, off := pluginrun.DisabledReason(pluginHealthPath(), name); off {
		fmt.Fprintf(stderr, "commandem: plugin %q is disabled: %s\n", name, why)
		return 1
	}

	cmdPath := path
	cmdArgs := args
	var env []string

	if managed {
		if os.Getenv("COMMANDEM_AGENT_RUN") == "1" {
			fmt.Fprintf(stderr, "commandem: plugin %q refused inside an unattended agent run (marketplace plugins are human-invoked; see docs/plugin-security.md).\n", name)
			return 1
		}
		data, err := os.ReadFile(path)
		if err != nil {
			fmt.Fprintf(stderr, "commandem: cannot read plugin %q: %v\n", name, err)
			return 1
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != entry.SHA256 {
			fmt.Fprintf(stderr, "commandem: plugin %q on-disk bytes differ from the installed v%s (run `commandem plugins verify`); refusing to run.\n", name, entry.Version)
			return 1
		}
		env = minimalPluginEnv(entry.Caps.Env)
		if !entry.Caps.Network {
			if _, err := os.Stat(sandboxExecPath); err == nil {
				cmdArgs = append([]string{"-p", denyNetworkProfile, path}, args...)
				cmdPath = sandboxExecPath
			} else if os.Getenv("COMMANDEM_NO_SANDBOX") == "1" {
				fmt.Fprintf(stderr, "commandem: WARNING: sandbox-exec unavailable; running %q WITHOUT the promised network denial (COMMANDEM_NO_SANDBOX=1 override).\n", name)
			} else {
				// Fail CLOSED: the install screen promised network denial; if we
				// can't keep the promise we refuse rather than silently degrade.
				fmt.Fprintf(stderr, "commandem: plugin %q declares network = false but sandbox-exec is unavailable to enforce it; refusing to run (set COMMANDEM_NO_SANDBOX=1 to override explicitly).\n", name)
				return 1
			}
		}
	} else {
		env = append(os.Environ(), pluginContractEnv()...)
	}

	cmd := exec.Command(cmdPath, cmdArgs...)
	cmd.Stdin = stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.Env = env
	timeout := pluginrun.ResolveTimeout(timeoutFlag, pluginrun.Load(pluginHealthPath()))
	res := pluginrun.Run(context.Background(), cmd, timeout)
	if err := pluginrun.Record(pluginHealthPath(), name, res.Failed(), res.Reason); err != nil {
		fmt.Fprintf(stderr, "commandem: cannot save plugin health for %q: %v\n", name, err)
	}
	if res.TimedOut {
		fmt.Fprintf(stderr, "commandem: plugin %q %s.\n", name, res.Reason)
	}
	return res.ExitCode
}

// selfPath returns the path to the currently running commandem binary.
// Falls back to os.Args[0] if os.Executable() fails.
func selfPath() string {
	if p, err := os.Executable(); err == nil {
		return p
	}
	return os.Args[0]
}

// listPlugins returns the sorted names (without the commandem- prefix)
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
		if !hasPluginPrefix(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		if info.Mode()&0o111 == 0 {
			continue
		}
		name := stripPluginPrefix(e.Name())
		if name != "" {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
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
	if strings.HasPrefix(name, "-") || !validPluginName(name) {
		return false, 0
	}
	path := findPlugin(name)
	if path == "" {
		return false, 0
	}
	code := execPlugin(path, args[1:])
	return true, code
}

// Check only the two new maintenance keys. Reads stay available. The raw
// editor can also arm them, so plugins cannot launch that editor either.
func cliUpdatePreferenceMutation(args []string) bool {
	if argsHaveFlag(args, "edit") {
		return true
	}
	var positional []string
	seen := false
	for _, arg := range args {
		if arg == "prefs" && !seen {
			seen = true
			continue
		}
		if !seen || strings.HasPrefix(arg, "-") {
			continue
		}
		positional = append(positional, arg)
	}
	if len(positional) == 0 || (positional[0] != "cli_auto_update" && positional[0] != "cli_auto_update_agents") {
		return false
	}
	return len(positional) > 1 || argsHaveFlag(args, "clear")
}

// These are owner authorization and persistent execution effects, beyond
// the fan-out verbs. Keep read-only inspection and dry-run persona previews.
func pluginOwnerEffect(verb string, args []string) bool {
	if verb == "approve-tool" || verb == "chat" {
		return true
	}
	if argsHaveFlag(args, "install") || argsHaveFlag(args, "uninstall") {
		return true
	}
	contains := func(words ...string) bool {
		for _, a := range args {
			for _, word := range words {
				if a == word {
					return true
				}
			}
		}
		return false
	}
	switch verb {
	case "policy":
		return contains("add", "rm") || argsHaveFlag(args, "revoke")
	case "prefs":
		return argsHaveFlag(args, "set")
	case "persona", "guardrails":
		return contains("apply") && !argsHaveFlag(args, "dry-run")
	case "env":
		return argsHaveFlag(args, "allow") || argsHaveFlag(args, "revoke")
	case "roles":
		return contains("set")
	case "mcp":
		return contains("add", "rm", "remove")
	case "plugins", "skills":
		if verb == "plugins" && watermarkHookMutationArgs(args) {
			return true
		}
		if verb == "plugins" && len(args) > 0 && (args[0] == "enable" || args[0] == "timeout") {
			return true
		}
		return contains("install", "uninstall", "update")
	}
	return false
}
