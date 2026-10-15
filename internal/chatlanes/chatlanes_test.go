package chatlanes

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

func readFixture(t *testing.T, data []byte) (Snapshot, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "chat_processes.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	result, readErr := Read(path)
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("read changed ledger bytes: %v", err)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 || entries[0].Name() != "chat_processes.json" {
		t.Fatalf("read created/quarantined state: entries=%v err=%v", entries, err)
	}
	return result, readErr
}

func requireSnapshotArrays(t *testing.T, snapshot Snapshot) {
	t.Helper()
	if snapshot.SchemaVersion != 1 || snapshot.Lanes == nil || snapshot.Warnings == nil || len(snapshot.Limits) == 0 {
		t.Fatalf("snapshot contract missing named arrays/version/limits: %#v", snapshot)
	}
}

func TestReadLegacyIdentityAndUnknownMetadata(t *testing.T) {
	snapshot, err := readFixture(t, []byte(`[{"pid":321,"lstart":"Wed Oct 14 17:00:00 2026","project":"Fixture","agent":"codex","ownerPid":123,"ownerLstart":"legacy owner birth","preferenceKey":"Fixture\u0001secondary"}]`))
	if err != nil || snapshot.SourceStatus != SourceAvailable || len(snapshot.Lanes) != 1 || len(snapshot.Warnings) != 0 {
		t.Fatalf("legacy ledger: snapshot=%#v err=%v", snapshot, err)
	}
	requireSnapshotArrays(t, snapshot)
	entry := snapshot.Lanes[0]
	if entry.PID == nil || *entry.PID != 321 || entry.OwnerPID == nil || *entry.OwnerPID != 123 || entry.Lstart == nil || *entry.Lstart != "Wed Oct 14 17:00:00 2026" || entry.OwnerLstart == nil || *entry.OwnerLstart != "legacy owner birth" {
		t.Fatalf("legacy process identity was parsed as time or altered: %#v", entry)
	}
	if entry.Project == nil || *entry.Project != "Fixture" || entry.Agent == nil || *entry.Agent != "codex" || entry.PreferenceKey == nil || *entry.PreferenceKey != "Fixture\x01secondary" {
		t.Fatalf("legacy project/tab identity changed: %#v", entry)
	}
	if entry.State != "unknown" || entry.Address != nil || entry.SessionID != nil || entry.LastTurnEnd != nil || entry.Preview != nil {
		t.Fatalf("legacy identity invented lane/turn metadata: %#v", entry)
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &object); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"schema_version", "source_status", "lanes", "warnings", "limits"} {
		if _, present := object[key]; !present {
			t.Errorf("snapshot JSON lacks %s", key)
		}
	}
	var lanes []map[string]any
	if err := json.Unmarshal(object["lanes"], &lanes); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"address", "session_id", "last_turn_end", "preview"} {
		if value, present := lanes[0][key]; !present || value != nil {
			t.Errorf("unknown %s must encode null, got %#v present=%v", key, value, present)
		}
	}
}

func TestReadNewStatesPreservesOrderDuplicatesAndExactMetadata(t *testing.T) {
	address := "codex@12345678-1234-1234-1234-123456789abc"
	rows := []map[string]any{}
	for _, state := range []string{"idle", "awaiting-approval", "busy", "idle"} {
		rows = append(rows, map[string]any{
			"pid": 9, "project": "Fixture", "agent": "codex", "address": address,
			"session_id": "provider-session-fixture", "state": state,
			"last_turn_end": "2026-10-15T12:34:56.123456789+02:00", "preview": "stored preview",
			"future_field": map[string]any{"ignored": true},
		})
	}
	data, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := readFixture(t, data)
	if err != nil || snapshot.SourceStatus != SourceAvailable || len(snapshot.Lanes) != len(rows) || len(snapshot.Warnings) != 0 {
		t.Fatalf("new ledger: snapshot=%#v err=%v", snapshot, err)
	}
	for index, entry := range snapshot.Lanes {
		if entry.State != rows[index]["state"] || entry.Address == nil || *entry.Address != address || entry.SessionID == nil || *entry.SessionID != "provider-session-fixture" || entry.LastTurnEnd == nil || *entry.LastTurnEnd != "2026-10-15T12:34:56.123456789+02:00" || entry.Preview == nil || *entry.Preview != "stored preview" {
			t.Errorf("entry %d reordered, deduplicated, normalized or inferred: %#v", index, entry)
		}
	}
}

func TestReadMixedMalformedRowsAndFieldsKeepsGoodSiblings(t *testing.T) {
	data := []byte(`[{"pid":1,"project":"first"},42,{"pid":"PRIVATE_SENTINEL","project":false,"agent":"codex","ownerPid":1.5,"address":"PRIVATE_SENTINEL","session_id":[],"state":"PRIVATE_SENTINEL","last_turn_end":"PRIVATE_SENTINEL","preview":{}},{"pid":4,"project":"last","state":"busy"},null,[]]`)
	snapshot, err := readFixture(t, data)
	if err != nil || snapshot.SourceStatus != SourceAvailable || len(snapshot.Lanes) != 3 {
		t.Fatalf("malformed rows erased good siblings: snapshot=%#v err=%v", snapshot, err)
	}
	if snapshot.Lanes[0].Project == nil || *snapshot.Lanes[0].Project != "first" || snapshot.Lanes[2].Project == nil || *snapshot.Lanes[2].Project != "last" || snapshot.Lanes[2].State != "busy" {
		t.Fatalf("good sibling identity/order lost: %#v", snapshot.Lanes)
	}
	broken := snapshot.Lanes[1]
	if broken.PID != nil || broken.Project != nil || broken.OwnerPID != nil || broken.Address != nil || broken.SessionID != nil || broken.State != "unknown" || broken.LastTurnEnd != nil || broken.Preview != nil || broken.Agent == nil || *broken.Agent != "codex" {
		t.Fatalf("malformed known fields were fabricated or good field lost: %#v", broken)
	}
	seen := map[string]bool{}
	for _, warning := range snapshot.Warnings {
		if warning.Index == nil || (*warning.Index != 1 && *warning.Index != 2 && *warning.Index != 4 && *warning.Index != 5) {
			t.Errorf("warning lost original array index: %#v", warning)
		}
		seen[warning.Field] = true
	}
	for _, field := range []string{"", "pid", "project", "ownerPid", "address", "session_id", "state", "last_turn_end", "preview"} {
		if !seen[field] {
			t.Errorf("malformed field/row %q lacks diagnostic", field)
		}
	}
	warnings, err := json.Marshal(snapshot.Warnings)
	if err != nil || strings.Contains(string(warnings), "PRIVATE_SENTINEL") {
		t.Fatalf("warnings contain input values: %s err=%v", warnings, err)
	}
}

func TestReadMissingNullAndWrongTypedFieldsRemainUnknown(t *testing.T) {
	snapshot, err := readFixture(t, []byte(`[{}, {"pid":null,"lstart":null,"project":null,"agent":null,"ownerPid":null,"ownerLstart":null,"preferenceKey":null,"address":null,"session_id":null,"state":null,"last_turn_end":null,"preview":null},{"pid":true,"lstart":1,"project":[],"agent":{},"ownerPid":"7","ownerLstart":false,"preferenceKey":2,"address":3,"session_id":false,"state":4,"last_turn_end":{},"preview":[]}]`))
	if err != nil || len(snapshot.Lanes) != 3 || len(snapshot.Warnings) != 12 {
		t.Fatalf("unknown/type treatment: lanes=%#v warnings=%#v err=%v", snapshot.Lanes, snapshot.Warnings, err)
	}
	for index, entry := range snapshot.Lanes {
		if !reflect.DeepEqual(entry, Entry{State: "unknown"}) {
			t.Errorf("entry %d invented missing/type-invalid metadata: %#v", index, entry)
		}
	}
	for _, warning := range snapshot.Warnings {
		if warning.Index == nil || *warning.Index != 2 || warning.Code != "invalid_type" {
			t.Errorf("type diagnostic leaked/reassigned source: %#v", warning)
		}
	}
}

func TestReadAddressGrammarAndRFC3339(t *testing.T) {
	for _, address := range []string{
		"codex@12345678-1234-1234-1234-123456789abc",
		"custom-provider:dev_1@12345678-1234-1234-1234-123456789abc",
		"Codex@12345678-1234-1234-1234-123456789abc",
		"codex@12345678-1234-1234-1234-123456789ABC", "codex", "", "codex@not-a-uuid",
		" codex@12345678-1234-1234-1234-123456789abc", "codex@12345678-1234-1234-1234-123456789abc\n",
	} {
		valid := address == "codex@12345678-1234-1234-1234-123456789abc" || strings.HasPrefix(address, "custom-provider:")
		data, _ := json.Marshal([]map[string]any{{"address": address}})
		snapshot, err := readFixture(t, data)
		if err != nil || len(snapshot.Lanes) != 1 || (snapshot.Lanes[0].Address != nil) != valid {
			t.Errorf("address grammar mismatch for synthetic fixture: snapshot=%#v err=%v", snapshot, err)
		}
		if !valid && (len(snapshot.Warnings) != 1 || snapshot.Warnings[0].Field != "address") {
			t.Errorf("invalid address lacks field-only diagnostic: %#v", snapshot.Warnings)
		}
	}
	for _, timestamp := range []string{"2026-10-15T12:34:56Z", "2026-10-15T12:34:56.123456789-04:00", "", "yesterday", "2026-13-40T99:00:00Z"} {
		valid := strings.HasPrefix(timestamp, "2026-10-15T")
		data, _ := json.Marshal([]map[string]any{{"last_turn_end": timestamp}})
		snapshot, err := readFixture(t, data)
		if err != nil || len(snapshot.Lanes) != 1 || (snapshot.Lanes[0].LastTurnEnd != nil) != valid {
			t.Errorf("timestamp parse treatment: snapshot=%#v err=%v", snapshot, err)
		} else if valid && *snapshot.Lanes[0].LastTurnEnd != timestamp {
			t.Error("valid timestamp representation was normalized")
		}
	}
}

func TestReadPreviewSanitizesControlsAndBoundsRunes(t *testing.T) {
	preview := " \n" + strings.Repeat("🙂", MaxPreviewRunes-2) + "\x1b\u2028\u202eTAIL"
	data, _ := json.Marshal([]map[string]any{{"preview": preview}})
	snapshot, err := readFixture(t, data)
	if err != nil || len(snapshot.Lanes) != 1 || snapshot.Lanes[0].Preview == nil {
		t.Fatalf("preview read: snapshot=%#v err=%v", snapshot, err)
	}
	value := *snapshot.Lanes[0].Preview
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) != MaxPreviewRunes || !strings.HasPrefix(value, strings.Repeat("🙂", MaxPreviewRunes-2)) {
		t.Fatalf("preview was byte-truncated or exceeds rune bound: %q", value)
	}
	for _, r := range value {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '\u2028' || r == '\u2029' {
			t.Fatalf("control/line separator survived preview sanitization: %q", value)
		}
	}
	codes := map[string]bool{}
	for _, warning := range snapshot.Warnings {
		if warning.Field != "preview" || warning.Index == nil || *warning.Index != 0 {
			t.Errorf("preview warning is not field/index-only: %#v", warning)
		}
		codes[warning.Code] = true
	}
	if !codes["sanitized"] || !codes["truncated"] {
		t.Fatalf("preview transformations were not disclosed: %#v", snapshot.Warnings)
	}
}

func TestReadMissingDiffersFromHealthyEmptyAndDoesNotCreateParents(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "still-absent", "chat_processes.json")
	missing, err := Read(path)
	if err != nil || missing.SourceStatus != SourceMissing || len(missing.Lanes) != 0 {
		t.Fatalf("missing source was not explicit: snapshot=%#v err=%v", missing, err)
	}
	requireSnapshotArrays(t, missing)
	if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
		t.Fatalf("read created absent parent: %v", err)
	}
	empty, err := readFixture(t, []byte(`[]`))
	if err != nil || empty.SourceStatus != SourceAvailable || len(empty.Lanes) != 0 || len(empty.Warnings) != 0 {
		t.Fatalf("healthy empty source: snapshot=%#v err=%v", empty, err)
	}
	requireSnapshotArrays(t, empty)
}

func TestReadRejectsInvalidSourcesWithoutRepairOrInputDiagnostics(t *testing.T) {
	for _, input := range [][]byte{nil, []byte(`null`), []byte(`{"PRIVATE_SENTINEL":true}`), []byte(`[{"project":"PRIVATE_SENTINEL"}`), []byte(`[] []`), []byte(`["PRIVATE_SENTINEL",]`)} {
		snapshot, err := readFixture(t, input)
		if err == nil || snapshot.SourceStatus != SourceInvalid || len(snapshot.Lanes) != 0 || strings.Contains(err.Error(), "PRIVATE_SENTINEL") {
			t.Errorf("invalid source hidden or diagnostic leaked input: snapshot=%#v err=%v", snapshot, err)
		}
		requireSnapshotArrays(t, snapshot)
	}
	root := t.TempDir()
	for _, path := range []string{"", root} {
		snapshot, err := Read(path)
		if err == nil || snapshot.SourceStatus != SourceInvalid || strings.Contains(err.Error(), root) {
			t.Errorf("unreadable/nonregular source lacks sanitized failure: snapshot=%#v err=%v", snapshot, err)
		}
	}
	parentFile := filepath.Join(root, "PRIVATE_PATH_SENTINEL")
	if err := os.WriteFile(parentFile, []byte(`[]`), 0o600); err != nil {
		t.Fatal(err)
	}
	snapshot, err := Read(filepath.Join(parentFile, "child"))
	if err == nil || snapshot.SourceStatus != SourceInvalid || strings.Contains(err.Error(), "PRIVATE_PATH_SENTINEL") {
		t.Errorf("OS error path leaked or became healthy: snapshot=%#v err=%v", snapshot, err)
	}
}

func TestReadByteAndRowLimitsHaveHealthyBoundaries(t *testing.T) {
	boundary := append([]byte(`[]`), bytes.Repeat([]byte{' '}, MaxFileBytes-2)...)
	snapshot, err := readFixture(t, boundary)
	if err != nil || snapshot.SourceStatus != SourceAvailable {
		t.Fatalf("exact byte bound refused: snapshot=%#v err=%v", snapshot, err)
	}
	snapshot, err = readFixture(t, append(boundary, ' '))
	if err == nil || snapshot.SourceStatus != SourceInvalid {
		t.Fatalf("oversize source presented as available: snapshot=%#v err=%v", snapshot, err)
	}
	rows := []byte("[" + strings.Repeat("{},", MaxRows-1) + "{}]")
	snapshot, err = readFixture(t, rows)
	if err != nil || snapshot.SourceStatus != SourceAvailable || len(snapshot.Lanes) != MaxRows {
		t.Fatalf("exact row bound refused: lanes=%d status=%s err=%v", len(snapshot.Lanes), snapshot.SourceStatus, err)
	}
	rows = []byte("[" + strings.Repeat("{},", MaxRows) + "{}]")
	snapshot, err = readFixture(t, rows)
	if err == nil || snapshot.SourceStatus != SourceInvalid || len(snapshot.Lanes) != 0 {
		t.Fatalf("row excess hidden/truncated as healthy: lanes=%d status=%s err=%v", len(snapshot.Lanes), snapshot.SourceStatus, err)
	}
}
