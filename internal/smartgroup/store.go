package smartgroup

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// Rule is one named smart group: a display name + a filter expression. Order
// is by name; the sidebar renders a section per rule with its matching set.
type Rule struct {
	Name string `json:"name"`
	Expr string `json:"expr"`
}

// Config is the persisted set of smart groups (smartgroups.json under the
// support dir). Additive/versioned like the other state files.
type Config struct {
	SchemaVersion int    `json:"schema_version"`
	Rules         []Rule `json:"rules"`
}

const currentSchemaVersion = 1

func configPath() string { return support.Path("smartgroups.json") }

// Load reads the smart-group config. A missing file is an empty config (not an
// error); a corrupt file is quarantined and returns empty (the state-file
// self-heal doctrine).
func Load() (Config, error) {
	b, err := os.ReadFile(configPath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Config{SchemaVersion: currentSchemaVersion}, nil
		}
		return Config{}, err
	}
	var c Config
	if err := json.Unmarshal(b, &c); err != nil {
		_, _ = store.QuarantineCorrupt(configPath())
		return Config{SchemaVersion: currentSchemaVersion}, nil
	}
	return c, nil
}

// Save writes the config atomically, refusing to overwrite a file a NEWER
// binary wrote (the schema-version ceiling every RMW path enforces).
func Save(c Config) error {
	if c.SchemaVersion > currentSchemaVersion {
		return fmt.Errorf("smartgroups.json schema v%d newer than this binary supports (v%d); not overwriting",
			c.SchemaVersion, currentSchemaVersion)
	}
	c.SchemaVersion = currentSchemaVersion
	sort.SliceStable(c.Rules, func(i, j int) bool {
		return strings.ToLower(c.Rules[i].Name) < strings.ToLower(c.Rules[j].Name)
	})
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(configPath(), b, 0o644)
}

// Add inserts or replaces a rule by name (case-insensitive), validating the
// expression first so a malformed rule never lands on disk.
func (c *Config) Add(name, expr string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("a smart group needs a name")
	}
	if err := Valid(expr); err != nil {
		return fmt.Errorf("invalid expression: %w", err)
	}
	for i := range c.Rules {
		if strings.EqualFold(c.Rules[i].Name, name) {
			c.Rules[i].Expr = expr
			return nil
		}
	}
	c.Rules = append(c.Rules, Rule{Name: name, Expr: expr})
	return nil
}

// Remove drops a rule by name (case-insensitive). Reports whether it existed.
func (c *Config) Remove(name string) bool {
	for i := range c.Rules {
		if strings.EqualFold(c.Rules[i].Name, name) {
			c.Rules = append(c.Rules[:i], c.Rules[i+1:]...)
			return true
		}
	}
	return false
}
