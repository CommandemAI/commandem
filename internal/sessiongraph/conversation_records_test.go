package sessiongraph

import (
	"errors"
	"io"
	"strings"
	"testing"
)

func TestConversationRecordScannerContinuesAndLabelsPhysicalRecords(t *testing.T) {
	raw := "first\r\n\n" + strings.Repeat("x", 200000) + "\nlast"
	sc := NewConversationRecordScanner(strings.NewReader(raw), 128*1024)
	var got []string
	for sc.Scan() {
		got = append(got, string(sc.Bytes()))
	}
	if sc.Err() != nil || strings.Join(got, "|") != "first||last" {
		t.Fatalf("records=%v err=%v", got, sc.Err())
	}
	omitted := sc.Omissions()
	if omitted == nil || omitted.OversizedRecords != 1 || len(omitted.RecordPositions) != 1 || omitted.RecordPositions[0] != 3 || omitted.LogicalTurnPositions != "unknown" {
		t.Fatalf("omissions=%+v", omitted)
	}
	if cap(sc.buffer) > 2*128*1024 {
		t.Fatalf("retained buffer capacity=%d", cap(sc.buffer))
	}
}

func TestConversationRecordScannerBoundsOmissionMetadataAndFinalRecord(t *testing.T) {
	sc := NewConversationRecordScanner(strings.NewReader(strings.Repeat(strings.Repeat("x", 32)+"\n", 1001)+strings.Repeat("x", 32)), 16)
	for sc.Scan() {
		t.Fatal("oversized record yielded searchable bytes")
	}
	omitted := sc.Omissions()
	if sc.Err() != nil || omitted == nil || omitted.OversizedRecords != 1002 || len(omitted.RecordPositions) != 1000 || !omitted.RecordPositionsTruncated || omitted.RecordPositions[999] != 1000 {
		t.Fatalf("omission metadata not bounded: %+v err=%v", omitted, sc.Err())
	}
}

type conversationBrokenReader struct{}

func (conversationBrokenReader) Read([]byte) (int, error) {
	return 0, errors.New("synthetic read failure")
}

func TestConversationRecordScannerPreservesReadErrors(t *testing.T) {
	sc := NewConversationRecordScanner(io.MultiReader(strings.NewReader("healthy\n"), conversationBrokenReader{}), 16)
	if !sc.Scan() || string(sc.Bytes()) != "healthy" {
		t.Fatal("healthy prefix missing")
	}
	if sc.Scan() || sc.Err() == nil || sc.Omissions() != nil {
		t.Fatalf("read error hidden: %v", sc.Err())
	}
}

func TestConversationRecordScannerKeepsExistingRecordBoundary(t *testing.T) {
	for _, tc := range []struct {
		raw     string
		skipped bool
	}{
		{strings.Repeat("x", 15) + "\n", false},
		{strings.Repeat("x", 16) + "\n", true},
		{strings.Repeat("x", 15), false},
		{strings.Repeat("x", 16), true},
	} {
		sc := NewConversationRecordScanner(strings.NewReader(tc.raw), 16)
		got := sc.Scan()
		if got == tc.skipped || sc.Err() != nil || (sc.Omissions() != nil) != tc.skipped {
			t.Fatalf("record_bytes=%d searchable=%t omissions=%+v", len(tc.raw), got, sc.Omissions())
		}
	}
}
