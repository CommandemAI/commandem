//go:build darwin || linux

package e2e

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func TestDetachedSlotExitNotifiesTheLaneCapturedBeforeDetach(t *testing.T) {
	l := newSlotLab(t)
	release := l.fill()
	const (
		project  = "Slot notification fixture"
		captured = "codex@11111111-1111-4111-8111-111111111111"
		other    = "codex@22222222-2222-4222-8222-222222222222"
		label    = "exit-note-control"
	)
	pid := os.Getpid()
	ps := exec.Command("/bin/ps", "-p", strconv.Itoa(pid), "-o", "lstart=")
	ps.Env = []string{"LC_ALL=C"}
	birth, err := ps.Output()
	if err != nil || strings.TrimSpace(string(birth)) == "" {
		t.Fatalf("cannot identify fixture ancestry: %v", err)
	}
	ledger := supportPath(l.home, "chat_processes.json")
	writeLane := func(address string) {
		t.Helper()
		row := map[string]any{
			"pid": pid, "lstart": strings.TrimSpace(string(birth)), "project": project,
			"agent": "codex", "address": address, "session_id": "slot-exit-fixture",
			"preferenceKey": "slot-exit-fixture", "state": "idle",
		}
		data, err := json.Marshal([]map[string]any{row})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(ledger, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeLane(captured)
	dir := supportPath(l.home, "announce")
	readNotes := func() []string {
		t.Helper()
		rows, err := os.ReadDir(dir)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			t.Fatal(err)
		}
		var notes []string
		for _, row := range rows {
			if filepath.Ext(row.Name()) == ".json" {
				notes = append(notes, filepath.Join(dir, row.Name()))
			}
		}
		return notes
	}

	launcher := l.cmd("slot", "run", "--label", label, "--", "/bin/sh", "-c",
		"echo slot-fixture-private-output; exit 7")
	launcher.Env = append(launcher.Env, "COMMANDEM_SLOT_DETACH=1", "COMMANDEM_SLOT_NO_LAUNCHD=1",
		"COMMANDEM_CHAT_ADDRESS="+other, "COMMANDEM_CHAT_PROJECT=Wrong fixture", "COMMANDEM_CHAT_AGENT=codex")
	if raw, err := launcher.CombinedOutput(); err != nil {
		t.Fatalf("detached launcher did not return while its job was queued: %v %s", err, raw)
	}
	l.waitFor("the detached job to be queued", func() bool {
		j := l.job(label)
		return j != nil && j.State == "queued"
	})
	if notes := readNotes(); len(notes) != 0 {
		t.Fatalf("job sent %d notes before exit", len(notes))
	}
	// The live ledger changes before exit. Completion still targets the lane
	// snapshotted by the launcher, never an ambient hint or the latest row.
	writeLane(other)
	release()
	l.waitFor("the detached job to record exit 7", func() bool {
		j := l.job(label)
		return j != nil && j.State == "done" && j.Exit != nil && *j.Exit == 7
	})
	job := l.job(label)
	l.waitFor("one detached exit note for the captured lane", func() bool { return len(readNotes()) > 0 })
	notes := readNotes()
	if len(notes) != 1 {
		t.Fatalf("got %d exit notes, want exactly one", len(notes))
	}
	var got struct {
		Project   string
		To        string
		Message   string
		Draft     bool
		FromOwner bool `json:"from_owner"`
	}
	raw, err := os.ReadFile(notes[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.To != captured || got.Project != project || got.Draft || got.FromOwner {
		t.Fatalf("wrong routing or authority: %+v", got)
	}
	log := supportPath(l.home, "slots", "jobs", job.ID+".log")
	if !strings.Contains(got.Message, label) || !regexp.MustCompile(`(?i)\bexit(?: code)?[ :]+7\b`).MatchString(got.Message) ||
		!strings.Contains(got.Message, log) || strings.Contains(got.Message, "slot-fixture-private-output") {
		t.Fatalf("exit note must identify label, exit and log without leaking its contents: %+v", got)
	}
	if _, err := os.Stat(log); err != nil {
		t.Fatalf("exit note points at an unavailable log: %v", err)
	}
}
