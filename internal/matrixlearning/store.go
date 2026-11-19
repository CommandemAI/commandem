package matrixlearning

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/CommandemAI/commandem/internal/support"
)

const (
	MaxRecordBytes       = 1 << 20
	MaxStoreRecords      = 256
	MaxQuarantineRecords = 32
)

var (
	ErrStoreUnsupported = errors.New("matrix learning capture unsupported on this platform")
	ErrStoreRefused     = errors.New("matrix learning store refused unsafe or unavailable filesystem state")
	ErrStoreBusy        = errors.New("matrix learning store is busy")
	ErrStoreConflict    = errors.New("matrix learning immutable event conflicts with retained evidence")
	ErrStoreCapacity    = errors.New("matrix learning store capacity reached; records are not evicted")
	ErrStoreCorrupt     = errors.New("matrix learning record is corrupt or incompatible")
	ErrPreparedMissing  = errors.New("matrix learning prepared anchor is unavailable")
)

// Store retains bounded, immutable capture metadata, never training labels or
// serving models. Its parent directory must already exist. Filesystem calls on
// regular files can still stall; these byte/count bounds are not wallclock bounds.
type Store struct{ Root string }

func storeContext(ctx context.Context) error {
	if ctx == nil {
		return ErrStoreRefused
	}
	return ctx.Err()
}
func eventFilename(e Event) string {
	id := e.ID
	if e.Kind == EventPrepared {
		id = e.OpportunityID
	}
	return string(e.Kind) + "-" + strings.TrimPrefix(id, "sha256:") + ".json"
}
func preparedFilename(id string) string {
	return "prepared-" + strings.TrimPrefix(id, "sha256:") + ".json"
}

func (s Store) locked(ctx context.Context, create bool) (dir, lock *os.File, resultErr error) {
	if err := storeContext(ctx); err != nil {
		return nil, nil, err
	}
	if !storeSupported() {
		return nil, nil, ErrStoreUnsupported
	}
	if !filepath.IsAbs(s.Root) || filepath.Clean(s.Root) != s.Root {
		return nil, nil, ErrStoreRefused
	}
	if err := support.GuardTestWrite(s.Root); err != nil {
		return nil, nil, err
	}
	if create {
		if err := os.Mkdir(s.Root, 0o700); err != nil && !os.IsExist(err) {
			return nil, nil, ErrStoreRefused
		}
	}
	root, err := storeOpenRoot(s.Root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, ErrPreparedMissing
		}
		return nil, nil, ErrStoreRefused
	}
	defer func() {
		if resultErr != nil {
			if lock != nil {
				_ = lock.Close()
			}
			_ = root.Close()
			dir = nil
			lock = nil
		}
	}()
	info, err := root.Stat()
	if err != nil || !info.IsDir() || !storePrivateDirectory(info) {
		return nil, nil, ErrStoreRefused
	}
	if err := storeContext(ctx); err != nil {
		return nil, nil, err
	}
	lock, err = storeOpenAt(root, ".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, nil, ErrStoreRefused
	}
	li, err := lock.Stat()
	if err != nil || !li.Mode().IsRegular() || !storePrivateRegular(li) {
		return nil, lock, ErrStoreRefused
	}
	if err := storeTryLock(lock); err != nil {
		return nil, lock, err
	}
	return root, lock, nil
}
func closeStore(dir, lock *os.File) error {
	unlockErr := storeUnlock(lock)
	lockErr := lock.Close()
	dirErr := dir.Close()
	if unlockErr != nil || lockErr != nil || dirErr != nil {
		return ErrStoreRefused
	}
	return nil
}
func sameStoreEntry(dir *os.File, name string, info os.FileInfo) bool {
	file, err := storeOpenAt(dir, name, os.O_RDONLY, 0)
	if err != nil {
		return false
	}
	current, statErr := file.Stat()
	closeErr := file.Close()
	return statErr == nil && closeErr == nil && current.Mode().IsRegular() && os.SameFile(current, info)
}

// quarantine keeps the exact admitted regular inode in a separate bounded
// namespace. Descriptor-relative links publish without overwriting anything;
// neither links nor special files are followed or moved into that namespace.
func (s Store) quarantine(ctx context.Context, dir *os.File, name string, info os.FileInfo) (resultErr error) {
	if err := storeContext(ctx); err != nil {
		return err
	}
	if !sameStoreEntry(dir, name, info) {
		return ErrStoreRefused
	}
	if err := support.GuardTestWrite(filepath.Join(s.Root, "quarantine")); err != nil {
		return err
	}
	if err := storeMkdirAt(dir, "quarantine"); err != nil && !os.IsExist(err) {
		return ErrStoreRefused
	}
	q, err := storeOpenDirAt(dir, "quarantine")
	if err != nil {
		return ErrStoreRefused
	}
	defer func() {
		if err := q.Close(); err != nil && resultErr == nil {
			resultErr = ErrStoreRefused
		}
	}()
	qi, err := q.Stat()
	if err != nil || !qi.IsDir() || !storePrivateDirectory(qi) {
		return ErrStoreRefused
	}
	names, err := q.Readdirnames(MaxQuarantineRecords + 1)
	if err != nil && err != io.EOF {
		return ErrStoreRefused
	}
	if len(names) >= MaxQuarantineRecords {
		return ErrStoreCapacity
	}
	key := HashBytes([]byte(name + "\x00" + info.ModTime().UTC().String() + "\x00" + stringInfoSize(info)))
	target := "corrupt-" + strings.TrimPrefix(key, "sha256:") + ".json"
	if err := storeContext(ctx); err != nil {
		return err
	}
	if err := storeLinkAt(dir, name, q, target); err != nil {
		return ErrStoreRefused
	}
	if !sameStoreEntry(q, target, info) || !sameStoreEntry(dir, name, info) {
		_ = storeUnlinkAt(q, target)
		return ErrStoreRefused
	}
	if err := storeUnlinkAt(dir, name); err != nil {
		return ErrStoreRefused
	}
	if err := q.Sync(); err != nil {
		return ErrStoreRefused
	}
	if err := dir.Sync(); err != nil {
		return ErrStoreRefused
	}
	return nil
}
func stringInfoSize(info os.FileInfo) string {
	b, _ := json.Marshal(info.Size())
	return string(b)
}
func (s Store) readEvent(ctx context.Context, dir *os.File, name string) (event Event, resultErr error) {
	if err := storeContext(ctx); err != nil {
		return Event{}, err
	}
	file, err := storeOpenAt(dir, name, os.O_RDONLY, 0)
	if err != nil {
		if os.IsNotExist(err) {
			return Event{}, ErrPreparedMissing
		}
		return Event{}, ErrStoreRefused
	}
	defer func() {
		if err := file.Close(); err != nil && resultErr == nil {
			event = Event{}
			resultErr = ErrStoreRefused
		}
	}()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || !storePrivateRegular(info) {
		return Event{}, ErrStoreRefused
	}
	corrupt := func() (Event, error) {
		if err := s.quarantine(ctx, dir, name, info); err != nil {
			return Event{}, err
		}
		return Event{}, ErrStoreCorrupt
	}
	if info.Size() < 0 || info.Size() > MaxRecordBytes {
		return corrupt()
	}
	body, err := io.ReadAll(io.LimitReader(file, info.Size()+1))
	if err != nil {
		return Event{}, ErrStoreRefused
	}
	after, err := file.Stat()
	if err != nil || !os.SameFile(info, after) || info.Size() != after.Size() || !info.ModTime().Equal(after.ModTime()) || !sameStoreEntry(dir, name, info) {
		return Event{}, ErrStoreRefused
	}
	if int64(len(body)) != info.Size() {
		return corrupt()
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&event); err != nil {
		return corrupt()
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return corrupt()
	}
	if event.Validate() != nil || eventFilename(event) != name {
		return corrupt()
	}
	return event, nil
}
func (s Store) readPrepared(ctx context.Context, dir *os.File, id string) (Opportunity, error) {
	if !ValidDigest(id) {
		return Opportunity{}, ErrStoreRefused
	}
	e, err := s.readEvent(ctx, dir, preparedFilename(id))
	if err != nil {
		return Opportunity{}, err
	}
	if e.Kind != EventPrepared || e.Prepared == nil || e.OpportunityID != id {
		return Opportunity{}, ErrStoreCorrupt
	}
	return *e.Prepared, nil
}

func (s Store) ReadPrepared(ctx context.Context, id string) (op Opportunity, resultErr error) {
	if !ValidDigest(id) {
		return Opportunity{}, ErrStoreRefused
	}
	dir, lock, err := s.locked(ctx, false)
	if err != nil {
		return Opportunity{}, err
	}
	defer func() {
		if err := closeStore(dir, lock); err != nil && resultErr == nil {
			op = Opportunity{}
			resultErr = err
		}
	}()
	return s.readPrepared(ctx, dir, id)
}
func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	seen := map[string]bool{}
	for _, id := range a {
		seen[id] = true
	}
	for _, id := range b {
		if !seen[id] {
			return false
		}
	}
	return len(seen) == len(a)
}
func (s Store) validateStage(ctx context.Context, dir *os.File, e Event) error {
	if e.Kind == EventPrepared {
		return nil
	}
	prepared, err := s.readPrepared(ctx, dir, e.OpportunityID)
	if err != nil {
		return err
	}
	digest, err := prepared.Digest()
	if err != nil {
		return ErrStoreCorrupt
	}
	if e.Kind == EventReviewed {
		if e.Review.PreparedDigest != digest {
			return ErrStoreConflict
		}
		for _, id := range e.Review.SelectedCandidateIDs {
			if !prepared.HasEligibleCandidate(id) {
				return ErrStoreConflict
			}
		}
		return nil
	}
	delivery := e.Delivery
	if delivery.PreparedDigest != digest || delivery.DestinationRouteHash != prepared.DestinationRouteHash || delivery.WrittenAt.Before(prepared.PreparedAt) {
		return ErrStoreConflict
	}
	reviewed, err := s.readEvent(ctx, dir, "reviewed-"+strings.TrimPrefix(delivery.ReviewID, "sha256:")+".json")
	if err != nil {
		return err
	}
	if reviewed.Kind != EventReviewed || reviewed.Review == nil || reviewed.OpportunityID != e.OpportunityID || reviewed.Review.PreparedDigest != digest || reviewed.Review.StartClean || reviewed.Review.PayloadHash != delivery.PayloadHash || !sameSet(reviewed.Review.SelectedCandidateIDs, delivery.DeliveredCandidateIDs) {
		return ErrStoreConflict
	}
	for _, id := range delivery.DeliveredCandidateIDs {
		if !prepared.HasEligibleCandidate(id) {
			return ErrStoreConflict
		}
	}
	return nil
}

func (s Store) Put(ctx context.Context, e Event) (resultErr error) {
	if err := storeContext(ctx); err != nil {
		return err
	}
	if err := e.Validate(); err != nil {
		return err
	}
	body, err := json.Marshal(e)
	if err != nil {
		return ErrStoreRefused
	}
	body = append(body, '\n')
	if len(body) > MaxRecordBytes {
		return ErrStoreCapacity
	}
	dir, lock, err := s.locked(ctx, true)
	if err != nil {
		return err
	}
	defer func() {
		if err := closeStore(dir, lock); err != nil && resultErr == nil {
			resultErr = err
		}
	}()
	name := eventFilename(e)
	existing, err := s.readEvent(ctx, dir, name)
	if err == nil {
		if existing.ID == e.ID {
			if err := s.validateStage(ctx, dir, e); err != nil {
				return err
			}
			return nil
		}
		return ErrStoreConflict
	}
	if !errors.Is(err, ErrPreparedMissing) {
		return err
	}
	if err := s.validateStage(ctx, dir, e); err != nil {
		return err
	}
	names, err := dir.Readdirnames(MaxStoreRecords + 3)
	if err != nil && err != io.EOF {
		return ErrStoreRefused
	}
	count := 0
	for _, n := range names {
		if n != ".lock" && n != "quarantine" {
			count++
		}
	}
	if count >= MaxStoreRecords {
		return ErrStoreCapacity
	}
	if err := storeContext(ctx); err != nil {
		return err
	}
	if err := support.GuardTestWrite(filepath.Join(s.Root, name)); err != nil {
		return err
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return ErrStoreRefused
	}
	temporary := ".pending-" + hex.EncodeToString(random[:])
	file, err := storeOpenAt(dir, temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return ErrStoreRefused
	}
	defer func() {
		if err := storeUnlinkAt(dir, temporary); err != nil && resultErr == nil {
			resultErr = ErrStoreRefused
		}
	}()
	if err := storeContext(ctx); err != nil {
		_ = file.Close()
		return err
	}
	n, writeErr := file.Write(body)
	syncErr := file.Sync()
	closeErr := file.Close()
	if writeErr != nil || n != len(body) || syncErr != nil || closeErr != nil {
		return ErrStoreRefused
	}
	if err := storeContext(ctx); err != nil {
		return err
	}
	if err := storeLinkAt(dir, temporary, dir, name); err != nil {
		return ErrStoreConflict
	}
	if err := dir.Sync(); err != nil {
		return ErrStoreRefused
	}
	return nil
}
