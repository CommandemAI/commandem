package matrixrefreshjournal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

func journalTestSupported(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("journal filesystem contract supported on Darwin/Linux only")
	}
}
func journalTestRoot(t *testing.T) string {
	t.Helper()
	journalTestSupported(t)
	return filepath.Join(t.TempDir(), "journal")
}
func journalTestRecord() Record {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	return Record{SchemaVersion: 1, StartedAt: start, EndedAt: start.Add(time.Second), DurationMS: 1000,
		Scope: "global", Caller: "graph_all", Origin: "unknown", Coverage: "partial_unknown", GraphResult: "returned", Reason: "none", ErrorClass: "none_observed",
		InventoryPublication: "published", ProjectionPublication: "published", Counts: Counts{Nodes: 2, Edges: 1, Projects: 1}}
}
func journalTestAppend(t *testing.T, root string, r Record) {
	t.Helper()
	if err := (Store{Root: root}).Append(context.Background(), r); err != nil {
		t.Fatal(err)
	}
}
func journalTestWrite(t *testing.T, root, leaf string, b []byte) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, leaf), b, 0600); err != nil {
		t.Fatal(err)
	}
}

type journalTestSnapshotEntry struct {
	Data     string
	Mode     os.FileMode
	Modified time.Time
}

func journalTestSnapshot(t *testing.T, root string) map[string]journalTestSnapshotEntry {
	t.Helper()
	out := map[string]journalTestSnapshotEntry{}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(root, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		out[entry.Name()] = journalTestSnapshotEntry{string(data), info.Mode(), info.ModTime()}
	}
	return out
}
func TestJournalRecordAdmission(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Record)
	}{
		{"schema", func(r *Record) { r.SchemaVersion = 2 }},
		{"zero_start", func(r *Record) { r.StartedAt = time.Time{} }},
		{"zero_end", func(r *Record) { r.EndedAt = time.Time{} }},
		{"reversed_times", func(r *Record) { r.EndedAt = r.StartedAt.Add(-time.Second) }},
		{"duration", func(r *Record) { r.DurationMS = -1 }},
	}
	for _, field := range []string{"Scope", "Caller", "Origin", "Coverage", "GraphResult", "Reason", "ErrorClass", "InventoryPublication", "ProjectionPublication"} {
		field := field
		cases = append(cases, struct {
			name   string
			mutate func(*Record)
		}{field, func(r *Record) { reflect.ValueOf(r).Elem().FieldByName(field).SetString("/synthetic/private-value") }})
	}
	typ := reflect.TypeOf(Counts{})
	for i := 0; i < typ.NumField(); i++ {
		index := i
		name := typ.Field(i).Name
		cases = append(cases, struct {
			name   string
			mutate func(*Record)
		}{name, func(r *Record) { reflect.ValueOf(&r.Counts).Elem().Field(index).SetInt(-1) }})
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := journalTestRoot(t)
			r := journalTestRecord()
			tc.mutate(&r)
			err := (Store{Root: root}).Append(context.Background(), r)
			var category *AppendError
			if !errors.As(err, &category) || category.Code != "invalid_record" || category.MayHaveAppended {
				t.Fatalf("invalid admission = %#v", err)
			}
			if strings.Contains(err.Error(), "synthetic") {
				t.Fatal("raw field escaped into error")
			}
			if _, err := os.Lstat(root); !os.IsNotExist(err) {
				t.Fatalf("invalid record created root: %v", err)
			}
		})
	}
}
func TestJournalAppendInspect(t *testing.T) {
	root := journalTestRoot(t)
	first := journalTestRecord()
	journalTestAppend(t, root, first)
	project := first
	project.Scope = "project"
	project.Caller = "graph_project"
	project.InventoryPublication = "not_applicable"
	project.ProjectionPublication = "not_applicable"
	project.EndedAt = project.EndedAt.Add(2 * time.Second)
	journalTestAppend(t, root, project)
	older := first
	older.StartedAt = first.StartedAt.Add(-time.Hour)
	older.EndedAt = first.EndedAt.Add(-time.Hour)
	journalTestAppend(t, root, older)
	before := journalTestSnapshot(t, root)
	got := Inspect(root)
	after := journalTestSnapshot(t, root)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("inspection changed journal bytes/modes/mtime")
	}
	if got.ReadState != "available" || !got.Complete || got.Exhaustive || got.ValidRecords != 3 || got.RecordsRead != 3 || got.InvalidRecords != 0 {
		t.Fatalf("inspection = %+v", got)
	}
	if got.LastGlobal == nil || !got.LastGlobal.EndedAt.Equal(first.EndedAt) || got.LastProject == nil || !got.LastProject.EndedAt.Equal(project.EndedAt) {
		t.Fatalf("latest = %+v %+v", got.LastGlobal, got.LastProject)
	}
	b, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(b, &obj); err != nil {
		t.Fatal(err)
	}
	if string(obj["exhaustive"]) != "false" {
		t.Fatal("explicit non-exhaustive qualification missing")
	}
	for _, key := range []string{"records", "recent", "rows"} {
		if _, ok := obj[key]; ok {
			t.Fatal("raw row list exported")
		}
	}
	for _, leaf := range []string{".lock", "current.jsonl"} {
		info, err := os.Stat(filepath.Join(root, leaf))
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatalf("private leaf %s: %v", leaf, err)
		}
	}
	info, err := os.Stat(root)
	if err != nil || info.Mode().Perm() != 0700 {
		t.Fatalf("private root: %v", err)
	}
}
func TestJournalInspectionAbsentAndMissingLock(t *testing.T) {
	root := journalTestRoot(t)
	got := Inspect(root)
	if got.ReadState != "absent" || got.Exhaustive {
		t.Fatalf("absent = %+v", got)
	}
	if _, err := os.Lstat(root); !os.IsNotExist(err) {
		t.Fatal("inspection created root")
	}
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	journalTestWrite(t, root, "current.jsonl", []byte("{}\n"))
	before := journalTestSnapshot(t, root)
	got = Inspect(root)
	if got.ReadState != "not_evaluated" || got.Complete || got.ValidRecords != 0 {
		t.Fatalf("missing lock = %+v", got)
	}
	if !reflect.DeepEqual(before, journalTestSnapshot(t, root)) {
		t.Fatal("missing lock inspection mutated")
	}
}
func TestJournalInspectionPartialTail(t *testing.T) {
	root := journalTestRoot(t)
	r := journalTestRecord()
	journalTestAppend(t, root, r)
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	data := append(append(append([]byte{}, b...), '\n'), []byte("{}\n")...)
	unterminated := r
	unterminated.EndedAt = r.EndedAt.Add(time.Hour)
	tail, err := json.Marshal(unterminated)
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, tail...) // valid JSON without a newline is still a partial row.
	journalTestWrite(t, root, "current.jsonl", data)
	before := journalTestSnapshot(t, root)
	got := Inspect(root)
	if got.ValidRecords != 1 || got.InvalidRecords != 1 || got.RecordsRead != 2 || got.PartialTailSegments != 1 || got.Complete || got.ReadState != "incomplete" || got.Reason != "partial_tail" {
		t.Fatalf("tail = %+v", got)
	}
	if got.LastGlobal == nil || !got.LastGlobal.EndedAt.Equal(r.EndedAt) {
		t.Fatal("unterminated row became latest")
	}
	if !reflect.DeepEqual(before, journalTestSnapshot(t, root)) {
		t.Fatal("partial-tail reader repaired data")
	}
}
func TestJournalRotation(t *testing.T) {
	t.Run("row_cap", func(t *testing.T) {
		root := journalTestRoot(t)
		r := journalTestRecord()
		journalTestAppend(t, root, r)
		journalTestWrite(t, root, "current.jsonl", bytes.Repeat([]byte("{}\n"), MaxSegmentRecords))
		journalTestAppend(t, root, r)
		got := Inspect(root)
		if got.ValidRecords != 1 || got.InvalidRecords != MaxSegmentRecords || got.RecordsRead != MaxSegmentRecords+1 {
			t.Fatalf("row cap = %+v", got)
		}
	})
	t.Run("byte_cap", func(t *testing.T) {
		root := journalTestRoot(t)
		r := journalTestRecord()
		journalTestAppend(t, root, r)
		row := append(bytes.Repeat([]byte("x"), 1023), '\n')
		journalTestWrite(t, root, "current.jsonl", bytes.Repeat(row, 256))
		journalTestAppend(t, root, r)
		got := Inspect(root)
		if got.ValidRecords != 1 || got.InvalidRecords != 256 {
			t.Fatalf("byte cap = %+v", got)
		}
		for _, leaf := range []string{"previous.jsonl", "current.jsonl"} {
			i, err := os.Stat(filepath.Join(root, leaf))
			if err != nil || i.Size() > MaxSegmentBytes {
				t.Fatalf("segment cap %s: %v", leaf, err)
			}
		}
	})
	t.Run("torn_tail", func(t *testing.T) {
		root := journalTestRoot(t)
		r := journalTestRecord()
		journalTestAppend(t, root, r)
		f, err := os.OpenFile(filepath.Join(root, "current.jsonl"), os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write([]byte("{\"schema_version\":")); err != nil {
			t.Fatal(err)
		}
		if err = f.Close(); err != nil {
			t.Fatal(err)
		}
		journalTestAppend(t, root, r)
		got := Inspect(root)
		if got.ValidRecords != 2 || got.PartialTailSegments != 1 {
			t.Fatalf("torn rotation = %+v", got)
		}
	})
}
func TestJournalCancellationDoesNotCreate(t *testing.T) {
	root := journalTestRoot(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, c := range []context.Context{nil, ctx} {
		if err := (Store{Root: root}).Append(c, journalTestRecord()); err == nil {
			t.Fatal("missing context refusal")
		}
		if _, err := os.Lstat(root); !os.IsNotExist(err) {
			t.Fatal("cancellation created root")
		}
	}
}
func TestJournalCrashLayoutPreviousOnly(t *testing.T) {
	root := journalTestRoot(t)
	journalTestAppend(t, root, journalTestRecord())
	if err := os.Rename(filepath.Join(root, "current.jsonl"), filepath.Join(root, "previous.jsonl")); err != nil {
		t.Fatal(err)
	}
	before := journalTestSnapshot(t, root)
	got := Inspect(root)
	if got.ValidRecords != 1 || got.LastGlobal == nil || got.Exhaustive {
		t.Fatalf("previous only = %+v", got)
	}
	if !reflect.DeepEqual(before, journalTestSnapshot(t, root)) {
		t.Fatal("crash layout reader created current")
	}
}

func TestJournalFullyPopulatedRecordFits(t *testing.T) {
	root := journalTestRoot(t)
	r := journalTestRecord()
	r.StartedAt = time.Date(2026, 1, 1, 0, 0, 0, 999999999, time.UTC)
	r.EndedAt = r.StartedAt.Add(time.Second)
	r.Scope = "project"
	r.Caller = "graph_project"
	r.Reason = "projection_inventory_mismatch"
	r.ErrorClass = "none_observed"
	r.InventoryPublication = "retained_previous"
	r.ProjectionPublication = "inventory_mismatch"
	r.Truncated = true
	value := reflect.ValueOf(&r.Counts).Elem()
	for i := 0; i < value.NumField(); i++ {
		value.Field(i).SetInt(123456)
	}
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) > MaxRecordBytes {
		t.Fatalf("fully populated producer record is %d bytes, limit %d", len(b), MaxRecordBytes)
	}
	journalTestAppend(t, root, r)
	got := Inspect(root)
	if got.ValidRecords != 1 || got.LastProject == nil || !reflect.DeepEqual(*got.LastProject, r) {
		t.Fatalf("fully populated observation lost: %+v", got)
	}
}

func TestJournalMaximumClosedRecordFits(t *testing.T) {
	root := journalTestRoot(t)
	r := journalTestRecord()
	r.StartedAt = time.Date(9999, 1, 1, 0, 0, 0, 999999999, time.UTC)
	r.EndedAt = r.StartedAt.Add(time.Second)
	r.DurationMS = int64(^uint64(0) >> 1)
	r.Scope = "project"
	r.Caller = "label_pair_identity"
	r.Reason = "projection_inventory_mismatch"
	r.ErrorClass = "none_observed"
	r.InventoryPublication = "retained_previous"
	r.ProjectionPublication = "inventory_mismatch"
	value := reflect.ValueOf(&r.Counts).Elem()
	for i := 0; i < value.NumField(); i++ {
		value.Field(i).SetInt(int64(^uint(0) >> 1))
	}
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) > MaxRecordBytes {
		t.Fatalf("maximum closed record is %d bytes, limit %d", len(b), MaxRecordBytes)
	}
	journalTestAppend(t, root, r)
	if got := Inspect(root); got.ValidRecords != 1 || got.LastProject == nil || !reflect.DeepEqual(*got.LastProject, r) {
		t.Fatalf("maximum closed observation lost: %+v", got)
	}
}

func TestJournalMarshalFailureDoesNotCreate(t *testing.T) {
	root := journalTestRoot(t)
	r := journalTestRecord()
	r.StartedAt = time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)
	r.EndedAt = r.StartedAt.Add(time.Second)
	if !validRecord(r) {
		t.Fatal("fixture must reach JSON timestamp encoding")
	}
	if _, err := json.Marshal(r); err == nil {
		t.Fatal("unsupported JSON timestamp fixture did not discriminate")
	}
	err := (Store{Root: root}).Append(context.Background(), r)
	var category *AppendError
	if !errors.As(err, &category) || category.Code != "invalid_record" || category.MayHaveAppended {
		t.Fatalf("marshal failure = %#v", err)
	}
	if _, err := os.Lstat(root); !os.IsNotExist(err) {
		t.Fatal("marshal failure created root")
	}
}

func TestJournalSegmentLastByteFitsThenRotates(t *testing.T) {
	root := journalTestRoot(t)
	r := journalTestRecord()
	journalTestAppend(t, root, r)
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	lineBytes := len(b) + 1
	target := MaxSegmentBytes - lineBytes
	var prefix []byte
	for len(prefix)+1024 <= target {
		prefix = append(prefix, bytes.Repeat([]byte{'x'}, 1023)...)
		prefix = append(prefix, '\n')
	}
	if remaining := target - len(prefix); remaining > 0 {
		prefix = append(prefix, bytes.Repeat([]byte{'x'}, remaining-1)...)
		prefix = append(prefix, '\n')
	}
	if len(prefix) != target {
		t.Fatal("exact-fit fixture size incorrect")
	}
	journalTestWrite(t, root, "current.jsonl", prefix)
	journalTestAppend(t, root, r)
	info, err := os.Stat(filepath.Join(root, "current.jsonl"))
	if err != nil || info.Size() != MaxSegmentBytes {
		t.Fatalf("last fitting byte was not appended: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(root, "previous.jsonl")); !os.IsNotExist(err) {
		t.Fatal("exact-fit append rotated early")
	}
	journalTestAppend(t, root, r)
	current, err := os.Stat(filepath.Join(root, "current.jsonl"))
	if err != nil || current.Size() != int64(lineBytes) {
		t.Fatalf("next append did not start new segment: %v", err)
	}
	previous, err := os.Stat(filepath.Join(root, "previous.jsonl"))
	if err != nil || previous.Size() != MaxSegmentBytes {
		t.Fatalf("full segment not retained: %v", err)
	}
	if got := Inspect(root); got.ValidRecords != 2 {
		t.Fatalf("exact-fit observations lost: %+v", got)
	}
}

func TestJournalPoisonedRowsAreNotExposed(t *testing.T) {
	const canary = "synthetic-private-canary"
	base := journalTestRecord()
	raw, err := json.Marshal(base)
	if err != nil {
		t.Fatal(err)
	}
	var clean map[string]any
	if err := json.Unmarshal(raw, &clean); err != nil {
		t.Fatal(err)
	}
	var poisoned [][]byte
	for _, field := range []string{"scope", "caller", "origin", "coverage", "graph_result", "reason", "error_class", "inventory_publication", "projection_publication"} {
		row := map[string]any{}
		for k, v := range clean {
			row[k] = v
		}
		row[field] = canary
		b, err := json.Marshal(row)
		if err != nil {
			t.Fatal(err)
		}
		poisoned = append(poisoned, b)
	}
	var schema map[string]any
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	schema["schema_version"] = 2
	b, err := json.Marshal(schema)
	if err != nil {
		t.Fatal(err)
	}
	poisoned = append(poisoned, b)
	typ := reflect.TypeOf(Counts{})
	for i := 0; i < typ.NumField(); i++ {
		var row map[string]any
		if err := json.Unmarshal(raw, &row); err != nil {
			t.Fatal(err)
		}
		row["counts"].(map[string]any)[typ.Field(i).Tag.Get("json")] = -1
		b, err := json.Marshal(row)
		if err != nil {
			t.Fatal(err)
		}
		poisoned = append(poisoned, b)
	}
	var extra map[string]any
	if err := json.Unmarshal(raw, &extra); err != nil {
		t.Fatal(err)
	}
	extra["unexpected"] = canary
	b, err = json.Marshal(extra)
	if err != nil {
		t.Fatal(err)
	}
	poisoned = append(poisoned, b)
	root := journalTestRoot(t)
	journalTestAppend(t, root, base)
	journalTestWrite(t, root, "current.jsonl", append(bytes.Join(poisoned, []byte{'\n'}), '\n'))
	before := journalTestSnapshot(t, root)
	got := Inspect(root)
	if got.ValidRecords != 0 || got.InvalidRecords != len(poisoned) || got.RecordsRead != len(poisoned) || got.LastGlobal != nil || got.LastProject != nil || got.Complete || got.ReadState != "incomplete" || got.Reason != "invalid_records" {
		t.Fatalf("poison admission: %+v", got)
	}
	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(encoded, []byte(canary)) {
		t.Fatal("poisoned string exported through summary")
	}
	if !reflect.DeepEqual(before, journalTestSnapshot(t, root)) {
		t.Fatal("poisoned-row inspection mutated input")
	}
}

func TestJournalClosedEnums(t *testing.T) {
	cases := map[string][]string{
		"Scope":                 {"global", "project"},
		"Caller":                {"graph_all", "graph_project", "label_queue", "label_batch", "review_pack", "label_pair_identity"},
		"Origin":                {"unknown", "reader_planner", "reader_bridge", "reader_sessions"},
		"Coverage":              {"partial_unknown"},
		"GraphResult":           {"returned", "failed"},
		"Reason":                {"none", "registry_unavailable", "no_projects", "profile_inventory_unavailable", "index_lock_unavailable", "index_lock_not_acquired", "provider_root_inaccessible", "provider_root_unavailable", "provider_inventory_failed", "index_save_failed", "projection_lock_not_acquired", "projection_lock_unavailable", "projection_inventory_mismatch", "projection_save_failed", "unclassified"},
		"ErrorClass":            {"none_observed", "unavailable", "invalid", "io", "unknown", "cancelled", "deadline"},
		"InventoryPublication":  {"not_applicable", "not_attempted", "published", "retained_previous", "failed", "disabled"},
		"ProjectionPublication": {"not_applicable", "not_attempted", "published", "lock_not_acquired", "inventory_mismatch", "failed", "disabled"},
	}
	for field, values := range cases {
		for _, value := range values {
			t.Run(field+"/"+value, func(t *testing.T) {
				root := journalTestRoot(t)
				r := journalTestRecord()
				reflect.ValueOf(&r).Elem().FieldByName(field).SetString(value)
				journalTestAppend(t, root, r)
				if got := Inspect(root); got.ValidRecords != 1 {
					t.Fatalf("closed value lost: %+v", got)
				}
			})
		}
	}
}

func TestJournalRecordByteBoundary(t *testing.T) {
	r := journalTestRecord()
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) >= MaxRecordBytes {
		t.Fatal("boundary fixture has no padding room")
	}
	exact := append(append([]byte{}, b...), bytes.Repeat([]byte{' '}, MaxRecordBytes-len(b))...)
	if _, ok := decodeRecord(exact); !ok {
		t.Fatal("exact record cap rejected")
	}
	if _, ok := decodeRecord(append(exact, ' ')); ok {
		t.Fatal("cap+1 record admitted")
	}
	root := journalTestRoot(t)
	journalTestAppend(t, root, r)
	journalTestWrite(t, root, "current.jsonl", append(append(append([]byte{}, exact...), '\n'), append(exact, ' ', '\n')...))
	got := Inspect(root)
	if got.ValidRecords != 1 || got.InvalidRecords != 1 || got.Complete || got.ReadState != "incomplete" || got.Reason != "invalid_records" || got.LastGlobal == nil || !got.LastGlobal.EndedAt.Equal(r.EndedAt) {
		t.Fatalf("record byte boundary = %+v", got)
	}
}

func TestJournalRepeatedRolloverStaysBounded(t *testing.T) {
	root := journalTestRoot(t)
	r := journalTestRecord()
	journalTestAppend(t, root, r)
	for i := 0; i < 4; i++ {
		journalTestWrite(t, root, "current.jsonl", bytes.Repeat([]byte("{}\n"), MaxSegmentRecords))
		journalTestAppend(t, root, r)
		entries, err := os.ReadDir(root)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 3 {
			t.Fatalf("rollover %d retained %d leaves", i, len(entries))
		}
		got := Inspect(root)
		if got.RecordsRead != MaxSegmentRecords+1 || got.ValidRecords != 1 {
			t.Fatalf("rollover %d = %+v", i, got)
		}
	}
}

func TestJournalRowBoundary(t *testing.T) {
	t.Run("last_row_fits", func(t *testing.T) {
		root := journalTestRoot(t)
		r := journalTestRecord()
		journalTestAppend(t, root, r)
		journalTestWrite(t, root, "current.jsonl", bytes.Repeat([]byte("{}\n"), MaxSegmentRecords-1))
		journalTestAppend(t, root, r)
		got := Inspect(root)
		if got.RecordsRead != MaxSegmentRecords || got.ValidRecords != 1 || got.InvalidRecords != MaxSegmentRecords-1 {
			t.Fatalf("last row = %+v", got)
		}
		if _, err := os.Lstat(filepath.Join(root, "previous.jsonl")); !os.IsNotExist(err) {
			t.Fatal("last fitting row rotated early")
		}
	})
	t.Run("existing_cap_plus_one_refused", func(t *testing.T) {
		root := journalTestRoot(t)
		r := journalTestRecord()
		journalTestAppend(t, root, r)
		journalTestWrite(t, root, "current.jsonl", bytes.Repeat([]byte("{}\n"), MaxSegmentRecords+1))
		before := journalTestSnapshot(t, root)
		if err := (Store{Root: root}).Append(context.Background(), r); err == nil {
			t.Fatal("existing row overflow admitted")
		}
		got := Inspect(root)
		if got.ReadState != "incomplete" || got.Complete || got.Reason != "capacity" {
			t.Fatalf("row cap+1 = %+v", got)
		}
		if !reflect.DeepEqual(before, journalTestSnapshot(t, root)) {
			t.Fatal("existing row overflow repaired")
		}
	})
}

func TestJournalDoesNotCreateAncestors(t *testing.T) {
	journalTestSupported(t)
	parent := filepath.Join(t.TempDir(), "missing-parent")
	root := filepath.Join(parent, "journal")
	if err := (Store{Root: root}).Append(context.Background(), journalTestRecord()); err == nil {
		t.Fatal("missing ancestor silently created")
	}
	if _, err := os.Lstat(parent); !os.IsNotExist(err) {
		t.Fatal("append created ancestor")
	}
	if got := Inspect(root); got.ReadState != "absent" {
		t.Fatalf("missing ancestor = %+v", got)
	}
	if _, err := os.Lstat(parent); !os.IsNotExist(err) {
		t.Fatal("inspection created ancestor")
	}
}

type journalTestIO struct {
	n                  int
	writeErr, closeErr error
}

func (f journalTestIO) Write(b []byte) (int, error) {
	if f.n < 0 {
		return len(b), f.writeErr
	}
	return f.n, f.writeErr
}
func (f journalTestIO) Close() error { return f.closeErr }
func TestJournalUncertainWriteAndClose(t *testing.T) {
	for _, tc := range []struct {
		name string
		f    journalTestIO
	}{
		{"short_write", journalTestIO{n: 1}},
		{"write_error", journalTestIO{n: 0, writeErr: errors.New("synthetic-write-canary")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := writeLine(tc.f, []byte("bounded\n"))
			var category *AppendError
			if !errors.As(err, &category) || category.Code != "write" || !category.MayHaveAppended {
				t.Fatalf("uncertain write = %#v", err)
			}
			if strings.Contains(err.Error(), "canary") {
				t.Fatal("write error leaked")
			}
		})
	}
	var err error
	closeAppend(journalTestIO{closeErr: errors.New("synthetic-close-canary")}, &err, true)
	var category *AppendError
	if !errors.As(err, &category) || category.Code != "close" || !category.MayHaveAppended {
		t.Fatalf("uncertain close = %#v", err)
	}
	if strings.Contains(err.Error(), "canary") {
		t.Fatal("close error leaked")
	}
	if strings.Contains((&AppendError{Code: "synthetic-exported-code-canary", MayHaveAppended: true}).Error(), "canary") {
		t.Fatal("exported Code leaked")
	}
}
