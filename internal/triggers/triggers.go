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
	Name     string `toml:"name"`
	Project  string `toml:"project"`  // name substring (case-insensitive); "" or "*" = any
	Contains string `toml:"contains"` // optional: the attention reason must contain this
	Do       string `toml:"do"`       // an Action
	Task     string `toml:"task"`     // for enqueue: the plan-only task prompt

	// Custom alert conditions (owner ask 2026-07-27: "alert me if a project
	// is stalled for more than a day"). Event picks the SIGNAL the rule
	// watches -- still only commandem's own attention-derived state, no new
	// event sources (the constrained-trigger doctrine holds):
	//   "" / "attention"  in the attention bucket (the original behavior)
	//   "stalled"         a stalled claude session (rules.Stalled)
	//   "idle"            in the idle bucket
	// For is an optional Go-duration threshold the condition must have
	// PERSISTED for: attention measures from the bucket-entry timestamp,
	// stalled/idle from the last claude activity.
	Event string `toml:"event"`
	For   string `toml:"for"`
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
	return c, nil
}

func validate(r Rule) error {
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
	return nil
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
		if !matchesProject(r.Project, p.Name) {
			continue
		}
		need := r.forDuration()
		switch strings.ToLower(strings.TrimSpace(r.Event)) {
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
			continue // unknown event: never fires (visible in --dry-run as absent)
		}
		out = append(out, Firing{Rule: r, Project: p.Name, Reason: reason})
	}
	return out
}

func (c Config) Match(project, reason string) []Firing {
	var out []Firing
	for _, r := range c.Rules {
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
