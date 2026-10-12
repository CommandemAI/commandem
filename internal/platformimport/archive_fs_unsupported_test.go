//go:build !darwin && !linux

package platformimport

import (
	"errors"
	"testing"
)

func TestPrivateArchiveUnsupportedPlatformRefuses(t *testing.T) {
	_, err := NewArchiveStore(t.TempDir())
	var refusal *ValidationError
	if !errors.As(err, &refusal) || refusal.Code != "storage_platform" {
		t.Fatal("unqualified platform did not categorically refuse archive storage")
	}
}
