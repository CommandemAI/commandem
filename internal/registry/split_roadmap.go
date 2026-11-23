package registry

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
)

const splitRoadmapSchema = 1
const splitRoadmapLayout = "split-v1"

func splitRoadmapRoot(repo string) string {
	return filepath.Join(repo, ".commandem", "roadmap")
}

type splitRoadmapRow struct {
	Schema int    `toml:"schema"`
	Order  *int64 `toml:"order"`
}

type splitMissionRecord struct {
	splitRoadmapRow
	Mission
}

type splitCampaignRecord struct {
	splitRoadmapRow
	Campaign
}

// loadSplitRoadmap returns partial rows and a source error independently of
// the manifest. A damaged roadmap must never stop policy or chat startup.
func loadSplitRoadmap(repo string) (Roadmap, bool, error) {
	dir := splitRoadmapRoot(repo)
	marker := filepath.Join(dir, "roadmap.toml")
	var layout struct {
		Schema int    `toml:"schema"`
		Layout string `toml:"layout"`
	}
	if _, err := toml.DecodeFile(marker, &layout); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Roadmap{}, false, nil
		}
		return Roadmap{}, true, fmt.Errorf("read split roadmap marker %s: %w", marker, err)
	}
	if layout.Schema != splitRoadmapSchema || layout.Layout != splitRoadmapLayout {
		return Roadmap{}, true, fmt.Errorf("unsupported split roadmap schema or layout in %s", marker)
	}
	missions, missionErr := loadSplitRows(filepath.Join(dir, "missions"), "m-", func(path string) (Mission, splitRoadmapRow, string, error) {
		var row splitMissionRecord
		_, err := toml.DecodeFile(path, &row)
		return row.Mission, row.splitRoadmapRow, row.Id, err
	})
	campaigns, campaignErr := loadSplitRows(filepath.Join(dir, "campaigns"), "c-", func(path string) (Campaign, splitRoadmapRow, string, error) {
		var row splitCampaignRecord
		_, err := toml.DecodeFile(path, &row)
		return row.Campaign, row.splitRoadmapRow, row.Id, err
	})
	return Roadmap{Missions: missions, Campaigns: campaigns}, true, errors.Join(missionErr, campaignErr)
}

func loadSplitRows[T any](dir, prefix string, decode func(string) (T, splitRoadmapRow, string, error)) ([]T, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return []T{}, nil // Empty directories do not survive a Git checkout.
	}
	if err != nil {
		return nil, fmt.Errorf("read split roadmap directory %s: %w", dir, err)
	}
	type ordered struct {
		row   T
		id    string
		order int64
	}
	var rows []ordered
	var failures []error
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".toml") || strings.HasPrefix(entry.Name(), ".") && entry.Type().IsRegular() {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		if !entry.Type().IsRegular() {
			failures = append(failures, fmt.Errorf("split roadmap entry is not a regular file: %s", path))
			continue
		}
		row, meta, id, err := decode(path)
		if err != nil {
			failures = append(failures, fmt.Errorf("read split roadmap entry %s: %w", path, err))
			continue
		}
		if meta.Schema != splitRoadmapSchema || meta.Order == nil ||
			!validRoadmapID(id, prefix) || id+".toml" != entry.Name() {
			failures = append(failures, fmt.Errorf("invalid split roadmap schema, order, or ID in %s", path))
			continue
		}
		rows = append(rows, ordered{row, id, *meta.Order})
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].order == rows[j].order {
			return rows[i].id < rows[j].id
		}
		return rows[i].order < rows[j].order
	})
	out := make([]T, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.row)
	}
	return out, errors.Join(failures...)
}
