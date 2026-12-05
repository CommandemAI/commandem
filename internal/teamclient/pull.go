package teamclient

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/teamkeys"
)

// PullResult reports a pull. Notes list every board that was not shown and
// why: nothing is skipped silently.
type PullResult struct {
	View   WorkspaceView
	Boards []BoardView
	Notes  []string
	// FreezesCompleted is how many freeze records the owner's Mac signed.
	FreezesCompleted int
}

func boardCacheName(slot, device string) string { return slot + "-" + device + ".json" }

// Pull fetches the roster, keys and every board, verifies and decrypts
// what this device can read, and replaces the local cache. Text from
// teammates is stored capped and cleaned, for display only.
func (e *Env) Pull(ctx context.Context, label string) (*PullResult, error) {
	w, err := e.OpenWorkspace(label)
	if err != nil {
		return nil, err
	}
	if err := w.Sync(ctx); err != nil {
		return nil, err
	}
	res := &PullResult{}
	res.Notes = append(res.Notes, w.Notes...)
	if w.IsOwner() {
		res.FreezesCompleted, _ = w.finishFreezes(ctx, "")
	}
	resp, err := w.Client.Do(ctx, "GET", w.path("/boards"), nil)
	if err != nil {
		return nil, fmt.Errorf("list boards: %w", err)
	}
	var list struct {
		Boards []struct {
			Slot        string `json:"slot"`
			Device      string `json:"device"`
			Subject     string `json:"subject"`
			Seq         uint64 `json:"seq"`
			Epoch       uint64 `json:"epoch"`
			PublishedAt string `json:"published_at"`
			FrozenAt    string `json:"frozen_at"`
		} `json:"boards"`
	}
	if json.Unmarshal(resp.Body, &list) != nil {
		return nil, errors.New("the team server's board list was not understood")
	}
	rootPub := ed25519.PublicKey(w.Org.RootPub)
	reader := teamkeys.BoardReader{Keys: teamkeys.WorkspaceKeys(w.Keyring, w.Packets)}
	keep := map[string]bool{}
	boards := map[string]BoardView{}
	for _, b := range list.Boards {
		name := boardCacheName(b.Slot, b.Device)
		keep[name] = true
		cached := w.readCachedBoard(name)
		if cached != nil && cached.Seq == b.Seq && cached.FrozenAt == b.FrozenAt && b.Seq > 0 {
			boards[name] = *cached
			continue
		}
		if cached != nil && b.Seq < cached.Seq {
			res.Notes = append(res.Notes, fmt.Sprintf("board %s/%s went from sequence %d back to %d; kept the newer cached copy", short(b.Slot), short(b.Device), cached.Seq, b.Seq))
			boards[name] = *cached
			continue
		}
		br, err := w.Client.Do(ctx, "GET", w.path("/boards/"+b.Slot+"/"+b.Device), nil)
		if err != nil {
			res.Notes = append(res.Notes, fmt.Sprintf("board %s/%s not fetched: %v", short(b.Slot), short(b.Device), err))
			if cached != nil {
				boards[name] = *cached
			}
			continue
		}
		signed, err := teamkeys.ParseSigned(br.Body)
		if err != nil {
			res.Notes = append(res.Notes, fmt.Sprintf("board %s/%s is unreadable and was not shown", short(b.Slot), short(b.Device)))
			continue
		}
		opened, err := reader.Open(signed, w.Roster)
		if err != nil {
			switch {
			case errors.Is(err, teamkeys.ErrNewerSchema):
				res.Notes = append(res.Notes, fmt.Sprintf("board %s/%s was published by a newer Commandem and was not shown", short(b.Slot), short(b.Device)))
			default:
				res.Notes = append(res.Notes, fmt.Sprintf("board %s/%s did not verify (%v) and was not shown", short(b.Slot), short(b.Device), err))
			}
			continue
		}
		h := opened.Header
		if h.Workspace != w.Org.Workspace || h.Slot != b.Slot || h.Device != b.Device || h.Seq != b.Seq {
			res.Notes = append(res.Notes, fmt.Sprintf("board %s/%s does not match what the server listed and was not shown", short(b.Slot), short(b.Device)))
			continue
		}
		if cached != nil && h.Seq < cached.Seq {
			boards[name] = *cached
			continue
		}
		frozenAt := ""
		if opened.DeviceState == teamkeys.DeviceRemoved || b.FrozenAt != "" {
			fz, err := w.Client.Do(ctx, "GET", w.path("/freezes/"+b.Slot+"/"+b.Device), nil)
			var rec *teamkeys.FreezeRecord
			if err == nil {
				if fs, perr := teamkeys.ParseSigned(fz.Body); perr == nil {
					if r, verr := teamkeys.VerifyFreeze(fs, rootPub, w.Org.Workspace); verr == nil && teamkeys.CheckFrozen(r, signed) == nil {
						rec = r
					}
				}
			}
			if rec == nil {
				res.Notes = append(res.Notes, fmt.Sprintf("board %s/%s belongs to a removed member and has no verified freeze record; not shown", short(b.Slot), short(b.Device)))
				continue
			}
			frozenAt = b.FrozenAt
			if frozenAt == "" {
				frozenAt = e.Store.now().UTC().Format(time.RFC3339)
			}
		}
		raw, ok := opened.Section(teamkeys.SectionMain)
		if !ok {
			res.Notes = append(res.Notes, fmt.Sprintf("board %s/%s has no section this Mac holds a key for (%s)", short(b.Slot), short(b.Device), skipReasons(opened)))
			continue
		}
		doc, newer, err := sanitizeDocument(raw)
		if err != nil {
			res.Notes = append(res.Notes, fmt.Sprintf("board %s/%s is not a board document and was not shown", short(b.Slot), short(b.Device)))
			continue
		}
		published, err := timestamp(b.PublishedAt)
		if err != nil {
			published = e.Store.now().UTC().Format(time.RFC3339Nano)
		}
		fv := ""
		if frozenAt != "" {
			if fv, err = timestamp(frozenAt); err != nil {
				fv = ""
			}
		}
		view := BoardView{SchemaVersion: viewSchema, Workspace: w.Org.Workspace, Slot: b.Slot, Device: b.Device, Subject: h.Subject,
			Seq: h.Seq, Epoch: h.Epoch, PublishedAt: published, FrozenAt: fv, NewerSchema: newer, Board: doc}
		if enc, err := json.Marshal(view); err == nil {
			_ = store.WriteAtomic(w.cachePath("boards", name), append(enc, '\n'), 0o600)
		}
		boards[name] = view
	}
	// Drop cached boards the server no longer lists.
	if entries, err := os.ReadDir(w.cachePath("boards")); err == nil {
		for _, ent := range entries {
			if !keep[ent.Name()] {
				_ = os.Remove(w.cachePath("boards", ent.Name()))
			}
		}
	}
	res.Boards = orderedBoards(boards)
	now := e.Store.now().UTC().Format(time.RFC3339)
	if err := e.Store.UpdateConfig(func(c *Config) error {
		if o := c.Orgs[label]; o != nil {
			o.PulledAt = now
		}
		return nil
	}); err != nil {
		return nil, err
	}
	w.Org.PulledAt = now
	res.View = w.View()
	return res, nil
}

func skipReasons(o *teamkeys.OpenedBoard) string {
	var r []string
	for _, s := range o.Skipped {
		r = append(r, s.Reason)
	}
	sort.Strings(r)
	return strings.Join(r, ", ")
}

func short(s string) string {
	if len(s) > 8 {
		return s[:8]
	}
	return s
}

func (w *Workspace) readCachedBoard(name string) *BoardView {
	raw, err := os.ReadFile(w.cachePath("boards", name))
	if err != nil {
		return nil
	}
	var v BoardView
	if json.Unmarshal(raw, &v) != nil || v.SchemaVersion < 1 || v.Workspace != w.Org.Workspace {
		return nil
	}
	return &v
}

// View is the display summary of this organization.
func (w *Workspace) View() WorkspaceView {
	v := WorkspaceView{SchemaVersion: viewSchema, Workspace: w.Org.Workspace, Server: w.Org.Server, Label: w.Label, Role: w.Org.Role,
		Device: w.Dev.ID(), Fingerprint: teamkeys.RootFingerprint(w.Org.RootPub), PulledAt: w.Org.PulledAt}
	if w.Roster != nil {
		if pending, since := w.Roster.RotationPending(); pending {
			v.RotationPendingSince = since.UTC().Format(time.RFC3339)
		}
	}
	return v
}

// Orgs lists the organizations on this Mac from local state only.
func (e *Env) Orgs() ([]WorkspaceView, error) {
	cfg, err := e.Store.LoadConfig()
	if err != nil {
		return nil, err
	}
	dev, _, _ := e.Store.Device(false)
	out := []WorkspaceView{}
	for _, label := range sortedKeys(cfg.Orgs) {
		o := cfg.Orgs[label]
		w := &Workspace{Env: e, Label: label, Org: o, Dev: dev, Packets: map[uint64]*teamkeys.KeyPacket{}}
		if validWorkspaceID(o.Workspace) == nil {
			w.loadCache()
		}
		v := WorkspaceView{SchemaVersion: viewSchema, Workspace: o.Workspace, Server: o.Server, Label: label, Role: o.Role,
			Fingerprint: teamkeys.RootFingerprint(o.RootPub), PulledAt: o.PulledAt}
		if dev != nil {
			v.Device = dev.ID()
		}
		if w.Roster != nil {
			if pending, since := w.Roster.RotationPending(); pending {
				v.RotationPendingSince = since.UTC().Format(time.RFC3339)
			}
		}
		out = append(out, v)
	}
	return out, nil
}

// CachedBoards reads the boards cached by the last pull, without touching
// the network. It is the data source of `org board`.
func (e *Env) CachedBoards(label string) (WorkspaceView, []BoardView, error) {
	cfg, err := e.Store.LoadConfig()
	if err != nil {
		return WorkspaceView{}, nil, err
	}
	o := cfg.Orgs[label]
	if o == nil {
		return WorkspaceView{}, nil, fmt.Errorf("no organization named %q on this Mac (see `commandem org ls`)", label)
	}
	if err := validWorkspaceID(o.Workspace); err != nil {
		return WorkspaceView{}, nil, err
	}
	views, _ := e.Orgs()
	var view WorkspaceView
	for _, v := range views {
		if v.Label == label {
			view = v
		}
	}
	dir := e.Store.cacheDir(o.Workspace)
	entries, _ := os.ReadDir(filepath.Join(dir, "boards"))
	boards := map[string]BoardView{}
	for _, ent := range entries {
		raw, err := os.ReadFile(filepath.Join(dir, "boards", ent.Name()))
		if err != nil {
			continue
		}
		var v BoardView
		if json.Unmarshal(raw, &v) != nil || v.SchemaVersion < 1 || v.Workspace != o.Workspace {
			continue
		}
		boards[ent.Name()] = v
	}
	return view, orderedBoards(boards), nil
}
