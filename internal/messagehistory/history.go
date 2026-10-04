// Package messagehistory projects existing coordination stores without rewriting,
// quarantining or joining unrelated records. Peer statements are unverified.
package messagehistory

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/a2a"
	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/board"
	"github.com/CommandemAI/commandem/internal/privacy"
)

const maxFileBytes = 8 * 1024 * 1024
const maxRecordBytes = 256 * 1024
const maxRows = 2000
const maxFiles = 1000
const maxBody = 2048

type Options struct {
	Project string
	Members map[string]bool
	Source  string
	Outcome string
	Lane    string
	Limit   int
	Bodies  bool
	Privacy privacy.Mode
}
type Entry struct {
	ID              string `json:"id"`
	RecordID        string `json:"record_id"`
	Source          string `json:"source"`
	Project         string `json:"project"`
	From            string `json:"from"`
	To              string `json:"to"`
	At              string `json:"at"`
	Stage           string `json:"stage"`
	Summary         string `json:"summary"`
	Store           string `json:"store"`
	ReplyTo         string `json:"reply_to,omitempty"`
	LinkStatus      string `json:"link_status"`
	Body            string `json:"body,omitempty"`
	BodyTruncated   bool   `json:"body_truncated,omitempty"`
	Acknowledgement bool   `json:"acknowledgement,omitempty"`
}
type Coverage struct {
	Source      string `json:"source"`
	Records     int    `json:"records"`
	Invalid     int    `json:"invalid"`
	Duplicates  int    `json:"duplicates"`
	Unavailable bool   `json:"unavailable"`
	Truncated   bool   `json:"truncated"`
	Retention   string `json:"retention"`
}
type Report struct {
	SchemaVersion  int          `json:"schema_version"`
	Scope          string       `json:"scope"`
	Entries        []Entry      `json:"entries"`
	Coverage       []Coverage   `json:"coverage"`
	Omitted        int          `json:"omitted"`
	Privacy        string       `json:"privacy"`
	ContentNotice  string       `json:"content_notice"`
	Limits         []string     `json:"limits"`
	PrivacyMode    privacy.Mode `json:"privacy_mode"`
	BodiesIncluded bool         `json:"bodies_included"`
}

func validLabel(s string, max int) bool {
	if len(s) > max || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if r < 32 || r == 127 {
			return false
		}
	}
	return true
}
func token(s string) bool {
	if s == "" || len(s) > 128 {
		return false
	}
	for _, r := range s {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}
func validTime(s string) bool {
	t, e := time.Parse(time.RFC3339Nano, s)
	return e == nil && !t.IsZero()
}
func validate(o Options) error {
	if o.Limit < 1 || o.Limit > 500 {
		return fmt.Errorf("history limit must be 1..500")
	}
	if o.Source != "" && o.Source != "board" && o.Source != "announce" && o.Source != "bus" {
		return fmt.Errorf("history source must be board, announce or bus")
	}
	if o.Outcome != "" {
		found := false
		for _, s := range []string{"posted", "staged", "delivered", "drafted", "skipped", "expired", "blocked", "asked", "answered", "acknowledged", "acknowledgement_claim", "finding"} {
			found = found || s == o.Outcome
		}
		if !found {
			return fmt.Errorf("unknown history outcome")
		}
	}
	if !validLabel(o.Project, 512) || !validLabel(o.Lane, 128) {
		return fmt.Errorf("invalid history filter")
	}
	if o.Privacy != "" && o.Privacy != privacy.ModeStandard && o.Privacy != privacy.ModeStrict && o.Privacy != privacy.ModeIncognito {
		return fmt.Errorf("invalid history privacy mode")
	}
	return nil
}
func inScope(e Entry, o Options) bool {
	if o.Project != "" {
		return strings.EqualFold(e.Project, o.Project) || strings.EqualFold(e.From, o.Project) || strings.EqualFold(e.To, o.Project) || e.Source == "board" && e.To == board.ToAll
	}
	if o.Members == nil {
		return true
	}
	return o.Members[e.Project] || o.Members[e.From] || o.Members[e.To] || e.Source == "board" && e.To == board.ToAll
}
func matchesLane(e Entry, lane string) bool {
	if lane == "" {
		return true
	}
	for _, s := range []string{e.From, e.To} {
		if strings.EqualFold(s, lane) || strings.EqualFold(strings.SplitN(s, "@", 2)[0], lane) {
			return true
		}
	}
	return false
}

// Build reads only bounded windows of existing regular files. Missing sources
// are empty; invalid or inaccessible records are reported, never repaired here.
func Build(root string, o Options) (Report, error) {
	r := Report{SchemaVersion: 1, Scope: o.Project, Entries: []Entry{}, Coverage: []Coverage{}, Privacy: "metadata only; bodies hidden", ContentNotice: board.EnvelopePreamble,
		Limits: []string{"Delivery means app acceptance, not provider consumption or completed work.", "Acknowledgements and findings are peer-recorded claims, not authenticated facts.", "Legacy ACK prose has no exact reply identity; only explicit reciprocal board references link.", "The board window is bounded; announce receipts retain up to 500 and the bus ledger up to 2000 records."}}
	if o.Privacy == "" {
		o.Privacy = privacy.ModeStandard
	}
	r.PrivacyMode = o.Privacy
	if root == "" {
		return r, fmt.Errorf("support directory unavailable")
	}
	if err := validate(o); err != nil {
		return r, err
	}
	if o.Privacy == privacy.ModeIncognito {
		r.Privacy = "Incognito: history read suppressed"
		return r, nil
	}
	bodies := o.Bodies && o.Privacy != privacy.ModeStrict
	r.BodiesIncluded = bodies
	if bodies {
		r.Privacy = "local board excerpts requested; no new persistence"
	}
	if o.Privacy == privacy.ModeStrict {
		r.Privacy = "Strict: metadata only; bodies suppressed"
	}
	var all []Entry
	add := func(e Entry) {
		if inScope(e, o) {
			all = append(all, e)
		}
	}
	bc := Coverage{Source: "board", Retention: "append-only; latest bounded window"}
	readLines(filepath.Join(root, "board", "board.jsonl"), &bc, func(raw []byte) bool {
		var m board.Message
		if json.Unmarshal(raw, &m) != nil || !token(m.ID) || !validTime(m.At) || m.To == "" || !validLabel(m.To, 512) || !validLabel(m.From, 512) || !board.ValidKind(m.Kind) && m.Kind != "" || m.ReplyTo != "" && !token(m.ReplyTo) {
			return false
		}
		e := Entry{ID: "board:" + m.ID, RecordID: m.ID, Source: "board", Project: m.To, From: m.From, To: m.To, At: m.At, Stage: "posted", Summary: "Board message recorded", Store: "board/board.jsonl", LinkStatus: "none", Acknowledgement: m.Acknowledgement}
		if m.ReplyTo != "" {
			e.ReplyTo = "board:" + m.ReplyTo
			e.LinkStatus = "unresolved"
		}
		if m.Acknowledgement || strings.HasPrefix(strings.TrimSpace(m.Body), "ACK ") {
			e.Stage = "acknowledgement_claim"
			e.Summary = "Acknowledgement claim recorded"
		}
		if strings.HasPrefix(strings.TrimSpace(m.Body), "FINDING ") {
			e.Stage = "finding"
			e.Summary = "Finding recorded by sender"
		}
		if bodies {
			body := []rune(m.Body)
			if len(body) > maxBody {
				body = body[:maxBody]
				e.BodyTruncated = true
			}
			e.Body = string(body)
		}
		add(e)
		return true
	})
	r.Coverage = append(r.Coverage, bc)
	ac := Coverage{Source: "announce", Retention: "latest 500 outcome receipts; staging is transient"}
	readFiles(filepath.Join(root, "announce_receipts"), &ac, func(name string, raw []byte) bool {
		var m announce.Receipt
		if json.Unmarshal(raw, &m) != nil || announce.ValidateReceipt(m) != nil || name != m.ID+".json" {
			return false
		}
		add(Entry{ID: "announce:" + m.ID + ":" + string(m.Outcome), RecordID: m.ID, Source: "announce", Project: m.Project, From: m.From, To: m.To, At: m.ResolvedAt.Format(time.RFC3339Nano), Stage: string(m.Outcome), Summary: string(m.Reason), Store: "announce_receipts/" + name, LinkStatus: "not_recorded"})
		return true
	})
	// Staged records can coexist with a receipt after interrupted cleanup. Keep
	// both observations, qualified by stage; never infer a second delivery.
	readFiles(filepath.Join(root, "announce"), &ac, func(name string, raw []byte) bool {
		var m announce.Record
		if json.Unmarshal(raw, &m) != nil || !token(m.ID) || name != m.ID+".json" || m.Project == "" || !validLabel(m.Project, 512) || !validLabel(m.From, 128) || !validLabel(m.To, 128) || m.CreatedAt.IsZero() {
			return false
		}
		add(Entry{ID: "announce:" + m.ID + ":staged", RecordID: m.ID, Source: "announce", Project: m.Project, From: m.From, To: m.To, At: m.CreatedAt.Format(time.RFC3339Nano), Stage: "staged", Summary: "Staged note remains on disk; delivery unknown", Store: "announce/" + name, LinkStatus: "not_recorded"})
		return true
	})
	r.Coverage = append(r.Coverage, ac)
	lc := Coverage{Source: "bus", Retention: "ledger capped at 2000 records"}
	readLines(filepath.Join(root, "a2a_ledger.jsonl"), &lc, func(raw []byte) bool {
		var m a2a.LedgerEntry
		if json.Unmarshal(raw, &m) != nil || !token(m.ID) || m.TS.IsZero() || !validLabel(m.FromProject, 512) || !validLabel(m.ToProject, 512) || !validLabel(m.FromRun, 128) {
			return false
		}
		switch m.Event {
		case "staged", "delivered", "expired", "blocked", "asked", "answered":
		default:
			return false
		}
		add(Entry{ID: "bus:" + m.ID + ":" + m.Event + ":" + m.TS.Format(time.RFC3339Nano), RecordID: m.ID, Source: "bus", Project: m.ToProject, From: m.FromProject, To: m.ToProject, At: m.TS.Format(time.RFC3339Nano), Stage: m.Event, Summary: "Governed bus " + m.Event + " recorded", Store: "a2a_ledger.jsonl", LinkStatus: "not_recorded"})
		return true
	})
	r.Coverage = append(r.Coverage, lc)
	sort.SliceStable(all, func(i, j int) bool {
		a, _ := time.Parse(time.RFC3339Nano, all[i].At)
		b, _ := time.Parse(time.RFC3339Nano, all[j].At)
		if a.Equal(b) {
			return all[i].ID < all[j].ID
		}
		return a.After(b)
	})
	seen := map[string]bool{}
	ambiguous := map[string]bool{}
	byID := map[string]Entry{}
	unique := []Entry{}
	for _, e := range all {
		if seen[e.ID] {
			if byID[e.ID] != e {
				ambiguous[e.ID] = true
			}
			for i := range r.Coverage {
				if r.Coverage[i].Source == e.Source {
					r.Coverage[i].Duplicates++
				}
			}
			continue
		}
		seen[e.ID] = true
		byID[e.ID] = e
		unique = append(unique, e)
	}
	for _, e := range unique {
		if e.ReplyTo != "" {
			parent, ok := byID[e.ReplyTo]
			switch {
			case ambiguous[e.ReplyTo]:
				e.LinkStatus = "ambiguous_target"
			case !ok:
				e.LinkStatus = "target_not_in_window"
			case e.From == "" || strings.EqualFold(e.From, parent.From):
				e.LinkStatus = "self_or_unknown_sender"
			case !strings.EqualFold(e.To, parent.From) || !strings.EqualFold(parent.To, e.From) && parent.To != board.ToAll:
				e.LinkStatus = "address_mismatch"
			default:
				e.LinkStatus = "explicit_reply"
				if e.Acknowledgement {
					e.Stage = "acknowledged"
					e.Summary = "Explicit peer acknowledgement recorded"
				}
			}
		}
		if (o.Source == "" || o.Source == e.Source) && (o.Outcome == "" || o.Outcome == e.Stage) && matchesLane(e, o.Lane) {
			r.Entries = append(r.Entries, e)
		}
	}
	if len(r.Entries) > o.Limit {
		r.Omitted = len(r.Entries) - o.Limit
		r.Entries = r.Entries[:o.Limit]
	}
	return r, nil
}

func boundedRead(path string, cap int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > cap {
		return nil, fmt.Errorf("invalid or oversized source")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, cap+1))
	if int64(len(b)) > cap {
		return nil, fmt.Errorf("source grew beyond bound")
	}
	return b, err
}
func readLines(path string, c *Coverage, decode func([]byte) bool) {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return
	}
	if err != nil || !info.Mode().IsRegular() {
		c.Unavailable = true
		return
	}
	f, err := os.Open(path)
	if err != nil {
		c.Unavailable = true
		return
	}
	defer f.Close()
	start := int64(0)
	if info.Size() > maxFileBytes {
		start = info.Size() - maxFileBytes
		c.Truncated = true
	}
	data, err := io.ReadAll(io.NewSectionReader(f, start, info.Size()-start))
	if err != nil {
		c.Unavailable = true
		return
	}
	if start > 0 {
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			data = data[i+1:]
		} else {
			data = nil
		}
	}
	lines := bytes.Split(data, []byte{'\n'})
	if len(lines) > maxRows {
		lines = lines[len(lines)-maxRows:]
		c.Truncated = true
	}
	for _, line := range lines {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		if len(line) > maxRecordBytes || !decode(line) {
			c.Invalid++
		} else {
			c.Records++
		}
	}
}
func readFiles(dir string, c *Coverage, decode func(string, []byte) bool) {
	info, statErr := os.Lstat(dir)
	if os.IsNotExist(statErr) {
		return
	}
	if statErr != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		c.Unavailable = true
		return
	}

	f, err := os.Open(dir)
	if os.IsNotExist(err) {
		return
	}
	if err != nil {
		c.Unavailable = true
		return
	}
	defer f.Close()
	// Bound directory traversal as well as individual record sizes.
	entries, err := f.ReadDir(maxFiles + 1)
	if err != nil && err != io.EOF {
		c.Unavailable = true
		return
	}
	if len(entries) > maxFiles {
		entries = entries[:maxFiles]
		c.Truncated = true
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	totalBytes := 0
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".json") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			c.Invalid++
			continue
		}
		if totalBytes+int(info.Size()) > maxFileBytes {
			c.Truncated = true
			continue
		}
		data, err := boundedRead(filepath.Join(dir, name), maxRecordBytes)
		totalBytes += len(data)
		if err != nil || !decode(name, data) {
			c.Invalid++
		} else {
			c.Records++
		}
	}
}
