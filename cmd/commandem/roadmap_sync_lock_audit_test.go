package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestAuditRoadmapSyncCLIHelper(t *testing.T) {
	if os.Getenv("COMMANDEM_AUDIT_SYNC_HELPER") != "1" {
		return
	}
	roleFixture(t, `[[mission]]
id = "m-12345678"
title = "Fixture"
status = "now"
issue = 42
`)
	code, output, diag := roleVerb(t, "roadmap", "role-fixture", "--sync")
	fmt.Print(output, diag)
	// Return through testing so fixture cleanup and TestMain's HOME removal
	// run in the child. os.Exit here bypasses both, even on success.
	if code != 0 {
		t.Fatalf("sync CLI exited with code %d", code)
	}
}
func TestAuditRoadmapSyncCLIDoesNotAcquireManifestLockTwice(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	roleFixture(t, `[[mission]]
id = "m-12345678"
title = "Fixture"
status = "now"
issue = 42
`)
	bin := t.TempDir()
	script := `#!/bin/sh
case "$2" in
view) printf '%s\n' '{"state":"OPEN","title":"Fixture","body":""}';;
edit) exit 0;;
*) exit 2;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("COMMANDEM_AUDIT_SYNC_HELPER", "1")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestAuditRoadmapSyncCLIHelper$")
	// Own the child's allocation root so even a failed regression is cleaned
	// up by the parent. Inspect it before parent cleanup: os.Exit in the
	// helper bypasses both t.TempDir cleanup and TestMain's private HOME removal.
	childTemp := t.TempDir()
	cmd.Env = append(os.Environ(), "TMPDIR="+childTemp)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("sync CLI failed or double-locked: %v %s", err, output)
	}
	entries, err := os.ReadDir(childTemp)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		t.Errorf("successful sync helper retained child temporary entry %q", entry.Name())
	}
}
