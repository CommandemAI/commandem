// Package asknote is the shared "how to ask this agent" note: when to use an
// agent, what to ask it for, and what never to ask it. It is guidance for the
// delegating agent and the owner. It enforces nothing: what an agent may do
// stays decided by its permission mode and the tool floor.
package asknote

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	MaxWhenChars  = 200
	MaxItems      = 5
	MaxItemChars  = 120
	fieldAskFor   = "ask_for"
	fieldNeverAsk = "never_ask"
)

// AskNote is attached additively to an agent definition (as `delegation`).
type AskNote struct {
	When     string   `json:"when" toml:"when" yaml:"when"`
	AskFor   []string `json:"ask_for,omitempty" toml:"ask_for,omitempty" yaml:"ask_for,omitempty"`
	NeverAsk []string `json:"never_ask,omitempty" toml:"never_ask,omitempty" yaml:"never_ask,omitempty"`
}

// Validate checks the caps and shape. Every error names the field it is about.
func (n AskNote) Validate() error {
	if err := singleLine("when", n.When, MaxWhenChars); err != nil {
		return err
	}
	if strings.TrimSpace(n.When) == "" {
		return fmt.Errorf("when is required: say in one line when to use this agent")
	}
	if err := items(fieldAskFor, n.AskFor); err != nil {
		return err
	}
	return items(fieldNeverAsk, n.NeverAsk)
}

func items(field string, list []string) error {
	if len(list) > MaxItems {
		return fmt.Errorf("%s has %d entries, at most %d allowed", field, len(list), MaxItems)
	}
	for i, s := range list {
		name := fmt.Sprintf("%s[%d]", field, i)
		if strings.TrimSpace(s) == "" {
			return fmt.Errorf("%s is empty: remove it or write a short phrase", name)
		}
		if err := singleLine(name, s, MaxItemChars); err != nil {
			return err
		}
	}
	return nil
}

func singleLine(name, s string, max int) error {
	if !utf8.ValidString(s) {
		return fmt.Errorf("%s contains invalid UTF-8", name)
	}
	if strings.ContainsAny(s, "\n\r\x00") {
		return fmt.Errorf("%s must be a single line", name)
	}
	if utf8.RuneCountInString(s) > max {
		return fmt.Errorf("%s exceeds %d characters", name, max)
	}
	return nil
}

// OneLine renders the note for a team list: the when text, then the things to
// never ask, for example "audits and second opinions; never: write code".
func (n AskNote) OneLine() string {
	out := strings.TrimSpace(n.When)
	if len(n.NeverAsk) > 0 {
		out += "; never: " + strings.Join(n.NeverAsk, ", ")
	}
	return out
}
