package registry

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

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
	return loadSplitRoadmapWithWorkers(repo, 1)
}

func loadSplitRoadmapWithWorkers(repo string, workers int) (Roadmap, bool, error) {
	return loadSplitRoadmapDir(RoadmapStoreDir(repo), workers)
}

// loadSplitRoadmapAt reads one explicit roadmap directory.
func loadSplitRoadmapAt(dir string) (Roadmap, bool, error) {
	return loadSplitRoadmapDir(dir, 1)
}

func loadSplitRoadmapDir(dir string, workers int) (Roadmap, bool, error) {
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
	missions, missionErr := loadSplitRows(filepath.Join(dir, "missions"), "m-", workers, func(path string) (Mission, splitRoadmapRow, string, error) {
		var row splitMissionRecord
		_, err := toml.DecodeFile(path, &row)
		return row.Mission, row.splitRoadmapRow, row.Id, err
	})
	campaigns, campaignErr := loadSplitRows(filepath.Join(dir, "campaigns"), "c-", workers, func(path string) (Campaign, splitRoadmapRow, string, error) {
		var row splitCampaignRecord
		_, err := toml.DecodeFile(path, &row)
		return row.Campaign, row.splitRoadmapRow, row.Id, err
	})
	return Roadmap{Missions: missions, Campaigns: campaigns}, true, errors.Join(missionErr, campaignErr)
}

func loadSplitRows[T any](dir, prefix string, workers int, decode func(string) (T, splitRoadmapRow, string, error)) ([]T, error) {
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
	type result struct {
		row *ordered
		err error
	}
	parse := func(entry os.DirEntry) result {
		if !strings.HasSuffix(entry.Name(), ".toml") || strings.HasPrefix(entry.Name(), ".") && entry.Type().IsRegular() {
			return result{}
		}
		path := filepath.Join(dir, entry.Name())
		if !entry.Type().IsRegular() {
			return result{err: fmt.Errorf("split roadmap entry is not a regular file: %s", path)}
		}
		row, meta, id, err := decode(path)
		if err != nil {
			return result{err: fmt.Errorf("read split roadmap entry %s: %w", path, err)}
		}
		if meta.Schema != splitRoadmapSchema || meta.Order == nil || !validRoadmapID(id, prefix) || id+".toml" != entry.Name() {
			return result{err: fmt.Errorf("invalid split roadmap schema, order, or ID in %s", path)}
		}
		return result{row: &ordered{row, id, *meta.Order}}
	}
	results := make([]result, len(entries))
	if workers <= 1 || len(entries) < 32 {
		for i, entry := range entries {
			results[i] = parse(entry)
		}
	} else {
		var wg sync.WaitGroup
		for worker := range workers {
			wg.Go(func() {
				for i := worker; i < len(entries); i += workers {
					results[i] = parse(entries[i])
				}
			})
		}
		wg.Wait()
	}
	var rows []ordered
	var failures []error
	for _, r := range results {
		if r.err != nil {
			failures = append(failures, r.err)
		}
		if r.row != nil {
			rows = append(rows, *r.row)
		}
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
