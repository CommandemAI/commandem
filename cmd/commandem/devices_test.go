package main

import "testing"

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
