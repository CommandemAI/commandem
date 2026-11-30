package registry

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// MissionFileSnapshot maps each Mission id under the split roadmap to a hash
// of its file. Taken before and after a roadmap write, it names the Mission
// files the write changed, so the verb can print the commit trailer each one
// needs (the commit-msg and pre-push hooks require `Mission: <id>` for every
// Mission file a commit adds or edits).
type MissionFileSnapshot map[string][sha256.Size]byte

// SnapshotMissionFiles hashes every .commandem/roadmap/missions/m-*.toml in
// repo. A missing directory yields an empty snapshot.
func SnapshotMissionFiles(repo string) MissionFileSnapshot {
	snap := MissionFileSnapshot{}
	dir := filepath.Join(splitRoadmapRoot(repo), "missions")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return snap
	}
	for _, e := range entries {
		name := e.Name()
		if !e.Type().IsRegular() || !strings.HasPrefix(name, "m-") || filepath.Ext(name) != ".toml" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		snap[strings.TrimSuffix(name, ".toml")] = sha256.Sum256(data)
	}
	return snap
}

// ChangedMissionIDs lists, sorted, the Mission ids added or edited between
// two snapshots. Deleted files are not listed (no trailer is required).
func ChangedMissionIDs(before, after MissionFileSnapshot) []string {
	var ids []string
	for id, sum := range after {
		if old, ok := before[id]; !ok || old != sum {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}

// MissionTrailerHints returns one stderr line per changed Mission.
func MissionTrailerHints(ids []string) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, fmt.Sprintf("commit with: Mission: %s", id))
	}
	return out
}
