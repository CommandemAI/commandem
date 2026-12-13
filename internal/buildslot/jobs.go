package buildslot

import (
	"context"
	"crypto/rand"
	"encoding/hex"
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
)

// Job records. Trigger: 2026-12-03 15:46 a Pathem codex lane queued a
// `slot run` (position 7) and ended its turn 22 s later; Codex marked the
// background command failed (exit -1) 57 ms after the turn completed, the
// waiter died with it, and nothing recorded that the job never ran: the wait
// log only writes when a command ends, and a wrapper killed outright writes
// nothing. A lane that believed it was queued waited for a job that no longer
// existed. Mechanism: the waiter's only durable trace was its queue ticket,
// reaped without a word once its lock was released.
//
// A job record is written when the job is queued, updated through running and
// done, and survives the waiter. A waiter that dies without finishing is
// reported "gone" with the facts needed to name the cause (parent process,
// process group, session, last queue position). Additive; the wait log and its
// shape are unchanged.

// Job states.
const (
	JobQueued  = "queued"
	JobRunning = "running"
	JobDone    = "done"
	JobGone    = "gone" // never ran to completion: see Reason
	// JobCanceled: an operator dropped the job with `slot cancel` (Reason says who and how).
	JobCanceled = "canceled"
)

const (
	jobKeep       = 24 * time.Hour
	jobsDirName   = "jobs"
	jobStartGrace = time.Minute
	jobSchemaVer  = 1
)

// Job is one jobs/<id>.json (schema_version 1, additive).
type Job struct {
	SchemaVersion int       `json:"schema_version"`
	ID            string    `json:"id"`
	Label         string    `json:"label"`
	Command       string    `json:"command,omitempty"`
	CWD           string    `json:"cwd,omitempty"`
	State         string    `json:"state"`
	Reason        string    `json:"reason,omitempty"` // why the job is gone (self-describing)
	Detached      bool      `json:"detached,omitempty"`
	PID           int       `json:"pid"`
	PIDStart      string    `json:"pid_start,omitempty"` // `ps lstart` text: pid reuse is not a live waiter
	PPID          int       `json:"ppid,omitempty"`
	PGID          int       `json:"pgid,omitempty"`
	SID           int       `json:"sid,omitempty"`
	ParentCommand string    `json:"parent_command,omitempty"`
	Position      int       `json:"position,omitempty"` // last queue position seen
	Load          float64   `json:"load,omitempty"`     // last 1-minute load seen while held
	Threshold     float64   `json:"threshold,omitempty"`
	Gate          string    `json:"gate,omitempty"` // "queue" or "load hold"
	ResourceHold  string    `json:"resource_hold,omitempty"`
	Priority      string    `json:"priority,omitempty"`
	QueuedAt      time.Time `json:"queued_at"`
	StartedAt     time.Time `json:"started_at,omitzero"`
	EndedAt       time.Time `json:"ended_at,omitzero"`
	ExitCode      *int      `json:"exit_code,omitempty"`
	Signal        string    `json:"signal,omitempty"`         // signal that ended the wait or terminated the command
	RunnerSignal  string    `json:"runner_signal,omitempty"`  // first signal received by slot run while the command was active
	Log           string    `json:"log,omitempty"`            // detached jobs: where the command's output went
	LaunchdLabel  string    `json:"launchd_label,omitempty"`  // detached jobs handed to launchd: the job's launchd label (differs from the job id)
	NotifyAddress string    `json:"notify_address,omitempty"` // exact lane authenticated by the launcher
	NotifyProject string    `json:"notify_project,omitempty"` // project from the same ledger row
	// StoppedBy names who ended the job when its own record could not
	// (roadmap 1305.14): "slot cancel" when that verb signaled it (written
	// before the signal), "unknown" for a job found gone with no such mark.
	StoppedBy string `json:"stopped_by,omitempty"`
	// LauncherAlive says whether the job's parent (PPID) was still alive when
	// the job was found gone: a live launcher means the job was killed
	// directly, not torn down with its turn. Nil when unknown.
	LauncherAlive *bool        `json:"launcher_alive,omitempty"`
	Progress      *JobProgress `json:"progress,omitempty"`
}

// JobProgress is the last reported progress of a running or finished job.
type JobProgress struct {
	Kind      string    `json:"progress_kind"`
	Done      *int      `json:"progress_done,omitempty"`
	Total     int       `json:"progress_total,omitempty"`
	Current   string    `json:"progress_current,omitempty"`
	At        time.Time `json:"progress_at,omitzero"`
	Elapsed   float64   `json:"elapsed_s"`
	OutputAge *float64  `json:"last_output_age_s,omitempty"`
}

// StoppedBy values.
const (
	StoppedBySlotCancel = "slot cancel"
	StoppedByUnknown    = "unknown"
)

// JobsDir is where job records live.
func JobsDir() string { return filepath.Join(Dir(), jobsDirName) }

func jobPath(id string) string { return filepath.Join(JobsDir(), id+".json") }

func jobLogPath(id string) string { return filepath.Join(JobsDir(), id+".log") }

// pruneOrphanJobLogs removes an output log older than the retention window
// whose record is already gone (a record pruned by an older binary, or lost).
// A log with a record is left to the record's own pruning.
func pruneOrphanJobLogs(now time.Time) {
	rows, err := os.ReadDir(JobsDir())
	if err != nil {
		return
	}
	for _, row := range rows {
		name := row.Name()
		id, ok := strings.CutSuffix(name, ".log")
		if !ok || !ValidJobID(id) {
			continue
		}
		if _, err := os.Stat(jobPath(id)); err == nil {
			continue
		}
		if fi, err := row.Info(); err == nil && now.Sub(fi.ModTime()) > jobKeep {
			_ = os.Remove(filepath.Join(JobsDir(), name))
		}
	}
}

// NewJobID is 16 random hex digits.
func NewJobID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%016x", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

// ValidJobID rejects anything that could name a path.
func ValidJobID(id string) bool {
	if len(id) != 16 {
		return false
	}
	for _, c := range id {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// ProcStart returns the `ps` start-time text of pid, empty when unknown.
// It is the process birth: a recycled pid has a different one.
func ProcStart(pid int) string {
	if pid <= 0 {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ps", "-p", fmt.Sprint(pid), "-o", "lstart=")
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.Join(strings.Fields(string(out)), " ")
}

// procCommand returns the command line of pid (best effort, clipped).
func procCommand(pid int) string {
	if pid <= 0 {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ps", "-p", fmt.Sprint(pid), "-o", "command=").Output()
	if err != nil {
		return ""
	}
	c := strings.TrimSpace(string(out))
	if len(c) > 200 {
		c = c[:200]
	}
	return c
}

// NewJob fills the identity of the calling process: who is waiting, and the
// chain that would end it (parent, group, session).
func NewJob(id, label, command, cwd string, now time.Time) Job {
	pgid, sid := groupAndSession()
	j := Job{SchemaVersion: jobSchemaVer, ID: id, Label: label, Command: command, CWD: cwd, State: JobQueued,
		PID: os.Getpid(), PIDStart: ProcStart(os.Getpid()), PPID: os.Getppid(), PGID: pgid, SID: sid,
		ParentCommand: procCommand(os.Getppid()), QueuedAt: now}
	return j
}

// WriteJob stores the record atomically (0600 file in a 0700 directory).
func WriteJob(j Job) error {
	if !ValidJobID(j.ID) {
		return fmt.Errorf("invalid job id %q", j.ID)
	}
	if err := ensureDir(); err != nil {
		return err
	}
	if err := os.MkdirAll(JobsDir(), 0o700); err != nil {
		return err
	}
	j.SchemaVersion = jobSchemaVer
	b, err := json.MarshalIndent(j, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(jobPath(j.ID), append(b, '\n'), 0o600)
}

// ReadJob reads one record without judging liveness.
func ReadJob(id string) (Job, error) {
	if !ValidJobID(id) {
		return Job{}, fmt.Errorf("invalid job id %q", id)
	}
	b, err := os.ReadFile(jobPath(id))
	if err != nil {
		return Job{}, err
	}
	var j Job
	if err := json.Unmarshal(b, &j); err != nil {
		return Job{}, err
	}
	return j, nil
}

// JobAlive says whether the recorded waiter process is still the same
// process. Injectable so tests need no real processes.
type JobAlive func(pid int, start string) bool

// procInfo returns the process state and start text from one `ps` call.
// found is false when ps says there is no such process; ok is false when ps
// itself could not answer (then callers trust the pid).
func procInfo(pid int) (state, start string, found, ok bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ps", "-p", fmt.Sprint(pid), "-o", "stat=,lstart=")
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return "", "", false, true
		}
		return "", "", false, false
	}
	f := strings.Fields(string(out))
	if len(f) == 0 {
		return "", "", false, true
	}
	return f[0], strings.Join(f[1:], " "), true, true
}

// ProcessAlive is the real liveness check: the pid exists, is not a zombie
// (a killed waiter whose parent has not reaped it yet is gone), and has the
// recorded start time (a recycled pid is another process). An empty recorded
// start trusts the pid alone.
func ProcessAlive(pid int, start string) bool {
	if pid <= 0 || !pidExists(pid) {
		return false
	}
	state, now, found, ok := procInfo(pid)
	if !ok {
		return true
	}
	if !found || strings.HasPrefix(state, "Z") {
		return false
	}
	return start == "" || now == "" || now == start
}

// goneReason names what happened to a waiter that ended without a result.
func goneReason(j Job, now time.Time) string {
	where := "queued"
	if j.State == JobRunning {
		where = "running"
	}
	parts := []string{fmt.Sprintf("the process for this job (pid %d) ended while it was %s, without recording a result", j.PID, where)}
	if j.Position > 0 {
		parts = append(parts, fmt.Sprintf("last seen at queue position %d", j.Position))
	}
	if j.Load > 0 && j.Threshold > 0 {
		parts = append(parts, fmt.Sprintf("load was %.0f (limit %.0f)", j.Load, j.Threshold))
	}
	parts = append(parts, fmt.Sprintf("queued %s ago", now.Sub(j.QueuedAt).Round(time.Second)))
	if j.ParentCommand != "" {
		parts = append(parts, fmt.Sprintf("started by pid %d (%s), process group %d, session %d", j.PPID, j.ParentCommand, j.PGID, j.SID))
	}
	if j.StoppedBy != "" && j.StoppedBy != StoppedByUnknown {
		parts = append(parts, "stopped by "+j.StoppedBy)
	}
	if j.LauncherAlive != nil {
		if *j.LauncherAlive {
			parts = append(parts, fmt.Sprintf("its launcher (pid %d) is still alive, so the job was killed directly, not torn down with its turn", j.PPID))
		} else {
			parts = append(parts, fmt.Sprintf("its launcher (pid %d) is gone too", j.PPID))
		}
	}
	parts = append(parts, "a waiter that is killed outright (its parent session or turn ended and tore down its children, or SIGKILL) cannot say why; it did NOT run")
	return strings.Join(parts, "; ")
}

// ReadActiveJobs observes queue and runner identities without rewriting job
// records. It includes live runners that temporarily hold no build slot.
func ReadActiveJobs(now time.Time, alive JobAlive) []Job {
	if alive == nil {
		alive = ProcessAlive
	}
	rows, err := os.ReadDir(JobsDir())
	if err != nil {
		return nil
	}
	var jobs []Job
	for _, row := range rows {
		if !strings.HasSuffix(row.Name(), ".json") {
			continue
		}
		j, err := ReadJob(strings.TrimSuffix(row.Name(), ".json"))
		if err != nil || (j.State != JobQueued && j.State != JobRunning) {
			continue
		}
		if jobStarting(j, now) || (j.PID > 0 && j.PIDStart != "" && alive(j.PID, j.PIDStart)) {
			jobs = append(jobs, j)
		}
	}
	return jobs
}

func jobStarting(j Job, now time.Time) bool {
	return j.State == JobQueued && j.PID <= 0 && j.Detached && now.Sub(j.QueuedAt) < jobStartGrace
}

// ObserveJobs lists job records newest first. A queued or running record whose
// process is gone is rewritten as gone with its reason; finished records older
// than a day are pruned. alive nil means the real check.
func ObserveJobs(now time.Time, alive JobAlive) []Job {
	if alive == nil {
		alive = ProcessAlive
	}
	rows, err := os.ReadDir(JobsDir())
	if err != nil {
		return nil
	}
	var out []Job
	for _, row := range rows {
		name := row.Name()
		if !strings.HasSuffix(name, ".json") {
			continue
		}
		j, err := ReadJob(strings.TrimSuffix(name, ".json"))
		if err != nil {
			continue
		}
		// A detached job handed to launchd has no pid until it starts and
		// writes its own record; give it a minute before calling it gone.
		starting := jobStarting(j, now)
		if (j.State == JobQueued || j.State == JobRunning) && !starting && !alive(j.PID, j.PIDStart) {
			j.State = JobGone
			j.EndedAt = now
			if j.StoppedBy == "" {
				j.StoppedBy = StoppedByUnknown
			}
			if j.PPID > 1 {
				up := alive(j.PPID, "")
				j.LauncherAlive = &up
			}
			j.Reason = goneReason(j, now)
			_ = WriteJob(j)
		}
		if j.State == JobDone || j.State == JobGone || j.State == JobCanceled {
			end := j.EndedAt
			if end.IsZero() {
				end = j.QueuedAt
			}
			if now.Sub(end) > jobKeep {
				_ = os.Remove(jobPath(j.ID))
				_ = os.Remove(jobLogPath(j.ID))
				continue
			}
		}
		out = append(out, j)
	}
	pruneOrphanJobLogs(now)
	sort.Slice(out, func(a, b int) bool { return out[a].QueuedAt.After(out[b].QueuedAt) })
	return out
}
