package landing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/CommandemAI/commandem/internal/filelock"
	"github.com/CommandemAI/commandem/internal/store"
)

var ErrRunnerBusy = errors.New("landing service is already running")

type Outcome struct {
	Schema  int    `json:"schema"`
	ID      string `json:"id"`
	Project string `json:"project,omitempty"`
	SHA     string `json:"sha,omitempty"`
	State   string `json:"state"`
	Exit    int    `json:"exit"`
	OnMain  bool   `json:"on_main"`
	Log     string `json:"log,omitempty"`
	Reason  string `json:"reason,omitempty"`
}

// RunNext holds the exclusive runner lock through execution and the final
// result write. The caller supplies the confined gate and guarded merge
// operation. Queue contents do not select that implementation.
func RunNext(ctx context.Context, root string, execute func(context.Context, Request) Outcome) (bool, error) {
	if err := os.MkdirAll(root, 0700); err != nil {
		return false, err
	}
	lock, err := os.OpenFile(filepath.Join(root, "runner.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return false, err
	}
	defer lock.Close()
	acquired, err := filelock.TryLock(lock)
	if err != nil {
		return false, err
	}
	if !acquired {
		return false, ErrRunnerBusy
	}
	defer filelock.Unlock(lock)

	request, err := claimNext(ctx, root)
	if err != nil || request.ID == "" {
		return false, err
	}
	outcome := execute(ctx, request)
	switch outcome.State {
	case "merged", "red", "conflict", "refused":
	default:
		outcome = Outcome{State: "refused", Exit: 1, Reason: "executor returned no terminal outcome"}
	}
	outcome.ID, outcome.Project, outcome.SHA = request.ID, request.Project, request.SHA
	return true, writeOutcome(root, outcome)
}

func claimNext(ctx context.Context, root string) (Request, error) {
	if err := ctx.Err(); err != nil {
		return Request{}, err
	}
	controlPath := filepath.Join(root, "control.json")
	unlock, err := store.Lock(controlPath)
	if err != nil {
		return Request{}, err
	}
	defer unlock()

	control, err := readControlRecovering(controlPath)
	if err != nil {
		return Request{}, err
	}
	queue := filepath.Join(root, "queue")
	requests, err := readQueueQuarantining(root, queue)
	if err != nil {
		return Request{}, err
	}
	pending := make([]Request, 0, len(requests))
	for _, request := range requests {
		prior, err := ReadOutcome(root, request.ID)
		if errors.Is(err, fs.ErrNotExist) {
			pending = append(pending, request)
			continue
		}
		if errors.Is(err, errInvalid) {
			// A damaged result may hide a merge that happened. Keep the
			// bytes, refuse the request, and never run it again.
			path := filepath.Join(root, "results", request.ID+".json")
			if _, qerr := quarantineFile(path, filepath.Dir(path), request.ID+".json.corrupt"); qerr != nil {
				return Request{}, qerr
			}
			refusal := Outcome{ID: request.ID, Project: request.Project, SHA: request.SHA, State: "refused", Exit: 1,
				Reason: "landing result was corrupt and was quarantined; inspect main before requesting again"}
			if err := writeOutcome(root, refusal); err != nil {
				return Request{}, err
			}
			continue
		}
		if err != nil {
			// I/O or newer-schema: leave this request alone, keep others moving.
			continue
		}
		if prior.State == "gating" {
			// The runner lock proves the previous runner no longer owns
			// this claim. Do not retry an operation that may have merged.
			prior.State, prior.Exit = "refused", 1
			prior.Reason = "previous runner stopped without a verdict; inspect main before requesting again"
			if err := writeOutcome(root, prior); err != nil {
				return Request{}, err
			}
		}
	}
	id := control.Next(pending)
	for _, request := range pending {
		if request.ID == id {
			err := writeOutcome(root, Outcome{ID: id, Project: request.Project, SHA: request.SHA, State: "gating"})
			return request, err
		}
	}
	return Request{}, nil
}

func writeOutcome(root string, outcome Outcome) error {
	outcome.Schema = Schema
	data, err := json.Marshal(outcome)
	if err != nil {
		return err
	}
	return store.WriteAtomic(filepath.Join(root, "results", outcome.ID+".json"), data, 0600)
}

func ReadOutcome(root, id string) (Outcome, error) {
	if !requestID.MatchString(id) {
		return Outcome{}, errors.New("invalid landing request ID")
	}
	data, err := ReadRegular(filepath.Join(root, "results", id+".json"), maxRequestBytes)
	if err != nil {
		return Outcome{}, err
	}
	var outcome Outcome
	if err := json.Unmarshal(data, &outcome); err != nil || outcome.Schema != Schema || outcome.ID != id {
		if err == nil && outcome.Schema > Schema {
			return Outcome{}, errNewerSchema
		}
		return Outcome{}, fmt.Errorf("%w: landing result %s", errInvalid, id)
	}
	switch outcome.State {
	case "gating", "merged", "red", "conflict", "refused":
		return outcome, nil
	default:
		return Outcome{}, fmt.Errorf("%w: landing state for %s", errInvalid, id)
	}
}

// readQueueQuarantining reads each queued request on its own. An entry that
// cannot be read, decoded or validated is moved to root/quarantine and given a
// refused result, so one bad file cannot stall valid work behind it.
func readQueueQuarantining(root, queue string) ([]Request, error) {
	entries, err := os.ReadDir(queue)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var requests []Request
	for _, entry := range entries {
		name := entry.Name()
		id := strings.TrimSuffix(name, ".json")
		if !strings.HasSuffix(name, ".json") || !requestID.MatchString(id) {
			continue
		}
		one, err := Requests(queue, id)
		if err == nil {
			requests = append(requests, one...)
			continue
		}
		if !errors.Is(err, errInvalid) {
			continue // I/O error: retry on the next pass, never refuse.
		}
		// Record the refusal first so a crash leaves the file queued and
		// the next pass finishes the job. A terminal result is never replaced.
		if prior, perr := ReadOutcome(root, id); perr != nil || prior.State == "gating" {
			if perr != nil && !errors.Is(perr, fs.ErrNotExist) {
				if !errors.Is(perr, errInvalid) {
					continue
				}
				rp := filepath.Join(root, "results", id+".json")
				if _, qerr := quarantineFile(rp, filepath.Dir(rp), id+".json.corrupt"); qerr != nil {
					return nil, qerr
				}
			}
			refusal := Outcome{ID: id, State: "refused", Exit: 1, Reason: "invalid landing request quarantined: " + err.Error()}
			if err := writeOutcome(root, refusal); err != nil {
				return nil, err
			}
		}
		if _, err := quarantineFile(filepath.Join(queue, name), filepath.Join(root, "quarantine"), name+".corrupt"); err != nil {
			return nil, err
		}
	}
	slices.SortFunc(requests, func(a, b Request) int {
		if order := a.Created.Compare(b.Created); order != 0 {
			return order
		}
		return strings.Compare(a.ID, b.ID)
	})
	return requests, nil
}

// quarantineFile moves src into dir under name, adding a numeric suffix so an
// earlier quarantined file is never replaced. It returns the final path.
func quarantineFile(src, dir, name string) (string, error) {
	dst, err := freeQuarantineName(dir, name)
	if err != nil {
		return "", err
	}
	return dst, os.Rename(src, dst)
}

// freeQuarantineName returns an unused path for name in dir, creating dir.
func freeQuarantineName(dir, name string) (string, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	dst := filepath.Join(dir, name)
	for n := 1; ; n++ {
		if _, err := os.Lstat(dst); errors.Is(err, fs.ErrNotExist) {
			break
		} else if err != nil {
			return "", err
		}
		dst = filepath.Join(dir, fmt.Sprintf("%s.%d", name, n))
	}
	return dst, nil
}
