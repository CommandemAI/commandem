package agentaccount

import (
	"os"
	"path/filepath"
	"sort"
)

// ParityGap is what a named Claude account home lacks that the default home
// has. Report only: nothing here copies or writes.
type ParityGap struct {
	Account string `json:"account"`
	Home    string `json:"home"`
	// Missing names top-level items (settings.json, agents/) the default home
	// has and this home does not.
	Missing []string `json:"missing,omitempty"`
	// MemoryMissing counts project memory directories (projects/<id>/memory)
	// the default home has and this home does not; MemoryTotal is the default
	// home's count, so the report reads "133 of 135".
	MemoryMissing int `json:"memory_missing,omitempty"`
	MemoryTotal   int `json:"memory_total,omitempty"`
}

// Empty reports whether the home already matches the default's coverage.
func (g ParityGap) Empty() bool { return len(g.Missing) == 0 && g.MemoryMissing == 0 }

// CompareClaudeHomes compares one account home with the default home.
//
// Trigger: Mission m-b101887a. Evidence: after an account switch the new home
// had no settings.json (PreToolUse hooks, permissions), no user agents and
// 133 of 135 project memories, so directives held in memory were lost.
func CompareClaudeHomes(defaultHome, account string) ParityGap {
	gap := ParityGap{Home: account}
	if hasFile(filepath.Join(defaultHome, "settings.json")) && !hasFile(filepath.Join(account, "settings.json")) {
		gap.Missing = append(gap.Missing, "settings.json")
	}
	if nonEmptyDir(filepath.Join(defaultHome, "agents")) && !nonEmptyDir(filepath.Join(account, "agents")) {
		gap.Missing = append(gap.Missing, "agents/")
	}
	for _, id := range projectMemories(defaultHome) {
		gap.MemoryTotal++
		if !nonEmptyDir(filepath.Join(account, "projects", id, "memory")) {
			gap.MemoryMissing++
		}
	}
	return gap
}

// ClaudeParity compares every named Claude account home with the default and
// returns only the homes that have a gap, in name order. A machine with no
// named accounts has nothing to compare and returns nil.
func ClaudeParity() ([]ParityGap, error) {
	profiles, err := StorageProfiles("claude")
	if err != nil {
		return nil, err
	}
	var out []ParityGap
	var def string
	for _, p := range profiles {
		if p.Name == DefaultName {
			def = p.Home
			break
		}
	}
	if def == "" {
		return nil, nil
	}
	for _, p := range profiles {
		if p.Name == DefaultName {
			continue
		}
		if gap := CompareClaudeHomes(def, p.Home); !gap.Empty() {
			gap.Account = p.Name
			out = append(out, gap)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Account < out[j].Account })
	return out, nil
}

// NamedClaudeAccounts counts configured named Claude accounts, so a caller can
// tell "no accounts to compare" from "all accounts match".
func NamedClaudeAccounts() int {
	profiles, err := StorageProfiles("claude")
	if err != nil {
		return 0
	}
	n := 0
	for _, p := range profiles {
		if p.Name != DefaultName {
			n++
		}
	}
	return n
}

func hasFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func nonEmptyDir(path string) bool {
	entries, err := os.ReadDir(path)
	return err == nil && len(entries) > 0
}

func projectMemories(home string) []string {
	entries, err := os.ReadDir(filepath.Join(home, "projects"))
	if err != nil {
		return nil
	}
	var ids []string
	for _, e := range entries {
		if e.IsDir() && nonEmptyDir(filepath.Join(home, "projects", e.Name(), "memory")) {
			ids = append(ids, e.Name())
		}
	}
	return ids
}
