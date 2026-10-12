//go:build !darwin && !linux

package platformimport

import (
	"context"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestArchiveItemReadUnsupportedPlatform(t *testing.T) {
	root := t.TempDir()
	store := &ArchiveStore{path: root}
	got, err := store.ReadOperationItem(context.Background(), strings.Repeat("a", 64), 0)
	var refusal *ValidationError
	if !errors.As(err, &refusal) || refusal.Code != "storage_platform" || !reflect.DeepEqual(got, ArchiveItemRead{}) {
		t.Fatal("unqualified platform did not refuse exact-item reading with zero content")
	}
	children, err := os.ReadDir(root)
	if err != nil || len(children) != 0 {
		t.Fatal("unsupported read created archive or lock state")
	}
	calls := 0
	got, err = store.readOperationItem(context.Background(), strings.Repeat("a", 64), -1, archiveInspectionHooks{beforeIO: func() { calls++ }})
	if !errors.As(err, &refusal) || refusal.Code != "storage_index" || calls != 0 || !reflect.DeepEqual(got, ArchiveItemRead{}) {
		t.Fatal("unsupported exact-item read bypassed pure index admission")
	}
}
