package serverteam

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"sort"
	"strconv"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/teamkeys"
)

// Roster, key packets and the recovery kit (design 4.2 to 4.5; lane C6).
//
// The server never holds a key, but it does check what it can without one,
// so a member device cannot lock the owner out: the workspace root public
// key is pinned once by an Admin, and every roster, key packet and freeze
// record must verify under it. Rosters only move forward (version up, epoch
// never down). A key packet must belong to the current roster (same epoch
// and roster version); the server keeps the latest packet per epoch, which
// is the one built for the highest roster version at that epoch, and older
// epochs keep their last packet for the back-link walk.

const maxKeyBlob = 1 << 20

var (
	errNoRoot    = &statusError{http.StatusConflict, "this workspace has no pinned root key yet; an Admin pins it with PUT /v1/workspaces/{ws}/root"}
	errNoRoster  = &statusError{http.StatusConflict, "this workspace has no roster yet"}
	errNotStored = &statusError{http.StatusNotFound, "not stored"}
)

func wireOK(body []byte) bool { return len(body) > 0 && utf8.Valid(body) }

func (s *Server) pinRoot(w http.ResponseWriter, r *http.Request, rec workspaceRecord, dev deviceRecord, body []byte) {
	var in struct {
		RootPub []byte `json:"root_pub"`
	}
	if json.Unmarshal(body, &in) != nil || len(in.RootPub) != ed25519.PublicKeySize {
		http.Error(w, `expected {"root_pub": "<base64 Ed25519 public key>"}`, http.StatusBadRequest)
		return
	}
	now := s.c.Now()
	if s.audited(w, r, "root.pin", rec.ID, func() error {
		s.objects.mu.Lock()
		defer s.objects.mu.Unlock()
		ws := s.objects.at(rec.ID)
		if ws.root != nil {
			if ctEq(ws.root.RootPub, in.RootPub) {
				return nil // the same key again: an idempotent retry
			}
			return &statusError{http.StatusConflict, "this workspace already has a different root key; a new root needs a new workspace"}
		}
		pin := rootPin{Schema: objectSchema, RootPub: in.RootPub, PinnedAt: stamp(now), PinnedBy: dev.Email}
		if err := s.objects.write(filepath.Join(rec.ID, "root.json"), pin); err != nil {
			return err
		}
		ws.root = &pin
		return nil
	}) {
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Server) getRoot(w http.ResponseWriter, r *http.Request, rec workspaceRecord, _ deviceRecord, _ []byte) {
	s.objects.mu.Lock()
	ws := s.objects.ws[rec.ID]
	var pin *rootPin
	if ws != nil && ws.root != nil {
		p := *ws.root
		pin = &p
	}
	s.objects.mu.Unlock()
	if pin == nil {
		workspaceError(w, errNotStored)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"schema_version": 1, "root_pub": pin.RootPub,
		"fingerprint": teamkeys.RootFingerprint(pin.RootPub), "pinned_at": pin.PinnedAt, "pinned_by": pin.PinnedBy})
}

func (s *Server) putRoster(w http.ResponseWriter, r *http.Request, rec workspaceRecord, dev deviceRecord, body []byte) {
	signed, err := teamkeys.ParseSigned(body)
	if err != nil || !wireOK(body) {
		blobError(w, err)
		return
	}
	now := s.c.Now()
	if s.audited(w, r, "roster.put", rec.ID, func() error {
		s.objects.mu.Lock()
		defer s.objects.mu.Unlock()
		ws := s.objects.at(rec.ID)
		if ws.root == nil {
			return errNoRoot
		}
		if ws.roster != nil && ws.roster.Blob == string(body) {
			return nil // the same roster again: an idempotent retry
		}
		roster, err := teamkeys.VerifyRoster(signed, ws.root.RootPub, ws.parsed)
		if err != nil {
			return keyError(err)
		}
		if roster.Workspace != rec.ID {
			return &statusError{http.StatusBadRequest, "roster names another workspace"}
		}
		b := storedBlob{Schema: objectSchema, Blob: string(body), PutAt: stamp(now), PutBy: dev.Email, Version: roster.Version, Epoch: roster.Epoch}
		if err := s.objects.write(filepath.Join(rec.ID, "roster.json"), b); err != nil {
			return err
		}
		ws.roster, ws.parsed = &b, roster
		return nil
	}) {
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Server) getRoster(w http.ResponseWriter, r *http.Request, rec workspaceRecord, _ deviceRecord, _ []byte) {
	s.serveBlob(w, rec.ID, func(ws *wsObjects) *storedBlob { return ws.roster }, nil)
}

func (s *Server) putKeyPacket(w http.ResponseWriter, r *http.Request, rec workspaceRecord, dev deviceRecord, body []byte) {
	signed, err := teamkeys.ParseSigned(body)
	if err != nil || !wireOK(body) {
		blobError(w, err)
		return
	}
	now := s.c.Now()
	if s.audited(w, r, "keypacket.put", rec.ID, func() error {
		s.objects.mu.Lock()
		defer s.objects.mu.Unlock()
		ws := s.objects.at(rec.ID)
		if ws.root == nil {
			return errNoRoot
		}
		if ws.parsed == nil {
			return errNoRoster
		}
		p, err := teamkeys.VerifyKeyPacket(signed, ws.root.RootPub, rec.ID)
		if err != nil {
			return keyError(err)
		}
		if p.Epoch != ws.parsed.Epoch || p.RosterVersion != ws.parsed.Version {
			return &statusError{http.StatusConflict, "key packet does not belong to the current roster (epoch " +
				strconv.FormatUint(ws.parsed.Epoch, 10) + ", version " + strconv.FormatUint(ws.parsed.Version, 10) + "); pull and rebuild it"}
		}
		if old := ws.packets[p.Epoch]; old != nil {
			if old.Blob == string(body) {
				return nil
			}
			if p.RosterVersion <= old.RosterVersion {
				return &statusError{http.StatusConflict, "a key packet for a newer roster is already stored for this epoch"}
			}
		}
		b := storedBlob{Schema: objectSchema, Blob: string(body), PutAt: stamp(now), PutBy: dev.Email, Epoch: p.Epoch, RosterVersion: p.RosterVersion}
		if err := s.objects.write(filepath.Join(rec.ID, "keypackets", strconv.FormatUint(p.Epoch, 10)+".json"), b); err != nil {
			return err
		}
		ws.packets[p.Epoch] = &b
		return nil
	}) {
		w.WriteHeader(http.StatusNoContent)
	}
}

// listKeyPackets names, per epoch, the latest packet stored.
func (s *Server) listKeyPackets(w http.ResponseWriter, r *http.Request, rec workspaceRecord, _ deviceRecord, _ []byte) {
	type item struct {
		Epoch         uint64 `json:"epoch"`
		RosterVersion uint64 `json:"roster_version"`
		Size          int    `json:"size"`
		PutAt         string `json:"put_at"`
	}
	out := []item{}
	s.objects.mu.Lock()
	if ws := s.objects.ws[rec.ID]; ws != nil {
		for e, p := range ws.packets {
			out = append(out, item{e, p.RosterVersion, len(p.Blob), p.PutAt})
		}
	}
	s.objects.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Epoch < out[j].Epoch })
	writeJSON(w, http.StatusOK, map[string]any{"schema_version": 1, "packets": out})
}

func (s *Server) getKeyPacket(w http.ResponseWriter, r *http.Request, rec workspaceRecord, _ deviceRecord, _ []byte) {
	epoch, err := strconv.ParseUint(r.PathValue("epoch"), 10, 64)
	if err != nil {
		workspaceError(w, errNotStored)
		return
	}
	s.serveBlob(w, rec.ID, func(ws *wsObjects) *storedBlob { return ws.packets[epoch] }, nil)
}

// putRewrap stores a member device's re-wrap of the current workspace key
// for a device the roster admitted without a wrap (design 4.3, re-wrap on
// request). The server holds no key, so it checks what it can: the re-wrap
// is signed by the sending device, which is active in the roster; it is for
// the target in the path, which is active in the roster and has no wrap in
// the current key packet; and it is for the current epoch. The recipient
// still checks the key against the root-signed commitment when it opens it.
func (s *Server) putRewrap(w http.ResponseWriter, r *http.Request, rec workspaceRecord, dev deviceRecord, body []byte) {
	target := r.PathValue("device")
	if !deviceIDShape.MatchString(target) {
		workspaceError(w, errNotStored)
		return
	}
	signed, err := teamkeys.ParseSigned(body)
	if err != nil || !wireOK(body) {
		blobError(w, err)
		return
	}
	now := s.c.Now()
	if s.audited(w, r, "rewrap.put", rec.ID+" "+target, func() error {
		s.objects.mu.Lock()
		defer s.objects.mu.Unlock()
		ws := s.objects.at(rec.ID)
		if ws.root == nil {
			return errNoRoot
		}
		if ws.parsed == nil {
			return errNoRoster
		}
		rw, err := teamkeys.VerifyRewrap(signed, ws.parsed)
		switch {
		case errors.Is(err, teamkeys.ErrNotInRoster):
			return &statusError{http.StatusForbidden, "the wrapping device is not active in the roster"}
		case err != nil:
			return keyError(err)
		case rw.By != dev.ID:
			return &statusError{http.StatusForbidden, "a device sends only re-wraps it made"}
		case rw.Wrap.Device != target:
			return &statusError{http.StatusBadRequest, "the re-wrap is for another device than the path names"}
		}
		if td, _, ok := ws.parsed.Device(target); !ok || td.State != teamkeys.DeviceActive {
			return &statusError{http.StatusForbidden, "the target device is not active in the roster"}
		}
		if rw.Epoch != ws.parsed.Epoch {
			return &statusError{http.StatusConflict, "the re-wrap is for epoch " + strconv.FormatUint(rw.Epoch, 10) +
				", not the current one (" + strconv.FormatUint(ws.parsed.Epoch, 10) + "); pull and wrap the current key"}
		}
		if stored := ws.packets[rw.Epoch]; stored != nil {
			ps, err := teamkeys.ParseSigned([]byte(stored.Blob))
			if err != nil {
				return err
			}
			p, err := teamkeys.VerifyKeyPacket(ps, ws.root.RootPub, rec.ID)
			if err != nil {
				return err
			}
			for _, wr := range p.Wraps {
				if wr.Device == target {
					return &statusError{http.StatusConflict, "the target already has a wrap in the current key packet"}
				}
			}
		}
		b := storedBlob{Schema: objectSchema, Blob: string(body), PutAt: stamp(now), PutBy: dev.Email, Epoch: rw.Epoch, Device: target}
		if err := s.objects.write(filepath.Join(rec.ID, "rewraps", target+".json"), b); err != nil {
			return err
		}
		ws.rewraps[target] = &b
		return nil
	}) {
		w.WriteHeader(http.StatusNoContent)
	}
}

// listRewraps returns the re-wraps addressed to the calling device for the
// current epoch, so a device admitted while the owner was away gets the key.
func (s *Server) listRewraps(w http.ResponseWriter, r *http.Request, rec workspaceRecord, dev deviceRecord, _ []byte) {
	type item struct {
		Epoch  uint64 `json:"epoch"`
		Rewrap string `json:"rewrap"`
		PutAt  string `json:"put_at"`
	}
	out := []item{}
	s.objects.mu.Lock()
	if ws := s.objects.ws[rec.ID]; ws != nil && ws.parsed != nil {
		if b := ws.rewraps[dev.ID]; b != nil && b.Epoch == ws.parsed.Epoch {
			out = append(out, item{b.Epoch, b.Blob, b.PutAt})
		}
	}
	s.objects.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"schema_version": 1, "rewraps": out})
}

// putRecoveryKit stores the owner's sealed root key. It is not signed (its
// AEAD under the recovery code is its integrity), so only the workspace's
// owner (its creator) may put it, and its root key must be the pinned one.
// Another Admin with a device in the workspace could otherwise replace the
// kit with one sealed under a code only they know.
func (s *Server) putRecoveryKit(w http.ResponseWriter, r *http.Request, rec workspaceRecord, dev deviceRecord, body []byte) {
	if dev.Email != rec.CreatedBy {
		http.Error(w, "only the workspace owner can store its recovery kit", http.StatusForbidden)
		return
	}
	var kit teamkeys.RecoveryKit
	if !wireOK(body) || json.Unmarshal(body, &kit) != nil || kit.SchemaVersion < 1 || len(kit.Ciphertext) == 0 {
		http.Error(w, "expected a recovery kit", http.StatusBadRequest)
		return
	}
	if kit.SchemaVersion > teamkeys.SchemaVersion {
		http.Error(w, "recovery kit is from a newer Commandem than this server understands", http.StatusBadRequest)
		return
	}
	now := s.c.Now()
	if s.audited(w, r, "recoverykit.put", rec.ID, func() error {
		s.objects.mu.Lock()
		defer s.objects.mu.Unlock()
		ws := s.objects.at(rec.ID)
		if ws.root == nil {
			return errNoRoot
		}
		if kit.Workspace != rec.ID || !ctEq(kit.RootPub, ws.root.RootPub) {
			return &statusError{http.StatusBadRequest, "recovery kit is for another workspace or root key"}
		}
		b := storedBlob{Schema: objectSchema, Blob: string(body), PutAt: stamp(now), PutBy: dev.Email}
		if err := s.objects.write(filepath.Join(rec.ID, "recovery-kit.json"), b); err != nil {
			return err
		}
		ws.kit = &b
		return nil
	}) {
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Server) getRecoveryKit(w http.ResponseWriter, r *http.Request, rec workspaceRecord, _ deviceRecord, _ []byte) {
	s.serveBlob(w, rec.ID, func(ws *wsObjects) *storedBlob { return ws.kit }, nil)
}

// serveBlob writes a stored blob's exact bytes. headers may add response
// headers from the stored metadata.
func (s *Server) serveBlob(w http.ResponseWriter, wsID string, pick func(*wsObjects) *storedBlob, headers func(http.Header, storedBlob)) {
	s.objects.mu.Lock()
	var b *storedBlob
	if ws := s.objects.ws[wsID]; ws != nil {
		if got := pick(ws); got != nil {
			c := *got
			b = &c
		}
	}
	s.objects.mu.Unlock()
	if b == nil {
		workspaceError(w, errNotStored)
		return
	}
	if headers != nil {
		headers(w.Header(), *b)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(b.Blob))
}

func blobError(w http.ResponseWriter, err error) {
	if errors.Is(err, teamkeys.ErrNewerSchema) {
		http.Error(w, "published by a newer Commandem than this server understands", http.StatusBadRequest)
		return
	}
	http.Error(w, "expected a signed object as UTF-8 JSON", http.StatusBadRequest)
}

// keyError maps a teamkeys refusal to its status.
func keyError(err error) error {
	switch {
	case errors.Is(err, teamkeys.ErrStale):
		return &statusError{http.StatusConflict, "version or epoch does not advance past the stored one; pull and retry"}
	case errors.Is(err, teamkeys.ErrBadSignature):
		return &statusError{http.StatusForbidden, "not signed by this workspace's root key"}
	case errors.Is(err, teamkeys.ErrWrongWorkspace):
		return &statusError{http.StatusBadRequest, "object names another workspace"}
	case errors.Is(err, teamkeys.ErrNewerSchema):
		return &statusError{http.StatusBadRequest, "published by a newer Commandem than this server understands"}
	default:
		return &statusError{http.StatusBadRequest, "malformed object"}
	}
}

// ctEq compares public values (keys the server already publishes).
func ctEq(a, b []byte) bool { return bytes.Equal(a, b) }
