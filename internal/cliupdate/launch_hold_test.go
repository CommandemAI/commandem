//go:build darwin || linux

package cliupdate

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"testing"
)

func launchHoldRecord(state, extra string) []byte {
	return []byte(fmt.Sprintf(`{"plan":{"name":"codex","prior_version":"1.0.0","target_version":"1.0.1"},"state":%q,"reason":"fixture","started_at":"2026-10-30T00:00:00Z","ended_at":"2026-10-30T00:00:01Z"%s}`, state, extra))
}

func TestMaintenanceLaunchHistoryStrictFieldsAndOpposites(t *testing.T) {
	root := maintenanceTestRoot(t)
	if err := CheckMaintenanceLaunchHistory(root, "codex"); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, state, extra string
		absent, wantAllow  bool
	}{
		{"healthy legacy", "updated", "", false, true},
		{"known closed failed", "failed", `,"process_group":0,"closure_verified":true`, false, true},
		{"post check failed closed", "post_check_failed", `,"process_group":20,"closure_verified":true`, false, true},
		{"updating", "updating", ``, true, false},
		{"unresolved present", "failed", `,"process_group":20,"closure_verified":false`, false, false},
		{"unresolved absent", "failed", `,"process_group":20,"closure_verified":false`, true, true},
		{"missing closure", "failed", `,"process_group":20`, true, false},
		{"null closure", "failed", `,"process_group":20,"closure_verified":null`, true, false},
		{"wrong closure type", "failed", `,"process_group":20,"closure_verified":"true"`, true, false},
		{"null group", "failed", `,"process_group":null,"closure_verified":false`, true, false},
		{"negative group", "failed", `,"process_group":-20,"closure_verified":false`, true, false},
		{"root group", "failed", `,"process_group":1,"closure_verified":false`, true, false},
		{"no group unresolved", "failed", `,"process_group":0,"closure_verified":false`, true, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			data := launchHoldRecord(test.state, test.extra)
			if err := WriteMaintenanceRecord(root, "codex", data); err != nil {
				t.Fatal(err)
			}
			if err := checkMaintenanceLaunchHistory(root, "codex", func(int) bool { return test.absent }); (err == nil) != test.wantAllow {
				t.Fatalf("allow=%v err=%v", test.wantAllow, err)
			}
			after, err := ReadMaintenanceRecord(root, "codex")
			if err != nil || !bytes.Equal(data, after) {
				t.Fatal("admission rewrote receipt")
			}
		})
	}
	for _, reason := range []string{"update_process_group_present", "update_process_group_unknown"} {
		t.Run(reason+" missing lifecycle", func(t *testing.T) {
			data := bytes.Replace(launchHoldRecord("failed", ""), []byte(`"reason":"fixture"`), []byte(fmt.Sprintf(`"reason":%q`, reason)), 1)
			if err := WriteMaintenanceRecord(root, "codex", data); err != nil {
				t.Fatal(err)
			}
			if err := checkMaintenanceLaunchHistory(root, "codex", func(int) bool { return true }); !errors.Is(err, ErrMaintenanceUnknown) {
				t.Fatal("legacy unfinished-group claim admitted without lifecycle evidence")
			}
			after, err := ReadMaintenanceRecord(root, "codex")
			if err != nil || !bytes.Equal(data, after) {
				t.Fatal("legacy refusal rewrote receipt")
			}
		})
	}
	if err := WriteMaintenanceRecord(root, "codex", []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if err := CheckMaintenanceLaunchHistory(root, "codex"); !errors.Is(err, ErrMaintenanceUnknown) {
		t.Fatal("malformed semantic history allowed")
	}
}

func TestMaintenanceLaunchHistoryActualReadOnlyGroupReconciliation(t *testing.T) {
	root := maintenanceTestRoot(t)
	cmd := exec.Command("/bin/sh", "-c", "exit 0")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pgid := cmd.Process.Pid
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	if !maintenanceOriginalGroupAbsent(pgid) {
		t.Fatal("INVALID owned no-child group not actually absent")
	}
	data := launchHoldRecord("failed", fmt.Sprintf(`,"process_group":%d,"closure_verified":false`, pgid))
	if err := WriteMaintenanceRecord(root, "codex", data); err != nil {
		t.Fatal(err)
	}
	if err := CheckMaintenanceLaunchHistory(root, "codex"); err != nil {
		t.Fatalf("ESRCH did not reconcile owner use: %v", err)
	}
	after, err := ReadMaintenanceRecord(root, "codex")
	if err != nil || !bytes.Equal(data, after) {
		t.Fatal("reconciliation rewrote original failure")
	}
	present, err := syscall.Getpgid(os.Getpid())
	if err != nil || present <= 1 {
		t.Fatal("INVALID present group")
	}
	if maintenanceOriginalGroupAbsent(present) {
		t.Fatal("actual present group treated absent")
	}
	if err := WriteMaintenanceRecord(root, "codex", launchHoldRecord("failed", fmt.Sprintf(`,"process_group":%d,"closure_verified":false`, present))); err != nil {
		t.Fatal(err)
	}
	if err := CheckMaintenanceLaunchHistory(root, "codex"); !errors.Is(err, ErrMaintenanceBusy) {
		t.Fatal("present unresolved group allowed")
	}
}
