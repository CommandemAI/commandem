package serverteam

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/teamkeys"
)

// Boards and freeze records (design 4.6, 3.4; lanes C7, C8).
//
// A board is the device-signed envelope of teamkeys, stored as the exact
// bytes sent: sections the server does not know (the reserved spend
// section, design 4.9) are kept and returned unchanged. The server checks
// only the clear envelope: it names this workspace, a slot of it, the
// sending device and that device's member; it is signed by that device's
// roster key; its epoch is the roster's; its sequence is above the stored
// one. One board per slot and device.
//
// When a member is removed or a device revoked, its boards freeze: kept and
// readable, never written or deleted again by any key. A frozen board is
// served only after a root-signed freeze record that matches its exact
// bytes has been stored (lane A review point 6), so the server never hands
// out an unpinned "last board".

const (
	maxBoardBody          = 1 << 20
	maxBoardsPerWorkspace = 1_000
)

var errFrozen = &statusError{http.StatusConflict, "this board is frozen: its member was removed; it can no longer be written or deleted"}

// validBoardKey is the shape check that runs before anything the caller
// typed in a path can reach the audit log.
func validBoardKey(key boardKey) bool {
	return workspaceID.MatchString(key.slot) && deviceIDShape.MatchString(key.device)
}

func (s *Server) slotExists(rec workspaceRecord, slot string) bool {
	for _, sl := range rec.Slots {
		if sl.ID == slot {
			return true
		}
	}
	return false
}

func (s *Server) putBoard(w http.ResponseWriter, r *http.Request, rec workspaceRecord, dev deviceRecord, body []byte) {
	key := boardKey{r.PathValue("slot"), r.PathValue("device")}
	if key.device != dev.ID {
		http.Error(w, "a device publishes only its own board", http.StatusForbidden)
		return
	}
	if !s.slotExists(rec, key.slot) {
		workspaceError(w, errNotStored)
		return
	}
	signed, err := teamkeys.ParseSigned(body)
	if err != nil || !wireOK(body) {
		blobError(w, err)
		return
	}
	h, err := teamkeys.ReadBoardHeader(signed)
	if err != nil {
		blobError(w, err)
		return
	}
	if h.Workspace != rec.ID || h.Slot != key.slot || h.Device != dev.ID || h.Subject != dev.Email {
		http.Error(w, "board envelope must name this workspace, slot, device and its member", http.StatusBadRequest)
		return
	}
	now := s.c.Now()
	err = func() error {
		s.objects.mu.Lock()
		defer s.objects.mu.Unlock()
		ws := s.objects.at(rec.ID)
		if ws.parsed == nil {
			return errNoRoster
		}
		rd, member, ok := ws.parsed.Device(dev.ID)
		if !ok || member.Subject != dev.Email || !ctEq(rd.SignPub, dev.SignPub) {
			return &statusError{http.StatusForbidden, "this device is not admitted in the workspace roster"}
		}
		if rd.State != teamkeys.DeviceActive {
			return &statusError{http.StatusForbidden, "this device is removed in the roster; its board is not accepted"}
		}
		// Verify the author's signature: no section is opened (no key).
		if _, err := (teamkeys.BoardReader{}).Open(signed, ws.parsed); err != nil {
			if errors.Is(err, teamkeys.ErrNewerSchema) {
				return keyError(err)
			}
			return &statusError{http.StatusForbidden, "board is not signed by its author device"}
		}
		if h.Epoch != ws.parsed.Epoch {
			return &statusError{http.StatusConflict, "board epoch " + strconv.FormatUint(h.Epoch, 10) + " is not the roster's (" +
				strconv.FormatUint(ws.parsed.Epoch, 10) + "); republish under the current workspace key"}
		}
		old := ws.boards[key]
		if old != nil && old.FrozenAt != "" {
			return errFrozen
		}
		if old != nil && h.Seq <= old.Seq {
			return &statusError{http.StatusConflict, "board sequence must be above the stored one (" + strconv.FormatUint(old.Seq, 10) + ")"}
		}
		if old == nil && len(ws.boards) >= maxBoardsPerWorkspace {
			return errWorkspaceFull
		}
		b := storedBlob{Schema: objectSchema, Blob: string(body), PutAt: stamp(now), PutBy: dev.Email,
			Slot: key.slot, Device: key.device, Subject: h.Subject, Seq: h.Seq, Epoch: h.Epoch}
		if err := s.objects.write(boardPath(rec.ID, key), b); err != nil {
			return err
		}
		ws.boards[key] = &b
		return nil
	}()
	if err != nil {
		workspaceError(w, err)
		return
	}
	s.coalesced(dev.Email, "board.publish", rec.ID+" "+key.slot+" "+key.device, now)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) deleteBoard(w http.ResponseWriter, r *http.Request, rec workspaceRecord, dev deviceRecord, _ []byte) {
	key := boardKey{r.PathValue("slot"), r.PathValue("device")}
	if key.device != dev.ID {
		http.Error(w, "a device deletes only its own board", http.StatusForbidden)
		return
	}
	if !validBoardKey(key) {
		workspaceError(w, errNotStored)
		return
	}
	if s.audited(w, r, "board.delete", rec.ID+" "+key.slot+" "+key.device, func() error {
		s.objects.mu.Lock()
		defer s.objects.mu.Unlock()
		ws := s.objects.at(rec.ID)
		old := ws.boards[key]
		if old == nil {
			return errNotStored
		}
		if old.FrozenAt != "" {
			return errFrozen
		}
		if err := os.Remove(filepath.Join(s.objects.dir, boardPath(rec.ID, key))); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		delete(ws.boards, key)
		return nil
	}) {
		w.WriteHeader(http.StatusNoContent)
	}
}

type boardView struct {
	Slot           string `json:"slot"`
	Device         string `json:"device"`
	Subject        string `json:"subject"`
	Seq            uint64 `json:"seq"`
	Epoch          uint64 `json:"epoch"`
	Size           int    `json:"size"`
	PublishedAt    string `json:"published_at"`
	FrozenAt       string `json:"frozen_at,omitempty"`
	FreezeVerified bool   `json:"freeze_verified,omitempty"`
}

// listBoards names every board with its envelope metadata. The entity tag
// changes whenever any board, freeze state or freeze record changes, so a
// client polls with If-None-Match.
func (s *Server) listBoards(w http.ResponseWriter, r *http.Request, rec workspaceRecord, _ deviceRecord, _ []byte) {
	out := []boardView{}
	s.objects.mu.Lock()
	if ws := s.objects.ws[rec.ID]; ws != nil {
		for key, b := range ws.boards {
			out = append(out, boardView{key.slot, key.device, b.Subject, b.Seq, b.Epoch, len(b.Blob), b.PutAt, b.FrozenAt,
				b.FrozenAt != "" && ws.freezes[key] != nil})
		}
	}
	s.objects.mu.Unlock()
	sort.Slice(out, func(i, j int) bool {
		if out[i].Slot != out[j].Slot {
			return out[i].Slot < out[j].Slot
		}
		return out[i].Device < out[j].Device
	})
	sum := sha256.New()
	for _, b := range out {
		sum.Write([]byte(b.Slot + b.Device + strconv.FormatUint(b.Seq, 10) + "|" + b.FrozenAt + strconv.FormatBool(b.FreezeVerified) + "\n"))
	}
	etag := `"` + hex.EncodeToString(sum.Sum(nil))[:32] + `"`
	w.Header().Set("ETag", etag)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"schema_version": 1, "boards": out})
}

func (s *Server) getBoard(w http.ResponseWriter, r *http.Request, rec workspaceRecord, _ deviceRecord, _ []byte) {
	key := boardKey{r.PathValue("slot"), r.PathValue("device")}
	s.objects.mu.Lock()
	var b *storedBlob
	verified := false
	if ws := s.objects.ws[rec.ID]; ws != nil && ws.boards[key] != nil {
		c := *ws.boards[key]
		b, verified = &c, ws.freezes[key] != nil
	}
	s.objects.mu.Unlock()
	if b == nil {
		workspaceError(w, errNotStored)
		return
	}
	if b.FrozenAt != "" && !verified {
		http.Error(w, "this board is frozen and waits for the owner's freeze record; it is not served until one verifies", http.StatusConflict)
		return
	}
	s.coalesced(who(r).session.Email, "board.read", rec.ID+" "+key.slot+" "+key.device, s.c.Now())
	if b.FrozenAt != "" {
		w.Header().Set("Commandem-Board-Frozen-At", b.FrozenAt)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(b.Blob))
}

// putFreeze stores a root-signed freeze record for a frozen board. It must
// verify under the pinned root and match the stored board byte for byte.
func (s *Server) putFreeze(w http.ResponseWriter, r *http.Request, rec workspaceRecord, dev deviceRecord, body []byte) {
	key := boardKey{r.PathValue("slot"), r.PathValue("device")}
	if !validBoardKey(key) {
		workspaceError(w, errNotStored)
		return
	}
	signed, err := teamkeys.ParseSigned(body)
	if err != nil || !wireOK(body) {
		blobError(w, err)
		return
	}
	now := s.c.Now()
	if s.audited(w, r, "freeze.record.put", rec.ID+" "+key.slot+" "+key.device, func() error {
		s.objects.mu.Lock()
		defer s.objects.mu.Unlock()
		ws := s.objects.at(rec.ID)
		if ws.root == nil {
			return errNoRoot
		}
		fr, err := teamkeys.VerifyFreeze(signed, ws.root.RootPub, rec.ID)
		if err != nil {
			return keyError(err)
		}
		board := ws.boards[key]
		if board == nil || fr.Slot != key.slot || fr.Device != key.device {
			return errNotStored
		}
		if board.FrozenAt == "" {
			return &statusError{http.StatusConflict, "this board is not frozen; remove the member or revoke the device first"}
		}
		stored, err := teamkeys.ParseSigned([]byte(board.Blob))
		if err != nil {
			return err
		}
		if err := teamkeys.CheckFrozen(fr, stored); err != nil {
			return &statusError{http.StatusConflict, "freeze record does not match the stored board"}
		}
		b := storedBlob{Schema: objectSchema, Blob: string(body), PutAt: stamp(now), PutBy: dev.Email, Slot: key.slot, Device: key.device}
		if err := s.objects.write(freezePath(rec.ID, key), b); err != nil {
			return err
		}
		ws.freezes[key] = &b
		return nil
	}) {
		w.WriteHeader(http.StatusNoContent)
	}
}

// pendingFreeze gives a root holder the exact stored bytes of a frozen board
// and their digest, so the freeze record it signs pins exactly what the
// server holds. Only a device listed in the roster's root_holders may ask.
// Once the record is stored, it answers with the record instead.
func (s *Server) pendingFreeze(w http.ResponseWriter, r *http.Request, rec workspaceRecord, dev deviceRecord, _ []byte) {
	key := boardKey{r.PathValue("slot"), r.PathValue("device")}
	s.objects.mu.Lock()
	ws := s.objects.ws[rec.ID]
	holder := false
	var board, freeze *storedBlob
	if ws != nil {
		if ws.parsed != nil {
			for _, id := range ws.parsed.RootHolders {
				holder = holder || id == dev.ID
			}
		}
		if b := ws.boards[key]; b != nil {
			c := *b
			board = &c
		}
		if f := ws.freezes[key]; f != nil {
			c := *f
			freeze = &c
		}
	}
	s.objects.mu.Unlock()
	switch {
	case !holder:
		http.Error(w, "only a device that holds the workspace root key may fetch a board pending freeze", http.StatusForbidden)
	case board == nil || board.FrozenAt == "":
		workspaceError(w, &statusError{http.StatusNotFound, "no frozen board at this slot and device"})
	case freeze != nil:
		writeJSON(w, http.StatusOK, map[string]any{"schema_version": 1, "state": "frozen", "frozen_at": board.FrozenAt, "freeze_record": freeze.Blob})
	default:
		signed, err := teamkeys.ParseSigned([]byte(board.Blob))
		if err != nil {
			http.Error(w, "stored board is unreadable", http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"schema_version": 1, "state": "pending", "frozen_at": board.FrozenAt,
			"board": board.Blob, "digest": hex.EncodeToString(teamkeys.BoardDigest(signed))})
	}
}

func (s *Server) getFreeze(w http.ResponseWriter, r *http.Request, rec workspaceRecord, _ deviceRecord, _ []byte) {
	key := boardKey{r.PathValue("slot"), r.PathValue("device")}
	s.serveBlob(w, rec.ID, func(ws *wsObjects) *storedBlob { return ws.freezes[key] }, nil)
}

// auditCoalescer writes at most one line per actor, action, object and
// clock hour (design 3.5), so a busy publisher cannot flood the log.
type auditCoalescer struct {
	mu   sync.Mutex
	hour int64
	seen map[string]bool
}

const maxCoalesced = 100_000

func (c *auditCoalescer) first(actor, action, object string, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	hour := now.Unix() / 3600
	if hour != c.hour || c.seen == nil || len(c.seen) >= maxCoalesced {
		c.hour, c.seen = hour, map[string]bool{}
	}
	key := actor + "\x00" + action + "\x00" + object
	if c.seen[key] {
		return false
	}
	c.seen[key] = true
	return true
}

func (s *Server) coalesced(actor, action, object string, now time.Time) {
	if s.coalesce.first(actor, action, object, now) {
		s.audit.append(AuditEntry{Time: stamp(now), Actor: actor, Role: string(s.grants.role(actor)), Action: action,
			Object: object, Outcome: "ok"})
	}
}
