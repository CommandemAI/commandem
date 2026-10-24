package sessiongraph

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Supplemental treatment controls. The original four baseline methods remain
// byte-exact; these pin the new error identity, discarded partial values and
// explicit reusable parser epoch after the root qualifies its caller baseline.
func TestParseSessionIncompleteScanReturnsClosedErrorAndNoPartialFeatures(t *testing.T) {
	body := append(append([]byte(nil), parseScanBaselinePrefix(t)...), parseScanBaselineOversizedLine(t, "PRIVATE_RAW_UUID_CANARY")...)
	parseScanBaselineAssertRealScannerFailure(t, body, 3)
	path := parseScanBaselineWrite(t, "PRIVATE_TRANSCRIPT_PATH_CANARY.jsonl", body)
	parsed, err := ParseSession(path, "PRIVATE_SESSION_ID_CANARY")
	if !errors.Is(err, ErrIncompleteSessionScan) || err != ErrIncompleteSessionScan {
		t.Fatalf("incomplete scan lost its categorical error: %v", err)
	}
	if !reflect.DeepEqual(parsed, SessionData{}) {
		t.Fatalf("failed scan exposed partial admitted features: %+v", parsed)
	}
	if err.Error() != "sessiongraph: transcript feature scan incomplete" || strings.Contains(err.Error(), "PRIVATE_") || strings.Contains(err.Error(), path) {
		t.Fatalf("error exposed raw source metadata: %v", err)
	}
}

func TestParseSessionCompletePrefixParserEpochIsExplicit(t *testing.T) {
	if ClaudeFeatureParserRevision != "claude-v3-complete-prefix" || ClaudeFeatureParserRevision == "claude-v2" {
		t.Fatalf("complete-prefix parser epoch requires explicit review: %q", ClaudeFeatureParserRevision)
	}
}

func TestParseSessionOpenErrorRetainsExistingCause(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "not-present.jsonl")
	parsed, err := ParseSession(missing, "fixture")
	if !errors.Is(err, os.ErrNotExist) || errors.Is(err, ErrIncompleteSessionScan) || !reflect.DeepEqual(parsed, SessionData{}) {
		t.Fatalf("open failure changed meaning: parsed=%+v err=%v", parsed, err)
	}
}
