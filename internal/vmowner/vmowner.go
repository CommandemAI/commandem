// Package vmowner reads the owner records scripts/vm-run.sh writes for every
// Tart VM it boots or reuses, and reports which running VMs have a dead owner.
//
// Trigger: vm-run.sh boots with `nohup tart run &` and can reuse a running VM,
// so every running VM looked orphaned. Mechanism: each runner writes
// <support>/vm-owners/<vm>.<pid>.json (pid, process start time, label,
// session) and removes it on exit; a record whose pid is gone, or alive with a
// different start time (pid reuse), is a dead owner. Read-only: this package
// never stops a VM.
package vmowner

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const (
	OwnerAlive   = "alive"
	OwnerDead    = "dead"
	OwnerUnknown = "unknown" // running VM with no owner record
)

// Record is the file vm-run.sh writes.
type Record struct {
	VM      string `json:"vm"`
	PID     int    `json:"pid"`
	Started string `json:"started"` // `ps -o lstart=` of the runner
	Label   string `json:"label,omitempty"`
	Session string `json:"session,omitempty"`
	Reused  bool   `json:"reused,omitempty"`
	// Kept marks a VM left running on purpose (COMMANDEM_VM_KEEP=1): the
	// runner is gone but the VM is not abandoned.
	Kept bool `json:"kept,omitempty"`
}

// VM is one running VM with its owner verdict.
type VM struct {
	VM      string `json:"vm"`
	Owner   string `json:"owner"`
	PID     int    `json:"owner_pid,omitempty"`
	Label   string `json:"label,omitempty"`
	Session string `json:"session,omitempty"`
}

func Dir(support string) string { return filepath.Join(support, "vm-owners") }

func readRecords(support string) []Record {
	entries, _ := os.ReadDir(Dir(support))
	var out []Record
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(Dir(support), e.Name()))
		if err != nil {
			continue
		}
		var r Record
		if json.Unmarshal(data, &r) != nil || r.VM == "" || r.PID <= 0 {
			continue
		}
		out = append(out, r)
	}
	return out
}

// Report lists each running VM with its owner state. procStart returns the
// start time string of a pid and whether it is running. A VM is alive if any
// of its records has a live owner, dead if it has records and none is live,
// and unknown if it has no record. Records for VMs not running are ignored.
func Report(support string, running []string, procStart func(pid int) (string, bool)) []VM {
	byVM := map[string][]Record{}
	for _, r := range readRecords(support) {
		byVM[r.VM] = append(byVM[r.VM], r)
	}
	var out []VM
	for _, name := range running {
		v := VM{VM: name, Owner: OwnerUnknown}
		recs := byVM[name]
		sort.Slice(recs, func(i, j int) bool { return recs[i].PID < recs[j].PID })
		for _, r := range recs {
			started, ok := procStart(r.PID)
			alive := (ok && started == r.Started) || r.Kept
			if v.Owner == OwnerUnknown || (alive && v.Owner == OwnerDead) {
				v.Owner, v.PID, v.Label, v.Session = OwnerDead, r.PID, r.Label, r.Session
				if alive {
					v.Owner = OwnerAlive
				}
			}
		}
		out = append(out, v)
	}
	return out
}

// DeadOwnerVMs names the VMs whose every recorded owner is gone. This is the
// function a Lookout trigger can call.
func DeadOwnerVMs(vms []VM) []string {
	var out []string
	for _, v := range vms {
		if v.Owner == OwnerDead {
			out = append(out, v.VM)
		}
	}
	return out
}

// ProcStart reads a pid's start time with `ps -o lstart=`, the same value the
// script records.
func ProcStart(pid int) (string, bool) {
	out, err := exec.Command("ps", "-o", "lstart=", "-p", strconv.Itoa(pid)).Output()
	s := strings.TrimSpace(string(out))
	if err != nil || s == "" {
		return "", false
	}
	return s, true
}

// RunningVMs lists the names `tart list` reports as running. A missing tart
// or a failing listing yields none.
func RunningVMs() []string {
	names, _ := RunningVMsContext(context.Background())
	return names
}

// RunningVMsContext distinguishes an unavailable inventory from an empty list.
func RunningVMsContext(ctx context.Context) ([]string, error) {
	out, err := exec.CommandContext(ctx, "tart", "list").Output()
	if err != nil {
		return nil, err
	}
	var names []string
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) >= 3 && f[0] == "local" && f[len(f)-1] == "running" {
			names = append(names, f[1])
		}
	}
	return names, nil
}

// Live reports the running VMs on this machine using the real process table.
func Live(support string) []VM { return Report(support, RunningVMs(), ProcStart) }
