package activity

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/checks"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/runhistory"
	"github.com/CommandemAI/commandem/internal/support"
)

// Project reads have their own finite admission contract. The original Gather
// remains unchanged for Home/workspace consumers. A refused scoped read yields
// no events, rather than an apparently complete partial feed.
type projectLimits struct {
	fileBytes, sharedBytes int64
	fileRecords, records   int
	recordBytes, response  int
}

func defaultProjectLimits() projectLimits {
	return projectLimits{8 << 20, 24 << 20, 8192, 32768, 256 << 10, 1 << 20}
}

type projectBudget struct {
	ctx    context.Context
	limits projectLimits
	bytes  int64
	rows   int
}

type projectFeedError struct{ source, code string }

func (e *projectFeedError) Error() string {
	return fmt.Sprintf("activity: exact-project feed unavailable (%s: %s); no partial events returned", e.source, e.code)
}
func projectFailure(source, code string) error { return &projectFeedError{source, code} }

// scopedReader counts actual bytes, including the one-byte overflow witness.
// Each of the four stores may read at most fileBytes+1; shared physical work
// is at most sharedBytes+4. Overflow prefixes are never returned as a feed.
type scopedReader struct {
	source io.Reader
	budget *projectBudget
	read   int64
}

func (r *scopedReader) Read(p []byte) (int, error) {
	left := min(r.budget.limits.fileBytes-r.read, r.budget.limits.sharedBytes-r.budget.bytes)
	if left < 0 {
		return 0, projectFailure("stores", "byte_limit")
	}
	if int64(len(p)) > left+1 {
		p = p[:left+1]
	}
	n, err := r.source.Read(p)
	r.read += int64(n)
	r.budget.bytes += int64(n)
	if int64(n) > left {
		return n, projectFailure("stores", "byte_limit")
	}
	return n, err
}

func (b *projectBudget) scan(input io.Reader, visit func([]byte) error) error {
	if b.limits.recordBytes < 1 {
		return projectFailure("stores", "invalid_limits")
	}
	reader := bufio.NewReaderSize(&scopedReader{source: input, budget: b}, b.limits.recordBytes+1)
	rows := 0
	for {
		if b.ctx != nil && b.ctx.Err() != nil {
			return projectFailure("stores", "cancelled")
		}
		line, err := reader.ReadSlice('\n')
		if len(line) != 0 {
			rows++
			b.rows++
			if rows > b.limits.fileRecords || b.rows > b.limits.records {
				return projectFailure("stores", "record_limit")
			}
			if len(line) > b.limits.recordBytes || errors.Is(err, bufio.ErrBufferFull) {
				return projectFailure("stores", "record_size_limit")
			}
			// A byte-limit/read failure can accompany a prefix. Do not decode it.
			if err != nil && !errors.Is(err, io.EOF) {
				return projectFailure("stores", "read_failed")
			}
			if len(strings.TrimSpace(string(line))) != 0 {
				if visitErr := visit(line); visitErr != nil {
					return visitErr
				}
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return projectFailure("stores", "read_failed")
		}
	}
}

func (b *projectBudget) file(name string, visit func([]byte) error) error {
	path := support.Path(name)
	if path == "" {
		return projectFailure(name, "source_unavailable")
	}
	// Nonblocking open prevents a substituted FIFO from waiting for a writer.
	// This is local store admission, not descriptor-bound archive authority.
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return projectFailure(name, "open_failed")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return projectFailure(name, "not_regular")
	}
	if err := b.scan(f, visit); err != nil {
		var refused *projectFeedError
		if errors.As(err, &refused) {
			return projectFailure(name, refused.code)
		}
		return projectFailure(name, "read_failed")
	}
	return nil
}

// GatherProject selects exact resolved identities before source/output caps.
// Projectless global directive-sync events are deliberately excluded: their
// multi-project title is not an exact-project news item.
func GatherProject(ctx context.Context, config registry.ProjectConfig, limit int) ([]Event, error) {
	return gatherProject(ctx, config, limit, defaultProjectLimits(), nil)
}

func gatherProject(ctx context.Context, config registry.ProjectConfig, limit int, limits projectLimits, git *projectGit) ([]Event, error) {
	if ctx == nil || config.Name == "" || !filepath.IsAbs(config.WorkingDir) {
		return nil, projectFailure("scope", "invalid_project")
	}
	if ctx.Err() != nil {
		return nil, projectFailure("scope", "cancelled")
	}
	if limit <= 0 {
		limit = 50
	}
	budget := &projectBudget{ctx: ctx, limits: limits}
	events := []Event{}
	add := func(e Event) {
		if e.Project == config.Name {
			events = append(events, e)
		}
	}
	decode := func(raw []byte, into any) error {
		if ctx.Err() != nil {
			return projectFailure("scope", "cancelled")
		}
		if json.Unmarshal(raw, into) != nil {
			return projectFailure("stores", "invalid_record")
		}
		return nil
	}
	visitReceipt := func(raw []byte) error {
		var r agents.Receipt
		if err := decode(raw, &r); err != nil {
			return err
		}
		if r.Project == config.Name {
			if r.FinishedAt.IsZero() {
				return projectFailure("receipts.jsonl", "invalid_timestamp")
			}
			ok := agents.ReceiptCompleted(r.Reason)
			add(Event{ID: "run:" + r.Project + ":" + r.FinishedAt.UTC().Format(time.RFC3339Nano),
				Kind: KindRun, Project: r.Project, TS: r.FinishedAt,
				Title: strings.TrimSpace(r.Kind + " " + r.Reason), Detail: truncate(r.Task, 100), OK: &ok})
		}
		return nil
	}
	if err := budget.file("receipts.jsonl", visitReceipt); err != nil {
		return nil, err
	}
	// Archived receipt segments are read-only history; an unreadable or
	// corrupt one is skipped (read as empty), never fatal and never rewritten.
	// It reads through runhistory's own byte and record bounds, not the
	// fail-closed live-store budget, so it cannot starve the other stores.
	archived, _ := runhistory.Read[agents.Receipt](runhistory.ReceiptPaths(support.Path("receipts.jsonl"))[1:], runhistory.Bounds{MaxRecords: 2000})
	for _, r := range archived {
		if r.Project == config.Name && !r.FinishedAt.IsZero() {
			ok := agents.ReceiptCompleted(r.Reason)
			add(Event{ID: "run:" + r.Project + ":" + r.FinishedAt.UTC().Format(time.RFC3339Nano),
				Kind: KindRun, Project: r.Project, TS: r.FinishedAt,
				Title: strings.TrimSpace(r.Kind + " " + r.Reason), Detail: truncate(r.Task, 100), OK: &ok})
		}
	}
	if err := budget.file("history.jsonl", func(raw []byte) error {
		var h checks.HistoryEntry
		if err := decode(raw, &h); err != nil {
			return err
		}
		if h.Project != config.Name {
			return nil
		}
		if h.TS.IsZero() {
			return projectFailure("history.jsonl", "invalid_timestamp")
		}
		var ok *bool
		if value, present := h.Detail["ok"].(bool); present {
			ok = &value
		} else {
			switch h.Event {
			case "check_recovered", "completed", "started":
				value := true
				ok = &value
			case "check_failed", "error", "stopped":
				value := false
				ok = &value
			}
		}
		add(Event{ID: "check:" + h.Project + ":" + h.TS.UTC().Format(time.RFC3339Nano),
			Kind: KindCheck, Project: h.Project, TS: h.TS, Title: strings.ReplaceAll(h.Event, "_", " "), OK: ok})
		return nil
	}); err != nil {
		return nil, err
	}
	if err := budget.file("deploys.jsonl", func(raw []byte) error {
		var d deployLine
		if err := decode(raw, &d); err != nil {
			return err
		}
		if d.Project != config.Name {
			return nil
		}
		ts, valid := parseTS(d.TS)
		if !valid {
			return projectFailure("deploys.jsonl", "invalid_timestamp")
		}
		title := "deployed " + d.Version
		if !d.OK {
			title = "deploy failed " + d.Version
		}
		if d.Forced {
			title += " (forced)"
		}
		add(Event{ID: "deploy:" + d.Project + ":" + d.TS, Kind: KindDeploy, Project: d.Project, TS: ts, Title: title, OK: &d.OK})
		return nil
	}); err != nil {
		return nil, err
	}
	if git == nil {
		git = newProjectGit()
	}
	commits, err := git.commits(ctx, config)
	if err != nil {
		return nil, err
	}
	events = append(events, commits...)
	sort.SliceStable(events, func(i, j int) bool { return events[i].TS.After(events[j].TS) })
	if len(events) > limit {
		events = events[:limit]
	}
	classifySignificance(events)
	ids := map[string]bool{}
	for _, event := range events {
		ids[event.ID] = true
	}
	comments := map[string][]Comment{}
	if err := budget.file("comments.jsonl", func(raw []byte) error {
		var c Comment
		if err := decode(raw, &c); err != nil {
			return err
		}
		if c.Project == config.Name && ids[c.EventID] {
			comments[c.EventID] = append(comments[c.EventID], c)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if err := attachProjectComments(events, comments, limits.response); err != nil {
		return nil, err
	}
	return events, nil
}

// Estimate includes worst-case JSON string expansion and framing before any
// repeated comment-slice attachment. An estimate refusal does not mean the
// actual encoded response was measured above its ceiling.
func attachProjectComments(events []Event, comments map[string][]Comment, ceiling int) error {
	remaining := int64(ceiling)
	charge := func(fields ...string) bool {
		cost := int64(256)
		for _, field := range fields {
			cost += 6 * int64(len(field))
		}
		remaining -= cost
		return remaining >= 0
	}
	for _, event := range events {
		if !charge(event.ID, event.Kind, event.Project, event.Title, event.Detail, event.URL, event.Significance) {
			return projectFailure("response", "conservative_size_limit")
		}
		for _, c := range comments[event.ID] {
			if !charge(c.ID, c.EventID, c.Project, c.Text) {
				return projectFailure("response", "conservative_size_limit")
			}
		}
	}
	for i := range events {
		items := comments[events[i].ID]
		sort.SliceStable(items, func(i, j int) bool { return items[i].TS.Before(items[j].TS) })
		events[i].Comments = items
	}
	encoded, err := json.MarshalIndent(struct {
		Events []Event `json:"events"`
		Count  int     `json:"count"`
	}{events, len(events)}, "", "  ")
	// emitJSON uses this same indentation plus a terminating newline.
	if err != nil || len(encoded)+1 > ceiling {
		return projectFailure("response", "encoded_size_limit")
	}
	return nil
}
