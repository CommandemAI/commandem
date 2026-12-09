package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/missionevidence"
	"github.com/CommandemAI/commandem/internal/readyreport"
)

func TestPublishReadyRefusesSymlinkMission(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	mission := "m-001abced"
	missions := filepath.Join(root, "missions")
	if err := os.MkdirAll(missions, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(missions, mission)); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	report := readyreport.Report{
		Schema:       readyreport.Schema,
		Branch:       "agent/codex-1",
		Head:         "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		MergeBase:    "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		Files:        []string{"ready-proof.txt"},
		Mission:      mission,
		RedThenGreen: readyreport.RedThenGreen{RedLog: "red.log", GreenLog: "green.log"},
	}
	if _, err := publishReady(missionevidence.New(root), report); err == nil {
		t.Fatal("publishReady wrote through a symlinked Mission directory")
	}
	if _, err := os.Stat(filepath.Join(outside, "evidence")); !os.IsNotExist(err) {
		t.Fatalf("evidence appeared outside the support directory: %v", err)
	}
}
