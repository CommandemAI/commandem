//go:build darwin || linux

package cliupdate

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestAgentsActivityReadIdentityChangeRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agents.json")
	if err := os.WriteFile(path, []byte(`{"agents":{}}`), 0600); err != nil {
		t.Fatal(err)
	}
	before, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !activityReadStable(before, before, before) {
		t.Fatal("healthy unchanged identity refused")
	}
	for _, change := range []string{"uid", "nlink"} {
		t.Run(change, func(t *testing.T) {
			// Keep the real standard-library FileInfo type used by SameFile.
			// Modify only these independent in-memory stat observations; the
			// fixture's actual owner/link count is never changed.
			after, err := os.Lstat(path)
			if err != nil {
				t.Fatal(err)
			}
			current, err := os.Lstat(path)
			if err != nil {
				t.Fatal(err)
			}
			for _, info := range []os.FileInfo{after, current} {
				identity := info.Sys().(*syscall.Stat_t)
				if change == "uid" {
					identity.Uid++
				} else {
					identity.Nlink++
				}
			}
			if activityReadStable(before, after, current) {
				t.Fatal("POST_READ_IDENTITY_CHANGE_ACCEPTED")
			}
		})
	}
}

func TestAgentsActivityFIFOAndHardlinkRefused(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "fifo")
	if err := syscall.Mkfifo(fifo, 0600); err != nil {
		t.Fatal(err)
	}
	result := make(chan ActivityEvidence, 1)
	go func() { result <- ReadAgentsActivity(fifo, "codex") }()
	select {
	case got := <-result:
		if got.State != Unknown {
			t.Fatalf("FIFO invented activity coverage: %+v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("FIFO open blocked; read-only admission is invalid")
	}
	file, link := filepath.Join(dir, "agents.json"), filepath.Join(dir, "hardlink")
	if err := os.WriteFile(file, []byte(`{"agents":{}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(file, link); err != nil {
		t.Fatal(err)
	}
	if got := ReadAgentsActivity(file, "codex"); got.State != Unknown {
		t.Fatalf("multiply-linked input accepted: %+v", got)
	}
}
