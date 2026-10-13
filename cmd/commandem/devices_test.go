package main

import (
	"encoding/json"
	"io"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// deviceStore write-back is schema-ceiling guarded like the other state files:
// refuse to overwrite a file a newer binary wrote, stamp the current version
// otherwise.
func TestDeviceSchemaCeiling(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := saveDevices(&deviceStore{SchemaVersion: deviceSchemaVersion + 1}); err == nil {
		t.Fatal("expected refusal writing a newer-schema devices.json")
	}
	if err := saveDevices(&deviceStore{SchemaVersion: deviceSchemaVersion}); err != nil {
		t.Fatalf("current-schema save should succeed: %v", err)
	}
	if got, err := loadDevices(); err != nil || got.SchemaVersion != deviceSchemaVersion {
		t.Errorf("saved version = %d (err %v), want %d", got.SchemaVersion, err, deviceSchemaVersion)
	}
}

// capturePairListJSON runs pairList(true) and returns its stdout, like the
// os.Pipe pattern pair_test.go uses for cmdPair.
func capturePairListJSON(t *testing.T) []byte {
	t.Helper()
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	rc := pairList(true)
	_ = w.Close()
	os.Stdout = old
	out, _ := io.ReadAll(r)
	if rc != 0 {
		t.Fatalf("pairList(true) rc = %d, out = %s", rc, out)
	}
	return out
}

// 2026-10-13 fix: authenticate() used to write last_seen straight into
// devices.json on every request, which raced `pair --revoke`'s
// read-modify-write of that file. It now flushes to the SEPARATE
// device_lastseen.json, off the hot path. This asserts the visible
// contract end to end: a real authenticated request makes `pair --list
// --json` show a last_seen for that device.
func TestAuthenticateFlushesLastSeenForPairList(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	token, name, err := mintDeviceToken("iPhone")
	if err != nil {
		t.Fatalf("mintDeviceToken: %v", err)
	}

	old := lastSeenFlusher
	defer func() { lastSeenFlusher = old }()
	done := make(chan struct{})
	lastSeenFlusher = func(n string) {
		flushLastSeen(n)
		close(done)
	}

	a := newDeviceAuther()
	if !a.authenticate(token) {
		t.Fatal("authenticate failed for a just-minted device")
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("last-seen flush never ran")
	}

	out := capturePairListJSON(t)
	var m struct {
		Devices []struct {
			Name     string `json:"name"`
			LastSeen string `json:"last_seen"`
		} `json:"devices"`
	}
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatalf("pair --list --json output is not JSON: %v\n%s", err, out)
	}
	var found bool
	for _, d := range m.Devices {
		if d.Name == name {
			found = true
			if d.LastSeen == "" {
				t.Errorf("device %q has empty last_seen after an authenticated request", name)
			}
		}
	}
	if !found {
		t.Fatalf("device %q missing from pair --list --json: %s", name, out)
	}
}

// A second authenticated request for the same device within the 5-minute
// throttle window must neither call the flusher again nor touch
// device_lastseen.json on disk -- the whole point of the in-memory
// lastFlush throttle devices.go's authenticate() carries.
func TestLastSeenThrottledWithinFiveMinutes(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	token, _, err := mintDeviceToken("iPhone")
	if err != nil {
		t.Fatalf("mintDeviceToken: %v", err)
	}

	old := lastSeenFlusher
	defer func() { lastSeenFlusher = old }()
	var calls int32
	lastSeenFlusher = func(n string) {
		atomic.AddInt32(&calls, 1)
		flushLastSeen(n) // a real write; a throttle failure would show on disk too
	}

	a := newDeviceAuther()
	if !a.authenticate(token) {
		t.Fatal("authenticate 1 failed")
	}
	st1, err := os.Stat(lastSeenPath())
	if err != nil {
		t.Fatalf("expected device_lastseen.json to exist after the first authenticated request: %v", err)
	}

	if !a.authenticate(token) {
		t.Fatal("authenticate 2 failed")
	}
	st2, err := os.Stat(lastSeenPath())
	if err != nil {
		t.Fatalf("device_lastseen.json vanished between requests: %v", err)
	}

	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Errorf("lastSeenFlusher called %d times for two requests inside the 5-minute throttle, want 1", got)
	}
	if !st1.ModTime().Equal(st2.ModTime()) || st1.Size() != st2.Size() {
		t.Errorf("device_lastseen.json was rewritten by the second (throttled) request: mtime %v -> %v, size %d -> %d",
			st1.ModTime(), st2.ModTime(), st1.Size(), st2.Size())
	}
}

// The scenario the coordinator flagged: a last-seen flush for a device and a
// concurrent `pair --revoke` of that SAME device must never interact. They
// write to different files (device_lastseen.json vs devices.json), so the
// revoke must win cleanly regardless of how the two interleave.
func TestRevokeConcurrentWithLastSeenFlushKeepsRevocation(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	token, name, err := mintDeviceToken("iPhone")
	if err != nil {
		t.Fatalf("mintDeviceToken: %v", err)
	}

	old := lastSeenFlusher
	defer func() { lastSeenFlusher = old }()
	var flushDone sync.WaitGroup
	flushDone.Add(1)
	lastSeenFlusher = func(n string) {
		go func() {
			defer flushDone.Done()
			time.Sleep(5 * time.Millisecond) // widen the overlap window below
			flushLastSeen(n)
		}()
	}

	a := newDeviceAuther()
	if !a.authenticate(token) {
		t.Fatal("authenticate failed before revoke")
	}

	var (
		revWG   sync.WaitGroup
		revName string
		found   bool
		revErr  error
	)
	revWG.Add(1)
	go func() {
		defer revWG.Done()
		revName, found, revErr = revokeDeviceToken(token)
	}()
	revWG.Wait()
	flushFinished := make(chan struct{})
	go func() {
		flushDone.Wait()
		close(flushFinished)
	}()
	select {
	case <-flushFinished:
	case <-time.After(2 * time.Second):
		t.Fatal("last-seen flush concurrent with the revoke never completed")
	}

	if revErr != nil || !found || revName != name {
		t.Fatalf("revoke: found=%v err=%v name=%q, want found=true err=nil name=%q", found, revErr, revName, name)
	}
	ds, err := loadDevices()
	if err != nil {
		t.Fatalf("loadDevices after concurrent revoke+flush: %v", err)
	}
	for _, d := range ds.Devices {
		if d.Name == name {
			t.Fatalf("device %q still present in devices.json after a concurrent revoke+last-seen-flush", name)
		}
	}
}
