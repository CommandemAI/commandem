package squadron

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ListReadOnly returns every parseable record, newest first, without writing
// anything: no handle backfill and no quarantine of a corrupt file (List does
// both). skipped counts files that could not be read, so a caller can say its
// view is partial. Status surfaces use this; writers keep using List.
func (st *Store) ListReadOnly() (out []*Squadron, skipped int, err error) {
	entries, err := os.ReadDir(st.dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, fmt.Errorf("squadron: list %s: %w", st.dir, err)
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".json") || !IsID(strings.TrimSuffix(name, ".json")) {
			continue
		}
		b, rerr := os.ReadFile(filepath.Join(st.dir, name))
		var s Squadron
		if rerr != nil || json.Unmarshal(b, &s) != nil || !IsID(s.ID) {
			skipped++
			continue
		}
		if s.Members == nil {
			s.Members = []Member{}
		}
		out = append(out, &s)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID > out[j].ID
	})
	return out, skipped, nil
}
