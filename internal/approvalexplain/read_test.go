//go:build darwin || linux

// No owner paths or journals are accessed.
package approvalexplain

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/interactionevents"
)

func TestReadSourceRegularIsReadOnlyAndPreservesSameKeyCandidates(t *testing.T) {
	dir := t.TempDir()
	allow := fixtureEvent("same-key", "allow", "desktop_chat")
	deny := allow
	deny.Outcome = "deny"
	data := fixtureBytes(t, allow, deny)
	path := fixtureFile(t, dir, data)
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal("INVALID: fixture stat failed")
	}
	result := ReadSource(dir, GoJournal, DefaultOptions(fixtureNow))
	if result.Coverage.Status != "readable" || result.Coverage.Incomplete || len(result.events) != 2 {
		t.Fatal("reader must preserve both contradictory candidates without metrics dedup")
	}
	if result.events[0].Outcome != "allow" || result.events[1].Outcome != "deny" {
		t.Fatal("reader altered candidate outcome/order")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, data) {
		t.Fatal("reader changed private journal bytes")
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode() != before.Mode() {
		t.Fatal("reader changed private journal mode")
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatal("reader created private state/locks")
	}
	encoded, err := json.Marshal(result)
	if err != nil || bytes.Contains(encoded, []byte("same-key")) || bytes.Contains(encoded, []byte("event_id")) {
		t.Fatal("ReadResult serialization exposed raw candidates")
	}
}

func TestReadSourceCapturedExtentDoesNotFollowDeliveredGrowth(t *testing.T) {
	dir := t.TempDir()
	original := fixtureBytes(t, fixtureEvent("before-growth", "allow", "desktop_chat"))
	path := fixtureFile(t, dir, original)
	options := DefaultOptions(fixtureNow)
	options.MaxBytes = 1024
	var captured int64
	result := readSource(dir, GoJournal, options, func(extent int64) {
		captured = extent
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
		if err != nil {
			t.Fatal("INVALID: could not deliver growth after capture")
		}
		growth := bytes.Repeat(fixtureBytes(t, fixtureEvent("after-growth", "deny", "desktop_chat")), 40)
		if _, err := f.Write(growth); err != nil {
			t.Fatal("INVALID: append delivery failed")
		}
		if err := f.Close(); err != nil {
			t.Fatal("INVALID: append fixture close failed")
		}
	})
	info, err := os.Stat(path)
	if err != nil || info.Size() <= captured {
		t.Fatal("INVALID: growth was not actually delivered")
	}
	if captured != int64(len(original)) || result.Coverage.BytesRead != captured || result.Coverage.BytesRead > options.MaxBytes {
		t.Fatal("reader consumed moving EOF instead of its captured physical extent")
	}
	if !result.Coverage.ChangedInRead || !result.Coverage.Incomplete {
		t.Fatal("delivered growth lost its uncertainty/coverage indication")
	}
	if len(result.events) != 1 || result.events[0].ID != "before-growth" {
		t.Fatal("reader incorporated appended candidates outside its captured extent")
	}
}

func TestReadSourceByteTailAndRowBudgetsHaveOppositeControls(t *testing.T) {
	dir := t.TempDir()
	var events []interactionevents.Event
	for index := 0; index < 8; index++ {
		events = append(events, fixtureEvent(fmt.Sprintf("row-%d", index), "allow", "desktop_chat"))
	}
	data := fixtureBytes(t, events...)
	fixtureFile(t, dir, data)
	options := DefaultOptions(fixtureNow)
	options.MaxRows = 2
	rows := ReadSource(dir, GoJournal, options)
	if len(rows.events) != 2 || rows.events[0].ID != "row-6" || rows.events[1].ID != "row-7" || rows.Coverage.OmittedRows != 6 || !rows.Coverage.Incomplete {
		t.Fatal("newest row budget or omitted-row coverage is wrong")
	}
	options.MaxRows = 8
	healthy := ReadSource(dir, GoJournal, options)
	if len(healthy.events) != 8 || healthy.Coverage.Incomplete {
		t.Fatal("healthy complete-file opposite failed")
	}
	options.MaxBytes = int64(len(data) / 2)
	tail := ReadSource(dir, GoJournal, options)
	if tail.Coverage.BytesRead > options.MaxBytes || tail.Coverage.OmittedBytes == 0 || !tail.Coverage.Incomplete {
		t.Fatal("physical tail budget or incomplete coverage is absent")
	}
	if len(tail.events) == 0 || tail.events[len(tail.events)-1].ID != "row-7" {
		t.Fatal("bounded newest complete row not retained")
	}
}

func TestReadSourceRejectsRootLeafSymlinkAndDirectoryWithRegularOpposite(t *testing.T) {
	for _, shape := range []string{"leaf-symlink", "root-symlink", "leaf-directory"} {
		t.Run(shape, func(t *testing.T) {
			dir, outside := t.TempDir(), t.TempDir()
			outsidePath := fixtureFile(t, outside, fixtureBytes(t, fixtureEvent("outside-canary", "allow", "desktop_chat")))
			switch shape {
			case "leaf-symlink":
				if err := os.Symlink(outsidePath, filepath.Join(dir, GoJournal.filename())); err != nil {
					t.Fatal("INVALID: private leaf symlink setup failed")
				}
			case "root-symlink":
				link := filepath.Join(dir, "linked-root")
				if err := os.Symlink(outside, link); err != nil {
					t.Fatal("INVALID: private root symlink setup failed")
				}
				dir = link
			case "leaf-directory":
				if err := os.Mkdir(filepath.Join(dir, GoJournal.filename()), 0o700); err != nil {
					t.Fatal("INVALID: private directory setup failed")
				}
			}
			result := ReadSource(dir, GoJournal, DefaultOptions(fixtureNow))
			if result.Coverage.Status != "refused" || len(result.events) != 0 {
				t.Fatal("special input was followed/read instead of refused")
			}
			opposite := ReadSource(outside, GoJournal, DefaultOptions(fixtureNow))
			if opposite.Coverage.Status != "readable" || len(opposite.events) != 1 {
				t.Fatal("actual regular-file opposite did not pass")
			}
		})
	}
}

func TestReadSourceMissingTornMalformedExpiredAndDuplicateJSONKeysRemainUncertain(t *testing.T) {
	for _, mode := range []string{"missing", "torn", "malformed", "expired", "duplicate-key", "oversized-row"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			options := DefaultOptions(fixtureNow)
			row := fixtureEvent("queried", "allow", "desktop_chat")
			switch mode {
			case "missing":
			case "torn":
				fixtureFile(t, dir, bytes.TrimSuffix(fixtureBytes(t, row), []byte{'\n'}))
			case "malformed":
				fixtureFile(t, dir, []byte("{MALFORMED_CANARY\n"))
			case "expired":
				row.ObservedAt = fixtureNow.Add(-interactionevents.DefaultRetention - 1)
				fixtureFile(t, dir, fixtureBytes(t, row))
			case "duplicate-key":
				encoded := strings.TrimSuffix(string(fixtureBytes(t, row)), "\n")
				fixtureFile(t, dir, []byte(strings.TrimSuffix(encoded, "}")+",\"outcome\":\"deny\"}\n"))
			case "oversized-row":
				options.MaxBytes = 64
				fixtureFile(t, dir, fixtureBytes(t, row))
			}
			result := ReadSource(dir, GoJournal, options)
			if len(result.events) != 0 || !result.Coverage.Incomplete {
				t.Fatal("unavailable/incomplete evidence became a candidate")
			}
			out := Project("queried", []ReadResult{result})
			if out.State != "unobserved" || !out.Incomplete {
				t.Fatal("incomplete evidence invented an observed owner/outcome")
			}
			encoded, _ := json.Marshal(out)
			if bytes.Contains(encoded, []byte(dir)) || bytes.Contains(encoded, []byte("MALFORMED_CANARY")) {
				t.Fatal("raw path or malformed payload leaked")
			}
		})
	}
}

func TestReadSourceRetainsIdenticalDuplicatesForProjectionOnly(t *testing.T) {
	dir := t.TempDir()
	event := fixtureEvent("duplicate", "allow", "desktop_chat")
	fixtureFile(t, dir, fixtureBytes(t, event, event))
	result := ReadSource(dir, GoJournal, DefaultOptions(fixtureNow))
	if len(result.events) != 2 || !reflect.DeepEqual(result.events[0], result.events[1]) {
		t.Fatal("reader silently deduplicated candidates")
	}
	projected := Project("duplicate", []ReadResult{result})
	if projected.State != "resolved_allow" || projected.DuplicateRows != 1 {
		t.Fatal("identical healthy duplicate became a conflict")
	}
}
