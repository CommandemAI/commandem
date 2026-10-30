package cliupdate

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMaintenanceJournalHealthyAtomicReplaceAndPermanentLocks(t *testing.T) {
	requireMaintenancePlatform(t)
	root := maintenanceTestRoot(t)
	lease, err := AcquireUpdate(root, "grok")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lease.Close() })
	lockBefore, err := os.Lstat(filepath.Join(root, "agent-grok.lock"))
	if err != nil {
		t.Fatal(err)
	}
	first := []byte(`{"old_version":"1.0.62","rollback":{"version":"1.0.62"}}`)
	second := []byte(`{"old_version":"1.0.70","rollback":{"version":"1.0.70"}}`)
	if err := WriteMaintenanceRecord(root, "grok", first); err != nil {
		t.Fatal(err)
	}
	before, err := os.Lstat(filepath.Join(root, "agent-grok.json"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := ReadMaintenanceRecord(root, "grok")
	if err != nil || !bytes.Equal(got, first) {
		t.Fatal("first durable receipt not read exactly")
	}
	if err := WriteMaintenanceRecord(root, "grok", second); err != nil {
		t.Fatal(err)
	}
	after, err := os.Lstat(filepath.Join(root, "agent-grok.json"))
	if err != nil {
		t.Fatal(err)
	}
	if os.SameFile(before, after) || after.Mode().Perm() != 0600 {
		t.Fatal("record was not privately replaced through a new inode")
	}
	got, err = ReadMaintenanceRecord(root, "grok")
	if err != nil || !bytes.Equal(got, second) {
		t.Fatal("replaced durable receipt not read exactly")
	}
	lockAfter, err := os.Lstat(filepath.Join(root, "agent-grok.lock"))
	if err != nil || !os.SameFile(lockBefore, lockAfter) {
		t.Fatal("journal changed permanent lock inode")
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 3 {
		t.Fatal("journal left a temporary file or removed a lock")
	}
	closeMaintenance(t, lease)
}

func TestMaintenanceJournalMissingReadCreatesNothing(t *testing.T) {
	requireMaintenancePlatform(t)
	root := maintenanceTestRoot(t)
	data, err := ReadMaintenanceRecord(root, "grok")
	if data != nil || !errors.Is(err, os.ErrNotExist) || !errors.Is(err, ErrMaintenanceRecordMissing) {
		t.Fatal("missing receipt became successful empty record")
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 0 {
		t.Fatal("read created a file")
	}
	absent := filepath.Join(root, "absent")
	if _, err := ReadMaintenanceRecord(absent, "grok"); err == nil {
		t.Fatal("missing root admitted")
	}
	if _, err := os.Lstat(absent); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("read created root")
	}
}

func TestMaintenanceJournalJSONOpposites(t *testing.T) {
	root := maintenanceTestRoot(t)
	for _, data := range [][]byte{nil, []byte(`null`), []byte(`[]`), []byte(`true`), []byte(`{"v":1}{"v":2}`), []byte(`{"v":1,"v":2}`), []byte(`{"v":`), []byte("{\"v\":\"\xff\"}"), bytes.Repeat([]byte("x"), MaxMaintenanceRecordBytes+1)} {
		if err := WriteMaintenanceRecord(root, "grok", data); !errors.Is(err, ErrMaintenanceRecordInvalid) {
			t.Fatal("invalid/oversized JSON object admitted")
		}
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 0 {
		t.Fatal("rejected JSON created journal artifacts")
	}
}

func TestMaintenanceJournalExactLimitAdmittedOverflowPreserved(t *testing.T) {
	requireMaintenancePlatform(t)
	root := maintenanceTestRoot(t)
	base := []byte(`{"v":true}`)
	exact := append(append([]byte(nil), base...), bytes.Repeat([]byte(" "), MaxMaintenanceRecordBytes-len(base))...)
	if err := WriteMaintenanceRecord(root, "grok", exact); err != nil {
		t.Fatal(err)
	}
	got, err := ReadMaintenanceRecord(root, "grok")
	if err != nil || !bytes.Equal(got, exact) {
		t.Fatal("exact64KiB admitted object did not round-trip")
	}
	if err := WriteMaintenanceRecord(root, "grok", append(exact, ' ')); !errors.Is(err, ErrMaintenanceRecordInvalid) {
		t.Fatal("overflow object admitted")
	}
	got, err = ReadMaintenanceRecord(root, "grok")
	if err != nil || !bytes.Equal(got, exact) {
		t.Fatal("overflow changed prior receipt")
	}
}

func TestMaintenanceJournalMalformedReadPreservesBytes(t *testing.T) {
	requireMaintenancePlatform(t)
	root := maintenanceTestRoot(t)
	path := filepath.Join(root, "agent-grok.json")
	for _, data := range [][]byte{[]byte(`{"private":"fixture",`), []byte(`{"version":1,"version":2}`), bytes.Repeat([]byte("x"), MaxMaintenanceRecordBytes+1)} {
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		before, err := os.Lstat(path)
		if err != nil {
			t.Fatal(err)
		}
		got, err := ReadMaintenanceRecord(root, "grok")
		if err == nil || got != nil {
			t.Fatal("malformed record became valid")
		}
		after, readErr := os.ReadFile(path)
		if readErr != nil || !bytes.Equal(after, data) {
			t.Fatal("read repaired or rewrote malformed input")
		}
		info, err := os.Lstat(path)
		if err != nil || !os.SameFile(before, info) {
			t.Fatal("read replaced malformed inode")
		}
	}
}

func TestMaintenanceJournalInvalidIDsNoFilesOrPrivateErrors(t *testing.T) {
	root := maintenanceTestRoot(t)
	for _, id := range []string{"", "local", "acp:fixture", "Grok", "../grok", "grok/private"} {
		if err := WriteMaintenanceRecord(root, id, []byte(`{"private":"fixture-content"}`)); !errors.Is(err, ErrMaintenanceRecordInvalid) || strings.Contains(err.Error(), "fixture-content") {
			t.Fatal("invalid target admitted or error leaked content")
		}
		if data, err := ReadMaintenanceRecord(root, id); !errors.Is(err, ErrMaintenanceRecordInvalid) || data != nil {
			t.Fatal("invalid read target admitted")
		}
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 0 {
		t.Fatal("invalid agent changed root")
	}
}
