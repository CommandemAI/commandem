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

func TestArchiveOperationInspectionUnsupportedPlatform(t *testing.T) {
	root := t.TempDir()
	store := &ArchiveStore{path: root}
	result, err := store.InspectOperation(context.Background(), strings.Repeat("a", 64))
	var refusal *ValidationError
	if !errors.As(err, &refusal) || refusal.Code != "storage_platform" || !reflect.DeepEqual(result, ArchiveOperationInspection{}) {
		t.Fatal("unqualified platform did not refuse inspection with a categorical error and zero result")
	}
	children, readErr := os.ReadDir(root)
	if readErr != nil || len(children) != 0 {
		t.Fatal("unsupported inspection created a lock, namespace or operation state")
	}
	calls := 0
	result, err = store.inspectOperation(nil, strings.Repeat("a", 64), archiveInspectionHooks{beforeIO: func() { calls++ }})
	if !errors.As(err, &refusal) || refusal.Code != "storage_cancelled" || calls != 0 || !reflect.DeepEqual(result, ArchiveOperationInspection{}) {
		t.Fatal("unsupported inspection bypassed pure context admission")
	}
}
