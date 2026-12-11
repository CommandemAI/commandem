package landing

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/CommandemAI/commandem/internal/store"
)

type ControlAction string

const (
	HoldAction   ControlAction = "hold"
	ResumeAction ControlAction = "resume"
	FirstAction  ControlAction = "first"
	CancelAction ControlAction = "cancel"
)

// Control lives outside the request inbox. It affects the next selection;
// it never signals, cancels, or changes the running gate.
type Control struct {
	Schema   int             `json:"schema"`
	Hold     string          `json:"hold,omitempty"`
	First    string          `json:"first,omitempty"`
	Canceled map[string]bool `json:"canceled,omitempty"`
	// Recovered names the .corrupt file when a damaged ledger was replaced.
	Recovered string `json:"recovered,omitempty"`
	// RecoveryShown is set once a resume has refused and shown the notice.
	RecoveryShown bool `json:"recovery_shown,omitempty"`
}

func ReadControl(path string) (Control, error) {
	control := Control{Schema: Schema}
	data, err := ReadRegular(path, maxRequestBytes)
	if errors.Is(err, fs.ErrNotExist) {
		kept, herr := quarantineOnlyHold(path)
		if herr != nil {
			return Control{}, herr
		}
		if kept != "" {
			control.Recovered = kept
			control.Hold = recoveryHoldPrefix + filepath.Base(kept) + "; review, then land resume"
		}
		return control, nil
	}
	if err != nil {
		return Control{}, err
	}
	control = Control{}
	if err := json.Unmarshal(data, &control); err != nil || control.Schema != Schema ||
		(control.First != "" && !requestID.MatchString(control.First)) {
		if err == nil && control.Schema > Schema {
			return Control{}, errNewerSchema
		}
		return Control{}, fmt.Errorf("%w: landing control ledger; refusing to select work", errInvalid)
	}
	for id, canceled := range control.Canceled {
		if !requestID.MatchString(id) || !canceled {
			return Control{}, fmt.Errorf("%w: landing cancellation in control ledger", errInvalid)
		}
	}
	return control, nil
}

var errNewerSchema = errors.New("landing state was written by a newer Commandem; refusing to rewrite it")

// errRecovered is returned by a resume that found and quarantined a corrupt
// ledger. The ledger may have lost cancellations, so the same call must not
// reopen the queue; the owner reviews the .corrupt file and resumes again.
var errRecovered = errors.New("landing control ledger was corrupt")

const recoveryHoldPrefix = "control ledger was corrupt and was quarantined to "

// readControlRecovering is ReadControl for callers that hold the control lock.
// A permanently invalid ledger is copied to control.json.corrupt (never
// overwritten) and then atomically replaced by a held ledger, so control.json
// is never absent mid-recovery. A .corrupt file with no ledger (a crash in an
// older build) reads as held. I/O errors and newer-schema files are returned
// untouched.
func readControlRecovering(path string) (Control, error) {
	control, _, err := recoverControl(path)
	return control, err
}

// recoverControl also reports the quarantine file when this call created it.
func recoverControl(path string) (Control, string, error) {
	control, err := ReadControl(path)
	if err == nil || !errors.Is(err, errInvalid) {
		return control, "", err
	}
	kept, qerr := copyQuarantine(path, filepath.Dir(path), filepath.Base(path)+".corrupt")
	if qerr != nil {
		return Control{}, "", qerr
	}
	control = Control{Schema: Schema, Recovered: kept, Hold: recoveryHoldPrefix + filepath.Base(kept) + "; review, then land resume"}
	data, err := json.Marshal(control)
	if err != nil {
		return Control{}, "", err
	}
	if err := store.WriteAtomic(path, data, 0600); err != nil {
		return Control{}, "", err
	}
	return control, kept, nil
}

// copyQuarantine keeps the bytes of src under a new name in dir and leaves src
// in place for the caller to replace atomically. A hard link keeps the bytes
// without a copy window; a plain copy is the fallback.
func copyQuarantine(src, dir, name string) (string, error) {
	dst, err := freeQuarantineName(dir, name)
	if err != nil {
		return "", err
	}
	if err := os.Link(src, dst); err == nil {
		return dst, nil
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return "", err
	}
	if err := store.WriteAtomic(dst, data, 0600); err != nil {
		return "", err
	}
	return dst, nil
}

// quarantineOnlyHold returns the .corrupt file when one exists but the live
// ledger is gone: recovery was interrupted, so the queue stays held. A
// directory that cannot be listed is an error (fail closed), never "unheld".
func quarantineOnlyHold(path string) (string, error) {
	entries, err := os.ReadDir(filepath.Dir(path))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	prefix := filepath.Base(path) + ".corrupt"
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), prefix) {
			return filepath.Join(filepath.Dir(path), e.Name()), nil
		}
	}
	return "", nil
}

func UpdateControl(path string, action ControlAction, value string) error {
	_, err := ApplyControl(path, action, value)
	return err
}

// ApplyControl applies one control action under the control lock and returns
// the resulting ledger so a verb can print any recovery notice. A cancel also
// writes a terminal "canceled" result outside the ledger, so a lost or torn
// ledger can never bring a canceled request back.
func ApplyControl(path string, action ControlAction, value string) (Control, error) {
	unlock, err := store.Lock(path)
	if err != nil {
		return Control{}, err
	}
	defer unlock()

	control, _, err := recoverControl(path)
	if err != nil {
		return Control{}, err
	}
	if action == ResumeAction && control.Recovered != "" && !control.RecoveryShown {
		// Recovery is ledger state, whoever did it. The first resume shows
		// the notice and refuses; the next one is the acknowledgment.
		control.RecoveryShown = true
		if err := writeControl(path, control); err != nil {
			return Control{}, err
		}
		return control, fmt.Errorf("%w: kept as %s and the queue stays held; review it, then land resume again", errRecovered, control.Recovered)
	}
	switch action {
	case HoldAction:
		value = strings.TrimSpace(value)
		if value == "" || len(value) > 512 || strings.ContainsAny(value, "\r\n\x00") {
			return Control{}, errors.New("landing hold requires a short, single-line reason")
		}
		control.Hold = value
	case ResumeAction:
		control.Hold, control.Recovered, control.RecoveryShown = "", "", false
	case FirstAction, CancelAction:
		if !requestID.MatchString(value) {
			return Control{}, errors.New("invalid landing request ID")
		}
		if action == FirstAction {
			if control.Canceled[value] {
				return Control{}, errors.New("cannot reorder a canceled landing request")
			}
			control.First = value
		} else {
			if control.Canceled == nil {
				control.Canceled = make(map[string]bool)
			}
			if err := writeCanceledResult(filepath.Dir(path), value); err != nil {
				return Control{}, err
			}
			control.Canceled[value] = true
			if control.First == value {
				control.First = ""
			}
		}
	default:
		return Control{}, errors.New("invalid landing control action")
	}
	if err := writeControl(path, control); err != nil {
		return Control{}, err
	}
	return control, nil
}

func writeControl(path string, control Control) error {
	data, err := json.Marshal(control)
	if err != nil {
		return err
	}
	if len(data) > maxRequestBytes {
		return errors.New("landing control ledger is too large")
	}
	return store.WriteAtomic(path, data, 0600)
}

// writeCanceledResult records a canceled request as a terminal refused result.
// A request that already has any result keeps it: a gating job is never
// signaled, and a terminal result is never replaced.
func writeCanceledResult(root, id string) error {
	if _, err := ReadOutcome(root, id); !errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	out := Outcome{ID: id, State: "refused", Exit: 1, Reason: "canceled"}
	if reqs, err := Requests(filepath.Join(root, "queue"), id); err == nil && len(reqs) == 1 {
		out.Project, out.SHA = reqs[0].Project, reqs[0].SHA
	}
	return writeOutcome(root, out)
}

// Next selects one pending request. The caller filters already claimed or
// completed work and passes the remaining requests in queue order.
func (c Control) Next(requests []Request) string {
	if c.Hold != "" || c.Recovered != "" {
		return ""
	}
	var oldest string
	for _, request := range requests {
		if c.Canceled[request.ID] {
			continue
		}
		if request.ID == c.First {
			return request.ID
		}
		if oldest == "" {
			oldest = request.ID
		}
	}
	return oldest
}
