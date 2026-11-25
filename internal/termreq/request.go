package termreq

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/termshare"
)

// Limits (design 2.1 item 6 and threat T8).
const (
	TTL              = 10 * time.Minute
	PruneAfter       = 24 * time.Hour
	MaxPendingPerPrj = 4
	MaxPendingTotal  = 32
	LaneInterval     = 10 * time.Second
	MaxWait          = TTL
)

var idPattern = regexp.MustCompile(`^tr-[a-f0-9]{24}$`)

// ValidID reports whether id is a request id.
func ValidID(id string) bool { return idPattern.MatchString(id) }

// Requester names who asked. Everything except Verified and the proxy fields
// is a claim read from the environment; the card says so. Verified is true
// only when the proxy found in the process ancestry matches a ledger row.
// The app re-derives verification from ProxyPID and ProxyLstart against its
// own record and never trusts this boolean alone.
type Requester struct {
	Agent       string `json:"agent"`
	Lane        string `json:"lane"`
	ChatProject string `json:"chat_project"`
	ProxyPID    int    `json:"proxy_pid"`
	ProxyLstart string `json:"proxy_lstart"`
	Verified    bool   `json:"verified"`
}

// Request is terminal-requests/<id>.json. It is inert: nothing in this
// package or the verbs acts on it after staging.
type Request struct {
	SchemaVersion    int       `json:"schema_version"`
	ID               string    `json:"id"`
	Kind             string    `json:"kind"`
	Project          string    `json:"project"`
	WorkingDirectory string    `json:"working_directory"`
	Tab              string    `json:"tab,omitempty"`
	Label            string    `json:"label,omitempty"`
	Text             string    `json:"text"`
	Enter            bool      `json:"enter"`
	Requester        Requester `json:"requester"`
	AccessMode       string    `json:"access_mode"`
	Policy           Verdict   `json:"policy"`
	CreatedAt        string    `json:"created_at"`
	ExpiresAt        string    `json:"expires_at"`
}

// Outcome is the answer shown to the caller.
type Outcome struct {
	Outcome string `json:"outcome"`
	Tab     string `json:"tab,omitempty"`
	Reason  string `json:"reason,omitempty"`
}

// Refusal is a request Go will not stage. Reason is in the refusal vocabulary.
type Refusal struct {
	Reason string
	Detail string
}

func (r *Refusal) Error() string { return r.Detail }

func refuse(reason, format string, a ...any) *Refusal {
	return &Refusal{Reason: reason, Detail: fmt.Sprintf(format, a...)}
}

// Dir is the request directory under the support dir.
func Dir() string { return support.Path("terminal-requests") }

func requestPath(id string) string { return filepath.Join(Dir(), id+".json") }
func outcomePath(id string) string { return filepath.Join(Dir(), id+".outcome.json") }

// Deps injects everything outside this package so tests need no process table,
// ledger, screen or clock.
type Deps struct {
	Now      func() time.Time
	NewID    func() string
	Table    func() (Table, error)
	Ledger   func() []LedgerRow
	Tab      TabLookup
	Judge    func(workingDir, text string) Verdict
	StartPID int
	AgentRun bool
	Plugin   bool
	Agent    string
	Lane     string
	ChatProj string
}

// DefaultDeps wires the real process, clock, ledger and tab reader.
func DefaultDeps() Deps {
	return Deps{
		Now:      time.Now,
		NewID:    newID,
		Table:    ReadTable,
		Ledger:   readLedger,
		Tab:      DefaultLookup,
		Judge:    Judge,
		StartPID: os.Getppid(),
		AgentRun: os.Getenv("COMMANDEM_AGENT_RUN") == "1",
		Plugin:   os.Getenv("COMMANDEM_PLUGIN") == "1",
		Agent:    clip(os.Getenv("COMMANDEM_CHAT_AGENT"), 32),
		Lane:     clip(os.Getenv("COMMANDEM_CHAT_ADDRESS"), 128),
		ChatProj: clip(os.Getenv("COMMANDEM_CHAT_PROJECT"), 128),
	}
}

func clip(s string, n int) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || isInvisible(r) {
			return -1
		}
		return r
	}, s)
	if len(s) > n {
		s = s[:n]
	}
	return s
}

func newID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return "tr-" + hex.EncodeToString(b[:])
}

func readLedger() []LedgerRow {
	snap, err := chatlanes.Read(support.InspectionPath("chat_processes.json"))
	if err != nil {
		return nil
	}
	var rows []LedgerRow
	for _, e := range snap.Lanes {
		if e.PID == nil || e.Lstart == nil || e.Project == nil {
			continue
		}
		rows = append(rows, LedgerRow{PID: *e.PID, Lstart: *e.Lstart, Project: *e.Project})
	}
	return rows
}

// Input is one request before the decision steps run.
type Input struct {
	Kind       string // run | type
	Project    string
	Root       string
	Tab        string // type only
	Label      string // run only
	Text       string
	Enter      bool
	Restricted bool // privacy classification is restricted (or unreadable)
}

// Prepare runs the decision steps of design 2.4 in order and returns the
// request that would be staged, or a Refusal. It writes nothing.
//  1. env refusal  2. ancestry  3. content  4. policy  5. restricted project.
//
// Limits (step 5, pending and rate) are applied by Stage, which holds the lock.
func Prepare(in Input, d Deps) (*Request, *Refusal) {
	// 1. Env refusal.
	if d.Plugin {
		return nil, refuse(ReasonPlugin, "a plugin cannot stage terminal requests")
	}
	if d.AgentRun {
		return nil, refuse(ReasonUnattended, "an unattended agent run cannot stage terminal requests")
	}
	// 2. Ancestry. Fails closed: an unreadable process table refuses.
	tbl, err := d.Table()
	if IsPermission(err) {
		// `ps` cannot run here (a seatbelt profile blocks it), so who is
		// asking cannot be established. Refuse, and say it is the sandbox.
		return nil, refuse(ReasonSandboxed, "the process table is not readable from this sandbox")
	}
	if err != nil {
		return nil, refuse(ReasonUnattended, "the process table could not be read to establish who is asking")
	}
	lin := Analyze(tbl, d.StartPID)
	if lin.Unattended {
		return nil, refuse(ReasonUnattended, "an unattended %s run is an ancestor of this request", lin.UnattendedVerb)
	}
	if lin.AccessMode == "plan" {
		return nil, refuse(ReasonPlanMode, "the requesting chat is in Plan mode")
	}
	// 3. Content.
	text := Normalize(in.Text)
	if strings.TrimSpace(text) == "" {
		return nil, refuse(ReasonControlChars, "the text is empty")
	}
	if r := ValidateText(in.Kind, text); r != "" {
		return nil, refuse(r, "the text is not acceptable: %s", r)
	}
	label := in.Label
	if in.Kind == kindRun {
		if strings.TrimSpace(label) == "" {
			return nil, refuse(ReasonControlChars, "run needs a --label")
		}
		if r := ValidateLabel(label); r != "" {
			return nil, refuse(r, "the label is not acceptable: %s", r)
		}
	} else {
		label = ""
	}
	// 5 (type part). A restricted project never takes typed input.
	if in.Kind == kindType {
		if in.Restricted {
			return nil, refuse(ReasonRestrictedProj, "terminal type is refused for a restricted project")
		}
		if !ValidTabID(in.Tab) {
			return nil, refuse(ReasonTabGone, "no such terminal tab")
		}
		st := d.Tab(in.Project, in.Root, in.Tab)
		switch {
		case st.Sandboxed:
			return nil, refuse(ReasonSandboxed, "terminal state is not readable from this sandbox")
		case !st.Found || !st.Running:
			return nil, refuse(ReasonTabGone, "that terminal tab is not running")
		case !st.Shared:
			return nil, refuse(ReasonNotShared, "that terminal tab is not shared with agents")
		}
	}
	// 4. Policy: deny refuses and names the rule; ask is shown on the card.
	v := d.Judge(in.Root, text)
	if v.Verdict == "deny" {
		return nil, refuse(ReasonPolicyDeny, "policy denies this command (%s, %s)", v.Entry, v.Source)
	}
	now := d.Now().UTC()
	req := &Request{
		SchemaVersion:    termshare.SchemaVersion,
		ID:               d.NewID(),
		Kind:             in.Kind,
		Project:          in.Project,
		WorkingDirectory: in.Root,
		Label:            label,
		Text:             text,
		Enter:            in.Enter && in.Kind == kindType,
		AccessMode:       lin.AccessMode,
		Policy:           v,
		CreatedAt:        now.Format(time.RFC3339),
		ExpiresAt:        now.Add(TTL).Format(time.RFC3339),
	}
	if in.Kind == kindType {
		req.Tab = in.Tab
	}
	req.Requester = Requester{Agent: d.Agent, Lane: d.Lane, ChatProject: d.ChatProj}
	if lin.Proxy != nil {
		req.Requester.ProxyPID = lin.Proxy.PID
		req.Requester.ProxyLstart = lin.Proxy.Lstart
		req.Requester.Verified = Verified(lin.Proxy, in.Project, d.Ledger())
	}
	return req, nil
}

// laneKey keys the per-lane spacing on the verified proxy identity (pid and
// start time). Every unverified request shares one bucket: the lane and agent
// strings come from the environment and an agent can change them per call.
func laneKey(r Requester) string {
	if r.Verified && r.ProxyPID != 0 {
		return fmt.Sprintf("proxy:%d:%s", r.ProxyPID, r.ProxyLstart)
	}
	return "unverified"
}

// Stage applies the pending and rate limits under a lock and, unless dryRun,
// writes the request (0600, atomic). A dry run reads the directory if it
// exists and writes nothing, not even the directory.
func Stage(req *Request, now time.Time, dryRun bool) *Refusal {
	dir := Dir()
	if dir == "" {
		return refuse(ReasonRateLimited, "no support directory")
	}
	check := func() *Refusal {
		pendingProject, pendingTotal := 0, 0
		key := laneKey(req.Requester)
		entries, err := Inventory(now)
		if err != nil {
			return inventoryRefusal(err)
		}
		for _, e := range entries {
			if e.Status.Outcome != "pending" {
				continue
			}
			pendingTotal++
			if e.Request.Project == req.Project {
				pendingProject++
			}
			if t, err := time.Parse(time.RFC3339, e.Request.CreatedAt); err == nil &&
				laneKey(e.Request.Requester) == key && now.Sub(t) < LaneInterval {
				return refuse(ReasonRateLimited, "this lane staged a request less than %ds ago", int(LaneInterval/time.Second))
			}
		}
		if pendingProject >= MaxPendingPerPrj {
			return refuse(ReasonRateLimited, "%d requests are already waiting for this project", pendingProject)
		}
		if pendingTotal >= MaxPendingTotal {
			return refuse(ReasonRateLimited, "%d requests are already waiting", pendingTotal)
		}
		return nil
	}
	if dryRun {
		return check()
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		if IsPermission(err) {
			return refuse(ReasonSandboxed, "terminal state is not writable from this sandbox")
		}
		return refuse(ReasonRateLimited, "cannot create the request directory: %v", err)
	}
	var refusal *Refusal
	err := store.WithLock(filepath.Join(dir, "stage"), func() error {
		prune(now)
		if refusal = check(); refusal != nil {
			return nil
		}
		raw, err := json.MarshalIndent(req, "", "  ")
		if err != nil {
			return err
		}
		return store.WriteAtomic(requestPath(req.ID), append(raw, '\n'), 0o600)
	})
	if err != nil {
		if IsPermission(err) {
			return refuse(ReasonSandboxed, "terminal state is not writable from this sandbox")
		}
		return refuse(ReasonRateLimited, "cannot stage the request: %v", err)
	}
	return refusal
}

// Entry is a request with its current status.
type Entry struct {
	Request Request
	Status  Outcome
}

// Load reads one request by id. A corrupt file is quarantined and read as
// missing. The id is validated before any path is built.
func Load(id string) (*Request, error) {
	if !ValidID(id) {
		return nil, fmt.Errorf("invalid request id")
	}
	raw, err := os.ReadFile(requestPath(id))
	if err != nil {
		return nil, err
	}
	var r Request
	if err := json.Unmarshal(raw, &r); err != nil || r.ID != id {
		_, _ = store.QuarantineCorrupt(requestPath(id))
		return nil, fmt.Errorf("request %s is corrupt", id)
	}
	if r.SchemaVersion > termshare.SchemaVersion {
		return nil, fmt.Errorf("request %s was written by a newer version", id)
	}
	return &r, nil
}

// inventoryRefusal names why the request inventory could not be counted. The
// caps need that count, so staging fails closed.
func inventoryRefusal(err error) *Refusal {
	if IsPermission(err) {
		return refuse(ReasonSandboxed, "terminal state is not readable from this sandbox")
	}
	return refuse(ReasonRateLimited, "the pending requests could not be counted (%v), so the caps cannot be enforced", err)
}

// List returns every readable request with its status at now. Read errors are
// swallowed; callers that enforce limits use Inventory.
func List(now time.Time) []Entry {
	out, _ := Inventory(now)
	return out
}

// Inventory returns every readable request with its status at now. A missing
// directory is empty. Any other failure to list the directory or to open a
// request file (permission, I/O) is an error, so a caller never mistakes an
// unreadable inventory for an empty one. A corrupt file is quarantined and
// skipped.
func Inventory(now time.Time) ([]Entry, error) {
	dir := Dir()
	ents, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Entry
	for _, e := range ents {
		name := e.Name()
		if !strings.HasSuffix(name, ".json") || strings.HasSuffix(name, ".outcome.json") {
			continue
		}
		id := strings.TrimSuffix(name, ".json")
		r, err := Load(id)
		if err != nil {
			var pathErr *fs.PathError
			if errors.As(err, &pathErr) && !errors.Is(err, fs.ErrNotExist) {
				return nil, err
			}
			continue
		}
		out = append(out, Entry{Request: *r, Status: Status(r, now)})
	}
	return out, nil
}

// effectiveExpiry is min(expires_at, created_at + TTL). The file's own
// expires_at is never trusted beyond the TTL, and an unparseable expiry or a
// created_at that is unparseable or in the future (beyond one minute of clock
// skew) counts as already expired.
func effectiveExpiry(req *Request, now time.Time) (time.Time, error) {
	created, err := time.Parse(time.RFC3339, req.CreatedAt)
	if err != nil {
		return time.Time{}, err
	}
	if created.After(now.Add(time.Minute)) {
		return time.Time{}, fmt.Errorf("created in the future")
	}
	expires, err := time.Parse(time.RFC3339, req.ExpiresAt)
	if err != nil {
		return time.Time{}, err
	}
	if limit := created.Add(TTL); expires.After(limit) {
		expires = limit
	}
	return expires, nil
}

// Status decides the outcome at read time. An app-written outcome file counts
// only when it is well formed, names this request, uses the vocabulary and was
// decided before expiry. With no valid outcome, a request past its expiry is
// "expired" (decided here, never by a stored flag) and otherwise "pending".
func Status(req *Request, now time.Time) Outcome {
	expires, expErr := effectiveExpiry(req, now)
	if raw, err := os.ReadFile(outcomePath(req.ID)); err == nil {
		var o termshare.RequestOutcome
		if json.Unmarshal(raw, &o) != nil {
			_, _ = store.QuarantineCorrupt(outcomePath(req.ID))
		} else if o.ID == req.ID && o.SchemaVersion <= termshare.SchemaVersion && o.Outcome != "pending" && inList(termshare.RequestOutcomes, o.Outcome) {
			decided, derr := time.Parse(time.RFC3339, o.DecidedAt)
			if derr == nil && (expErr != nil || !decided.After(expires)) {
				tab := o.Tab
				if tab != "" && !ValidTabID(tab) {
					tab = ""
				}
				return Outcome{Outcome: o.Outcome, Tab: tab, Reason: clip(o.Reason, 200)}
			}
		}
	}
	if expErr != nil || !now.Before(expires) {
		return Outcome{Outcome: "expired", Reason: ReasonExpired}
	}
	return Outcome{Outcome: "pending"}
}

func inList(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// AllowReason returns the outcome's allow reason when it is in the vocabulary.
func AllowReason(req *Request) string {
	raw, err := os.ReadFile(outcomePath(req.ID))
	if err != nil {
		return ""
	}
	var o termshare.RequestOutcome
	if json.Unmarshal(raw, &o) != nil || !inList(termshare.AllowReasons, o.Reason) {
		return ""
	}
	return o.Reason
}

// Wait polls for a decision until the deadline. It returns the last status,
// which is "pending" when the deadline passes first.
func Wait(req *Request, d Deps, wait time.Duration) Outcome {
	if wait > MaxWait {
		wait = MaxWait
	}
	deadline := time.Now().Add(wait)
	for {
		st := Status(req, d.Now())
		if st.Outcome != "pending" || !time.Now().Before(deadline) {
			return st
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// prune drops requests (and their outcomes) resolved more than 24 hours ago.
func prune(now time.Time) {
	for _, e := range List(now) {
		if e.Status.Outcome == "pending" {
			continue
		}
		when, err := effectiveExpiry(&e.Request, now)
		if err != nil {
			when, err = time.Time{}, nil // unreadable times: resolved long ago
		}
		if raw, rerr := os.ReadFile(outcomePath(e.Request.ID)); rerr == nil {
			var o termshare.RequestOutcome
			if json.Unmarshal(raw, &o) == nil {
				if t, perr := time.Parse(time.RFC3339, o.DecidedAt); perr == nil {
					when, err = t, nil
				}
			}
		}
		if err == nil && now.Sub(when) > PruneAfter {
			_ = os.Remove(requestPath(e.Request.ID))
			_ = os.Remove(outcomePath(e.Request.ID))
		}
	}
}
