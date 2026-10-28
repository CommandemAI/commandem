// Package launchd manages the user-scope service that keeps
// `commandem daemon` (and the runner / notify / slack / claude-check / links
// jobs) running across logout. It replaces the manual "write a unit + load it"
// steps with a single `commandem <verb> --install`.
//
// The package name is historical: on macOS it drives a launchd LaunchAgent
// plist (~/Library/LaunchAgents + launchctl); on Linux it drives a systemd
// USER unit (~/.config/systemd/user + systemctl --user). The OS-agnostic
// surface -- the job labels, the parameterized `agentSpec`, and the public
// Install/Uninstall/Status/*PlistPath wrappers -- lives here; the OS-specific
// service writing/loading + path resolution live in launchd_darwin.go and
// launchd_linux.go behind the installSpec / uninstallFor / statusForLabel /
// servicePathFor / logPathFor / migrateLegacyLabel seam.
//
// Scope: user-only; commandem is a personal command center and there's no
// reason for a system-wide daemon.
package launchd

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// defaultLabelPrefix is the reverse-DNS namespace (scarcrux.com) for every
// commandem service job. It is the single source the six job labels derive
// from, overridable via COMMANDEM_LABEL_PREFIX so a fork/contributor isn't
// pinned to one brand. Changing it orphans any jobs already installed under
// the old prefix -- bootout + reinstall to migrate (or set the env var to
// keep an existing namespace).
const defaultLabelPrefix = "com.scarcrux.commandem"

// legacyLabelPrefix is the pre-rename (Polaris) namespace. On install we retire
// any job still registered under it for the SAME job id (see migrateLegacyLabel),
// so renaming the prefix doesn't leave a duplicate agent running under the old
// brand. No-op under a custom COMMANDEM_LABEL_PREFIX.
const legacyLabelPrefix = "com.scarcrux.polaris"

// LabelPrefix returns the active reverse-DNS prefix for service job ids:
// COMMANDEM_LABEL_PREFIX if set, else defaultLabelPrefix.
func LabelPrefix() string {
	if p := strings.TrimSpace(os.Getenv("COMMANDEM_LABEL_PREFIX")); p != "" {
		return p
	}
	return defaultLabelPrefix
}

// The six service job identifiers, each derived from LabelPrefix() so the
// namespace lives in exactly one place. Distinct labels (+ unit + log)
// per job so installing/uninstalling one never touches another. Computed
// once at package init (the env doesn't change within a CLI process).
var (
	// Label is the daemon job. (Matches the Bundle ID convention even
	// though commandem isn't a bundled app; launchctl doesn't care.)
	Label = LabelPrefix() + ".daemon"
	// RunnerLabel is the phase-15b agent runner.
	RunnerLabel = LabelPrefix() + ".runner"
	// NotifyLabel is the standalone notification watcher.
	NotifyLabel = LabelPrefix() + ".notify"
	// SlackLabel is the Slack webhook poster.
	SlackLabel = LabelPrefix() + ".slack"
	// ClaudeCheckLabel is the periodic claude-CLI version watcher.
	ClaudeCheckLabel = LabelPrefix() + ".claude-check"
	// CLIsLabel is the daily health checkup across every CLI commandem drives.
	CLIsLabel = LabelPrefix() + ".clis"
	// LinksLabel is the periodic link-check routine.
	LinksLabel = LabelPrefix() + ".links"
	// AutomationsLabel is the user-armed trigger and schedule watcher.
	AutomationsLabel = LabelPrefix() + ".automations"
	// VulnsLabel is the periodic dependency-vulnerability scan routine.
	VulnsLabel = LabelPrefix() + ".vulns"
	// RoadmapPollLabel is the periodic roadmap<->GitHub-Issue sync poll (the
	// background trigger behind the field-level merge + conflict cards).
	RoadmapPollLabel = LabelPrefix() + ".roadmap-poll"
	// AnnounceReleaseDeferredLabel is the periodic check that releases
	// `announce --when <agent>-available` notes once their target agent's
	// usage frees back up.
	AnnounceReleaseDeferredLabel = LabelPrefix() + ".announce-release-deferred"
)

// agentSpec parameterizes one service job. The daemon and the runner
// differ only in label, the program args after the binary, and
// KeepAlive: the daemon is a supervised long-lived loop (respawn on
// exit); the runner is RunAtLoad-only (KeepAlive=false) so a
// deliberate `commandem kill` is NOT silently undone by a respawn
// within the session.
type agentSpec struct {
	Label     string
	Args      []string // program args after the binary path
	LogBase   string   // log filename under the OS log dir
	KeepAlive bool
	// StartInterval > 0 makes this a periodic one-shot timer (the service
	// re-spawns it every N seconds), instead of a supervised loop. Used
	// by the claude-version watcher; 0 = the existing RunAtLoad behavior.
	StartInterval int
	// ThrottleInterval is the minimum seconds between respawns of a
	// KeepAlive job. Without it, a job that exits fatally at startup (e.g.
	// a corrupt state file the process can't get past) busy-loops as fast
	// as the service manager can fork it, pegging a core and flooding the
	// log. Set on every KeepAlive=true job as a backstop; 0 omits the key
	// (launchd's default 10s applies). Ignored for one-shot
	// (StartInterval) jobs.
	ThrottleInterval int
}

func daemonSpec() agentSpec {
	return agentSpec{Label: Label, Args: []string{"daemon"},
		LogBase: "commandem-daemon.log", KeepAlive: true, ThrottleInterval: 30}
}

// runnerSpec is the installed runner job. It passes --from-launchd so
// the runner HONORS a prior stop sentinel instead of clearing it (a
// non-interactive start is not the explicit per-invocation intent a
// manual `commandem runner` is). extra carries the user's chosen
// --interval/--budget-runs/--auto-execute.
func runnerSpec(extra []string) agentSpec {
	return agentSpec{Label: RunnerLabel,
		Args:    append([]string{"runner", "--from-launchd"}, extra...),
		LogBase: "commandem-runner.log", KeepAlive: false}
}

// notifySpec is the installed notification watcher job. extra carries
// the user's chosen --interval. KeepAlive=true so it restarts if it
// crashes (same as the daemon: it's a long-lived loop, unlike the runner
// which is one-shot-per-login).
func notifySpec(extra []string) agentSpec {
	return agentSpec{Label: NotifyLabel,
		Args:    append([]string{"notify"}, extra...),
		LogBase: "commandem-notify.log", KeepAlive: true, ThrottleInterval: 30}
}

func automationsSpec(extra []string) agentSpec {
	return agentSpec{Label: AutomationsLabel,
		Args:    append([]string{"triggers", "--watch"}, extra...),
		LogBase: "commandem-automations.log", KeepAlive: true, ThrottleInterval: 30}
}

// slackSpec is the installed Slack webhook job. extra carries the
// user's --webhook-file (a 0600 path, never the secret URL itself: the
// plist is 0644), --watch, --interval. KeepAlive=true so
// it restarts if it crashes (same as notify: it's a long-lived loop).
func slackSpec(extra []string) agentSpec {
	return agentSpec{Label: SlackLabel,
		Args:    append([]string{"slack"}, extra...),
		LogBase: "commandem-slack.log", KeepAlive: true, ThrottleInterval: 30}
}

// claudeCheckSpec is the periodic claude-version watcher: a one-shot
// `commandem claude-check --notify` re-run every intervalSeconds
// (RunAtLoad fires it once at login too). KeepAlive is false because it
// exits each run; StartInterval drives the cadence.
func claudeCheckSpec(intervalSeconds int) agentSpec {
	if intervalSeconds <= 0 {
		intervalSeconds = 3600
	}
	return agentSpec{Label: ClaudeCheckLabel,
		Args:          []string{"claude-check", "--notify"},
		LogBase:       "commandem-claude-check.log",
		KeepAlive:     false,
		StartInterval: intervalSeconds}
}

// ClaudeCheckPlistPath returns the watcher's service-unit location.
func ClaudeCheckPlistPath() (string, error) { return servicePathFor(ClaudeCheckLabel) }

// ClaudeCheckInstall installs the periodic version watcher at the given
// interval (seconds).
func ClaudeCheckInstall(binPath string, intervalSeconds int) error {
	return installSpec(claudeCheckSpec(intervalSeconds), binPath)
}

// ClaudeCheckUninstall stops + removes the watcher.
func ClaudeCheckUninstall() error { return uninstallFor(ClaudeCheckLabel) }

// clisSpec is the DAILY health checkup across every CLI commandem drives
// (claude/codex/gemini/gh). Same one-shot shape as claudeCheckSpec -- it
// exits each run, so StartInterval drives the cadence -- but it covers the
// whole dependency set instead of one package, because three CLIs drifted
// in one day (2026-09-06) and each was found by hand.
func clisSpec(intervalSeconds int) agentSpec {
	if intervalSeconds <= 0 {
		intervalSeconds = 86400
	}
	return agentSpec{Label: CLIsLabel,
		Args:          []string{"clis", "--notify"},
		LogBase:       "commandem-clis.log",
		KeepAlive:     false,
		StartInterval: intervalSeconds}
}

// CLIsPlistPath returns the checkup's service-unit location.
func CLIsPlistPath() (string, error) { return servicePathFor(CLIsLabel) }

// CLIsInstall installs the daily CLI health checkup.
func CLIsInstall(binPath string, intervalSeconds int) error {
	return installSpec(clisSpec(intervalSeconds), binPath)
}

// CLIsUninstall stops + removes the checkup.
func CLIsUninstall() error { return uninstallFor(CLIsLabel) }

// linksSpec is the periodic link-check routine: a one-shot `commandem links`
// re-run every intervalSeconds (RunAtLoad fires it once at install too).
// One-shot (KeepAlive=false); StartInterval drives cadence.
func linksSpec(intervalSeconds int, extra []string) agentSpec {
	if intervalSeconds <= 0 {
		intervalSeconds = 86400 // daily
	}
	return agentSpec{Label: LinksLabel,
		Args:          append([]string{"links"}, extra...),
		LogBase:       "commandem-links.log",
		KeepAlive:     false,
		StartInterval: intervalSeconds}
}

// LinksPlistPath returns the link-check service-unit location.
func LinksPlistPath() (string, error) { return servicePathFor(LinksLabel) }

// LinksInstall installs the periodic link-check routine at the given
// interval (seconds). extra carries the user's flags (e.g. a pattern).
func LinksInstall(binPath string, intervalSeconds int, extra []string) error {
	return installSpec(linksSpec(intervalSeconds, extra), binPath)
}

// LinksUninstall stops + removes the link-check routine.
func LinksUninstall() error { return uninstallFor(LinksLabel) }

// vulnsSpec is the periodic dependency-vulnerability scan routine: a
// one-shot `commandem vulns` re-run every intervalSeconds (RunAtLoad fires it
// once at install too). Vulnerability databases change daily, not
// per-commit, so this defaults to 24h -- the same cadence and one-shot shape
// as linksSpec, which this mirrors (mission follow-up to 630: the scan +
// attention-on-critical/high landed on-demand; this is wiring it to the
// existing schedule infra, not new infra). One-shot (KeepAlive=false);
// StartInterval drives cadence.
func vulnsSpec(intervalSeconds int, extra []string) agentSpec {
	if intervalSeconds <= 0 {
		intervalSeconds = 86400 // daily
	}
	return agentSpec{Label: VulnsLabel,
		Args:          append([]string{"vulns"}, extra...),
		LogBase:       "commandem-vulns.log",
		KeepAlive:     false,
		StartInterval: intervalSeconds}
}

// VulnsPlistPath returns the vulnerability-scan service-unit location.
func VulnsPlistPath() (string, error) { return servicePathFor(VulnsLabel) }

// VulnsInstall installs the periodic dependency-scan routine at the given
// interval (seconds). extra carries the user's flags (e.g. a pattern).
func VulnsInstall(binPath string, intervalSeconds int, extra []string) error {
	return installSpec(vulnsSpec(intervalSeconds, extra), binPath)
}

// VulnsUninstall stops + removes the dependency-scan routine.
func VulnsUninstall() error { return uninstallFor(VulnsLabel) }

// DefaultRoadmapPollInterval is the scheduled roadmap-poll cadence when the
// user names none. 45 minutes is the midpoint of the design memo's conservative
// 30-60m range: responsive enough to catch a "both sides changed" divergence
// the same work session, yet well within GitHub's shared 5,000/hr token budget
// at any realistic binding count (the rate-limit guard still refuses a cadence
// that would overrun it -- see roadmapsyncstate.Verdict).
const DefaultRoadmapPollInterval = 45 * 60 // seconds

// roadmapPollSpec is the periodic roadmap-sync poll: a one-shot
// `commandem roadmap --poll` re-run every intervalSeconds (RunAtLoad fires it
// once at install too). One-shot (KeepAlive=false), like linksSpec/vulnsSpec;
// StartInterval drives cadence. extra carries any user flags.
func roadmapPollSpec(intervalSeconds int, extra []string) agentSpec {
	if intervalSeconds <= 0 {
		intervalSeconds = DefaultRoadmapPollInterval
	}
	return agentSpec{Label: RoadmapPollLabel,
		Args:          append([]string{"roadmap", "--poll"}, extra...),
		LogBase:       "commandem-roadmap-poll.log",
		KeepAlive:     false,
		StartInterval: intervalSeconds}
}

// RoadmapPollPlistPath returns the roadmap-poll service-unit location.
func RoadmapPollPlistPath() (string, error) { return servicePathFor(RoadmapPollLabel) }

// RoadmapPollInstall installs the periodic roadmap-sync poll at the given
// interval (seconds). extra carries the user's flags.
func RoadmapPollInstall(binPath string, intervalSeconds int, extra []string) error {
	return installSpec(roadmapPollSpec(intervalSeconds, extra), binPath)
}

// RoadmapPollUninstall stops + removes the roadmap-sync poll routine.
func RoadmapPollUninstall() error { return uninstallFor(RoadmapPollLabel) }

// SlackPlistPath returns the Slack service-unit location.
func SlackPlistPath() (string, error) { return servicePathFor(SlackLabel) }

// SlackInstall installs the Slack webhook agent. extraArgs carry the
// user's flags (e.g. --webhook-file, --watch, --interval).
func SlackInstall(binPath string, extraArgs []string) error {
	return installSpec(slackSpec(extraArgs), binPath)
}

// SlackUninstall stops + removes the Slack agent.
func SlackUninstall() error { return uninstallFor(SlackLabel) }

// NotifyPlistPath returns the notify service-unit location.
func NotifyPlistPath() (string, error) { return servicePathFor(NotifyLabel) }

// NotifyInstall installs the notification watcher agent. extraArgs
// carry the user's flags (e.g. --interval 60s).
func NotifyInstall(binPath string, extraArgs []string) error {
	return installSpec(notifySpec(extraArgs), binPath)
}

// NotifyUninstall stops + removes the notify agent.
func NotifyUninstall() error { return uninstallFor(NotifyLabel) }

// AutomationsPlistPath returns the trigger/schedule watcher's service-unit location.
func AutomationsPlistPath() (string, error) { return servicePathFor(AutomationsLabel) }

// AutomationsInstall explicitly arms the watcher across login. Its effects
// remain the trigger engine's closed set; this service adds persistence, not authority.
func AutomationsInstall(binPath string, extraArgs []string) error {
	return installSpec(automationsSpec(extraArgs), binPath)
}

func AutomationsUninstall() error { return uninstallFor(AutomationsLabel) }

func AutomationsStatus() (loaded bool, pid int, err error) { return statusForLabel(AutomationsLabel) }

// PlistPath returns the daemon service-unit location.
func PlistPath() (string, error) { return servicePathFor(Label) }

// RunnerPlistPath returns the runner service-unit location.
func RunnerPlistPath() (string, error) { return servicePathFor(RunnerLabel) }

// Install installs the daemon agent (public API unchanged).
func Install(binPath string) error { return installSpec(daemonSpec(), binPath) }

// RunnerInstall installs the phase-15b runner agent. extraArgs are
// the user's runner flags (e.g. --interval, --budget-runs,
// --auto-execute); the installed job always runs with --from-launchd
// so it honors the stop sentinel rather than clearing it.
func RunnerInstall(binPath string, extraArgs []string) error {
	return installSpec(runnerSpec(extraArgs), binPath)
}

// Uninstall stops the daemon and removes its unit (public API unchanged).
func Uninstall() error { return uninstallFor(Label) }

// RunnerUninstall stops + removes the runner agent.
func RunnerUninstall() error { return uninstallFor(RunnerLabel) }

// Status reports whether the daemon job is loaded and (if so) its PID.
func Status() (loaded bool, pid int, err error) { return statusForLabel(Label) }

// migrateLegacyLabel retires the pre-rename (com.scarcrux.polaris.*) job for
// the SAME job id before its commandem-prefixed replacement is installed, so
// the Polaris->Commandem rename never leaves a duplicate agent running under
// the old brand. No-op under a custom COMMANDEM_LABEL_PREFIX (the new label
// won't carry the default prefix) or when no legacy job exists.
func migrateLegacyLabel(newLabel string) {
	if !strings.HasPrefix(newLabel, defaultLabelPrefix) {
		return
	}
	legacy := legacyLabelPrefix + strings.TrimPrefix(newLabel, defaultLabelPrefix)
	if legacy != newLabel {
		_ = uninstallFor(legacy) // idempotent: unload + rm the old unit
	}
}

// announceReleaseDeferredSpec is the periodic deferred-release check: a
// one-shot `commandem announce release-deferred` re-run every
// intervalSeconds (RunAtLoad fires it once at install too). One-shot
// (KeepAlive=false), like linksSpec/vulnsSpec; StartInterval drives
// cadence. 5 minutes is deliberately short relative to those: a deferred
// note's whole point is "deliver the moment the allowance frees," and
// usage can free up at an unpredictable moment (an early/promotional
// reset), not only at the provider's advertised reset time.
func announceReleaseDeferredSpec(intervalSeconds int) agentSpec {
	if intervalSeconds <= 0 {
		intervalSeconds = 5 * 60
	}
	return agentSpec{Label: AnnounceReleaseDeferredLabel,
		Args:          []string{"announce", "release-deferred"},
		LogBase:       "commandem-announce-release-deferred.log",
		KeepAlive:     false,
		StartInterval: intervalSeconds}
}

// AnnounceReleaseDeferredPlistPath returns the deferred-release check's
// service-unit location.
func AnnounceReleaseDeferredPlistPath() (string, error) {
	return servicePathFor(AnnounceReleaseDeferredLabel)
}

// AnnounceReleaseDeferredInstall installs the periodic deferred-release
// check at the given interval (seconds).
func AnnounceReleaseDeferredInstall(binPath string, intervalSeconds int) error {
	return installSpec(announceReleaseDeferredSpec(intervalSeconds), binPath)
}

// AnnounceReleaseDeferredUninstall stops + removes the deferred-release check.
func AnnounceReleaseDeferredUninstall() error { return uninstallFor(AnnounceReleaseDeferredLabel) }

// checkAbsBin is the shared install precondition: binPath must be absolute
// (os.Executable), so the service manager resolves the binary the same way
// regardless of the runtime cwd.
func checkAbsBin(binPath string) error {
	if !filepath.IsAbs(binPath) {
		return errors.New("binPath must be absolute (use os.Executable)")
	}
	return nil
}

// parsePositiveInt parses a base-10 non-negative integer, rejecting empty and
// non-digit input. Used by both OS status parsers.
func parsePositiveInt(s string) (int, error) {
	n := 0
	if s == "" {
		return 0, errors.New("empty")
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, errors.New("non-digit")
		}
		n = n*10 + int(c-'0')
	}
	return n, nil
}
