package registry

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/CommandemAI/commandem/internal/store"
)

const splitOrderStep int64 = 1 << 32

type splitChange struct {
	path string
	old  []byte
	next []byte
}

func writeSplitRoadmap(repo string, before, next Roadmap) error {
	return writeSplitRoadmapWithExtras(repo, before, next, nil)
}

func writeSplitRoadmapWithExtras(repo string, before, next Roadmap, extras map[string][]string) error {
	return writeSplitRoadmapAt(RoadmapStoreDir(repo), before, next, extras)
}

// writeSplitRoadmapAt writes the split roadmap under an explicit root. The
// in-tree layout migration stages into a scratch tree and must never follow
// a configured store, so it passes its own root.
func writeSplitRoadmapAt(root string, before, next Roadmap, extras map[string][]string) error {
	missions, err := planSplitChanges(filepath.Join(root, "missions"), "m-", before.Missions, next.Missions, extras,
		func(m Mission) string { return m.Id },
		func(meta splitRoadmapRow, m Mission) any { return splitMissionRecord{meta, m} })
	if err != nil {
		return err
	}
	campaigns, err := planSplitChanges(filepath.Join(root, "campaigns"), "c-", before.Campaigns, next.Campaigns, nil,
		func(c Campaign) string { return c.Id },
		func(meta splitRoadmapRow, c Campaign) any { return splitCampaignRecord{meta, c} })
	if err != nil {
		return err
	}
	changes := append(missions, campaigns...)
	for i, change := range changes {
		if err := applySplitChange(change.path, change.next); err != nil {
			failure := fmt.Errorf("write split roadmap %s: %w", change.path, err)
			for j := i - 1; j >= 0; j-- {
				prior := changes[j]
				if err := applySplitChange(prior.path, prior.old); err != nil {
					failure = errors.Join(failure, fmt.Errorf("restore %s: %w", prior.path, err))
				}
			}
			return failure
		}
	}
	return nil
}

func applySplitChange(path string, data []byte) error {
	if data == nil {
		return os.Remove(path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	return store.WriteAtomic(path, data, 0644)
}

func planSplitChanges[T any](dir, prefix string, before, next []T, extras map[string][]string, idOf func(T) string, makeRecord func(splitRoadmapRow, T) any) ([]splitChange, error) {
	oldRows := make(map[string]T, len(before))
	oldData := make(map[string][]byte, len(before))
	oldOrder := make(map[string]int64, len(before))
	for _, row := range before {
		id := idOf(row)
		p := filepath.Join(dir, id+".toml")
		raw, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		var meta splitRoadmapRow
		if _, err := toml.Decode(string(raw), &meta); err != nil {
			return nil, fmt.Errorf("read split roadmap order %s: %w", p, err)
		}
		if meta.Schema != splitRoadmapSchema || meta.Order == nil {
			return nil, fmt.Errorf("invalid split roadmap order or schema in %s", p)
		}
		oldRows[id], oldData[id], oldOrder[id] = row, raw, *meta.Order
	}
	ids := make([]string, len(next))
	seen := make(map[string]bool, len(next))
	for i, row := range next {
		id := idOf(row)
		if !validRoadmapID(id, prefix) || seen[id] {
			return nil, fmt.Errorf("invalid or duplicate split roadmap ID %q", id)
		}
		ids[i], seen[id] = id, true
	}
	orders := splitOrders(ids, oldOrder)
	var changes []splitChange
	for i, row := range next {
		id := ids[i]
		raw := oldData[id]
		if raw != nil && oldOrder[id] == orders[i] && reflect.DeepEqual(oldRows[id], row) {
			continue
		}
		data, err := encodeSplitRow(makeRecord(splitRoadmapRow{Schema: splitRoadmapSchema, Order: &orders[i]}, row), raw, extras[id])
		if err != nil {
			return nil, fmt.Errorf("encode split roadmap %s: %w", id, err)
		}
		changes = append(changes, splitChange{filepath.Join(dir, id+".toml"), raw, data})
	}
	for _, row := range before {
		id := idOf(row)
		if !seen[id] {
			changes = append(changes, splitChange{path: filepath.Join(dir, id+".toml"), old: oldData[id]})
		}
	}
	return changes, nil
}

// Keep the largest already-ordered subsequence of rows as anchors. A single
// move or insert can then use a neighboring gap without rewriting other rows.
func splitOrders(ids []string, prior map[string]int64) []int64 {
	out := make([]int64, len(ids))
	// tails keeps the lowest last (order, id) for each subsequence length.
	var tails []int
	prev := make([]int, len(ids))
	for i, id := range ids {
		order, ok := prior[id]
		if !ok || order <= 0 {
			continue
		}
		j := searchSplitOrder(tails, ids, prior, id)
		prev[i] = -1
		if j > 0 {
			prev[i] = tails[j-1]
		}
		if j == len(tails) {
			tails = append(tails, i)
		} else {
			tails[j] = i
		}
	}
	if len(tails) != 0 {
		for i := tails[len(tails)-1]; i >= 0; i = prev[i] {
			out[i] = prior[ids[i]]
		}
	}
	last := -1
	for i := 0; i <= len(out); i++ {
		if i < len(out) && out[i] == 0 {
			continue
		}
		low := int64(0)
		if last >= 0 {
			low = out[last]
		}
		pending := int64(i - last - 1)
		gap := splitOrderStep
		if pending > 0 {
			if i < len(out) {
				gap = (out[i] - low) / (pending + 1)
			}
			if gap == 0 || (math.MaxInt64-low)/gap < pending {
				for j := range out {
					out[j] = int64(j+1) * splitOrderStep
				}
				return out
			}
			for j := last + 1; j < i; j++ {
				out[j] = low + int64(j-last)*gap
			}
		}
		last = i
	}
	return out
}

func searchSplitOrder(tails []int, ids []string, prior map[string]int64, id string) int {
	low, high := 0, len(tails)
	for low < high {
		mid := (low + high) / 2
		candidate := ids[tails[mid]]
		if prior[candidate] < prior[id] || (prior[candidate] == prior[id] && candidate < id) {
			low = mid + 1
		} else {
			high = mid
		}
	}
	return low
}

func encodeSplitRow(record any, previous []byte, carried []string) ([]byte, error) {
	var buf bytes.Buffer
	if err := toml.NewEncoder(&buf).Encode(record); err != nil {
		return nil, err
	}
	var known map[string]any
	if _, err := toml.Decode(buf.String(), &known); err != nil {
		return nil, err
	}
	// Include omitted known fields so clearing one does not preserve it as
	// an unknown field. Keep single-line extra scalars as the inline writer does.
	switch record.(type) {
	case splitMissionRecord:
		for key := range missionKnownTOMLKeys() {
			known[key] = nil
		}
	case splitCampaignRecord:
		for _, f := range reflect.VisibleFields(reflect.TypeOf(Campaign{})) {
			if key, _, _ := strings.Cut(f.Tag.Get("toml"), ","); key != "" && key != "-" {
				known[key] = nil
			}
		}
	}
	keys := make(map[string]bool, len(known))
	for key := range known {
		keys[key] = true
	}
	var extras strings.Builder
	for _, line := range carried {
		extras.WriteString(line + "\n")
	}
	for _, line := range strings.Split(string(previous), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") {
			break
		}
		if isUnknownMissionScalarLine(trimmed, keys) {
			extras.WriteString(line + "\n")
		}
	}
	raw := extras.String() + buf.String()
	var validate map[string]any
	if _, err := toml.Decode(raw, &validate); err != nil {
		return nil, err
	}
	return []byte(raw), nil
}
