//go:build !darwin && !linux

package matrixrefreshjournal

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func TestJournalUnsupportedPlatform(t *testing.T) {
	root := filepath.Join(t.TempDir(), "journal")
	err := (Store{Root: root}).Append(context.Background(), journalTestRecord())
	var category *AppendError
	if !errors.As(err, &category) || category.Code != "unsupported" || category.MayHaveAppended {
		t.Fatalf("unsupported append = %#v", err)
	}
	if got := Inspect(root); got.ReadState != "unsupported" || got.Complete || got.Exhaustive {
		t.Fatalf("unsupported read = %+v", got)
	}
}
