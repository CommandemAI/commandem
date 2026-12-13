package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/buildslot"
)

const slotProgressInterval = 2 * time.Second
const slotProgressStale = 3 * time.Minute

// The slot runner owns both progress and lifecycle writes. Observing the
// stream here also preserves the raw stdout consumed by the hook pipeline.
type slotProgressTracker struct {
	mu        sync.Mutex
	job       *slotJob
	progress  buildslot.JobProgress
	start     time.Time
	lastWrite time.Time
	timer     *time.Timer
	closed    bool
	active    []string
	done      map[string]bool
}

func observeSlotOutput(job *slotJob, child *exec.Cmd, argv []string, tail *tailWriter) *slotProgressTracker {
	if job == nil || !job.ok {
		return nil
	}
	tracker := &slotProgressTracker{
		job: job, start: time.Now(), progress: buildslot.JobProgress{Kind: "generic"},
	}
	writer := &slotProgressWriter{dst: child.Stdout, tracker: tracker}
	if args, ok := slotGoTestJSONArgs(argv); ok {
		tracker.progress.Kind = "go-test"
		total, _ := strconv.Atoi(os.Getenv("COMMANDEM_SLOT_GO_TEST_TOTAL"))
		if total <= 0 {
			total = slotExplicitPackageTotal(args)
		}
		tracker.progress.Total = total
		tracker.done = make(map[string]bool)
		writer.structured = true
		child.Stdout = writer
	}
	if tail != nil {
		// os/exec keeps a single pipe when stdout and stderr share a
		// writer. Preserve the combined output order promised by --tail.
		child.Stdout, child.Stderr = writer, writer
	}
	tracker.save(tracker.start)
	return tracker
}

// The capped test runner invokes Go through env to isolate HOME and support
// state. Inspect argv before the slot's own priority wrapper is applied.
func slotGoTestJSONArgs(argv []string) ([]string, bool) {
	if len(argv) > 0 && filepath.Base(argv[0]) == "env" {
		argv = argv[1:]
		for len(argv) > 0 {
			switch {
			case argv[0] == "-u" && len(argv) > 1:
				argv = argv[2:]
			case strings.Contains(argv[0], "="):
				argv = argv[1:]
			default:
				goto command
			}
		}
	}
command:
	if len(argv) < 3 || argv[1] != "test" {
		return nil, false
	}
	name := strings.TrimSuffix(filepath.Base(argv[0]), ".exe")
	if name != "go" {
		return nil, false
	}
	for _, arg := range argv[2:] {
		switch arg {
		case "-json", "-json=true", "--json", "--json=true":
			return argv[2:], true
		case "-args", "--args", "--":
			return nil, false
		}
	}
	return nil, false
}

// An explicit list gives a total for the straightforward CLI form. A pattern
// or an ambiguous flag may expand to any number of packages. The capped
// runner supplies its precomputed count for invocations with separate values.
func slotExplicitPackageTotal(args []string) int {
	packages := make(map[string]bool)
	for _, arg := range args {
		if strings.HasPrefix(arg, "-") {
			if arg == "-json" || arg == "--json" || strings.Contains(arg, "=") {
				continue
			}
			return 0
		}
		if strings.Contains(arg, "...") || strings.HasSuffix(arg, ".go") ||
			arg == "all" || arg == "std" || arg == "cmd" {
			return 0
		}
		packages[arg] = true
	}
	return max(1, len(packages))
}

func (p *slotProgressTracker) save(now time.Time) {
	p.lastWrite = now
	progress := p.progress
	progress.Elapsed = now.Sub(p.start).Seconds()
	if p.done != nil {
		done := len(p.done)
		progress.Done = &done
	}
	p.job.update(func(job *buildslot.Job) { job.Progress = &progress })
}

// Output-only writes are coalesced. A timer makes the most recent start and
// output visible within the interval even if that package then goes quiet.
func (p *slotProgressTracker) note(events []slotTestEvent) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	p.progress.At = now
	completed := false
	for _, event := range events {
		switch event.Action {
		case "start":
			if !p.done[event.Package] && !slices.Contains(p.active, event.Package) {
				p.active = append(p.active, event.Package)
			}
		case "pass", "fail", "skip":
			if !p.done[event.Package] {
				p.done[event.Package] = true
				completed = true
			}
			if i := slices.Index(p.active, event.Package); i >= 0 {
				p.active = slices.Delete(p.active, i, i+1)
			}
		}
	}
	p.progress.Current = ""
	if len(p.active) > 0 {
		p.progress.Current = p.active[len(p.active)-1]
	}
	if p.progress.Total > 0 && len(p.done) > p.progress.Total {
		p.progress.Total = 0 // The explicit count did not match the stream.
	}
	remaining := slotProgressInterval - now.Sub(p.lastWrite)
	if completed || remaining <= 0 {
		p.save(now)
	} else if p.timer == nil {
		p.timer = time.AfterFunc(remaining, p.flush)
	}
}

func (p *slotProgressTracker) flush() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.timer = nil
	if p.closed || !p.progress.At.After(p.lastWrite) {
		return
	}
	now := time.Now()
	if remaining := slotProgressInterval - now.Sub(p.lastWrite); remaining > 0 {
		p.timer = time.AfterFunc(remaining, p.flush)
		return
	}
	p.save(now)
}

func (p *slotProgressTracker) finish(success bool) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	if p.timer != nil {
		p.timer.Stop()
	}
	if success && p.done != nil {
		p.progress.Total = len(p.done)
	}
	p.progress.Current = ""
	p.save(time.Now())
}

type slotTestEvent struct {
	Action  string
	Package string
	Test    string
}

// Keep only a bounded partial line and forward every byte, including invalid
// JSON and oversized output.
type slotProgressWriter struct {
	dst        io.Writer
	tracker    *slotProgressTracker
	structured bool
	line       []byte
	overflow   bool
}

func (w *slotProgressWriter) Write(data []byte) (int, error) {
	var events []slotTestEvent
	if w.structured {
		for rest := data; len(rest) > 0; {
			line, next, complete := bytes.Cut(rest, []byte{'\n'})
			if len(w.line)+len(line) > 1024*1024 {
				w.overflow = true
			}
			if !w.overflow {
				w.line = append(w.line, line...)
			}
			if complete {
				var event slotTestEvent
				if !w.overflow && json.Unmarshal(w.line, &event) == nil &&
					event.Package != "" && event.Test == "" {
					events = append(events, event)
				}
				w.line = w.line[:0]
				w.overflow = false
			}
			rest = next
		}
	}
	w.tracker.note(events)
	return w.dst.Write(data)
}

func slotProgressAt(job buildslot.Job, now time.Time) buildslot.Job {
	if job.Progress == nil {
		return job
	}
	progress := *job.Progress
	end := now
	if !job.EndedAt.IsZero() {
		end = job.EndedAt
	}
	progress.Elapsed = max(0, end.Sub(job.StartedAt).Seconds())
	// Detached generic commands already write to a log. Use its modification
	// time without replacing the command's inherited file descriptors.
	if progress.Kind == "generic" && job.Log != "" {
		if info, err := os.Stat(job.Log); err == nil && info.ModTime().After(progress.At) {
			progress.At = info.ModTime()
		}
	}
	if !progress.At.IsZero() {
		age := max(0, end.Sub(progress.At).Seconds())
		progress.OutputAge = &age
	}
	job.Progress = &progress
	return job
}

func slotProgressLine(job buildslot.Job) string {
	p := job.Progress
	if p == nil {
		return ""
	}
	elapsed := time.Duration(p.Elapsed * float64(time.Second)).Round(time.Second)
	line := fmt.Sprintf(" · elapsed %s", elapsed)
	if p.Kind == "go-test" && p.Done != nil {
		count := fmt.Sprintf("%d done", *p.Done)
		if p.Total > 0 {
			count = fmt.Sprintf("%d/%d", *p.Done, p.Total)
		}
		line = " · go test " + count
		if p.Current != "" {
			line += " · pkg " + p.Current
		}
		line += " · " + elapsed.String()
	}
	if job.State == buildslot.JobRunning && p.OutputAge != nil {
		age := time.Duration(*p.OutputAge * float64(time.Second))
		if age >= slotProgressStale {
			line += " · no output " + age.Round(time.Minute).String()
		} else if p.Kind == "generic" {
			line += " · last output " + age.Round(time.Second).String() + " ago"
		}
	}
	return line
}
