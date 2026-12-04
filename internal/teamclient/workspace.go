package teamclient

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/teamkeys"
)

var workspaceIDPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

// Workspace is one joined organization with its verified roster, key
// packets and this Mac's keyring loaded.
type Workspace struct {
	Env    *Env
	Label  string
	Org    *OrgEntry
	Client *Client
	Dev    *teamkeys.DeviceKeys
	Email  string

	Roster    *teamkeys.Roster
	RosterRaw []byte
	Packets   map[uint64]*teamkeys.KeyPacket
	Keyring   *teamkeys.Keyring
	// RewrapRequested is set when the keyring file was unreadable and was
	// set aside: this Mac holds no workspace key until a member device
	// re-wraps one for it.
	RewrapRequested bool
	// Notes are facts Sync found worth telling the person (for example a
	// re-wrap that was offered but did not verify). Pull shows them.
	Notes []string

	root       *teamkeys.RootKey
	keyringDir string
}

func (s *Store) keyringPath(ws string) string { return s.path("org-keyring-" + ws + ".json") }
func (s *Store) rootPath(ws string) string    { return s.path("org-root-" + ws + ".json") }
func (s *Store) cacheDir(ws string) string    { return filepath.Join(s.Dir, "org-cache", ws) }

func validWorkspaceID(id string) error {
	if !workspaceIDPattern.MatchString(id) {
		return fmt.Errorf("%q is not a workspace id (32 lowercase hex characters)", id)
	}
	return nil
}

// OpenWorkspace loads the org named label and the local key material. It
// reads files only; Sync talks to the server.
func (e *Env) OpenWorkspace(label string) (*Workspace, error) {
	cfg, err := e.Store.LoadConfig()
	if err != nil {
		return nil, err
	}
	org := cfg.Orgs[label]
	if org == nil {
		return nil, fmt.Errorf("no organization named %q on this Mac (see `commandem org ls`)", label)
	}
	if err := validWorkspaceID(org.Workspace); err != nil {
		return nil, err
	}
	srv := cfg.Servers[org.Server]
	dev, _, err := e.Store.Device(false)
	if err != nil {
		return nil, err
	}
	w := &Workspace{Env: e, Label: label, Org: org, Dev: dev, Email: srv.Email, Packets: map[uint64]*teamkeys.KeyPacket{}}
	w.Client = e.newClient(org.Server, dev)
	if err := w.loadKeyring(); err != nil {
		return nil, err
	}
	if org.Role == "owner" {
		raw, err := os.ReadFile(e.Store.rootPath(org.Workspace))
		if err != nil {
			return nil, fmt.Errorf("this Mac is the owner of %q but its root key file is missing; run `commandem org recover` with your recovery code", label)
		}
		root, ws, err := teamkeys.ParseRootFile(raw)
		if err != nil {
			if errors.Is(err, teamkeys.ErrNewerSchema) {
				return nil, ErrNewerSchema
			}
			return nil, fmt.Errorf("root key file for %q is unreadable (left unchanged): %w", label, err)
		}
		if ws != org.Workspace {
			return nil, fmt.Errorf("root key file belongs to another workspace")
		}
		w.root = root
	}
	w.loadCache()
	return w, nil
}

// loadKeyring reads the keyring file. A newer schema is left untouched and
// refused; a corrupt file is set aside and read as empty.
func (w *Workspace) loadKeyring() error {
	p := w.Env.Store.keyringPath(w.Org.Workspace)
	raw, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		w.Keyring = teamkeys.NewKeyring(w.Org.Workspace)
		return nil
	}
	if err != nil {
		return err
	}
	kr, err := teamkeys.ParseKeyring(raw)
	if err == nil && kr.Workspace != w.Org.Workspace {
		err = teamkeys.ErrMalformed
	}
	switch {
	case err == nil:
		w.Keyring = kr
	case errors.Is(err, teamkeys.ErrNewerSchema):
		return ErrNewerSchema
	default:
		if _, qerr := store.QuarantineCorrupt(p); qerr != nil {
			return qerr
		}
		w.Keyring = teamkeys.NewKeyring(w.Org.Workspace)
		w.RewrapRequested = true
	}
	return nil
}

func (w *Workspace) saveKeyring() error {
	raw, err := w.Keyring.Marshal()
	if err != nil {
		return err
	}
	return store.WriteAtomic(w.Env.Store.keyringPath(w.Org.Workspace), raw, 0o600)
}

// loadCache reads the roster and packets this Mac last verified. They are
// only a starting point (the pinned root key re-verifies them on use).
func (w *Workspace) loadCache() {
	dir := w.Env.Store.cacheDir(w.Org.Workspace)
	rootPub := ed25519.PublicKey(w.Org.RootPub)
	if raw, err := os.ReadFile(filepath.Join(dir, "roster.json")); err == nil {
		if s, err := teamkeys.ParseSigned(raw); err == nil {
			if r, err := teamkeys.VerifyRoster(s, rootPub, nil); err == nil && r.Workspace == w.Org.Workspace {
				w.Roster, w.RosterRaw = r, raw
			}
		}
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "packets"))
	for _, ent := range entries {
		raw, err := os.ReadFile(filepath.Join(dir, "packets", ent.Name()))
		if err != nil {
			continue
		}
		if s, err := teamkeys.ParseSigned(raw); err == nil {
			if p, err := teamkeys.VerifyKeyPacket(s, rootPub, w.Org.Workspace); err == nil {
				w.Packets[p.Epoch] = p
			}
		}
	}
}

func (w *Workspace) cachePath(parts ...string) string {
	return filepath.Join(append([]string{w.Env.Store.cacheDir(w.Org.Workspace)}, parts...)...)
}

func (w *Workspace) path(rest string) string { return "/v1/workspaces/" + w.Org.Workspace + rest }

// IsOwner reports whether this Mac holds the workspace root key.
func (w *Workspace) IsOwner() bool { return w.root != nil }

// Sync fetches the roster and every key packet, verifies them against the
// pinned root key, stores what advanced, and opens this device's wraps into
// the keyring. A roster that does not advance, or is signed by another key,
// is refused and nothing is stored.
func (w *Workspace) Sync(ctx context.Context) error {
	rootPub := ed25519.PublicKey(w.Org.RootPub)
	resp, err := w.Client.Do(ctx, "GET", w.path("/roster"), nil)
	if err != nil {
		return fmt.Errorf("fetch roster: %w", err)
	}
	if !bytes.Equal(bytes.TrimSpace(resp.Body), bytes.TrimSpace(w.RosterRaw)) {
		signed, err := teamkeys.ParseSigned(resp.Body)
		if err != nil {
			return fmt.Errorf("roster from the server is unreadable: %w", err)
		}
		ro, err := teamkeys.VerifyRoster(signed, rootPub, w.Roster)
		switch {
		case errors.Is(err, teamkeys.ErrStale):
			return errors.New("the server's roster does not advance past the one this Mac verified; refusing it (possible rollback)")
		case errors.Is(err, teamkeys.ErrNewerSchema):
			return errors.New("the roster was published by a newer Commandem; update this Commandem")
		case err != nil:
			return fmt.Errorf("the server's roster is not signed by this organization's root key: %w", err)
		}
		if ro.Workspace != w.Org.Workspace {
			return errors.New("the server's roster names another workspace")
		}
		if err := store.WriteAtomic(w.cachePath("roster.json"), resp.Body, 0o600); err != nil {
			return err
		}
		w.Roster, w.RosterRaw = ro, append([]byte(nil), resp.Body...)
	}
	list, err := w.Client.Do(ctx, "GET", w.path("/keypackets"), nil)
	if err != nil {
		return fmt.Errorf("fetch key packets: %w", err)
	}
	var meta struct {
		Packets []struct {
			Epoch         uint64 `json:"epoch"`
			RosterVersion uint64 `json:"roster_version"`
		} `json:"packets"`
	}
	if err := json.Unmarshal(list.Body, &meta); err != nil {
		return errors.New("key packet list from the server is unreadable")
	}
	for _, m := range meta.Packets {
		if have := w.Packets[m.Epoch]; have != nil && have.RosterVersion >= m.RosterVersion {
			continue
		}
		pr, err := w.Client.Do(ctx, "GET", w.path("/keypackets/"+strconv.FormatUint(m.Epoch, 10)), nil)
		if err != nil {
			return fmt.Errorf("fetch key packet: %w", err)
		}
		signed, err := teamkeys.ParseSigned(pr.Body)
		if err != nil {
			return fmt.Errorf("key packet is unreadable: %w", err)
		}
		p, err := teamkeys.VerifyKeyPacket(signed, rootPub, w.Org.Workspace)
		if err != nil || p.Epoch != m.Epoch {
			return fmt.Errorf("key packet for epoch %d is not signed by this organization's root key", m.Epoch)
		}
		if err := store.WriteAtomic(w.cachePath("packets", strconv.FormatUint(m.Epoch, 10)+".json"), pr.Body, 0o600); err != nil {
			return err
		}
		w.Packets[m.Epoch] = p
	}
	changed := false
	for epoch, p := range w.Packets {
		if _, ok := w.Keyring.Get(epoch); ok {
			continue
		}
		key, err := w.Dev.OpenPacket(p)
		if errors.Is(err, teamkeys.ErrNoWrap) {
			continue // not wrapped for this device (yet)
		}
		if err != nil {
			return fmt.Errorf("could not open the key for epoch %d: %w", epoch, err)
		}
		if err := w.Keyring.Add(epoch, key); err != nil {
			return err
		}
		changed = true
	}
	if w.Roster != nil {
		if added, err := w.openRewraps(ctx); err != nil {
			return err
		} else if added {
			changed = true
		}
	}
	if changed {
		return w.saveKeyring()
	}
	return nil
}

// openRewraps fetches the re-wraps a member device made for this device and
// opens the one for the current epoch into the keyring. It does nothing when
// the key is already held. The key is checked against the root-signed
// commitment in the key packet, so a false re-wrap is refused.
func (w *Workspace) openRewraps(ctx context.Context) (bool, error) {
	epoch := w.Roster.Epoch
	if _, ok := w.Keyring.Get(epoch); ok {
		return false, nil
	}
	p := w.Packets[epoch]
	if p == nil {
		return false, nil
	}
	resp, err := w.Client.Do(ctx, "GET", w.path("/rewraps"), nil)
	if err != nil {
		if IsStatus(err, http.StatusNotFound) || IsStatus(err, http.StatusForbidden) {
			return false, nil
		}
		return false, fmt.Errorf("fetch re-wraps: %w", err)
	}
	var list struct {
		Rewraps []struct {
			Epoch  uint64 `json:"epoch"`
			Rewrap string `json:"rewrap"`
		} `json:"rewraps"`
	}
	if json.Unmarshal(resp.Body, &list) != nil {
		return false, errors.New("re-wrap list from the server is unreadable")
	}
	for _, r := range list.Rewraps {
		if r.Epoch != epoch {
			continue
		}
		signed, err := teamkeys.ParseSigned([]byte(r.Rewrap))
		if err != nil {
			w.Notes = append(w.Notes, "a re-wrap of the workspace key was offered for this Mac but is unreadable, so it was ignored; ask a member to run `commandem org rewrap` again")
			continue
		}
		key, err := w.Dev.OpenRewrap(signed, w.Roster, p)
		if err != nil {
			// A re-wrap that does not verify is ignored, never trusted.
			w.Notes = append(w.Notes, fmt.Sprintf("a re-wrap of the workspace key was offered for this Mac but did not verify (%v), so it was ignored; ask a member to run `commandem org rewrap` again", err))
			continue
		}
		if err := w.Keyring.Add(epoch, key); err != nil {
			return false, err
		}
		return true, nil
	}
	return false, nil
}

// WorkspaceKey returns the key of epoch, walking back links when this Mac
// holds only a newer one.
func (w *Workspace) WorkspaceKey(epoch uint64) (teamkeys.SecretKey, error) {
	k, err := w.Keyring.Resolve(epoch, w.Packets)
	if err != nil {
		if w.RewrapRequested {
			return k, errors.New("this Mac's keyring was unreadable and was set aside; ask a member to re-wrap the workspace key for this device")
		}
		return k, fmt.Errorf("this Mac does not hold the workspace key for epoch %d yet (it is wrapped to a device when the owner admits it or rotates; run `commandem org pull`)", epoch)
	}
	return k, nil
}

func normalizeEmail(s string) (string, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	at := strings.LastIndex(s, "@")
	if at < 1 || at == len(s)-1 || strings.ContainsAny(s, " \t\r\n/") || len(s) > 254 {
		return "", fmt.Errorf("expected an email address, got %q", s)
	}
	return s, nil
}
