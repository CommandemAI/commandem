package teamclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/teamboard"
	"github.com/CommandemAI/commandem/internal/teamkeys"
)

// PushItem is one project's projected board. The caller builds it through
// internal/teamboard from trusted local state; this package only seals and
// sends it.
type PushItem struct {
	Project string
	Board   teamboard.Board
}

// PublishedBoard is one board that reached the server.
type PublishedBoard struct {
	Project string
	Slot    string
	Seq     uint64
	Bytes   int
}

// PushResult reports a push. Unsent names projects whose board could not
// be sent (offline or refused); only the newest unsent board is kept.
type PushResult struct {
	Published            []PublishedBoard
	Unsent               []string
	RotationPendingSince string
	DryRun               bool
	Would                []PublishedBoard
}

// publishEntry is one line of the publish log: facts about a send, never
// board content.
type publishEntry struct {
	At      string `json:"at"`
	Org     string `json:"org"`
	Project string `json:"project"`
	Slot    string `json:"slot"`
	Seq     uint64 `json:"seq,omitempty"`
	Epoch   uint64 `json:"epoch,omitempty"`
	Bytes   int    `json:"bytes,omitempty"`
	Outcome string `json:"outcome"`
	Error   string `json:"error,omitempty"`
}

func (e *Env) logPublish(p publishEntry) {
	p.At = e.Store.now().UTC().Format(time.RFC3339)
	raw, err := json.Marshal(p)
	if err == nil {
		_ = store.AppendLineCapped(e.Store.path(publishLog), raw, 0o600, maxPublishLog)
	}
}

// Push seals each item to the workspace key of the current epoch, signs it
// with this device and replaces this device's board in the item's slot. It
// keeps publishing during a pending rotation and reports how long the
// rotation has been pending.
func (e *Env) Push(ctx context.Context, label string, items []PushItem, dryRun bool) (*PushResult, error) {
	w, err := e.OpenWorkspace(label)
	if err != nil {
		return nil, err
	}
	res := &PushResult{DryRun: dryRun}
	for _, it := range items {
		sh := w.Org.Shares[it.Project]
		if sh == nil || sh.Slot == "" {
			return nil, fmt.Errorf("project %q is not shared with %q; run `commandem org share %s %s --apply`", it.Project, label, it.Project, label)
		}
	}
	if dryRun {
		for _, it := range items {
			doc, err := teamboard.Encode(it.Board)
			if err != nil {
				return nil, err
			}
			res.Would = append(res.Would, PublishedBoard{Project: it.Project, Slot: w.Org.Shares[it.Project].Slot, Bytes: len(doc)})
		}
		return res, nil
	}
	if err := w.Sync(ctx); err != nil {
		var ae *APIError
		if errors.As(err, &ae) || w.Roster == nil {
			return nil, err
		}
		// Offline: seal against the roster and keys already verified and
		// keep the newest board for the next push.
	}
	if w.Roster == nil || !w.Roster.IsActive(w.Dev.ID()) {
		return nil, errors.New("this Mac's device is not an active member of the organization's roster; ask the owner to admit it")
	}
	if pending, since := w.Roster.RotationPending(); pending {
		res.RotationPendingSince = since.UTC().Format(time.RFC3339)
	}
	for _, it := range items {
		sh := w.Org.Shares[it.Project]
		pb, err := w.publishOne(ctx, it, sh.Slot)
		if err != nil {
			e.logPublish(publishEntry{Org: label, Project: it.Project, Slot: sh.Slot, Outcome: "error", Error: limitText(err.Error(), 200)})
			var ae *APIError
			if errors.As(err, &ae) {
				return res, fmt.Errorf("project %q: %w", it.Project, err)
			}
			res.Unsent = append(res.Unsent, it.Project)
			continue
		}
		res.Published = append(res.Published, pb)
		_ = os.Remove(w.cachePath("outbox", sh.Slot+".json"))
	}
	if len(res.Unsent) > 0 {
		return res, fmt.Errorf("could not reach the team server for %d project(s); the next push sends the newest board", len(res.Unsent))
	}
	return res, nil
}

func (w *Workspace) publishOne(ctx context.Context, it PushItem, slot string) (PublishedBoard, error) {
	for attempt := 0; ; attempt++ {
		pb, err := w.sealAndSend(ctx, it, slot)
		if err == nil {
			return pb, nil
		}
		var ae *APIError
		if attempt == 0 && errors.As(err, &ae) && ae.Status == http.StatusConflict {
			// Another device or a rotation moved the epoch or sequence:
			// learn the current state once and retry.
			if serr := w.Sync(ctx); serr != nil {
				return pb, serr
			}
			continue
		}
		return pb, err
	}
}

func (w *Workspace) sealAndSend(ctx context.Context, it PushItem, slot string) (PublishedBoard, error) {
	epoch := w.Roster.Epoch
	wk, err := w.WorkspaceKey(epoch)
	if err != nil {
		return PublishedBoard{}, err
	}
	seq, err := w.nextSeq(ctx, slot)
	if err != nil {
		var ae *APIError
		if errors.As(err, &ae) {
			return PublishedBoard{}, err
		}
		// Offline: the server's sequence is unknown, so the clock stands in.
		seq = uint64(w.Env.Store.now().Unix())
	}
	// Never at or below a sequence this device already used, whatever the
	// clock says: the counter is persisted, so a clock moved backward cannot
	// produce a stale or duplicate sequence.
	last := w.lastSeq(slot)
	if seq <= last {
		seq = last + 1
	}
	w.saveLastSeq(slot, seq)
	doc, err := teamboard.Encode(it.Board)
	if err != nil {
		return PublishedBoard{}, err
	}
	hdr := teamkeys.BoardHeader{Workspace: w.Org.Workspace, Slot: slot, Subject: w.Email, Device: w.Dev.ID(), Seq: seq, Epoch: epoch}
	signed, err := w.Dev.SealBoard(hdr, wk, doc)
	if err != nil {
		return PublishedBoard{}, err
	}
	raw, err := signed.Marshal()
	if err != nil {
		return PublishedBoard{}, err
	}
	// Keep only the newest sealed board in case the send fails.
	_ = store.WriteAtomic(w.cachePath("outbox", slot+".json"), raw, 0o600)
	if _, err := w.Client.Do(ctx, "PUT", w.path("/boards/"+slot+"/"+w.Dev.ID()), raw); err != nil {
		return PublishedBoard{}, err
	}
	w.Env.logPublish(publishEntry{Org: w.Label, Project: it.Project, Slot: slot, Seq: seq, Epoch: epoch, Bytes: len(raw), Outcome: "ok"})
	return PublishedBoard{Project: it.Project, Slot: slot, Seq: seq, Bytes: len(raw)}, nil
}

// nextSeq is one above this device's stored sequence in slot.
func (w *Workspace) nextSeq(ctx context.Context, slot string) (uint64, error) {
	resp, err := w.Client.Do(ctx, "GET", w.path("/boards"), nil)
	if err != nil {
		return 0, err
	}
	var list struct {
		Boards []struct {
			Slot   string `json:"slot"`
			Device string `json:"device"`
			Seq    uint64 `json:"seq"`
		} `json:"boards"`
	}
	if json.Unmarshal(resp.Body, &list) != nil {
		return 0, errors.New("the team server's board list was not understood")
	}
	var seq uint64
	for _, b := range list.Boards {
		if b.Slot == slot && b.Device == w.Dev.ID() && b.Seq > seq {
			seq = b.Seq
		}
	}
	return seq + 1, nil
}

// deleteOwnBoard deletes this device's board in slot from the server.
func (w *Workspace) deleteOwnBoard(ctx context.Context, slot string) error {
	_, err := w.Client.Do(ctx, "DELETE", w.path("/boards/"+slot+"/"+w.Dev.ID()), nil)
	if IsStatus(err, http.StatusConflict) || IsStatus(err, http.StatusNotFound) {
		return nil
	}
	return err
}

// CreateSlot asks the server for a new slot in the workspace.
func (w *Workspace) CreateSlot(ctx context.Context) (string, error) {
	resp, err := w.Client.Do(ctx, "POST", w.path("/slots"), []byte("{}"))
	if IsStatus(err, http.StatusForbidden) {
		return "", errors.New("create slot: the team server lets only the Admin role create a slot for now; ask an admin to share this project, or to change your role")
	}
	if err != nil {
		return "", fmt.Errorf("create slot: %w", err)
	}
	var s struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(resp.Body, &s) != nil || s.ID == "" {
		return "", errors.New("the team server's slot answer was not understood")
	}
	return s.ID, nil
}

// Share binds a project to a new slot (or updates its level and spend) and
// saves it. Slot creation is the only network step.
func (e *Env) Share(ctx context.Context, label, project, level string, spend *bool, setSpend bool) (*Share, error) {
	w, err := e.OpenWorkspace(label)
	if err != nil {
		return nil, err
	}
	var slot string
	if cur := w.Org.Shares[project]; cur != nil {
		slot = cur.Slot
	} else {
		if slot, err = w.CreateSlot(ctx); err != nil {
			return nil, err
		}
	}
	var out *Share
	err = e.Store.UpdateConfig(func(c *Config) error {
		o := c.Orgs[label]
		if o == nil {
			return fmt.Errorf("no organization named %q", label)
		}
		if o.Shares == nil {
			o.Shares = map[string]*Share{}
		}
		sh := o.Shares[project]
		if sh == nil {
			sh = &Share{Slot: slot, SharedAt: e.Store.now().UTC().Format(time.RFC3339)}
			o.Shares[project] = sh
		}
		if level != "" {
			sh.Level = level
		}
		if setSpend {
			sh.Spend = spend
		}
		cp := *sh
		out = &cp
		return nil
	})
	return out, err
}

// Unshare removes a project's binding and deletes this device's board from
// the server.
func (e *Env) Unshare(ctx context.Context, label, project string) error {
	w, err := e.OpenWorkspace(label)
	if err != nil {
		return err
	}
	sh := w.Org.Shares[project]
	if sh == nil {
		return fmt.Errorf("project %q is not shared with %q", project, label)
	}
	if err := w.deleteOwnBoard(ctx, sh.Slot); err != nil {
		return fmt.Errorf("delete the board on the server: %w", err)
	}
	return e.Store.UpdateConfig(func(c *Config) error {
		if o := c.Orgs[label]; o != nil {
			delete(o.Shares, project)
		}
		return nil
	})
}

func (w *Workspace) seqPath(slot string) string { return w.cachePath("seq", slot+".txt") }

// lastSeq is the highest sequence this device sealed in slot, 0 if none.
func (w *Workspace) lastSeq(slot string) uint64 {
	raw, err := os.ReadFile(w.seqPath(slot))
	if err != nil {
		return 0
	}
	n, _ := strconv.ParseUint(strings.TrimSpace(string(raw)), 10, 64)
	return n
}

func (w *Workspace) saveLastSeq(slot string, seq uint64) {
	_ = store.WriteAtomic(w.seqPath(slot), []byte(strconv.FormatUint(seq, 10)+"\n"), 0o600)
}
