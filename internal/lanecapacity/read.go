package lanecapacity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/buildslot"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/filelock"
	"github.com/CommandemAI/commandem/internal/lanelive"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/usagefleet"
	"github.com/CommandemAI/commandem/internal/wblease"
	"github.com/CommandemAI/commandem/internal/workbench"
	"github.com/CommandemAI/commandem/internal/workbenchlane"
)

var providers = []string{"claude", "codex", "antigravity", "copilot", "gemini", "grok", "local"}

// Read observes the current machine and registered pools. It creates no slot,
// reservation or squadron record. Callers supply passive account observations.
func Read(ctx context.Context, root, diskPath string, pref, workbenchPref int, accounts []usagefleet.Row, now time.Time) Report {
	r := Report{}
	fail := func(source string, err error) {
		if err != nil {
			r.Unavailable = append(r.Unavailable, source+": "+err.Error())
		}
	}
	machine := buildslot.Detect()
	n, _ := buildslot.Resolve(pref, machine)
	load := buildslot.LoadAvg() / float64(runtime.NumCPU())
	if load > 0 {
		r.LoadPerCore = &load
	}
	// Read the scaler's last decision without advancing its cache.
	var scale buildslot.ScaleState
	if os.Getenv("COMMANDEM_BUILD_SLOTS") == "" && pref == 0 && n >= 3 {
		previous := n
		if raw, err := os.ReadFile(filepath.Join(root, "slots", "scale.json")); err == nil && json.Unmarshal(raw, &scale) == nil &&
			scale.Schema == 1 && scale.Base == n && scale.Effective >= buildslot.ScaleMin && scale.Effective <= buildslot.ScaleMax {
			previous = scale.Effective
		}
		n = buildslot.NextSlots(previous, load)
	}
	r.BuildSlots = n
	entries, err := os.ReadDir(filepath.Join(root, "slots"))
	if !errors.Is(err, os.ErrNotExist) {
		fail("build slots", err)
	}
	for _, e := range entries {
		name := e.Name()
		fast := name == "fast-0.lock"
		if !fast && !(strings.HasPrefix(name, "slot-") && strings.HasSuffix(name, ".lock")) {
			continue
		}
		index := 0
		if !fast {
			var parseErr error
			index, parseErr = strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(name, "slot-"), ".lock"))
			if parseErr != nil {
				continue
			}
		}
		b, busy, err := readBuild(filepath.Join(root, "slots", name), index, fast)
		fail("build slot "+name, err)
		if busy {
			r.RunningBuilds = append(r.RunningBuilds, b)
		}
	}
	r.FreeDiskBytes, err = freeDisk(ctx, diskPath)
	fail("disk space", err)
	configs, err := registry.LoadFrom(filepath.Join(root, "projects"))
	fail("project registry", err)
	cwdCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	cwds, cwdErr := workbench.RunningCwdsChecked(cwdCtx)
	cancel()
	ledger, ledgerErr := chatlanes.Read(filepath.Join(root, "chat_processes.json"))
	seen := map[string]bool{}
	observations := observePools(ctx, configs, probePool)
	for i, cfg := range configs {
		if ctx.Err() != nil {
			fail("remaining workbench pools", ctx.Err())
			break
		}
		observation := observations[i]
		primary := observation.primary
		if primary == "" || seen[primary] {
			continue
		}
		seen[primary] = true
		if observation.err != nil {
			fail("workbenches for "+cfg.Name, observation.err)
			continue
		}
		benches := observation.benches
		counts := map[string]*Pool{}
		for _, provider := range providers {
			counts[provider] = &Pool{Project: cfg.Name, Provider: provider, Cap: workbenchlane.PoolSize(provider, workbenchPref)}
		}
		reserved, resErr := readReservations(filepath.Join(root, "workbench-reservations", workbench.Slugify(cfg.Name)+".json"))
		fail("reservations for "+cfg.Name, resErr)
		for _, b := range benches {
			provider, suffix, _ := strings.Cut(b.Agent, "-")
			slot, slotErr := strconv.Atoi(suffix)
			pool, ok := counts[provider]
			// Take scans canonical numbered slots inside the effective pool.
			if !ok || slotErr != nil || slot < 1 || slot > pool.Cap || suffix != strconv.Itoa(slot) {
				continue
			}
			pool.Existing++
			if b.Dirty || b.Ahead != 0 || b.Missing || b.Trunk == "HEAD" || cwdErr != nil || resErr != nil || workbench.IsBusy(b.Dir, cwds) {
				continue
			}
			taken, leaseErr := leaseBusy(root, cfg.Name, b.Agent, ledger, ledgerErr, now)
			fail("workbench lease "+b.Agent, leaseErr)
			if leaseErr != nil {
				continue
			}
			for _, hold := range reserved {
				if hold.Slot != b.Agent {
					continue
				}
				verdict, _ := workbench.DecideReservation(hold, true, true, workbench.OwnerAlive(hold), now, workbench.ReservationTTL, workbench.ReservationGrace)
				taken = taken || verdict == workbench.ReservationLive
			}
			if !taken {
				pool.Reusable++
			}
		}
		for _, provider := range providers {
			r.Workbenches = append(r.Workbenches, *counts[provider])
		}
	}
	if len(seen) > 0 {
		fail("workbench process inventory", cwdErr)
	}
	squadDir := filepath.Join(root, "squadrons")
	files, err := os.ReadDir(squadDir)
	if !errors.Is(err, os.ErrNotExist) {
		fail("squadrons", err)
	}
	for _, f := range files {
		if !squadron.IsID(strings.TrimSuffix(f.Name(), ".json")) || !strings.HasSuffix(f.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(squadDir, f.Name()))
		if err != nil {
			fail("squadron "+f.Name(), err)
			continue
		}
		var sq squadron.Squadron
		if err := json.Unmarshal(raw, &sq); err != nil {
			fail("squadron "+f.Name(), err)
			continue
		}
		if sq.SchemaVersion > squadron.CurrentSchemaVersion {
			fail("squadron "+f.Name(), errors.New("newer schema"))
			continue
		}
		if sq.ClosedAt == nil {
			r.OpenSquadrons = append(r.OpenSquadrons, Squadron{ID: sq.ID, Project: sq.Project, Title: sq.Title})
		}
	}
	starts := map[int]string{}
	r.Accounts = accountLaneCounts(accountSnapshots(accounts), ledger, func(pid int, birth string) bool {
		if ctx.Err() != nil {
			return false
		}
		actual, seen := starts[pid]
		if !seen {
			actual = workbench.ProcessStart(pid)
			starts[pid] = actual
		}
		return actual == birth
	})

	return Derive(r, now)
}

// Probe only existing lock files. A capacity read never reserves or creates one.
func readBuild(path string, index int, fast bool) (Build, bool, error) {
	lane := "general"
	if fast {
		lane = "fast"
	}
	b := Build{Slot: index, Lane: lane}
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return b, false, err
	}
	defer f.Close()
	unlocked, err := filelock.TryLock(f)
	if err != nil {
		return b, false, err
	}
	if unlocked {
		return b, false, filelock.Unlock(f)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return b, true, err
	}
	var h buildslot.Holder
	if err := json.Unmarshal(raw, &h); err != nil {
		return b, true, err
	}
	b.PID, b.Label, b.Since = h.PID, h.Label, h.Since
	return b, true, nil
}

func readReservations(path string) ([]workbench.Reservation, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var f struct {
		Schema       int                     `json:"schema"`
		Reservations []workbench.Reservation `json:"reservations"`
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, err
	}
	if f.Schema != workbench.ReservationSchema {
		return nil, errors.New("unsupported reservation schema")
	}
	return f.Reservations, nil
}

func freeDisk(ctx context.Context, path string) (*uint64, error) {
	c, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(c, "df", "-Pk", path).Output()
	if err != nil {
		return nil, err
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) < 2 {
		return nil, errors.New("unrecognized df response")
	}
	cols := strings.Fields(lines[len(lines)-1])
	if len(cols) < 4 {
		return nil, errors.New("unrecognized df columns")
	}
	kb, err := strconv.ParseUint(cols[3], 10, 64)
	if err != nil || kb > ^uint64(0)/1024 {
		return nil, fmt.Errorf("invalid df available block count")
	}
	bytes := kb * 1024
	return &bytes, nil
}

func leaseBusy(root, project, slot string, ledger chatlanes.Snapshot, ledgerErr error, now time.Time) (bool, error) {
	path := filepath.Join(root, "workbenches", workbench.Slugify(project), slot+".json")
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var lease wblease.Lease
	if err := json.Unmarshal(raw, &lease); err != nil {
		return false, err
	}
	if err := lease.Validate(); err != nil {
		return false, err
	}
	if lease.Owner.PID > 0 && lease.Owner.PIDStart != "" && workbench.ProcessStart(lease.Owner.PID) == lease.Owner.PIDStart {
		return true, nil
	}
	session := lease.Owner.SessionID
	if session == "" {
		session = lease.Owner.ParentSession
	}
	if session == "" {
		return false, nil
	}
	if ledgerErr != nil {
		return false, ledgerErr
	}
	if ledger.SourceStatus != chatlanes.SourceAvailable {
		return false, errors.New("lane ledger unavailable")
	}
	activity := lanelive.Observe(session, ledger.Lanes, func(pid int, birth string) bool { return workbench.ProcessStart(pid) == birth })
	return activity.Live(now, lanelive.Window(0)), nil
}
