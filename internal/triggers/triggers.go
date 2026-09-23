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

	"github.com/Scarcrux/commandem/internal/project"
	"github.com/Scarcrux/commandem/internal/rules"
	"github.com/Scarcrux/commandem/internal/store"
	"github.com/Scarcrux/commandem/internal/support"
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

// Firing is a rule matched against a specific project + reason.
type Firing struct {
	Rule    Rule
	Project string
	Reason  string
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
	// A threshold event needs a positive `count` -- catch the misconfiguration
	// at Load time rather than let it silently never fire.
	if ev := strings.ToLower(strings.TrimSpace(r.Event)); thresholdEvents[ev] && r.Count < 1 {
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
