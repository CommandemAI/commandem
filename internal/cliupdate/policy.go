package cliupdate

import (
	"errors"
	"io"
	"os"

	"github.com/BurntSushi/toml"
	"github.com/CommandemAI/commandem/internal/support"
)

type AutoUpdatePolicy struct {
	Enabled bool
	Agents  []string
}

// ReadAutoUpdatePolicy is a checked read, not LoadPreferences: it never migrates
// settings, repairs corruption, or treats future/invalid policy as permission.
// Missing settings is the explicit default-off policy.
func ReadAutoUpdatePolicy(path string) (AutoUpdatePolicy, error) {
	var policy AutoUpdatePolicy
	if path == "" {
		return policy, errors.New("auto-update policy path unavailable")
	}
	f, err := openActivityFile(path)
	if os.IsNotExist(err) {
		return policy, nil
	}
	if err != nil {
		return policy, errors.New("auto-update policy unreadable")
	}
	defer f.Close()
	before, err := f.Stat()
	if err != nil || !activityFileInfoSafe(before) || before.Mode().Perm()&0022 != 0 || before.Size() > 1<<20 {
		return policy, errors.New("auto-update policy unsafe")
	}
	data, err := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	if err != nil || len(data) > 1<<20 {
		return policy, errors.New("auto-update policy exceeds limit")
	}
	after, err := f.Stat()
	current, currentErr := os.Lstat(path)
	if err != nil || currentErr != nil || !activityReadStable(before, after, current) {
		return policy, errors.New("auto-update policy changed during read")
	}
	var projection struct {
		SchemaVersion int    `toml:"schema_version"`
		Enabled       bool   `toml:"cli_auto_update"`
		Agents        string `toml:"cli_auto_update_agents"`
	}
	if toml.Unmarshal(data, &projection) != nil || projection.SchemaVersion < 0 || projection.SchemaVersion > support.CurrentPrefsSchemaVersion {
		return policy, errors.New("auto-update policy invalid or newer")
	}
	agents, err := support.ParseCLIAutoUpdateAgents(projection.Agents)
	if err != nil {
		return policy, errors.New("auto-update target policy invalid")
	}
	return AutoUpdatePolicy{Enabled: projection.Enabled, Agents: agents}, nil
}
