//go:build darwin || linux

package stafflaunch

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/chatlanes"
)

func TestReadStaffLaunchReceipt(t *testing.T) {
	const id = "0123456789abcdef0123456789abcdef"
	key, project, birth := "Fixture\x01tab:2", "Fixture", "Fri Dec  4 10:11:12 2026"
	pid := int64(123)
	expected := ExpectedLaunch{IntentID: id, Project: project, LaneKey: key, Role: "auditor", AuthorizingLaneKey: "Fixture\x01admiral"}
	receipt := Receipt{SchemaVersion: 1, IntentID: id, LaneKey: key, Role: expected.Role, AuthorizingLaneKey: expected.AuthorizingLaneKey, PID: int32(pid), ProcessBirth: birth}
	entry := chatlanes.Entry{Project: &project, PreferenceKey: &key, PID: &pid, Lstart: &birth}
	for _, tc := range []string{
		"valid", "wrong_intent", "different_raw_key", "invalid_filename", "wrong_role", "wrong_authorizing_lane",
		"ledger_duplicate", "reused_pid", "wrong_birth", "no_live_process",
		"missing_direct_pid", "additive_field", "duplicate_fields", "trailing_object", "oversize",
		"wrong_mode", "directory_mode", "leaf_symlink", "intermediate_symlink", "hardlink",
	} {
		t.Run(tc, func(t *testing.T) {
			root := t.TempDir()
			parent := filepath.Join(root, "orchestration", "staff")
			dir := filepath.Join(parent, "launch-receipts")
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, id+".json")
			want, row, args := receipt, entry, expected
			live := func(gotPID int, gotBirth string) bool {
				return gotPID == int(pid) && gotBirth == "Fri Dec 4 10:11:12 2026"
			}
			switch tc {
			case "wrong_intent":
				want.IntentID = strings.Repeat("f", 32)
			case "different_raw_key":
				want.LaneKey = "Fixture|tab:2"
			case "wrong_role":
				want.Role = "researcher"
			case "wrong_authorizing_lane":
				want.AuthorizingLaneKey = "Fixture|admiral"
			case "invalid_filename":
				args.IntentID = "../" + id
			case "reused_pid":
				other := pid + 1
				row.PID = &other
			case "wrong_birth":
				other := "different birth"
				row.Lstart = &other
			case "no_live_process":
				live = func(int, string) bool { return false }
			case "missing_direct_pid":
				row.OwnerPID, row.PID = row.PID, nil
			}
			raw, err := json.Marshal(want)
			if err != nil {
				t.Fatal(err)
			}
			switch tc {
			case "additive_field":
				raw = append(raw[:len(raw)-1], []byte(`,"owner":true}`)...)
			case "duplicate_fields":
				raw = append(raw[:len(raw)-1], []byte(`,"pid":123}`)...)
			case "trailing_object":
				raw = append(raw, []byte(`{}`)...)
			case "oversize":
				raw = append(raw, []byte(strings.Repeat(" ", maxReceiptBytes))...)
			}
			if err := os.WriteFile(path, raw, 0o600); err != nil {
				t.Fatal(err)
			}
			switch tc {
			case "wrong_mode":
				err = os.Chmod(path, 0o640)
			case "directory_mode":
				err = os.Chmod(dir, 0o750)
			case "leaf_symlink":
				sibling := filepath.Join(dir, "symlink-source")
				if err = os.Rename(path, sibling); err == nil {
					err = os.Symlink(sibling, path)
				}
			case "intermediate_symlink":
				sibling := filepath.Join(root, "redirect")
				if err = os.Rename(parent, sibling); err == nil {
					err = os.Symlink(sibling, parent)
				}
			case "hardlink":
				err = os.Link(path, filepath.Join(dir, "hardlink-source"))
			}
			if err != nil {
				t.Fatal(err)
			}
			observed := chatlanes.Snapshot{SourceStatus: chatlanes.SourceAvailable, Lanes: []chatlanes.Entry{row}}
			if tc == "ledger_duplicate" {
				observed.Lanes = append(observed.Lanes, row)
			}
			got, err := ReadReceipt(root, args, observed, live)
			if tc == "valid" || tc == "additive_field" {
				if err != nil || got != receipt {
					t.Fatalf("receipt mismatch, err=%v", err)
				}
			} else if err == nil {
				t.Fatal("ineligible receipt was accepted")
			}
		})
	}
}

func TestReadMacStaffLaunchReceiptContract(t *testing.T) {
	fixture := func(name string) []byte {
		t.Helper()
		data, err := os.ReadFile(filepath.Join("..", "..", "contract", "fixtures", "staff_launch_receipt", name+".json"))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	var intent Intent
	if err := json.Unmarshal(fixture("intent"), &intent); err != nil {
		t.Fatal(err)
	}
	var row chatlanes.Entry
	if err := json.Unmarshal(fixture("ledger_row"), &row); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	dir := filepath.Join(root, "orchestration", "staff", "launch-receipts")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, intent.ID+".json")
	expected := ExpectedLaunch{
		IntentID: intent.ID, Project: intent.Project, LaneKey: intent.ExpectedLaneKey,
		Role: string(intent.Role), AuthorizingLaneKey: intent.AuthorizingLaneKey,
	}
	ledger := chatlanes.Snapshot{SourceStatus: chatlanes.SourceAvailable, Lanes: []chatlanes.Entry{row}}
	for _, name := range []string{"valid", "mismatch_pid", "mismatch_birth"} {
		t.Run(name, func(t *testing.T) {
			if err := os.WriteFile(path, fixture(name), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := ReadReceipt(root, expected, ledger, func(pid int, birth string) bool {
				return pid == int(*row.PID) && birth == normalizedBirth(*row.Lstart)
			})
			if (err == nil) != (name == "valid") {
				t.Fatalf("receipt validation: %v", err)
			}
		})
	}
}
