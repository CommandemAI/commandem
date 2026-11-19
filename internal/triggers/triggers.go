// Package triggers is commandem's declarative reaction layer: rules that fire a
// commandem action when a project ENTERS the attention bucket. It is deliberately
// the narrow, in-scope reading of "event automation" -- not a general workflow
// engine. It holds the project's two doctrines hard:
//
//   - It reacts only to commandem's OWN attention events (rules.Bucket), the thing
//     commandem already computes; it invents no new event source.
//   - Actions are a closed set of EXISTING commandem capabilities -- notify, slack,
//     or enqueue a PLAN-ONLY agent task. There is no arbitrary-shell action and
//     no auto-EXECUTE: `enqueue` only queues work for your review (the runner
//     still runs only when you start it), so "guardrails before autonomy" and
//     "no silent execution" both survive. A trigger can get your attention or
//     stage work; it can never run code on its own.
//
// Rules live in triggers.toml under the support dir and are evaluated by a
// USER-STARTED watcher (`commandem triggers --watch`), never a daemon that starts
// itself -- the same discipline as `notify` and `runner`.
package triggers

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"time"
)

// Action is the closed set of things a trigger may do. Note what is ABSENT:
// no shell, no git push, no agent EXECUTE -- only get-attention or stage-work.
type Action string

const (
	ActionNotify  Action = "notify"  // macOS notification
	ActionSlack   Action = "slack"   // post to the configured Slack webhook
	ActionEnqueue Action = "enqueue" // queue a PLAN-ONLY agent task (never executes)
)

// Rule is one declarative reaction.
type Rule struct {
	Name      string   `toml:"name"`
	Project   string   `toml:"project"`    // name substring (case-insensitive); "" or "*" = any
	Contains  string   `toml:"contains"`   // optional: the attention reason must contain this
	Do        string   `toml:"do"`         // an Action
	Task      string   `toml:"task"`       // for enqueue: the plan-only task prompt
	Schedule  string   `toml:"schedule"`   // @hourly/@daily/... or five-field cron; mutually exclusive with event conditions
	Owner     string   `toml:"owner"`      // optional human-facing owner; defaults to local-user
	Profile   string   `toml:"profile"`    // optional named Profile for the staged plan
	DependsOn []string `toml:"depends_on"` // declared ordering edges; never grant execution authority
	Fallback  string   `toml:"fallback"`   // optional named automation inspected before arming
	Disabled  bool     `toml:"disabled"`

	// Custom alert conditions (owner ask 2026-07-27: "alert me if a project
	// is stalled for more than a day"). Event picks the SIGNAL the rule
	// watches -- still only commandem's own attention-derived state, no new
	// event sources (the constrained-trigger doctrine holds):
	//   "" / "attention"  in the attention bucket (the original behavior)
	//   "stalled"         a stalled claude session (rules.Stalled)
	//   "idle"            in the idle bucket
	//
	// USER-DEFINED THRESHOLD events (phase 93) fire when a cheaply-derived
	// measurable CROSSES `count` (fires when measured >= count, count>=1).
	// All read state the snapshot already computes -- no new source, no new
	// authority; they fire the SAME closed action set (notify/slack/enqueue):
	//   "failing_checks"  number of failing check_results >= count
	//   "unpushed"        git commits ahead of origin >= count
	//   "behind"          git commits behind origin >= count
	//   "dirty_files"     uncommitted (dirty) file count >= count
	// A threshold event with count<=0 never fires (a misconfigured rule
	// degrades to inert, it never crashes the watch loop). `For` is ignored
	// by the threshold events -- a count crossing IS the edge, and the
	// watcher's per-episode dedup fires it once per crossing (re-arms when
	// the measured value drops back below `count`).
	//
	// For is an optional Go-duration threshold the condition must have
	// PERSISTED for: attention measures from the bucket-entry timestamp,
	// stalled/idle from the last claude activity.
	Event string `toml:"event"`
	For   string `toml:"for"`
	Count int    `toml:"count"` // threshold for failing_checks|unpushed|behind|dirty_files

	// IncludeOwnerKilled only matters for event = "run_killed". A DELIBERATE
	// owner kill (`commandem kill`, `kill --swarm`, `swarm kill`, or a
	// cancelled context review -- see isOwnerKilled) is excluded by default
	// so an intentional stop doesn't spam a notify/slack rule; set this true
	// to also fire on those (phase-46/notification-redesign doctrine:
	// deliberate kills shouldn't spam).
	IncludeOwnerKilled bool `toml:"include_owner_killed"`
}

// thresholdEvents are the event names whose firing is a `measured >= count`
// crossing rather than a bucket/duration condition. Kept here so validate and
// MatchProject agree on the set.
var thresholdEvents = map[string]bool{
	"failing_checks": true,
	"unpushed":       true,
	"behind":         true,
	"dirty_files":    true,
}

// runEvents are AGENT-RUN-LIFECYCLE event names (Mission 847, borrowed from
// Paseo's plugin lifecycle hook taxonomy but reading only state commandem's
// own internal/agents run store already computes -- no new event source,
// same closed notify/slack/enqueue action set). Unlike the bucket/threshold
// events above (which read a project snapshot), these read one RUN's
// phase/outcome; MatchRuns -- not MatchProject -- evaluates them, and the
// caller dedups per (rule, project, run id) across polls the same way the
// existing watcher dedups attention/threshold firings per (rule, project).
//
//	"run_started"       a queued run started executing (Phase -> executing)
//	"run_finished"      a run reached Phase done
//	"run_failed"        a run reached Phase failed
//	"run_killed"        a run reached Phase killed (see IncludeOwnerKilled)
//	"awaiting_approval" (alias "approval_pending") a run is waiting on
//	                    `commandem approve`. `for` gates on time since the
//	                    run STARTED -- AgentRun carries no exact
//	                    phase-entry timestamp, so this is a best-effort
//	                    floor on wait time, not an exact one.
//	"budget_capped"     a run stopped because it hit its budget cap
//	                    (Reason "budget": Phase done for autopilot-style
//	                    runs, Phase failed for a queued run's own
//	                    enqueue --max-budget-usd cap -- the same Reason
//	                    `queue`/`queue --receipts` already surfaces).
//	"verify_failed"     a run reached Phase failed because its OWN
//	                    --verify gate exited non-zero (AgentRun.
//	                    VerifyFailed; Mission 847 follow-up) -- a strict
//	                    SUBSET of run_failed, for a rule that wants to
//	                    react to a verify-gate miss specifically rather
//	                    than any failure reason. A run_failed rule still
//	                    fires for the same event too (the closed event
//	                    set is additive, not a replacement).
var runEvents = map[string]bool{
	"run_started":       true,
	"run_finished":      true,
	"run_failed":        true,
	"run_killed":        true,
	"awaiting_approval": true,
	"approval_pending":  true, // alias for awaiting_approval
	"budget_capped":     true,
	"verify_failed":     true,
}

// knownEvent reports whether ev (already lower-cased + trimmed) is a
// recognized Rule.Event value -- the built-in bucket conditions, a
// user-defined threshold, or an agent-run lifecycle event. Empty is always
// valid (defaults to "attention"). Load refuses an unrecognized event rather
// than silently never firing it, so a typo surfaces at config time instead
// of as a rule that quietly never does anything.
func knownEvent(ev string) bool {
	switch ev {
	case "", "attention", "stalled", "idle":
		return true
	}
	return thresholdEvents[ev] || runEvents[ev]
}

// measure returns the value a threshold event reads from a project's state.
// It reads only fields the snapshot already computes (no new source). The bool
// is false for a non-threshold event.
func measure(event string, p project.Project) (int, bool) {
	switch event {
	case "failing_checks":
		n := 0
		for _, cr := range p.CheckResults {
			if !cr.OK {
				n++
			}
		}
		return n, true
	case "unpushed":
		if p.Git == nil {
			return 0, true
		}
		return p.Git.Ahead, true
	case "behind":
		if p.Git == nil {
			return 0, true
		}
		return p.Git.Behind, true
	case "dirty_files":
		if p.Git == nil {
			return 0, true
		}
		return p.Git.DirtyFileCount, true
	}
	return 0, false
}

// forDuration parses Rule.For ("" = no threshold -> zero).
func (r Rule) forDuration() time.Duration {
	if strings.TrimSpace(r.For) == "" {
		return 0
	}
	d, err := time.ParseDuration(r.For)
	if err != nil || d < 0 {
		return 0
	}
	return d
}

// Config is the parsed triggers.toml.
type Config struct {
	Rules []Rule `toml:"rule"`
}

// Firing is a rule matched against a specific project + reason. RunID is set
// only for an agent-run-lifecycle Firing (from MatchRuns); empty for every
// project/threshold/schedule Firing, so a caller can fold RunID into its
// dedup key unconditionally without branching on which matcher produced it.
type Firing struct {
	Rule    Rule
	Project string
	Reason  string
	RunID   string
}

// Path is the triggers.toml location ("" if the support dir can't resolve).
func Path() string { return support.Path("triggers.toml") }

// Load reads and validates the rules. A missing file is not an error (no rules).
func Load() (Config, error) {
	p := Path()
	if p == "" {
		return Config{}, fmt.Errorf("could not resolve the commandem support dir")
	}
	if _, err := os.Stat(p); os.IsNotExist(err) {
		return Config{}, nil
	}
	var c Config
	if _, err := toml.DecodeFile(p, &c); err != nil {
		return Config{}, fmt.Errorf("parsing %s: %w", p, err)
	}
	for i, r := range c.Rules {
		if err := validate(r); err != nil {
			return Config{}, fmt.Errorf("rule %d (%q): %w", i+1, r.Name, err)
		}
	}
	seen := map[string]bool{}
	for i, r := range c.Rules {
		name := strings.TrimSpace(r.Name)
		if name == "" {
			return Config{}, fmt.Errorf("rule %d: missing `name`", i+1)
		}
		if seen[name] {
			return Config{}, fmt.Errorf("rule %d (%q): duplicate name", i+1, name)
		}
		seen[name] = true
	}
	return c, nil
}

func validate(r Rule) error {
	if strings.TrimSpace(r.Schedule) != "" {
		if strings.TrimSpace(r.Event) != "" || strings.TrimSpace(r.For) != "" || r.Count != 0 || strings.TrimSpace(r.Contains) != "" {
			return fmt.Errorf("schedule is mutually exclusive with event/for/count/contains")
		}
		if _, err := ParseSchedule(r.Schedule); err != nil {
			return err
		}
	}
	switch Action(r.Do) {
	case ActionNotify, ActionSlack:
	case ActionEnqueue:
		if strings.TrimSpace(r.Task) == "" {
			return fmt.Errorf("an `enqueue` rule needs a `task`")
		}
	case "":
		return fmt.Errorf("missing `do` (notify|slack|enqueue)")
	default:
		return fmt.Errorf("unknown action %q (notify|slack|enqueue)", r.Do)
	}
	ev := strings.ToLower(strings.TrimSpace(r.Event))
	if !knownEvent(ev) {
		return fmt.Errorf("unknown event %q", r.Event)
	}
	// A threshold event needs a positive `count` -- catch the misconfiguration
	// at Load time rather than let it silently never fire.
	if thresholdEvents[ev] && r.Count < 1 {
		return fmt.Errorf("event %q needs a positive `count` threshold", ev)
	}
	return nil
}

// Revision is the exact canonical rule-set identity stamped on previews and
// execution history. It intentionally excludes comments and file metadata.
func (c Config) Revision() string {
	b, _ := json.Marshal(c.Rules)
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// CatchAllNotifyWarnings names enabled `do = "notify"` rules that match every
// project on every attention entry (project "" or "*", no `contains`, no
// schedule, event attention). Such a rule banners on each attention entry, so
// it overrides the owner decision that only approvals interrupt. It is a
// deliberate user-declared exception and is NEVER changed or refused; this is
// the plain warning the person gets so the override is not a surprise.
func (c Config) CatchAllNotifyWarnings() []string {
	var out []string
	for _, r := range c.Rules {
		if r.Disabled || Action(strings.ToLower(strings.TrimSpace(r.Do))) != ActionNotify {
			continue
		}
		if p := strings.TrimSpace(r.Project); p != "" && p != "*" {
			continue
		}
		if strings.TrimSpace(r.Contains) != "" || strings.TrimSpace(r.Schedule) != "" {
			continue
		}
		if ev := strings.ToLower(strings.TrimSpace(r.Event)); ev != "" && ev != string(rules.BucketAttention) {
			continue
		}
		out = append(out, fmt.Sprintf("rule %q is a catch-all notify rule (every project, no filter): it will interrupt on every attention entry, overriding \"only approvals interrupt\". Add a project or contains filter, or leave it if that is what you want.", r.Name))
	}
	return out
}

// DependencyWarnings reports edges that would be unsafe or ambiguous to arm.
// Dependencies are descriptive today; they never cause another rule to run.
func (c Config) DependencyWarnings() map[string][]string {
	byName := map[string]Rule{}
	for _, r := range c.Rules {
		byName[r.Name] = r
	}
	out := map[string][]string{}
	for _, r := range c.Rules {
		for _, dep := range r.DependsOn {
			if _, ok := byName[dep]; !ok {
				out[r.Name] = append(out[r.Name], "unknown dependency: "+dep)
			}
		}
		if r.Fallback != "" {
			if _, ok := byName[r.Fallback]; !ok {
				out[r.Name] = append(out[r.Name], "unknown fallback: "+r.Fallback)
			}
		}
	}
	state := map[string]int{}
	var visit func(string, []string)
	visit = func(name string, stack []string) {
		if state[name] == 2 {
			return
		}
		if state[name] == 1 {
			for _, member := range stack {
				out[member] = append(out[member], "dependency loop detected")
			}
			return
		}
		state[name] = 1
		r, ok := byName[name]
		if ok {
			for _, dep := range r.DependsOn {
				visit(dep, append(stack, name))
			}
		}
		state[name] = 2
	}
	for name := range byName {
		visit(name, nil)
	}
	return out
}

// Match returns the rules that fire for a project that just entered attention
// with the given reason.
// MatchProject is the condition-aware evaluator: it takes the full project
// (for stalled/idle signals), attention membership + its entry time, and
// the clock. The legacy Match remains for attention-only callers/tests.
func (c Config) MatchProject(p project.Project, inAttention bool, reason string,
	attentionSince time.Time, now time.Time) []Firing {
	var out []Firing
	lastAct := time.Time{}
	if p.Claude != nil {
		lastAct = p.Claude.LastActivity
	}
	for _, r := range c.Rules {
		if r.Disabled || strings.TrimSpace(r.Schedule) != "" {
			continue
		}
		if !matchesProject(r.Project, p.Name) {
			continue
		}
		need := r.forDuration()
		fireReason := reason
		ev := strings.ToLower(strings.TrimSpace(r.Event))
		switch ev {
		case "", "attention":
			if !inAttention {
				continue
			}
			if r.Contains != "" && !strings.Contains(strings.ToLower(reason), strings.ToLower(r.Contains)) {
				continue
			}
			if need > 0 && (attentionSince.IsZero() || now.Sub(attentionSince) < need) {
				continue
			}
		case "stalled":
			if !rules.Stalled(p) {
				continue
			}
			if need > 0 && (lastAct.IsZero() || now.Sub(lastAct) < need) {
				continue
			}
		case "idle":
			if inAttention || rules.Bucket(p) != rules.BucketQuiet {
				continue
			}
			if need > 0 && (lastAct.IsZero() || now.Sub(lastAct) < need) {
				continue
			}
		default:
			// A user-defined threshold: fire when the measured value has
			// CROSSED `count`. count<1 is inert (also refused at Load).
			// Any other unknown event never fires (visible in --dry-run as
			// absent).
			if !thresholdEvents[ev] || r.Count < 1 {
				continue
			}
			val, ok := measure(ev, p)
			if !ok || val < r.Count {
				continue
			}
			fireReason = thresholdReason(ev, val, r.Count)
		}
		out = append(out, Firing{Rule: r, Project: p.Name, Reason: fireReason})
	}
	return out
}

// Agent-run Phase string values MatchRuns compares against, mirrored from
// internal/agents.Phase's wire values. Not imported directly: this package
// deliberately stays decoupled from the (much heavier) agent-runtime
// package, the same way it already reads project.Project rather than
// anything claude/chat-specific. A cross-package test in cmd/commandem pins
// these literals against the real agents.Phase constants so the two can't
// silently drift.
const (
	RunPhaseExecuting        = "executing"
	RunPhaseDone             = "done"
	RunPhaseFailed           = "failed"
	RunPhaseKilled           = "killed"
	RunPhaseAwaitingApproval = "awaiting-approval"
)

// RunState is the minimal agent-run-lifecycle data a rule can react to. The
// caller (cmd/commandem) adapts it from agents.AgentRun; kept as its own
// small struct here rather than importing internal/agents directly.
type RunState struct {
	RunID     string
	Project   string
	Phase     string // one of the RunPhase* constants (others are ignored)
	Reason    string // e.g. "budget" (agents.AgentRun.Reason)
	Err       string // e.g. "killed via commandem kill" (agents.AgentRun.Err)
	StartedAt time.Time
	// VerifyFailed mirrors agents.AgentRun.VerifyFailed: this Failed run's
	// failure was specifically its own --verify gate exiting non-zero.
	// Read only by the "verify_failed" event.
	VerifyFailed bool
}

// ownerKilledPrefix is the common prefix every direct `commandem kill` /
// `kill --swarm` / `swarm kill` call site stamps onto AgentRun.Err.
const ownerKilledPrefix = "killed via commandem"

// isOwnerKilled is a best-effort classification over every known Killed
// call-site as of this writing: the direct kill paths stamp Err with
// ownerKilledPrefix, and a cancelled context review stamps Reason
// "context_review_cancelled" instead (it clears Err). Both are a human
// deliberately stopping the run -- the exact case "deliberate kills
// shouldn't spam" needs excluded by default. A future Killed call-site this
// doesn't recognize degrades to "not owner-killed" (included by default),
// matching the project's documented-escape-hatch-over-silent-gap doctrine.
func isOwnerKilled(r RunState) bool {
	return strings.HasPrefix(r.Err, ownerKilledPrefix) || r.Reason == "context_review_cancelled"
}

// MatchRuns returns the rules that fire for the given run states right now.
// Pure + stateless like MatchProject -- the caller dedups across polls
// (mirrors the fired-map pattern cmd/commandem's watcher already uses for
// attention/threshold events), keyed by rule+project+run id instead of just
// rule+project so two different runs of the same project never collide.
func (c Config) MatchRuns(runs []RunState, now time.Time) []Firing {
	var out []Firing
	for _, r := range runs {
		for _, rule := range c.Rules {
			if rule.Disabled || strings.TrimSpace(rule.Schedule) != "" {
				continue
			}
			ev := strings.ToLower(strings.TrimSpace(rule.Event))
			if ev == "approval_pending" {
				ev = "awaiting_approval"
			}
			if !runEvents[ev] {
				continue
			}
			if !matchesProject(rule.Project, r.Project) {
				continue
			}
			switch ev {
			case "run_started":
				if r.Phase != RunPhaseExecuting {
					continue
				}
			case "run_finished":
				if r.Phase != RunPhaseDone {
					continue
				}
			case "run_failed":
				if r.Phase != RunPhaseFailed {
					continue
				}
			case "verify_failed":
				if r.Phase != RunPhaseFailed || !r.VerifyFailed {
					continue
				}
			case "run_killed":
				if r.Phase != RunPhaseKilled {
					continue
				}
				if !rule.IncludeOwnerKilled && isOwnerKilled(r) {
					continue
				}
			case "budget_capped":
				if (r.Phase != RunPhaseDone && r.Phase != RunPhaseFailed) || r.Reason != "budget" {
					continue
				}
			case "awaiting_approval":
				if r.Phase != RunPhaseAwaitingApproval {
					continue
				}
				need := rule.forDuration()
				if need > 0 && (r.StartedAt.IsZero() || now.Sub(r.StartedAt) < need) {
					continue
				}
			default:
				continue
			}
			out = append(out, Firing{Rule: rule, Project: r.Project, RunID: r.RunID, Reason: runEventReason(ev, r)})
		}
	}
	return out
}

// runEventReason builds the human-readable reason a run-lifecycle firing
// reports (surfaced in --dry-run / notify / automation history).
func runEventReason(event string, r RunState) string {
	switch event {
	case "run_started":
		return fmt.Sprintf("run %s started", r.RunID)
	case "run_finished":
		return fmt.Sprintf("run %s finished", r.RunID)
	case "run_failed":
		reason := strings.TrimSpace(r.Err)
		if reason == "" {
			reason = "no error recorded"
		}
		return fmt.Sprintf("run %s failed: %s", r.RunID, reason)
	case "verify_failed":
		reason := strings.TrimSpace(r.Err)
		if reason == "" {
			reason = "no error recorded"
		}
		return fmt.Sprintf("run %s failed its --verify gate: %s", r.RunID, reason)
	case "run_killed":
		return fmt.Sprintf("run %s was killed", r.RunID)
	case "budget_capped":
		return fmt.Sprintf("run %s hit its --max-budget-usd cap", r.RunID)
	case "awaiting_approval":
		return fmt.Sprintf("run %s is awaiting approval", r.RunID)
	}
	return fmt.Sprintf("run %s: %s", r.RunID, event)
}

func (c Config) Match(project, reason string) []Firing {
	var out []Firing
	for _, r := range c.Rules {
		if r.Disabled || strings.TrimSpace(r.Schedule) != "" {
			continue
		}
		if !matchesProject(r.Project, project) {
			continue
		}
		if r.Contains != "" && !strings.Contains(strings.ToLower(reason), strings.ToLower(r.Contains)) {
			continue
		}
		out = append(out, Firing{Rule: r, Project: project, Reason: reason})
	}
	return out
}

// thresholdReason builds the human-readable reason a threshold rule reports.
func thresholdReason(event string, val, count int) string {
	switch event {
	case "failing_checks":
		return fmt.Sprintf("%d failing check(s) (>= %d)", val, count)
	case "unpushed":
		return fmt.Sprintf("%d unpushed commit(s) (>= %d)", val, count)
	case "behind":
		return fmt.Sprintf("%d commit(s) behind origin (>= %d)", val, count)
	case "dirty_files":
		return fmt.Sprintf("%d uncommitted file(s) (>= %d)", val, count)
	}
	return fmt.Sprintf("%s >= %d", event, count)
}

func matchesProject(pattern, project string) bool {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" || pattern == "*" {
		return true
	}
	return strings.Contains(strings.ToLower(project), strings.ToLower(pattern))
}

// exampleTOML is the scaffold written by `commandem triggers --init`.
const exampleTOML = `# commandem triggers -- declarative reactions to attention events.
#
# Each [[rule]] fires when a project ENTERS the attention bucket and matches.
# Actions are limited to: notify | slack | enqueue (plan-only; never executes).
# Evaluate with: commandem triggers (dry-run) / commandem triggers --watch.

# Notify on macOS whenever ANY project needs attention.
[[rule]]
name    = "notify-all"
project = "*"
do      = "notify"

# Post to Slack only when a check is failing, for a specific project.
# [[rule]]
# name     = "slack-on-check-fail"
# project  = "polaris"
# contains = "check"
# do       = "slack"

# Queue a plan-only investigation when a project errors (you review + run it).
# [[rule]]
# name     = "triage-errors"
# project  = "*"
# contains = "error"
# do       = "enqueue"
# task     = "Investigate why this project entered attention and propose a fix plan."

# THRESHOLD rules (phase 93): fire when a measurable CROSSES a count. They read
# only state commandem already computes and fire the same closed action set.
# Events: failing_checks | unpushed | behind | dirty_files. Each needs a
# positive count; the rule fires once per crossing (re-arms when it drops back
# below count). --watch arms them like any other rule.

# Notify when a project has 2+ failing checks.
# [[rule]]
# name  = "many-failing-checks"
# event = "failing_checks"
# count = 2
# do    = "notify"

# Slack when any project has 10+ commits unpushed to origin.
# [[rule]]
# name  = "unpushed-pileup"
# event = "unpushed"
# count = 10
# do    = "slack"

# Notify when a project accumulates 20+ uncommitted files.
# [[rule]]
# name  = "dirty-tree"
# event = "dirty_files"
# count = 20
# do    = "notify"

# AGENT-RUN-LIFECYCLE events (Mission 847) fire on one agent run's own
# transitions, read from commandem's run store (the same data "queue" shows).
# Events: run_started | run_finished | run_failed | run_killed |
# awaiting_approval | budget_capped | verify_failed. Each fires once per
# (rule, project, run).

# Notify whenever any fleet run fails.
# [[rule]]
# name  = "any-run-failed"
# event = "run_failed"
# do    = "notify"

# Notify specifically when a run's own --verify gate exited non-zero (a
# strict subset of run_failed, for when you only care about the verify
# gate rather than every failure reason).
# [[rule]]
# name  = "verify-gate-failed"
# event = "verify_failed"
# do    = "notify"

# Notify when a run sits awaiting your approval for 10+ minutes.
# [[rule]]
# name  = "approval-waiting"
# event = "awaiting_approval"
# for   = "10m"
# do    = "notify"

# run_killed skips a DELIBERATE "commandem kill" by default (so stopping a
# run on purpose doesn't also spam a notification); set
# include_owner_killed = true to be notified on those too.
# [[rule]]
# name  = "unexpected-kill"
# event = "run_killed"
# do    = "notify"

# SCHEDULE rules use standard five-field cron or a macro. They share the same
# closed effects; enqueue still stages a plan and never executes it.
# [[rule]]
# name     = "morning-briefing"
# schedule = "@daily"
# project  = "*"
# do       = "enqueue"
# task     = "Pull current status and prepare a morning briefing for review."
`

// ScaffoldExample writes the commented example to triggers.toml. It refuses to
// clobber an existing file unless force is set.
func ScaffoldExample(force bool) (string, error) {
	p := Path()
	if p == "" {
		return "", fmt.Errorf("could not resolve the commandem support dir")
	}
	if _, err := os.Stat(p); err == nil && !force {
		return p, fmt.Errorf("%s already exists (use --force to overwrite)", filepath.Base(p))
	}
	if err := store.WriteAtomic(p, []byte(exampleTOML), 0o644); err != nil {
		return "", err
	}
	return p, nil
}
