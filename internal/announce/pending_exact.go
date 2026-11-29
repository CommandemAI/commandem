package announce

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/support"
)

// PendingExactReceipts exposes storage, never provider acceptance. Inspect only
// bounded regular files; malformed notes are reported without repair or text.
func PendingExactReceipts(now time.Time, limit int) ([]ReceiptView, string) {
	out := []ReceiptView{}
	dir := support.InspectionPath("announce")
	files, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return out, "available"
	}
	if err != nil {
		return out, "unavailable"
	}
	status := "available"
	for i, file := range files {
		if i >= maxReceipts {
			status = "partial"
			break
		}
		if file.IsDir() || !strings.HasSuffix(file.Name(), ".json") {
			continue
		}
		raw, err := readReceiptDocument(filepath.Join(dir, file.Name()), maxStagedReceiptBytes)
		var note struct {
			ID string `json:"id"`
			To string `json:"to"`
		}
		if err != nil || json.Unmarshal(raw, &note) != nil {
			status = "partial"
			continue
		}
		if !ValidLaneAddress(note.To) {
			continue
		}
		if !validBoundedToken(note.ID, maxReceiptIDBytes) || sanitize(note.ID)+".json" != file.Name() {
			status = "partial"
			continue
		}
		view, err := LookupReceipt(note.ID, now)
		if err != nil {
			status = "partial"
			continue
		}
		if view.Lifecycle == ReceiptStaged && view.ResolvedAt == nil && view.Outcome == "" {
			out = append(out, view)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].StagedAt.Equal(out[j].StagedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].StagedAt.After(out[j].StagedAt)
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, status
}
