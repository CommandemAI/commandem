//go:build !darwin && !linux

package platformimport

import (
	"context"
	"errors"
	"testing"

	"github.com/CommandemAI/commandem/internal/privacy"
)

func TestArchiveSetupUnsupportedPlatformRefuses(t *testing.T) {
	// The platform helper refuses independently of native path grammar. Common
	// admission precedes it; a Unix spelling need not be canonical on Windows.
	receipt, err := setupArchiveRootOnPlatform(context.Background(), "/synthetic-selected-parent/archive", archiveSetupHooks{})
	var refusal *ValidationError
	if !errors.As(err, &refusal) || refusal.Code != "storage_platform" || receipt.Outcome != "not_created" || receipt.Created || receipt.Ready || receipt.BindingDigest != "" {
		t.Fatal("unqualified platform did not refuse with an empty setup effect receipt")
	}
	ioCalls := 0
	_, err = setupArchiveRoot(context.Background(), "/synthetic-selected-parent/archive", privacy.ModeIncognito, archiveSetupHooks{beforeIO: func() { ioCalls++ }})
	if !errors.As(err, &refusal) || refusal.Code != "storage_retention" || ioCalls != 0 {
		t.Fatal("unsupported platform bypassed common pure retention admission")
	}
}
