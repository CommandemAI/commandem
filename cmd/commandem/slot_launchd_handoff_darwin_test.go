//go:build darwin

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSlotLaunchdAdoptionRefusesMismatchedPayloadWithoutConsuming(t *testing.T) {
	root := t.TempDir()
	id := "0123456789abcdef"
	path := filepath.Join(root, id+".env")
	t.Setenv(slotLaunchdEnv, slotLaunchdPrefix+id)
	t.Setenv(slotEnvFileEnv, path)
	payload := slotCwdEnvEntry + "=" + root + "\x00" + slotJobEnv + "=0000000000000000\x00" + slotDetachedEnv + "=1\x00"
	if err := os.WriteFile(path, []byte(payload), 0o600); err != nil {
		t.Fatal(err)
	}
	if label, err := slotAdoptLaunchdEnv(); err == nil || label != "" {
		t.Fatalf("mismatched payload admitted or returned an actionable cleanup label: %q %v", label, err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("mismatched request consumed a handoff file: %v", err)
	}
}

func TestSlotLaunchdConsumesLegacyMatchingHandoff(t *testing.T) {
	root := t.TempDir()
	id := "0123456789abcdef"
	path := filepath.Join(root, id+".env")
	payload := slotCwdEnvEntry + "=" + root + "\x00" + slotJobEnv + "=" + id + "\x00" +
		slotDetachedEnv + "=1\x00" + slotLaunchdEnv + "=" + slotLaunchdPrefix + id + "\x00"
	if err := os.WriteFile(path, []byte(payload), 0o600); err != nil {
		t.Fatal(err)
	}
	env, err := slotConsumeLaunchdEnvironment(path, id, true)
	if err != nil || env[slotJobEnv] != id || env[slotLaunchdEnv] != "" {
		t.Fatal("legacy queued job lost its identity or leaked its cleanup label")
	}
}

func TestSlotLaunchdLegacyAdoptionReturnsOnlyMatchingCleanupLabel(t *testing.T) {
	root := t.TempDir()
	id := "0123456789abcdef"
	path := filepath.Join(root, id+".env")
	t.Chdir(root)
	t.Setenv(slotEnvFileEnv, path)
	t.Setenv(slotLaunchdEnv, "")
	t.Setenv(slotJobEnv, "")
	t.Setenv(slotDetachedEnv, "")
	if err := os.Unsetenv(slotLaunchdEnv); err != nil {
		t.Fatal(err)
	}
	payload := slotCwdEnvEntry + "=" + root + "\x00" + slotJobEnv + "=" + id + "\x00" +
		slotDetachedEnv + "=1\x00" + slotLaunchdEnv + "=" + slotLaunchdPrefix + id + "\x00"
	if err := os.WriteFile(path, []byte(payload), 0o600); err != nil {
		t.Fatal(err)
	}
	label, err := slotAdoptLaunchdEnv()
	if err != nil || label != slotLaunchdPrefix+id || os.Getenv(slotJobEnv) != id {
		t.Fatalf("initial legacy handoff was not adopted: label=%q err=%v", label, err)
	}
	t.Setenv(slotEnvFileEnv, path)
	if label, err := slotAdoptLaunchdEnv(); err == nil || label != "" {
		t.Fatalf("legacy replay may start a job or remove a registration: label=%q err=%v", label, err)
	}
}
