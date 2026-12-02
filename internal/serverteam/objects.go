package serverteam

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/teamkeys"
)

// The team objects of a shared workspace (design 5.1): enrolled devices, the
// pinned root key, the roster, key packets, the recovery kit, boards and
// freeze records. One file per object under DataDir/workspaces/<ws>/, written
// with store.WriteAtomic at 0600. Blobs are kept as the exact bytes a client
// sent and returned unchanged; the server reads only their clear envelopes
// (design 4.7) and never holds a key. A file that does not parse is
// quarantined and that object reads as absent; a newer schema is left alone.

const objectSchema = 1

var (
	deviceIDShape = regexp.MustCompile(`^d-[0-9a-f]{32}$`)
	epochFile     = regexp.MustCompile(`^([0-9]{1,19})\.json$`)
)

// storedBlob is the file form of an opaque client object plus the metadata
// the server derives from its envelope. Blob is the wire text, verbatim.
type storedBlob struct {
	Schema        int    `json:"schema_version"`
	Blob          string `json:"blob"`
	PutAt         string `json:"put_at"`
	PutBy         string `json:"put_by"`
	Version       uint64 `json:"version,omitempty"`        // roster
	Epoch         uint64 `json:"epoch,omitempty"`          // roster, packet, board
	RosterVersion uint64 `json:"roster_version,omitempty"` // packet
	// Board fields.
	Slot     string `json:"slot,omitempty"`
	Device   string `json:"device,omitempty"`
	Subject  string `json:"subject,omitempty"`
	Seq      uint64 `json:"seq,omitempty"`
	FrozenAt string `json:"frozen_at,omitempty"`
}

type rootPin struct {
	Schema   int    `json:"schema_version"`
	RootPub  []byte `json:"root_pub"`
	PinnedAt string `json:"pinned_at"`
	PinnedBy string `json:"pinned_by"`
}

type boardKey struct{ slot, device string }

type wsObjects struct {
	root    *rootPin
	roster  *storedBlob
	parsed  *teamkeys.Roster
	packets map[uint64]*storedBlob
	kit     *storedBlob
	boards  map[boardKey]*storedBlob
	freezes map[boardKey]*storedBlob
	// rewraps holds the latest member re-wrap per target device (keys.go).
	rewraps map[string]*storedBlob
}

type teamObjects struct {
	mu  sync.Mutex
	dir string // DataDir/workspaces
	// devDir holds one file per confirmed device (DataDir/devices).
	devDir  string
	devices map[string]*deviceRecord
	ws      map[string]*wsObjects
}

func newWSObjects() *wsObjects {
	return &wsObjects{packets: map[uint64]*storedBlob{},
		boards: map[boardKey]*storedBlob{}, freezes: map[boardKey]*storedBlob{}, rewraps: map[string]*storedBlob{}}
}

// openObjects loads every workspace's objects. Problems are returned as
// operator notes; one bad file never hides the others.
func openObjects(dir, devDir string) (*teamObjects, []string, error) {
	o := &teamObjects{dir: dir, devDir: devDir, devices: map[string]*deviceRecord{}, ws: map[string]*wsObjects{}}
	if err := os.MkdirAll(devDir, 0o700); err != nil {
		return nil, nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, err
	}
	var notes []string
	note := func(format string, args ...any) { notes = append(notes, fmt.Sprintf(format, args...)) }
	load := func(path string, into any, check func() bool) bool {
		data, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			return false
		}
		if err != nil {
			note("%s is unreadable (%v); it is not served", path, err)
			return false
		}
		var head struct {
			Schema int `json:"schema_version"`
		}
		if json.Unmarshal(data, &head) == nil && head.Schema > objectSchema {
			note("%s has schema %d, newer than this server understands (%d); it is left untouched and not served", path, head.Schema, objectSchema)
			return false
		}
		if json.Unmarshal(data, into) != nil || head.Schema < 1 || !check() {
			moved, qerr := store.QuarantineCorrupt(path)
			if qerr != nil {
				note("%s is unreadable and could not be quarantined: %v", path, qerr)
			} else {
				note("%s was unreadable and is quarantined at %s; it is not served", path, moved)
			}
			return false
		}
		return true
	}
	if items, _ := os.ReadDir(devDir); items != nil {
		for _, it := range items {
			id := strings.TrimSuffix(it.Name(), ".json")
			if !deviceIDShape.MatchString(id) || it.Name() != id+".json" {
				continue
			}
			var d deviceRecord
			if load(filepath.Join(devDir, it.Name()), &d, func() bool { return d.ID == id && d.public().Check() == nil }) {
				o.devices[id] = &d
			}
		}
	}
	for _, entry := range entries {
		if !entry.IsDir() || !workspaceID.MatchString(entry.Name()) {
			continue
		}
		ws := newWSObjects()
		base := filepath.Join(dir, entry.Name())
		var pin rootPin
		if load(filepath.Join(base, "root.json"), &pin, func() bool { return len(pin.RootPub) == 32 }) {
			ws.root = &pin
		}
		var roster storedBlob
		if ws.root != nil && load(filepath.Join(base, "roster.json"), &roster, func() bool {
			s, err := teamkeys.ParseSigned([]byte(roster.Blob))
			if err != nil {
				return false
			}
			r, err := teamkeys.VerifyRoster(s, pin.RootPub, nil)
			if err != nil || r.Workspace != entry.Name() {
				return false
			}
			ws.parsed = r
			return true
		}) {
			ws.roster = &roster
		}
		if items, _ := os.ReadDir(filepath.Join(base, "keypackets")); items != nil {
			for _, it := range items {
				m := epochFile.FindStringSubmatch(it.Name())
				if m == nil {
					continue
				}
				epoch, err := strconv.ParseUint(m[1], 10, 64)
				if err != nil {
					continue
				}
				var p storedBlob
				if load(filepath.Join(base, "keypackets", it.Name()), &p, func() bool { return p.Epoch == epoch && p.Blob != "" }) {
					ws.packets[epoch] = &p
				}
			}
		}
		if items, _ := os.ReadDir(filepath.Join(base, "rewraps")); items != nil {
			for _, it := range items {
				id := strings.TrimSuffix(it.Name(), ".json")
				if !deviceIDShape.MatchString(id) || it.Name() != id+".json" {
					continue
				}
				var b storedBlob
				if load(filepath.Join(base, "rewraps", it.Name()), &b, func() bool { return b.Blob != "" && b.Device == id }) {
					ws.rewraps[id] = &b
				}
			}
		}
		var kit storedBlob
		if load(filepath.Join(base, "recovery-kit.json"), &kit, func() bool { return kit.Blob != "" }) {
			ws.kit = &kit
		}
		for _, kind := range []string{"boards", "freezes"} {
			slots, _ := os.ReadDir(filepath.Join(base, kind))
			for _, slot := range slots {
				if !slot.IsDir() || !workspaceID.MatchString(slot.Name()) {
					continue
				}
				items, _ := os.ReadDir(filepath.Join(base, kind, slot.Name()))
				for _, it := range items {
					id := strings.TrimSuffix(it.Name(), ".json")
					if !deviceIDShape.MatchString(id) || it.Name() != id+".json" {
						continue
					}
					var b storedBlob
					key := boardKey{slot.Name(), id}
					if load(filepath.Join(base, kind, slot.Name(), it.Name()), &b, func() bool { return b.Blob != "" && b.Slot == key.slot && b.Device == key.device }) {
						if kind == "boards" {
							ws.boards[key] = &b
						} else {
							ws.freezes[key] = &b
						}
					}
				}
			}
		}
		o.ws[entry.Name()] = ws
	}
	return o, notes, nil
}

// at returns the objects of workspace id, creating an empty set. Caller
// holds mu.
func (o *teamObjects) at(id string) *wsObjects {
	ws := o.ws[id]
	if ws == nil {
		ws = newWSObjects()
		o.ws[id] = ws
	}
	return ws
}

func (o *teamObjects) write(rel string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(o.dir, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return store.WriteAtomic(path, append(data, '\n'), 0o600)
}

// device returns a confirmed device by id.
func (o *teamObjects) device(id string) (deviceRecord, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	d := o.devices[id]
	if d == nil {
		return deviceRecord{}, false
	}
	return *d, true
}

// addDeviceEntryHook, when set by a test, runs as addDeviceIf is entered,
// before the objects lock: where a grant revoke can land after any check
// made outside the lock.
var addDeviceEntryHook func()

func (o *teamObjects) addDevice(d deviceRecord) error { return o.addDeviceIf(d, nil) }

// addDeviceIf is addDevice with a check run inside the critical section,
// after the objects lock is taken. revokeAllFor holds the same lock from
// choosing a person's devices to ending them, so a check that reads the
// grant here sees either the grant before the revoke (and the device is
// then ended by it) or after it (and the check refuses).
func (o *teamObjects) addDeviceIf(d deviceRecord, check func() error) error {
	if addDeviceEntryHook != nil {
		addDeviceEntryHook()
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if check != nil {
		if err := check(); err != nil {
			return err
		}
	}
	if _, ok := o.devices[d.ID]; ok {
		return &statusError{http.StatusConflict, "this device is already confirmed"}
	}
	mine := 0
	for _, other := range o.devices {
		if other.Email == d.Email && other.State == deviceActive {
			mine++
		}
	}
	if len(o.devices) >= maxDevices || mine >= maxDevicesPerUse {
		return &statusError{http.StatusInsufficientStorage, "device limit reached; revoke an old device first"}
	}
	data, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	if err := store.WriteAtomic(filepath.Join(o.devDir, d.ID+".json"), append(data, '\n'), 0o600); err != nil {
		return err
	}
	o.devices[d.ID] = &d
	return nil
}

type deviceView struct {
	ID          string `json:"id"`
	Email       string `json:"email"`
	SignPub     []byte `json:"sign_pub"`
	EncPub      []byte `json:"enc_pub"`
	Fingerprint string `json:"fingerprint"`
	State       string `json:"state"`
	ConfirmedAt string `json:"confirmed_at"`
	RevokedAt   string `json:"revoked_at,omitempty"`
	Statement   string `json:"statement"`
}

// devicesOf lists the devices of the given members.
func (o *teamObjects) devicesOf(members map[string]workspaceMember) []deviceView {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := []deviceView{}
	for _, d := range o.devices {
		if _, ok := members[d.Email]; ok {
			out = append(out, deviceView{d.ID, d.Email, d.SignPub, d.EncPub, d.public().Fingerprint(), d.State, d.ConfirmedAt, d.RevokedAt, d.Statement})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// backfillSubjects records on each active device that carries no subject the
// subject its email is bound to, so a binding changed later ends the device.
// It is a one-time migration for devices confirmed before devices carried a
// subject (the caller runs it once, behind a persisted marker): run at every
// start it would tie an old device to whichever account is bound now, which
// is the very rebind it exists to catch. Devices whose email is not bound
// stay without one, and are refused once it is (see deviceSigned).
func (o *teamObjects) backfillSubjects(bound func(email string) string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	for id, d := range o.devices {
		subject := bound(d.Email)
		if d.State != deviceActive || d.Subject != "" || subject == "" {
			continue
		}
		next := *d
		next.Subject = subject
		data, err := json.MarshalIndent(next, "", "  ")
		if err != nil {
			return err
		}
		if err := store.WriteAtomic(filepath.Join(o.devDir, id+".json"), append(data, '\n'), 0o600); err != nil {
			return err
		}
		o.devices[id] = &next
	}
	return nil
}

// revokeSnapshotHook, when set by a test, runs once revokeAllFor has chosen
// the devices to end and before it ends them.
var revokeSnapshotHook func(o *teamObjects)

// revokeAllFor ends every active device of email, as revoke does for one.
// It is the other half of an Admin revoking a person's grant: a device key
// confirmed under the old binding must not outlive it.
func (o *teamObjects) revokeAllFor(email string, now time.Time) ([]frozenBoard, error) {
	// One critical section: a confirm in flight cannot add a device between
	// choosing the devices and ending them.
	o.mu.Lock()
	defer o.mu.Unlock()
	var ids []string
	for id, d := range o.devices {
		if d.Email == email && d.State == deviceActive {
			ids = append(ids, id)
		}
	}
	if revokeSnapshotHook != nil {
		revokeSnapshotHook(o)
	}
	sort.Strings(ids)
	var frozen []frozenBoard
	for _, id := range ids {
		got, err := o.revokeLocked(id, now)
		frozen = append(frozen, got...)
		if err != nil {
			return frozen, err
		}
	}
	return frozen, nil
}

// devicesOfPerson names one person's devices, newest state included.
func (o *teamObjects) devicesOfPerson(email string) []deviceView {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := []deviceView{}
	for _, d := range o.devices {
		if d.Email == email {
			out = append(out, deviceView{d.ID, d.Email, d.SignPub, d.EncPub, d.public().Fingerprint(), d.State, d.ConfirmedAt, d.RevokedAt, d.Statement})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// frozenBoard names one board a removal or revocation froze, for its audit
// line.
type frozenBoard struct{ ws, slot, device string }

func (f frozenBoard) object() string { return f.ws + " " + f.slot + " " + f.device }

// revoke ends a device everywhere and freezes its boards in every workspace
// (design 3.4, device lost). It returns the boards it froze.
func (o *teamObjects) revoke(id string, now time.Time) ([]frozenBoard, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.revokeLocked(id, now)
}

// revokeLocked is revoke with o.mu already held.
func (o *teamObjects) revokeLocked(id string, now time.Time) ([]frozenBoard, error) {
	d := o.devices[id]
	if d == nil {
		return nil, &statusError{http.StatusNotFound, "device not found"}
	}
	if d.State != deviceRevoked {
		next := *d
		next.State, next.RevokedAt = deviceRevoked, stamp(now)
		data, err := json.MarshalIndent(next, "", "  ")
		if err != nil {
			return nil, err
		}
		if err := store.WriteAtomic(filepath.Join(o.devDir, id+".json"), append(data, '\n'), 0o600); err != nil {
			return nil, err
		}
		o.devices[id] = &next
	}
	var frozen []frozenBoard
	for wsID, ws := range o.ws {
		got, err := o.freezeBoards(wsID, ws, func(key boardKey, _ *storedBlob) bool { return key.device == id }, now)
		frozen = append(frozen, got...)
		if err != nil {
			return frozen, err
		}
	}
	return frozen, nil
}

// freezeMember freezes every board email published in workspace wsID
// (design 3.4, member removed) and returns the boards it froze.
func (o *teamObjects) freezeMember(wsID, email string, now time.Time) ([]frozenBoard, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	ws := o.ws[wsID]
	if ws == nil {
		return nil, nil
	}
	return o.freezeBoards(wsID, ws, func(_ boardKey, b *storedBlob) bool { return b.Subject == email }, now)
}

// freezeBoards marks every board match selects frozen: kept, served (once
// its freeze record verifies), never written or deleted again. Caller holds
// mu.
func (o *teamObjects) freezeBoards(wsID string, ws *wsObjects, match func(boardKey, *storedBlob) bool, now time.Time) ([]frozenBoard, error) {
	var frozen []frozenBoard
	for key, b := range ws.boards {
		if !match(key, b) || b.FrozenAt != "" {
			continue
		}
		next := *b
		next.FrozenAt = stamp(now)
		if err := o.write(boardPath(wsID, key), next); err != nil {
			return frozen, err
		}
		ws.boards[key] = &next
		frozen = append(frozen, frozenBoard{wsID, key.slot, key.device})
	}
	sort.Slice(frozen, func(i, j int) bool { return frozen[i].object() < frozen[j].object() })
	return frozen, nil
}

func boardPath(wsID string, key boardKey) string {
	return filepath.Join(wsID, "boards", key.slot, key.device+".json")
}

func freezePath(wsID string, key boardKey) string {
	return filepath.Join(wsID, "freezes", key.slot, key.device+".json")
}
