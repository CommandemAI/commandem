//go:build !darwin && !linux

package privacyreceipt

import (
	"errors"
	"os"
	"testing"
)

func TestOverrideAuditUnsupportedPlatformDoesNotWrite(t *testing.T) {
	root := t.TempDir()
	t.Setenv("COMMANDEM_HOME", root)
	// The primitive is unavailable before it opens or creates state. The record
	// API's schema validation is tested on enabled platforms separately.
	err := appendOverrideAuthorizationAt(root+"/audit", []byte("{}"), defaultOverrideAuditOps())
	var typed *OverrideAuditError
	if !errors.As(err, &typed) || typed.Stage != "unsupported" || typed.MayHaveAppended {
		t.Fatalf("unsupported persistence admitted: %v", err)
	}
	entries, e := os.ReadDir(root)
	if e != nil || len(entries) != 0 {
		t.Fatalf("unsupported persistence wrote state: %v %d", e, len(entries))
	}
}
