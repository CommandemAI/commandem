// Package lanectl is the Go half of Admiral lane control. Go asks, the app
// acts: a verb validates a lane action against the chat lane ledger and stages
// a request file; the app executes it (background, never taking focus) and
// appends its own receipt. This package never starts or stops a process.
//
// Request files live in <support>/lane_requests/<id>.json and receipts are
// appended to <support>/lane_receipts.jsonl. State evolves additively: the
// app ignores request fields it does not know and requests with a newer
// schema than it knows.
package lanectl

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/laneid"
	"github.com/CommandemAI/commandem/internal/store"
)

const (
	SchemaVersion = 1
	// Lifetime is how long the app may still act on a staged request.
	Lifetime = 5 * time.Minute

	Start  = "start"
	Resume = "resume"
	Fresh  = "fresh"
	Stop   = "stop"

	StatusRequested = "requested"
	StatusRefused   = "refused"
)

// Request is the file the app consumes. Background is always true: lane
// control never takes focus.
type Request struct {
	Schema     int       `json:"schema_version"`
	ID         string    `json:"id"`
	Action     string    `json:"action"`
	Project    string    `json:"project"`
	Tab        string    `json:"tab,omitempty"`
	Agent      string    `json:"agent,omitempty"`
	Account    string    `json:"account,omitempty"`
	Model      string    `json:"model,omitempty"`
	SessionID  string    `json:"session_id,omitempty"`
	Note       string    `json:"note,omitempty"`
	Origin     string    `json:"origin"`
	Background bool      `json:"background"`
	CreatedAt  time.Time `json:"created_at"`
	ExpiresAt  time.Time `json:"expires_at"`
}

// Receipt is one line of lane_receipts.jsonl. The app appends further lines
// with status "done" or "failed" for the same request id.
type Receipt struct {
	Schema    int       `json:"schema_version"`
	RequestID string    `json:"request_id,omitempty"`
	Action    string    `json:"action"`
	Project   string    `json:"project"`
	Tab       string    `json:"tab,omitempty"`
	Origin    string    `json:"origin,omitempty"`
	Status    string    `json:"status"`
	Reason    string    `json:"reason,omitempty"`
	At        time.Time `json:"at"`
}

// Row is one tab of a project as the ledger shows it.
type Row struct {
	Project   string `json:"project"`
	Tab       string `json:"tab"`
	LaneName  string `json:"lane_name,omitempty"`
	Agent     string `json:"agent,omitempty"`
	Account   string `json:"account,omitempty"`
	SessionID string `json:"session_id,omitempty"`
	Address   string `json:"address,omitempty"`
	State     string `json:"state"`
	Live      bool   `json:"live"`
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// Rows lists the project's ledger rows. Live means the recorded process is
// still the same process (pid plus start time).
func Rows(lanes []chatlanes.Entry, project string, alive func(int, string) bool) []Row {
	var rows []Row
	for _, l := range lanes {
		if str(l.Project) != project {
			continue
		}
		rows = append(rows, Row{Project: project, Tab: str(l.PreferenceKey), LaneName: l.LaneName,
			Agent: str(l.Agent), Account: str(l.Account), SessionID: str(l.SessionID),
			Address: str(l.Address), State: l.State, Live: laneid.MatchesProcess(l, alive)})
	}
	return rows
}

// SessionLive reports whether any ledger row, in any project, holds the
// session with a verified process. This is the resume guard.
func SessionLive(sessionID string, lanes []chatlanes.Entry, alive func(int, string) bool) bool {
	if sessionID == "" {
		return false
	}
	for _, l := range lanes {
		if str(l.SessionID) == sessionID && laneid.MatchesProcess(l, alive) {
			return true
		}
	}
	return false
}

// Select finds the one row a selector names: the exact tab key, the key's
// last path element, the lane name, or a session id prefix.
func Select(rows []Row, selector string) (Row, error) {
	selector = strings.TrimSpace(selector)
	if selector == "" {
		return Row{}, errors.New("name the tab (its key, lane name or session id prefix)")
	}
	var hits []Row
	for _, r := range rows {
		tail := r.Tab
		if i := strings.LastIndex(tail, "/"); i >= 0 {
			tail = tail[i+1:]
		}
		if r.Tab == selector || tail == selector || (r.LaneName != "" && r.LaneName == selector) ||
			(len(selector) >= 6 && r.SessionID != "" && strings.HasPrefix(r.SessionID, selector)) {
			hits = append(hits, r)
		}
	}
	switch len(hits) {
	case 0:
		return Row{}, fmt.Errorf("no tab matches %q", selector)
	case 1:
		return hits[0], nil
	}
	return Row{}, fmt.Errorf("%q matches %d tabs; name one exactly", selector, len(hits))
}

// Input is everything Plan needs; it reads no files.
type Input struct {
	Action, Project, Selector, Agent, Account, Model, Note, Origin string
	Rows                                                           []Row
	Lanes                                                          []chatlanes.Entry
	Alive                                                          func(int, string) bool
	Now                                                            time.Time
}

// Plan validates one action and returns the request to stage.
func Plan(in Input) (Request, error) {
	now := in.Now
	if now.IsZero() {
		now = time.Now()
	}
	req := Request{Schema: SchemaVersion, Action: in.Action, Project: in.Project, Origin: in.Origin,
		Background: true, CreatedAt: now.UTC(), ExpiresAt: now.UTC().Add(Lifetime)}
	switch in.Action {
	case Start:
		if strings.TrimSpace(in.Agent) == "" {
			return req, errors.New("start needs --agent")
		}
		req.Agent, req.Account, req.Model = in.Agent, in.Account, in.Model
	case Resume, Fresh, Stop:
		row, err := Select(in.Rows, in.Selector)
		if err != nil {
			return req, err
		}
		req.Tab, req.Agent, req.Account = row.Tab, row.Agent, row.Account
		switch in.Action {
		case Resume:
			if row.SessionID == "" {
				return req, errors.New("that tab has no recorded session to resume; use fresh")
			}
			if row.Live || SessionLive(row.SessionID, in.Lanes, in.Alive) {
				return req, errors.New("that session is live in a running chat; refusing to attach a second tab to it")
			}
			req.SessionID = row.SessionID
		case Stop:
			req.Note = strings.TrimSpace(in.Note)
		}
	default:
		return req, fmt.Errorf("unknown lane action %q", in.Action)
	}
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return req, err
	}
	req.ID = hex.EncodeToString(id)
	return req, nil
}

func receiptsPath(dir string) string { return filepath.Join(dir, "lane_receipts.jsonl") }

func appendReceipt(dir string, rc Receipt) error {
	rc.Schema = SchemaVersion
	if rc.At.IsZero() {
		rc.At = time.Now().UTC()
	}
	b, err := json.Marshal(rc)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return store.AppendLine(receiptsPath(dir), b, 0o600)
}

// Submit stages the request for the app and records the receipt.
func Submit(dir string, req Request) (Receipt, error) {
	b, err := json.MarshalIndent(req, "", "  ")
	if err != nil {
		return Receipt{}, err
	}
	reqDir := filepath.Join(dir, "lane_requests")
	if err := os.MkdirAll(reqDir, 0o700); err != nil {
		return Receipt{}, err
	}
	if err := store.WriteAtomic(filepath.Join(reqDir, req.ID+".json"), append(b, '\n'), 0o600); err != nil {
		return Receipt{}, err
	}
	rc := Receipt{RequestID: req.ID, Action: req.Action, Project: req.Project, Tab: req.Tab,
		Origin: req.Origin, Status: StatusRequested}
	return rc, appendReceipt(dir, rc)
}

// Refuse records a refusal receipt. No request is staged.
func Refuse(dir, action, project, reason string) (Receipt, error) {
	rc := Receipt{Action: action, Project: project, Status: StatusRefused, Reason: reason}
	rc.At = time.Now().UTC()
	return rc, appendReceipt(dir, rc)
}
