package teamclient

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/teamkeys"
)

// Env is what the org verbs run against: the state store, how to show the
// person a message, how to open the browser for the one confirmation, and
// how patiently to wait for it.
type Env struct {
	Store   *Store
	Browser func(url string) error
	Notice  func(msg string)
	HTTP    *http.Client
	Poll    time.Duration
	Wait    time.Duration
}

func (e *Env) notice(format string, a ...any) {
	if e.Notice != nil {
		e.Notice(fmt.Sprintf(format, a...))
	}
}

func (e *Env) newClient(server string, dev *teamkeys.DeviceKeys) *Client {
	c := NewClient(server, dev)
	if e.HTTP != nil {
		c.HTTP = e.HTTP
	}
	c.Now = e.Store.now
	return c
}

// ErrNotConfirmed means the one browser confirmation did not happen in time.
var ErrNotConfirmed = errors.New("this Mac's device was not confirmed in time; run the same command again to get a new code")

// EnrollResult describes this Mac's device on one server.
type EnrollResult struct {
	Server      string
	Email       string
	Device      string
	Fingerprint string
	Confirmed   bool
	Already     bool
}

// Enroll makes this Mac's device known to the server and waits for the one
// browser confirmation. When the device is already confirmed it does
// nothing else. After this, every request is device-signed.
func (e *Env) Enroll(ctx context.Context, server, email string) (*EnrollResult, error) {
	origin, err := NormalizeServer(server)
	if err != nil {
		return nil, err
	}
	email, err = normalizeEmail(email)
	if err != nil {
		return nil, err
	}
	cfg, err := e.Store.LoadConfig()
	if err != nil {
		return nil, err
	}
	if have, ok := cfg.Servers[origin]; ok && have.Email != "" && have.Email != email {
		return nil, fmt.Errorf("this Mac's device is enrolled on %s as %s, not %s", origin, have.Email, email)
	}
	dev, replaced, err := e.Store.Device(true)
	if err != nil {
		return nil, err
	}
	if replaced {
		e.notice("the old org device key was unreadable and was set aside; this Mac now has a new device")
	}
	c := e.newClient(origin, dev)
	res := &EnrollResult{Server: origin, Email: email, Device: dev.ID(), Fingerprint: dev.Public().Fingerprint()}
	probe := func() (bool, error) {
		_, err := c.Do(ctx, "GET", "/v1/workspaces", nil)
		if err == nil {
			return true, nil
		}
		if IsStatus(err, http.StatusUnauthorized) {
			return false, nil
		}
		return false, err
	}
	if ok, err := probe(); err != nil {
		return nil, err
	} else if ok {
		res.Confirmed, res.Already = true, true
		return res, e.recordServer(origin, email, false)
	}
	statement, err := dev.SignStatement(origin, e.Store.now())
	if err != nil {
		return nil, err
	}
	raw, err := statement.Marshal()
	if err != nil {
		return nil, err
	}
	reqBody, _ := json.Marshal(map[string]string{"email": email, "statement": string(raw)})
	resp, err := c.DoUnsigned(ctx, "POST", "/v1/enroll", reqBody)
	if err != nil {
		return nil, fmt.Errorf("enroll: %w", err)
	}
	var ans struct {
		Code        string `json:"code"`
		Fingerprint string `json:"fingerprint"`
		ConfirmURL  string `json:"confirm_url"`
	}
	if json.Unmarshal(resp.Body, &ans) != nil || ans.Code == "" || ans.ConfirmURL == "" {
		return nil, errors.New("the team server's enrollment answer was not understood")
	}
	if !teamkeys.FingerprintsEqual(ans.Fingerprint, res.Fingerprint) {
		return nil, errors.New("the team server shows a different fingerprint for this device than this Mac computed; stop and do not confirm")
	}
	if err := e.recordServer(origin, email, true); err != nil {
		return nil, err
	}
	e.notice("Confirm this Mac in your browser, once.\n  Code:        %s\n  Fingerprint: %s\n  Page:        %s\nMatch the code and fingerprint on the page with these before you confirm.\nIf the page says your role does not allow this, ask a server admin to grant you a role first, then confirm the page again.", ans.Code, res.Fingerprint, ans.ConfirmURL)
	if e.Browser != nil {
		if err := e.Browser(ans.ConfirmURL); err != nil {
			e.notice("could not open the browser (%v); open the page above yourself", err)
		}
	}
	poll, wait := e.Poll, e.Wait
	if poll <= 0 {
		poll = 2 * time.Second
	}
	if wait <= 0 {
		wait = 10 * time.Minute
	}
	deadline := time.Now().Add(wait)
	for {
		ok, err := probe()
		if err != nil {
			return nil, err
		}
		if ok {
			res.Confirmed = true
			return res, e.recordServer(origin, email, false)
		}
		if time.Now().After(deadline) {
			return res, ErrNotConfirmed
		}
		select {
		case <-ctx.Done():
			return res, ctx.Err()
		case <-time.After(poll):
		}
	}
}

func (e *Env) recordServer(origin, email string, enrolling bool) error {
	return e.Store.UpdateConfig(func(c *Config) error {
		if c.Servers == nil {
			c.Servers = map[string]ServerEntry{}
		}
		s := c.Servers[origin]
		s.Email = email
		now := e.Store.now().UTC().Format(time.RFC3339)
		if enrolling {
			s.EnrolledAt = now
		} else if s.ConfirmedAt == "" {
			s.ConfirmedAt = now
		}
		c.Servers[origin] = s
		return nil
	})
}

// CreateResult is what `org create` reports. RecoveryCode is shown once and
// never stored.
type CreateResult struct {
	Label        string
	Workspace    string
	Server       string
	Fingerprint  string
	RecoveryCode string
}

// Create makes a new organization: a workspace on the server, a root key
// that stays on this Mac, the first roster, the first workspace key and a
// recovery kit. It enrolls this Mac first when it is not confirmed.
func (e *Env) Create(ctx context.Context, label, server, email string) (*CreateResult, error) {
	if !ValidLabel(label) {
		return nil, fmt.Errorf("organization name %q must be letters, digits, dot, dash or underscore (up to 64)", label)
	}
	if cfg, err := e.Store.LoadConfig(); err != nil {
		return nil, err
	} else if cfg.Orgs[label] != nil {
		return nil, fmt.Errorf("an organization named %q already exists on this Mac", label)
	}
	enr, err := e.Enroll(ctx, server, email)
	if err != nil {
		return nil, err
	}
	dev, _, err := e.Store.Device(false)
	if err != nil {
		return nil, err
	}
	c := e.newClient(enr.Server, dev)
	resp, err := c.Do(ctx, "POST", "/v1/workspaces", []byte("{}"))
	if err != nil {
		return nil, fmt.Errorf("create workspace: %w", err)
	}
	var view struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(resp.Body, &view) != nil || validWorkspaceID(view.ID) != nil {
		return nil, errors.New("the team server's workspace answer was not understood")
	}
	root, err := teamkeys.GenerateRoot()
	if err != nil {
		return nil, err
	}
	rootFile, err := root.MarshalFile(view.ID)
	if err != nil {
		return nil, err
	}
	// The root key is on disk before the server hears of it, so a crash
	// between the two never strands a pinned root nobody holds.
	if err := writeSecret(e.Store.rootPath(view.ID), rootFile); err != nil {
		return nil, err
	}
	org := &OrgEntry{Server: enr.Server, Workspace: view.ID, Role: "owner", RootPub: root.Public(), CreatedAt: e.Store.now().UTC().Format(time.RFC3339)}
	if err := e.Store.UpdateConfig(func(cfg *Config) error {
		if cfg.Orgs == nil {
			cfg.Orgs = map[string]*OrgEntry{}
		}
		cfg.Orgs[label] = org
		return nil
	}); err != nil {
		return nil, err
	}
	w, err := e.OpenWorkspace(label)
	if err != nil {
		return nil, err
	}
	pin, _ := json.Marshal(map[string][]byte{"root_pub": root.Public()})
	if _, err := c.Do(ctx, "PUT", w.path("/root"), pin); err != nil {
		return nil, fmt.Errorf("pin root key: %w", err)
	}
	ro := &teamkeys.Roster{Workspace: view.ID, Version: 1, Epoch: 0, RootHolders: []string{dev.ID()},
		Members: []teamkeys.RosterMember{{Subject: enr.Email, Role: "owner",
			Devices: []teamkeys.RosterDevice{{DevicePublic: dev.Public(), State: teamkeys.DeviceActive}}}}}
	wk, err := teamkeys.NewSecretKey()
	if err != nil {
		return nil, err
	}
	if err := w.Keyring.Add(0, wk); err != nil {
		return nil, err
	}
	if err := w.saveKeyring(); err != nil {
		return nil, err
	}
	if err := w.publishRoster(ctx, ro, wk, nil); err != nil {
		return nil, err
	}
	code, err := teamkeys.NewRecoveryCode()
	if err != nil {
		return nil, err
	}
	kit, err := root.SealRecoveryKit(view.ID, code)
	if err != nil {
		return nil, err
	}
	kitRaw, _ := json.Marshal(kit)
	if _, err := c.Do(ctx, "PUT", w.path("/recovery-kit"), kitRaw); err != nil {
		return nil, fmt.Errorf("store recovery kit: %w", err)
	}
	return &CreateResult{Label: label, Workspace: view.ID, Server: enr.Server, Fingerprint: teamkeys.RootFingerprint(root.Public()), RecoveryCode: code}, nil
}

// publishRoster signs ro with the root key, stores it, then builds and
// stores the key packet for its epoch. prev is the previous epoch's key.
func (w *Workspace) publishRoster(ctx context.Context, ro *teamkeys.Roster, wk teamkeys.SecretKey, prev *teamkeys.SecretKey) error {
	if w.root == nil {
		return errors.New("only the owner's Mac holds the root key")
	}
	signed, err := w.root.SignRoster(ro)
	if err != nil {
		return err
	}
	raw, err := signed.Marshal()
	if err != nil {
		return err
	}
	if _, err := w.Client.Do(ctx, "PUT", w.path("/roster"), raw); err != nil {
		return fmt.Errorf("store roster: %w", err)
	}
	return w.publishPacket(ctx, ro, wk, prev, raw)
}

// publishPacket stores the key packet of ro's epoch and version.
func (w *Workspace) publishPacket(ctx context.Context, ro *teamkeys.Roster, wk teamkeys.SecretKey, prev *teamkeys.SecretKey, rosterRaw []byte) error {
	ps, err := w.root.BuildKeyPacket(ro, wk, prev)
	if err != nil {
		return err
	}
	praw, err := ps.Marshal()
	if err != nil {
		return err
	}
	if _, err := w.Client.Do(ctx, "PUT", w.path("/keypackets"), praw); err != nil {
		return fmt.Errorf("store key packet: %w", err)
	}
	// Keep our own view current without another round trip.
	rs, _ := teamkeys.ParseSigned(rosterRaw)
	if r, err := teamkeys.VerifyRoster(rs, ed25519.PublicKey(w.Org.RootPub), nil); err == nil {
		w.Roster, w.RosterRaw = r, rosterRaw
		_ = store.WriteAtomic(w.cachePath("roster.json"), rosterRaw, 0o600)
	}
	if p, err := teamkeys.VerifyKeyPacket(ps, ed25519.PublicKey(w.Org.RootPub), w.Org.Workspace); err == nil {
		w.Packets[p.Epoch] = p
		_ = store.WriteAtomic(w.cachePath("packets", fmt.Sprintf("%d.json", p.Epoch)), praw, 0o600)
	}
	return nil
}

// previousKey returns the key of epoch-1 for a back link, or nil at epoch 0.
func (w *Workspace) previousKey(epoch uint64) (*teamkeys.SecretKey, error) {
	if epoch == 0 {
		return nil, nil
	}
	k, err := w.WorkspaceKey(epoch - 1)
	if err != nil {
		return nil, err
	}
	return &k, nil
}

func cloneRoster(r *teamkeys.Roster) (*teamkeys.Roster, error) {
	raw, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	var out teamkeys.Roster
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// requireOwner syncs and checks this Mac may change membership.
func (w *Workspace) requireOwner(ctx context.Context) error {
	if !w.IsOwner() {
		return fmt.Errorf("only the owner's Mac holds the root key for %q; membership changes are made there", w.Label)
	}
	if err := w.Sync(ctx); err != nil {
		return err
	}
	if w.Roster == nil {
		return errors.New("this organization has no roster yet")
	}
	return nil
}

// AdmitResult lists what admit did.
type AdmitResult struct {
	Email   string
	Devices []string
	Already bool
}

// Admit admits the device of email whose fingerprint the owner typed. The
// fingerprint is computed from the keys in the device's own signed
// statement, never taken from the server's word for it, so a server that
// swapped the pending device's key cannot be admitted by mistake.
func (e *Env) Admit(ctx context.Context, label, email, fingerprint string) (*AdmitResult, error) {
	email, err := normalizeEmail(email)
	if err != nil {
		return nil, err
	}
	if fingerprint == "" {
		return nil, errors.New("admit needs --fingerprint: the device fingerprint the invitee read to you over a channel the server does not control")
	}
	w, err := e.OpenWorkspace(label)
	if err != nil {
		return nil, err
	}
	if err := w.requireOwner(ctx); err != nil {
		return nil, err
	}
	// The server lists only the devices of workspace members, so the person
	// is added to the server's list first. That grants access to ciphertext
	// only; no key reaches them until the fingerprint below matches.
	wasMember := w.serverMember(ctx, email)
	if _, err := w.Client.Do(ctx, "PUT", w.path("/members/"+email), nil); err != nil {
		return nil, fmt.Errorf("add %s to the workspace: %w", email, err)
	}
	// Until the roster names the device, a refused admit leaves nothing
	// behind: the membership this call added is removed again, and the
	// rollback is recorded here (the server audits the removal itself).
	committed := false
	defer func() {
		if committed || wasMember {
			return
		}
		_, derr := w.Client.Do(context.WithoutCancel(ctx), "DELETE", w.path("/members/"+email), nil)
		outcome, detail := "ok", ""
		if derr != nil {
			outcome, detail = "error", limitText(derr.Error(), 200)
		}
		e.logPublish(publishEntry{Org: label, Project: email, Outcome: "admit_rollback_" + outcome, Error: detail})
	}()
	resp, err := w.Client.Do(ctx, "GET", w.path("/devices"), nil)
	if err != nil {
		return nil, fmt.Errorf("list devices: %w", err)
	}
	var list struct {
		Devices []struct {
			ID        string `json:"id"`
			Email     string `json:"email"`
			SignPub   []byte `json:"sign_pub"`
			EncPub    []byte `json:"enc_pub"`
			State     string `json:"state"`
			Statement string `json:"statement"`
		} `json:"devices"`
	}
	if json.Unmarshal(resp.Body, &list) != nil {
		return nil, errors.New("the team server's device list was not understood")
	}
	var matches []teamkeys.DevicePublic
	seen := 0
	for _, d := range list.Devices {
		if d.Email != email || d.State != teamkeys.DeviceActive {
			continue
		}
		seen++
		signed, err := teamkeys.ParseSigned([]byte(d.Statement))
		if err != nil {
			continue
		}
		st, err := teamkeys.VerifyStatement(signed, w.Org.Server)
		if err != nil || st.Device.ID != d.ID || string(st.Device.SignPub) != string(d.SignPub) || string(st.Device.EncPub) != string(d.EncPub) {
			continue // the listed keys are not the ones the device signed for
		}
		if teamkeys.FingerprintsEqual(st.Device.Fingerprint(), fingerprint) {
			matches = append(matches, st.Device)
		}
	}
	if len(matches) == 0 {
		return nil, fmt.Errorf("no device of %s matches that fingerprint (%d device(s) listed by the server). Nothing was admitted. Ask them to read the fingerprint from their Mac again; a mismatch can mean the server or network swapped a key", email, seen)
	}
	ro, err := cloneRoster(w.Roster)
	if err != nil {
		return nil, err
	}
	res := &AdmitResult{Email: email}
	add := []teamkeys.DevicePublic{}
	for _, d := range matches {
		if rd, _, ok := ro.Device(d.ID); ok {
			if rd.State != teamkeys.DeviceActive {
				return nil, errors.New("that device was removed from this organization; the person must enroll a new device")
			}
			continue
		}
		add = append(add, d)
	}
	wk, err := w.WorkspaceKey(ro.Epoch)
	if err != nil {
		return nil, err
	}
	prev, err := w.previousKey(ro.Epoch)
	if err != nil {
		return nil, err
	}
	committed = len(add) == 0
	if len(add) == 0 {
		// Already in the roster: make sure a packet for this roster exists
		// (a previous admit may have stopped before storing it).
		res.Already = true
		for _, d := range matches {
			res.Devices = append(res.Devices, d.ID)
		}
		if p := w.Packets[ro.Epoch]; p == nil || p.RosterVersion != ro.Version {
			return res, w.publishPacket(ctx, ro, wk, prev, w.RosterRaw)
		}
		return res, nil
	}
	idx := -1
	for i, m := range ro.Members {
		if m.Subject == email {
			idx = i
		}
	}
	if idx < 0 {
		ro.Members = append(ro.Members, teamkeys.RosterMember{Subject: email, Role: "collaborator"})
		idx = len(ro.Members) - 1
	}
	for _, d := range add {
		ro.Members[idx].Devices = append(ro.Members[idx].Devices, teamkeys.RosterDevice{DevicePublic: d, State: teamkeys.DeviceActive})
		res.Devices = append(res.Devices, d.ID)
	}
	ro.Version++
	committed = true
	if err := w.publishRoster(ctx, ro, wk, prev); err != nil {
		return nil, err
	}
	return res, nil
}

// serverMember reports whether email is already on the server's member list.
func (w *Workspace) serverMember(ctx context.Context, email string) bool {
	resp, err := w.Client.Do(ctx, "GET", w.path(""), nil)
	if err != nil {
		return true // unknown: never remove a membership this call may not have added
	}
	var v struct {
		Members []string `json:"members"`
	}
	if json.Unmarshal(resp.Body, &v) != nil {
		return true
	}
	for _, m := range v.Members {
		if m == email {
			return true
		}
	}
	return false
}

// RemoveResult reports a removal.
type RemoveResult struct {
	Email           string
	Devices         []string
	FrozenBoards    int
	FreezesPending  int
	RotationPending bool
	// Rotated is true when the same call also started a new key epoch.
	Rotated      bool
	RotatedEpoch uint64
}

// Remove ends a member's access: the server stops serving them and freezes
// their boards, the roster marks their devices removed, and the freeze
// records are signed. It does not rotate the key; rotation stays pending
// (and is shown with its age) until `org rotate`.
func (e *Env) Remove(ctx context.Context, label, email string) (*RemoveResult, error) {
	email, err := normalizeEmail(email)
	if err != nil {
		return nil, err
	}
	w, err := e.OpenWorkspace(label)
	if err != nil {
		return nil, err
	}
	if err := w.requireOwner(ctx); err != nil {
		return nil, err
	}
	if email == w.Email {
		return nil, errors.New("you cannot remove yourself from the organization you own")
	}
	ro, err := cloneRoster(w.Roster)
	if err != nil {
		return nil, err
	}
	res := &RemoveResult{Email: email}
	found := false
	now := e.Store.now().UTC().Format(time.RFC3339)
	epoch := ro.Epoch
	for i := range ro.Members {
		if ro.Members[i].Subject != email {
			continue
		}
		found = true
		for j := range ro.Members[i].Devices {
			d := &ro.Members[i].Devices[j]
			if d.State == teamkeys.DeviceActive {
				d.State, d.RemovedAt, d.RemovedInEpoch = teamkeys.DeviceRemoved, now, &epoch
				res.Devices = append(res.Devices, d.ID)
			}
		}
	}
	if !found {
		return nil, fmt.Errorf("%s is not in the roster of %q", email, label)
	}
	if _, err := w.Client.Do(ctx, "DELETE", w.path("/members/"+email), nil); err != nil && !IsStatus(err, http.StatusNotFound) {
		return nil, fmt.Errorf("remove %s on the server: %w", email, err)
	}
	if len(res.Devices) > 0 {
		wk, err := w.WorkspaceKey(ro.Epoch)
		if err != nil {
			return nil, err
		}
		prev, err := w.previousKey(ro.Epoch)
		if err != nil {
			return nil, err
		}
		ro.Version++
		if err := w.publishRoster(ctx, ro, wk, prev); err != nil {
			return nil, err
		}
	}
	res.FrozenBoards, res.FreezesPending = w.finishFreezes(ctx, email)
	res.RotationPending, _ = w.Roster.RotationPending()
	return res, nil
}

// finishFreezes signs a freeze record for every frozen board of a removed
// member that has none yet (all removed members when email is empty). It
// returns how many boards it covered and how many are still waiting.
func (w *Workspace) finishFreezes(ctx context.Context, email string) (done, pending int) {
	if !w.IsOwner() {
		return 0, 0
	}
	resp, err := w.Client.Do(ctx, "GET", w.path("/boards"), nil)
	if err != nil {
		return 0, 0
	}
	var list struct {
		Boards []struct {
			Slot           string `json:"slot"`
			Device         string `json:"device"`
			Subject        string `json:"subject"`
			FrozenAt       string `json:"frozen_at"`
			FreezeVerified bool   `json:"freeze_verified"`
		} `json:"boards"`
	}
	if json.Unmarshal(resp.Body, &list) != nil {
		return 0, 0
	}
	for _, b := range list.Boards {
		if b.FrozenAt == "" || b.FreezeVerified || (email != "" && b.Subject != email) {
			continue
		}
		pr, err := w.Client.Do(ctx, "GET", w.path("/freezes/"+b.Slot+"/"+b.Device+"/pending"), nil)
		if err != nil {
			pending++
			continue
		}
		var p struct {
			State string `json:"state"`
			Board string `json:"board"`
		}
		if json.Unmarshal(pr.Body, &p) != nil || p.State != "pending" {
			continue
		}
		signed, err := teamkeys.ParseSigned([]byte(p.Board))
		if err != nil {
			pending++
			continue
		}
		fr, err := w.root.SignFreeze(signed, w.Env.Store.now())
		if err != nil {
			pending++
			continue
		}
		raw, _ := fr.Marshal()
		if _, err := w.Client.Do(ctx, "PUT", w.path("/freezes/"+b.Slot+"/"+b.Device), raw); err != nil {
			pending++
			continue
		}
		done++
	}
	return done, pending
}

// RotateResult reports a rotation.
type RotateResult struct {
	Epoch   uint64
	Devices int
}

// Rotate starts a new key epoch for the remaining devices. Each new key
// carries a back link, so remaining and future members still read frozen
// boards from earlier epochs; a removed device gets nothing newer.
func (e *Env) Rotate(ctx context.Context, label string) (*RotateResult, error) {
	w, err := e.OpenWorkspace(label)
	if err != nil {
		return nil, err
	}
	if err := w.requireOwner(ctx); err != nil {
		return nil, err
	}
	ro, err := cloneRoster(w.Roster)
	if err != nil {
		return nil, err
	}
	old, err := w.WorkspaceKey(ro.Epoch)
	if err != nil {
		return nil, err
	}
	// An earlier rotate may have saved the next epoch's key and then failed
	// before the server heard of it. The retry reuses that key: a fresh one
	// would be refused by the keyring and leave the owner unable to rotate.
	next, held := w.Keyring.Get(ro.Epoch + 1)
	if !held {
		next, err = teamkeys.NewSecretKey()
		if err != nil {
			return nil, err
		}
	}
	ro.Epoch++
	ro.Version++
	// The new key is kept locally first: a crash after the server hears of
	// the new epoch must not leave the owner without it.
	if err := w.Keyring.Add(ro.Epoch, next); err != nil {
		return nil, err
	}
	if err := w.saveKeyring(); err != nil {
		return nil, err
	}
	if err := w.publishRoster(ctx, ro, next, &old); err != nil {
		return nil, err
	}
	return &RotateResult{Epoch: ro.Epoch, Devices: len(ro.ActiveDevices())}, nil
}

// Join pins an organization this person was admitted to. The root key
// fingerprint must match what the owner read out over another channel.
func (e *Env) Join(ctx context.Context, label, server, workspace, rootFingerprint string) (*Workspace, error) {
	if !ValidLabel(label) {
		return nil, fmt.Errorf("organization name %q must be letters, digits, dot, dash or underscore (up to 64)", label)
	}
	if err := validWorkspaceID(workspace); err != nil {
		return nil, err
	}
	if rootFingerprint == "" {
		return nil, errors.New("join needs --root-fingerprint: the organization's root fingerprint the owner gave you over a channel the server does not control")
	}
	origin, err := NormalizeServer(server)
	if err != nil {
		return nil, err
	}
	cfg, err := e.Store.LoadConfig()
	if err != nil {
		return nil, err
	}
	if cfg.Orgs[label] != nil {
		return nil, fmt.Errorf("an organization named %q already exists on this Mac", label)
	}
	srv, ok := cfg.Servers[origin]
	if !ok || srv.ConfirmedAt == "" {
		return nil, fmt.Errorf("this Mac is not enrolled on %s; run `commandem org enroll %s --email <you>` first", origin, origin)
	}
	dev, _, err := e.Store.Device(false)
	if err != nil {
		return nil, err
	}
	c := e.newClient(origin, dev)
	resp, err := c.Do(ctx, "GET", "/v1/workspaces/"+workspace+"/root", nil)
	if err != nil {
		if IsStatus(err, http.StatusNotFound) {
			return nil, fmt.Errorf("the team server does not list this workspace for %s, so the owner has not admitted this Mac yet. Give the owner this Mac's device fingerprint (%s); they run `commandem org admit <org> %s --fingerprint <it>`, then run join again. If the workspace id is wrong, check it with the owner", srv.Email, dev.Public().Fingerprint(), srv.Email)
		}
		return nil, fmt.Errorf("fetch root key: %w", err)
	}
	var root struct {
		RootPub []byte `json:"root_pub"`
	}
	if json.Unmarshal(resp.Body, &root) != nil || len(root.RootPub) != ed25519.PublicKeySize {
		return nil, errors.New("the team server's root key answer was not understood")
	}
	if !teamkeys.FingerprintsEqual(teamkeys.RootFingerprint(root.RootPub), rootFingerprint) {
		return nil, errors.New("that root fingerprint does not match the organization on the server; nothing was joined. Check it with the owner")
	}
	err = e.Store.UpdateConfig(func(c *Config) error {
		if c.Orgs == nil {
			c.Orgs = map[string]*OrgEntry{}
		}
		c.Orgs[label] = &OrgEntry{Server: origin, Workspace: workspace, Role: "member", RootPub: root.RootPub,
			CreatedAt: e.Store.now().UTC().Format(time.RFC3339)}
		return nil
	})
	if err != nil {
		return nil, err
	}
	w, err := e.OpenWorkspace(label)
	if err != nil {
		return nil, err
	}
	return w, w.Sync(ctx)
}

// RecoverResult reports a recovery.
type RecoverResult struct {
	Label       string
	Workspace   string
	Fingerprint string
	// KeyPending is true when this Mac holds the root key again but not
	// the workspace key: a member device must re-wrap it (`org rewrap`), so
	// admit, remove and rotate refuse until then.
	KeyPending bool
}

// Recover restores the root key on a new Mac from the recovery code and
// adds this Mac's device to the roster. It cannot restore the workspace
// key, which only member devices hold.
func (e *Env) Recover(ctx context.Context, label, server, workspace, code string) (*RecoverResult, error) {
	if !ValidLabel(label) {
		return nil, fmt.Errorf("organization name %q must be letters, digits, dot, dash or underscore (up to 64)", label)
	}
	if err := validWorkspaceID(workspace); err != nil {
		return nil, err
	}
	if code == "" {
		return nil, errors.New("recover needs the recovery code that `org create` showed once; without it the root key cannot be restored (the remedy is a new organization)")
	}
	origin, err := NormalizeServer(server)
	if err != nil {
		return nil, err
	}
	cfg, err := e.Store.LoadConfig()
	if err != nil {
		return nil, err
	}
	if cfg.Orgs[label] != nil {
		return nil, fmt.Errorf("an organization named %q already exists on this Mac", label)
	}
	srv, ok := cfg.Servers[origin]
	if !ok || srv.ConfirmedAt == "" {
		return nil, fmt.Errorf("this Mac is not enrolled on %s; run `commandem org enroll %s --email <you>` first", origin, origin)
	}
	dev, _, err := e.Store.Device(false)
	if err != nil {
		return nil, err
	}
	c := e.newClient(origin, dev)
	rr, err := c.Do(ctx, "GET", "/v1/workspaces/"+workspace+"/root", nil)
	if err != nil {
		return nil, fmt.Errorf("fetch root key: %w", err)
	}
	var pin struct {
		RootPub []byte `json:"root_pub"`
	}
	if json.Unmarshal(rr.Body, &pin) != nil || len(pin.RootPub) != ed25519.PublicKeySize {
		return nil, errors.New("the team server's root key answer was not understood")
	}
	kr, err := c.Do(ctx, "GET", "/v1/workspaces/"+workspace+"/recovery-kit", nil)
	if err != nil {
		return nil, fmt.Errorf("fetch recovery kit: %w", err)
	}
	var kit teamkeys.RecoveryKit
	if json.Unmarshal(kr.Body, &kit) != nil {
		return nil, errors.New("the recovery kit from the server is unreadable")
	}
	root, err := teamkeys.OpenRecoveryKit(&kit, code, pin.RootPub)
	if err != nil {
		return nil, errors.New("that recovery code does not open this organization's recovery kit; nothing was changed")
	}
	rootFile, err := root.MarshalFile(workspace)
	if err != nil {
		return nil, err
	}
	if err := writeSecret(e.Store.rootPath(workspace), rootFile); err != nil {
		return nil, err
	}
	if err := e.Store.UpdateConfig(func(cfg *Config) error {
		if cfg.Orgs == nil {
			cfg.Orgs = map[string]*OrgEntry{}
		}
		cfg.Orgs[label] = &OrgEntry{Server: origin, Workspace: workspace, Role: "owner", RootPub: pin.RootPub,
			CreatedAt: e.Store.now().UTC().Format(time.RFC3339)}
		return nil
	}); err != nil {
		return nil, err
	}
	w, err := e.OpenWorkspace(label)
	if err != nil {
		return nil, err
	}
	if err := w.Sync(ctx); err != nil {
		return nil, err
	}
	res := &RecoverResult{Label: label, Workspace: workspace, Fingerprint: teamkeys.RootFingerprint(pin.RootPub)}
	if w.Roster != nil && !w.Roster.IsActive(dev.ID()) {
		ro, err := cloneRoster(w.Roster)
		if err != nil {
			return nil, err
		}
		idx := -1
		for i, m := range ro.Members {
			if m.Subject == srv.Email {
				idx = i
			}
		}
		if idx < 0 {
			ro.Members = append(ro.Members, teamkeys.RosterMember{Subject: srv.Email, Role: "owner"})
			idx = len(ro.Members) - 1
		}
		ro.Members[idx].Devices = append(ro.Members[idx].Devices, teamkeys.RosterDevice{DevicePublic: dev.Public(), State: teamkeys.DeviceActive})
		ro.RootHolders = append(ro.RootHolders, dev.ID())
		ro.Version++
		signed, err := root.SignRoster(ro)
		if err != nil {
			return nil, err
		}
		raw, _ := signed.Marshal()
		if _, err := c.Do(ctx, "PUT", "/v1/workspaces/"+workspace+"/roster", raw); err != nil {
			return nil, fmt.Errorf("add this Mac to the roster: %w", err)
		}
	}
	_, held := w.Keyring.Get(w.Roster.Epoch)
	res.KeyPending = !held
	return res, nil
}

// writeSecret writes a key file at 0600.
func writeSecret(path string, raw []byte) error {
	return store.WriteAtomic(path, append(raw, '\n'), 0o600)
}

// RewrapResult reports a re-wrap pass.
type RewrapResult struct {
	Devices []string
	// Recipients names each device wrapped for, so the owner can check them.
	Recipients []RewrapRecipient
}

// RewrapRecipient is one device a re-wrap was made for.
type RewrapRecipient struct {
	Email       string
	Device      string
	Fingerprint string
}

// Rewrap wraps this Mac's workspace key for every device the roster lists as
// active that has no wrap in the current key packet (a recovered Mac, or a
// device admitted while the owner was away). Any member device holding the
// key can do it; the recipient checks the key against the root-signed
// commitment, so this grants no authority. The owner's Mac republishes the
// root-signed packet instead, which is why a second call finds nothing to do;
// another member's re-wrap is stored beside the packet and may be repeated.
func (e *Env) Rewrap(ctx context.Context, label string) (*RewrapResult, error) {
	w, err := e.OpenWorkspace(label)
	if err != nil {
		return nil, err
	}
	if err := w.Sync(ctx); err != nil {
		return nil, err
	}
	if w.Roster == nil {
		return nil, errors.New("this organization has no roster yet")
	}
	p := w.Packets[w.Roster.Epoch]
	if p == nil {
		return nil, errors.New("this organization has no key packet for the current epoch yet")
	}
	wk, err := w.WorkspaceKey(w.Roster.Epoch)
	if err != nil {
		return nil, err
	}
	wrapped := map[string]bool{}
	for _, wr := range p.Wraps {
		wrapped[wr.Device] = true
	}
	res := &RewrapResult{}
	if w.IsOwner() {
		// The root key signs packets, so the owner republishes the packet for
		// the current roster instead: it wraps every active device, and the
		// next call finds nothing missing.
		for _, d := range w.Roster.ActiveDevices() {
			if !wrapped[d.ID] {
				res.add(w.Roster, d)
			}
		}
		if len(res.Devices) == 0 {
			return res, nil
		}
		prev, err := w.previousKey(w.Roster.Epoch)
		if err != nil {
			return nil, err
		}
		return res, w.publishPacket(ctx, w.Roster, wk, prev, w.RosterRaw)
	}
	for _, d := range w.Roster.ActiveDevices() {
		if wrapped[d.ID] || d.ID == w.Dev.ID() {
			continue
		}
		raw, err := w.Dev.RewrapFor(w.Roster, p, wk, d.DevicePublic, e.Store.now())
		if err != nil {
			return nil, err
		}
		body, err := raw.Marshal()
		if err != nil {
			return nil, err
		}
		if _, err := w.Client.Do(ctx, "PUT", w.path("/rewraps/"+d.ID), body); err != nil {
			return nil, fmt.Errorf("store re-wrap for %s: %w", d.ID, err)
		}
		res.add(w.Roster, d)
	}
	return res, nil
}

// add records d as a recipient, with the email the roster lists it under.
func (r *RewrapResult) add(ro *teamkeys.Roster, d teamkeys.RosterDevice) {
	email := ""
	if _, m, ok := ro.Device(d.ID); ok {
		email = m.Subject
	}
	r.Devices = append(r.Devices, d.ID)
	r.Recipients = append(r.Recipients, RewrapRecipient{Email: email, Device: d.ID, Fingerprint: d.DevicePublic.Fingerprint()})
}

// RemoveAndRotate removes a member and, unless rotate is false, starts a new
// key epoch in the same call so nothing new is readable to the removed
// device. When rotation fails the removal stands and the error says so.
func (e *Env) RemoveAndRotate(ctx context.Context, label, email string, rotate bool) (*RemoveResult, error) {
	res, err := e.Remove(ctx, label, email)
	if err != nil || !rotate {
		return res, err
	}
	rot, err := e.Rotate(ctx, label)
	if err != nil {
		return res, fmt.Errorf("%s was removed, but the key rotation failed (%w); run `commandem org rotate %s` so nothing new is readable to them", res.Email, err, label)
	}
	res.Rotated, res.RotatedEpoch, res.RotationPending = true, rot.Epoch, false
	return res, nil
}
