// Package vmlease is the fleet-wide lease on a Tart VM or a simulator.
//
// Trigger: lanes collided on shared Tart VMs and the Windows Fusion VM and
// coordinated by chat notes; macOS also allows only two running VMs.
// Mechanism: nothing recorded WHO intended to use a VM across lanes (the
// vm-owner records only cover a vm-run.sh runner while it lives). Change: one
// file per VM name under <support>/vm-leases holding owner lane/session,
// project, purpose, holder pid (with its start time, so a reused pid is not
// mistaken for the holder), start and expiry. Take refuses a live other
// owner and a third running leased VM; reap clears dead or expired leases and
// stops only a VM whose lease it reaped.
//
// Bridge to internal/vmowner: the owner records scripts/vm-owner.sh writes
// are READ here (never duplicated). A live, non-kept runner record on a VM is
// a holder for Take, and reap never stops a VM a live owner record still
// claims. Leases are advisory coordination, not a security boundary.
package vmlease

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/vmowner"
)

const (
	SchemaVersion = 1
	KindVM        = "vm"
	KindSimulator = "simulator"
	// MaxRunningVMs is the macOS limit on concurrently running VMs.
	MaxRunningVMs = 2
	DefaultTTL    = 2 * time.Hour

	StateLive    = "live"
	StateExpired = "expired"
	StateDead    = "dead-holder"
)

// ErrHeld is returned when a live other owner holds the name or a runner
// record claims the VM; ErrCap when two leased VMs are already running.
var (
	ErrHeld = errors.New("held")
	ErrCap  = errors.New("running cap")
)

// Lease is one file. Fields only ever get added.
type Lease struct {
	Schema     int       `json:"schema"`
	Name       string    `json:"name"`
	Kind       string    `json:"kind"`
	Owner      string    `json:"owner"`
	Session    string    `json:"session,omitempty"`
	Project    string    `json:"project,omitempty"`
	Purpose    string    `json:"purpose,omitempty"`
	PID        int       `json:"pid,omitempty"`
	PIDStarted string    `json:"pid_started,omitempty"`
	Started    time.Time `json:"started"`
	Expires    time.Time `json:"expires"`
}

// Env holds every outside dependency so tests can drive them.
type Env struct {
	Support   string
	Now       func() time.Time
	ProcStart func(pid int) (string, bool)
	Running   func() []string
	Stop      func(name string) error
	// DryRun makes Take, Renew and Release validate without writing.
	DryRun bool
}

// NewEnv wires the real process table and `tart` on PATH.
func NewEnv(support string) Env {
	return Env{Support: support, Now: time.Now, ProcStart: vmowner.ProcStart,
		Running: vmowner.RunningVMs, Stop: TartStop}
}

// TartStop runs `tart stop <name>`.
func TartStop(name string) error {
	out, err := exec.Command("tart", "stop", name).CombinedOutput()
	if err != nil {
		return fmt.Errorf("tart stop %s: %v: %s", name, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func Dir(support string) string { return filepath.Join(support, "vm-leases") }

func validName(name string) error {
	if name == "" || strings.ContainsAny(name, "/\\\x00") || name == "." || name == ".." || strings.HasPrefix(name, ".") {
		return fmt.Errorf("invalid VM name %q", name)
	}
	return nil
}

func path(support, name string) string { return filepath.Join(Dir(support), name+".json") }

func (e Env) lock() (func(), error) { return store.Lock(filepath.Join(Dir(e.Support), "leases")) }

func (e Env) read(name string) (*Lease, error) {
	data, err := os.ReadFile(path(e.Support, name))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var l Lease
	if err := json.Unmarshal(data, &l); err != nil || l.Name == "" {
		// Corrupt: quarantine, read as empty (never overwrite in place).
		_ = os.Rename(path(e.Support, name), path(e.Support, name)+".corrupt")
		return nil, nil
	}
	if l.Schema > SchemaVersion {
		return nil, fmt.Errorf("lease %s has schema %d, newer than this binary knows (%d)", name, l.Schema, SchemaVersion)
	}
	return &l, nil
}

func (e Env) write(l *Lease) error {
	if e.DryRun {
		return nil
	}
	l.Schema = SchemaVersion
	data, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(path(e.Support, l.Name), append(data, '\n'), 0o600)
}

// State classifies a lease: expired wins over a dead holder.
func (e Env) State(l *Lease) string {
	if !e.Now().Before(l.Expires) {
		return StateExpired
	}
	if l.PID > 0 {
		started, ok := e.ProcStart(l.PID)
		if !ok || (l.PIDStarted != "" && started != l.PIDStarted) {
			return StateDead
		}
	}
	return StateLive
}

func (e Env) readAll() ([]*Lease, error) {
	entries, err := os.ReadDir(Dir(e.Support))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []*Lease
	for _, ent := range entries {
		n := ent.Name()
		if ent.IsDir() || !strings.HasSuffix(n, ".json") {
			continue
		}
		// A lease this binary cannot read (newer schema) is skipped here so it
		// cannot block other VMs; Take on that very name still refuses.
		l, err := e.read(strings.TrimSuffix(n, ".json"))
		if err == nil && l != nil {
			out = append(out, l)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// TakeInput describes a Take or Renew.
type TakeInput struct {
	Name, Kind, Owner, Session, Project, Purpose string
	PID                                          int
	TTL                                          time.Duration
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// ownerRecord returns the live, non-kept vm-run.sh runner record for name.
func (e Env) ownerRecord(name string) (vmowner.VM, bool) {
	for _, v := range vmowner.Report(e.Support, []string{name}, e.ProcStart) {
		if v.Owner == vmowner.OwnerAlive && !keptOnly(e.Support, name, e.ProcStart) {
			return v, true
		}
	}
	return vmowner.VM{}, false
}

// keptOnly reports that the VM's only live claim is a COMMANDEM_VM_KEEP record
// (the runner is gone; the VM was left running on purpose).
func keptOnly(support, name string, procStart func(int) (string, bool)) bool {
	entries, _ := os.ReadDir(vmowner.Dir(support))
	sawLive := false
	for _, ent := range entries {
		if !strings.HasPrefix(ent.Name(), name+".") || !strings.HasSuffix(ent.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(vmowner.Dir(support), ent.Name()))
		if err != nil {
			continue
		}
		var r vmowner.Record
		if json.Unmarshal(data, &r) != nil || r.VM != name {
			continue
		}
		if s, ok := procStart(r.PID); ok && s == r.Started {
			sawLive = true // a live runner, not just a kept flag
		}
	}
	return !sawLive
}

// Take grants the lease. The same owner taking again renews it.
func (e Env) Take(in TakeInput) (*Lease, error) {
	if err := validName(in.Name); err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Owner) == "" {
		return nil, errors.New("an owner is required")
	}
	if in.Kind == "" {
		in.Kind = KindVM
	}
	if in.Kind != KindVM && in.Kind != KindSimulator {
		return nil, fmt.Errorf("unknown kind %q (want vm or simulator)", in.Kind)
	}
	if in.TTL <= 0 {
		in.TTL = DefaultTTL
	}
	if err := os.MkdirAll(Dir(e.Support), 0o755); err != nil {
		return nil, err
	}
	release, err := e.lock()
	if err != nil {
		return nil, err
	}
	defer release()

	cur, err := e.read(in.Name)
	if err != nil {
		return nil, err
	}
	now := e.Now()
	started := now
	if cur != nil && e.State(cur) == StateLive {
		if cur.Owner != in.Owner {
			return nil, fmt.Errorf("%w: %s is leased by %s (%s) until %s", ErrHeld, in.Name,
				cur.Owner, firstNonEmpty(cur.Purpose, cur.Project, "no purpose"), cur.Expires.Local().Format(time.RFC3339))
		}
		started = cur.Started
	}
	running := e.Running()
	if in.Kind == KindVM {
		if v, ok := e.ownerRecord(in.Name); ok && contains(running, in.Name) && !(cur != nil && cur.Owner == in.Owner) {
			return nil, fmt.Errorf("%w: %s is running under a vm-run.sh runner (%s, pid %d)", ErrHeld, in.Name, v.Label, v.PID)
		}
		if !contains(running, in.Name) {
			all, err := e.readAll()
			if err != nil {
				return nil, err
			}
			n := 0
			for _, l := range all {
				if l.Kind == KindVM && l.Name != in.Name && contains(running, l.Name) && e.State(l) == StateLive {
					n++
				}
			}
			if n >= MaxRunningVMs {
				return nil, fmt.Errorf("%w: %d leased VMs are already running (macOS allows %d)", ErrCap, n, MaxRunningVMs)
			}
		}
	}
	l := &Lease{Name: in.Name, Kind: in.Kind, Owner: in.Owner, Session: in.Session, Project: in.Project,
		Purpose: in.Purpose, PID: in.PID, Started: started, Expires: now.Add(in.TTL)}
	if in.PID > 0 {
		if s, ok := e.ProcStart(in.PID); ok {
			l.PIDStarted = s
		} else {
			return nil, fmt.Errorf("holder pid %d is not running", in.PID)
		}
	}
	return l, e.write(l)
}

func firstNonEmpty(s ...string) string {
	for _, x := range s {
		if x != "" {
			return x
		}
	}
	return ""
}

// Renew extends a live lease the caller owns.
func (e Env) Renew(name, owner string, ttl time.Duration) (*Lease, error) {
	if err := validName(name); err != nil {
		return nil, err
	}
	if ttl <= 0 {
		ttl = DefaultTTL
	}
	release, err := e.lock()
	if err != nil {
		return nil, err
	}
	defer release()
	cur, err := e.read(name)
	if err != nil {
		return nil, err
	}
	if cur == nil {
		return nil, fmt.Errorf("no lease on %s", name)
	}
	if cur.Owner != owner {
		return nil, fmt.Errorf("%w: %s is leased by %s, not %s", ErrHeld, name, cur.Owner, owner)
	}
	cur.Expires = e.Now().Add(ttl)
	return cur, e.write(cur)
}

// Release removes the lease. Only the owner may, unless force.
func (e Env) Release(name, owner string, force bool) error {
	if err := validName(name); err != nil {
		return err
	}
	release, err := e.lock()
	if err != nil {
		return err
	}
	defer release()
	cur, err := e.read(name)
	if err != nil {
		return err
	}
	if cur == nil {
		return fmt.Errorf("no lease on %s", name)
	}
	if cur.Owner != owner && !force && e.State(cur) == StateLive {
		return fmt.Errorf("%w: %s is leased by %s, not %s (use --force)", ErrHeld, name, cur.Owner, owner)
	}
	if e.DryRun {
		return nil
	}
	return os.Remove(path(e.Support, name))
}

// Row is one line of ls.
type Row struct {
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	State   string `json:"state"`
	Running bool   `json:"running"`
	Owner   string `json:"owner,omitempty"`
	Session string `json:"session,omitempty"`
	Project string `json:"project,omitempty"`
	Purpose string `json:"purpose,omitempty"`
	PID     int    `json:"pid,omitempty"`
	Expires string `json:"expires,omitempty"`
	// RunnerOwner is the vm-owner record verdict for a running VM
	// (alive|dead|unknown); empty when not running.
	RunnerOwner string `json:"runner_owner,omitempty"`
	RunnerLabel string `json:"runner_label,omitempty"`
}

// List joins leases with running VMs and their owner records. Running VMs
// with no lease appear with state "unleased".
func (e Env) List() ([]Row, error) {
	all, err := e.readAll()
	if err != nil {
		return nil, err
	}
	running := e.Running()
	owners := map[string]vmowner.VM{}
	for _, v := range vmowner.Report(e.Support, running, e.ProcStart) {
		owners[v.VM] = v
	}
	seen := map[string]bool{}
	var rows []Row
	for _, l := range all {
		seen[l.Name] = true
		r := Row{Name: l.Name, Kind: l.Kind, State: e.State(l), Running: contains(running, l.Name),
			Owner: l.Owner, Session: l.Session, Project: l.Project, Purpose: l.Purpose, PID: l.PID,
			Expires: l.Expires.UTC().Format(time.RFC3339)}
		if o, ok := owners[l.Name]; ok {
			r.RunnerOwner, r.RunnerLabel = o.Owner, o.Label
		}
		rows = append(rows, r)
	}
	for _, n := range running {
		if seen[n] {
			continue
		}
		r := Row{Name: n, Kind: KindVM, State: "unleased", Running: true}
		if o, ok := owners[n]; ok {
			r.RunnerOwner, r.RunnerLabel = o.Owner, o.Label
		}
		rows = append(rows, r)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Name < rows[j].Name })
	return rows, nil
}

// ReapItem is one reaped (or would-be reaped) lease.
type ReapItem struct {
	Name    string `json:"name"`
	Reason  string `json:"reason"` // expired | dead-holder
	Owner   string `json:"owner"`
	Running bool   `json:"running"`
	// Action: cleared (lease removed, VM not running), stopped (VM stopped,
	// lease removed), would-clear, would-stop, kept-running (VM left running
	// because a live runner record claims it), failed.
	Action string `json:"action"`
	Detail string `json:"detail,omitempty"`
}

// ReapResult also reports running VMs reap deliberately did not touch.
type ReapResult struct {
	Applied bool       `json:"applied"`
	Reaped  []ReapItem `json:"reaped"`
	// Untouched are running VMs with no lease; never stopped.
	Untouched []Row `json:"untouched"`
}

// Reap clears dead or expired leases. Without apply it only reports. With
// apply it stops a VM only when its lease is reaped AND the VM is running AND
// no live runner record still claims it.
func (e Env) Reap(apply bool) (*ReapResult, error) {
	if err := os.MkdirAll(Dir(e.Support), 0o755); err != nil {
		return nil, err
	}
	release, err := e.lock()
	if err != nil {
		return nil, err
	}
	defer release()
	all, err := e.readAll()
	if err != nil {
		return nil, err
	}
	running := e.Running()
	res := &ReapResult{Applied: apply, Reaped: []ReapItem{}, Untouched: []Row{}}
	leased := map[string]bool{}
	var failed []string
	for _, l := range all {
		leased[l.Name] = true
		st := e.State(l)
		if st == StateLive {
			continue
		}
		it := ReapItem{Name: l.Name, Reason: st, Owner: l.Owner, Running: l.Kind == KindVM && contains(running, l.Name)}
		stop := it.Running
		if stop {
			if _, claimed := e.ownerRecord(l.Name); claimed {
				stop = false
				it.Detail = "a live vm-run.sh runner still claims it"
			}
		}
		switch {
		case !apply && stop:
			it.Action = "would-stop"
		case !apply:
			it.Action = "would-clear"
		case stop:
			if err := e.Stop(l.Name); err != nil {
				it.Action, it.Detail = "failed", err.Error()
				failed = append(failed, l.Name)
			} else {
				it.Action = "stopped"
			}
		case it.Running:
			it.Action = "kept-running"
		default:
			it.Action = "cleared"
		}
		if apply && it.Action != "failed" {
			if err := os.Remove(path(e.Support, l.Name)); err != nil && !os.IsNotExist(err) {
				return res, err
			}
		}
		res.Reaped = append(res.Reaped, it)
	}
	owners := map[string]vmowner.VM{}
	for _, v := range vmowner.Report(e.Support, running, e.ProcStart) {
		owners[v.VM] = v
	}
	for _, n := range running {
		if leased[n] {
			continue
		}
		r := Row{Name: n, Kind: KindVM, State: "unleased", Running: true}
		if o, ok := owners[n]; ok {
			r.RunnerOwner, r.RunnerLabel = o.Owner, o.Label
		}
		res.Untouched = append(res.Untouched, r)
	}
	if len(failed) > 0 {
		return res, fmt.Errorf("could not stop %s", strings.Join(failed, ", "))
	}
	return res, nil
}
