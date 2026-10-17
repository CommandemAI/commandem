package privacy

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const scanReadBudgetMarker = "READ_BUDGET_SENTINEL\n"

type scanReadBudgetObservation struct {
	Attempts int `json:"read_attempts"`
	Bytes    int `json:"returned_bytes"`
}

// Only the private, pinned source overlay writes these fixed-category integer
// events. There is no observer hook or counter API in production scan.go.
func readScanReadBudgetObservation(t *testing.T, path string) scanReadBudgetObservation {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal("INVALID passive read observer receipt missing")
	}
	var got scanReadBudgetObservation
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) == 0 || len(lines)%2 != 0 {
		t.Fatal("INVALID passive read observer event count")
	}
	for i, line := range lines {
		t.Logf("READ_BUDGET_EVENT %s", line)
		parts := strings.Fields(line)
		if len(parts) != 2 {
			t.Fatal("INVALID passive read observer encoding")
		}
		n, err := strconv.Atoi(parts[1])
		if err != nil || n < 0 {
			t.Fatal("INVALID passive read observer integer")
		}
		if i%2 == 0 {
			if parts[0] != "attempt" || n != 1 {
				t.Fatal("INVALID passive read observer attempt")
			}
			got.Attempts++
		} else {
			if parts[0] != "bytes" {
				t.Fatal("INVALID passive read observer byte event")
			}
			got.Bytes += n
		}
	}
	return got
}

func TestPrivacyScanReadBudget(t *testing.T) {
	instrumented := os.Getenv("COMMANDEM_PRIVACY_BUDGET_INSTRUMENTED") == "1"
	for _, tc := range []struct {
		name          string
		bodies        []string
		maxFiles      int
		maxBytes      int64
		wantFiles     int
		wantBytes     int64
		wantFindings  int
		wantTruncated bool
		wantObserved  scanReadBudgetObservation
	}{
		{
			name: "binary_consumes_file_attempt", bodies: []string{"\x00bbbbbbb", "\x00bbbbbbb", scanReadBudgetMarker},
			maxFiles: 1, maxBytes: 128, wantTruncated: true,
			wantObserved: scanReadBudgetObservation{Attempts: 1, Bytes: 8},
		},
		{
			name: "binary_consumes_byte_budget", bodies: []string{"\x00bbbbbbbbb", scanReadBudgetMarker},
			maxFiles: 8, maxBytes: 8, wantTruncated: true,
			wantObserved: scanReadBudgetObservation{Attempts: 1, Bytes: 9},
		},
		{
			name: "binary_prefixes_share_one_global_probe", bodies: []string{"\x00bbbbbbbb", "\x00bbbbbbbb", scanReadBudgetMarker},
			maxFiles: 8, maxBytes: 16, wantTruncated: true,
			wantObserved: scanReadBudgetObservation{Attempts: 2, Bytes: 17},
		},
		{
			name: "healthy_regular_text", bodies: []string{scanReadBudgetMarker, scanReadBudgetMarker},
			maxFiles: 2, maxBytes: 128, wantFiles: 2, wantBytes: int64(2 * len(scanReadBudgetMarker)), wantFindings: 2,
			wantObserved: scanReadBudgetObservation{Attempts: 2, Bytes: 2 * len(scanReadBudgetMarker)},
		},
		{
			name: "text_exact_byte_boundary", bodies: []string{scanReadBudgetMarker},
			maxFiles: 1, maxBytes: int64(len(scanReadBudgetMarker)), wantFiles: 1, wantBytes: int64(len(scanReadBudgetMarker)), wantFindings: 1,
			wantObserved: scanReadBudgetObservation{Attempts: 1, Bytes: len(scanReadBudgetMarker)},
		},
		{
			name: "text_single_truncation_probe", bodies: []string{scanReadBudgetMarker + "X"},
			maxFiles: 1, maxBytes: int64(len(scanReadBudgetMarker)), wantFiles: 1, wantBytes: int64(len(scanReadBudgetMarker)), wantFindings: 1, wantTruncated: true,
			wantObserved: scanReadBudgetObservation{Attempts: 1, Bytes: len(scanReadBudgetMarker) + 1},
		},
		{
			name: "short_binary_then_text_within_budget", bodies: []string{"\x00b", scanReadBudgetMarker},
			maxFiles: 2, maxBytes: 64, wantFiles: 1, wantBytes: int64(len(scanReadBudgetMarker)), wantFindings: 1,
			wantObserved: scanReadBudgetObservation{Attempts: 2, Bytes: 2 + len(scanReadBudgetMarker)},
		},
		{
			name: "binary_only_exact_boundary", bodies: []string{"\x00bbbbbbb"},
			maxFiles: 1, maxBytes: 8,
			wantObserved: scanReadBudgetObservation{Attempts: 1, Bytes: 8},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			receipt := filepath.Join(t.TempDir(), "read-observations.txt")
			t.Setenv("COMMANDEM_PRIVACY_BUDGET_RECEIPT", receipt)
			paths := make([]string, len(tc.bodies))
			for i, body := range tc.bodies {
				paths[i] = string(rune('a'+i)) + ".fixture"
				if err := os.WriteFile(filepath.Join(root, paths[i]), []byte(body), 0600); err != nil {
					t.Fatal("INVALID read-budget fixture file")
				}
			}
			result, err := ScanProject(root, ProjectPolicy{SensitivePatterns: []string{"^READ_BUDGET_SENTINEL$"}}, ScanOptions{Paths: paths, MaxFiles: tc.maxFiles, MaxBytes: tc.maxBytes})
			if err != nil {
				t.Fatal("INVALID read-budget scanner refusal")
			}
			public := struct {
				Files     int   `json:"files_scanned"`
				Bytes     int64 `json:"bytes_scanned"`
				Findings  int   `json:"findings"`
				Truncated bool  `json:"truncated"`
			}{result.FilesScanned, result.BytesScanned, len(result.Findings), result.Truncated}
			encoded, _ := json.Marshal(public)
			t.Logf("READ_BUDGET_PUBLIC %s", encoded)
			if instrumented {
				observed := readScanReadBudgetObservation(t, receipt)
				b, _ := json.Marshal(observed)
				t.Logf("READ_BUDGET_OBSERVED %s", b)
				if observed.Attempts > tc.maxFiles || int64(observed.Bytes) > tc.maxBytes+1 {
					t.Errorf("physical read bound exceeded: attempts=%d bytes=%d; max attempts=%d bytes=%d", observed.Attempts, observed.Bytes, tc.maxFiles, tc.maxBytes+1)
				}
				if observed != tc.wantObserved {
					t.Errorf("physical read delivery differs: attempts=%d bytes=%d; want attempts=%d bytes=%d", observed.Attempts, observed.Bytes, tc.wantObserved.Attempts, tc.wantObserved.Bytes)
				}
			}
			if result.FilesScanned != tc.wantFiles || result.BytesScanned != tc.wantBytes || len(result.Findings) != tc.wantFindings || result.Counts["operator_pattern"] != tc.wantFindings || result.Truncated != tc.wantTruncated {
				t.Errorf("public read-budget result differs: files=%d bytes=%d findings=%d truncated=%t; want files=%d bytes=%d findings=%d truncated=%t", result.FilesScanned, result.BytesScanned, len(result.Findings), result.Truncated, tc.wantFiles, tc.wantBytes, tc.wantFindings, tc.wantTruncated)
			}
			for _, finding := range result.Findings {
				if finding.Kind != "configured_pattern" || finding.Line != 1 {
					t.Error("healthy text did not reach the unchanged scanner")
				}
			}
		})
	}
}
