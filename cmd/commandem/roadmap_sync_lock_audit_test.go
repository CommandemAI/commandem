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
	os.Exit(code)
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
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("sync CLI failed or double-locked: %v %s", err, output)
	}
}
