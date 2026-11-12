package privacyrecovery

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"
)

const (
	StoreDirectory    = "privacy-recovery"
	StoreFilename     = "episodes.json"
	StoreLockFilename = ".lock"
	storeChunkBytes   = 16 << 10
	StoreBudget       = 500 * time.Millisecond
)

// StoreError exposes only closed reason codes. PersistenceUnknown means the
// atomic rename succeeded but durable completion could not be confirmed.
type StoreError struct {
	Reason             Reason
	PersistenceUnknown bool
}

func (e *StoreError) Error() string {
	if e.PersistenceUnknown {
		return "privacy recovery persistence outcome is unknown"
	}
	return "privacy recovery store unavailable: " + string(e.Reason)
}
func (e *StoreError) Is(target error) bool {
	other, ok := target.(*StoreError)
	return ok && e.Reason == other.Reason && e.PersistenceUnknown == other.PersistenceUnknown
}

var (
	ErrStoreBusy        = &StoreError{Reason: Busy}
	ErrStoreDeadline    = &StoreError{Reason: Deadline}
	ErrStoreUnsafe      = &StoreError{Reason: UnsafeSource}
	ErrStoreCorrupt     = &StoreError{Reason: CorruptSource}
	ErrStoreUnsupported = &StoreError{Reason: UnsupportedSchema}
	ErrStoreCapacity    = &StoreError{Reason: Capacity}
	ErrStoreIO          = &StoreError{Reason: IOFailed}
	ErrStoreConflict    = &StoreError{Reason: InvalidDescriptor}
	ErrStoreMissing     = &StoreError{Reason: InvalidDescriptor}
)

// Store is a synchronous inner worker API, not a hard wallclock boundary.
// Root is an explicitly admitted, existing private support directory, whose
// ancestors are trusted by the caller. All child accesses are descriptor-relative.
// Regular-file syscalls (including fsync) can stall past the cooperative budget;
// the caller must provide the separately bounded finite process boundary.
type Store struct{ Root string }

type storeSession struct{ parent, dir, lock *os.File }

func (s *storeSession) close() {
	if s.lock != nil {
		_ = storeUnlock(s.lock)
		_ = s.lock.Close()
	}
	if s.dir != nil {
		_ = s.dir.Close()
	}
	if s.parent != nil {
		_ = s.parent.Close()
	}
}
func boundedStoreContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
		child, cancel := context.WithCancel(ctx)
		cancel()
		return child, cancel
	}
	return context.WithTimeout(ctx, StoreBudget)
}
func checkStoreContext(ctx context.Context) error {
	if ctx.Err() != nil {
		return ErrStoreDeadline
	}
	return nil
}

func (s Store) open(ctx context.Context, create bool) (_ *storeSession, resultErr error) {
	if err := checkStoreContext(ctx); err != nil {
		return nil, err
	}
	if !storeSupported() {
		return nil, ErrStoreUnsupported
	}
	if !filepath.IsAbs(s.Root) || filepath.Clean(s.Root) != s.Root {
		return nil, ErrStoreUnsafe
	}
	session := &storeSession{}
	defer func() {
		if resultErr != nil {
			session.close()
		}
	}()
	parent, err := storeOpenRoot(s.Root)
	if os.IsNotExist(err) && !create {
		if err := checkStoreContext(ctx); err != nil {
			return nil, err
		}
		return nil, nil
	}
	if err != nil {
		return nil, ErrStoreUnsafe
	}
	session.parent = parent
	info, err := parent.Stat()
	if err != nil || !storeSupportDirectory(info) {
		return nil, ErrStoreUnsafe
	}
	if err := checkStoreContext(ctx); err != nil {
		return nil, err
	}
	dir, err := storeOpenDirAt(parent, StoreDirectory)
	if os.IsNotExist(err) && create {
		if err := storeMkdirAt(parent, StoreDirectory); err != nil && !os.IsExist(err) {
			return nil, ErrStoreIO
		}
		if err := checkStoreContext(ctx); err != nil {
			return nil, err
		}
		dir, err = storeOpenDirAt(parent, StoreDirectory)
	}
	if os.IsNotExist(err) && !create {
		if err := checkStoreContext(ctx); err != nil {
			return nil, err
		}
		session.close()
		return nil, nil
	}
	if err != nil {
		return nil, ErrStoreUnsafe
	}
	session.dir = dir
	info, err = dir.Stat()
	if err != nil || !storePrivateDirectory(info) {
		return nil, ErrStoreUnsafe
	}
	if err := checkStoreContext(ctx); err != nil {
		return nil, err
	}
	lock, err := storeOpenAt(dir, StoreLockFilename, os.O_RDWR, 0)
	if os.IsNotExist(err) && create {
		lock, err = storeOpenAt(dir, StoreLockFilename, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
		if os.IsExist(err) {
			lock, err = storeOpenAt(dir, StoreLockFilename, os.O_RDWR, 0)
		}
	}
	if os.IsNotExist(err) && !create {
		// A missing lock is empty only when the canonical leaf is also absent.
		leaf, leafErr := storeOpenAt(dir, StoreFilename, os.O_RDONLY, 0)
		if leaf != nil {
			_ = leaf.Close()
		}
		if !os.IsNotExist(leafErr) {
			return nil, ErrStoreUnsafe
		}
		if err := checkStoreContext(ctx); err != nil {
			return nil, err
		}
		session.close()
		return nil, nil
	}
	if err != nil {
		return nil, ErrStoreUnsafe
	}
	session.lock = lock
	info, err = lock.Stat()
	if err != nil || !storePrivateRegular(info) {
		return nil, ErrStoreUnsafe
	}
	if err := checkStoreContext(ctx); err != nil {
		return nil, err
	}
	if err := storeTryLock(lock); err != nil {
		return nil, err
	}
	if err := checkStoreContext(ctx); err != nil {
		return nil, err
	}
	if !sameStoreEntry(parent, StoreDirectory, session.dir, true) || !sameStoreEntry(dir, StoreLockFilename, lock, false) {
		return nil, ErrStoreUnsafe
	}
	return session, nil
}

func sameStoreEntry(dir *os.File, name string, expected *os.File, directory bool) bool {
	var file *os.File
	var err error
	if directory {
		file, err = storeOpenDirAt(dir, name)
	} else {
		file, err = storeOpenAt(dir, name, os.O_RDONLY, 0)
	}
	if err != nil {
		return false
	}
	defer file.Close()
	current, err := file.Stat()
	original, originalErr := expected.Stat()
	return err == nil && originalErr == nil && os.SameFile(current, original) && ((directory && storePrivateDirectory(current)) || (!directory && storePrivateRegular(current)))
}

func (s *storeSession) anchorsValid() bool {
	return sameStoreEntry(s.parent, StoreDirectory, s.dir, true) && sameStoreEntry(s.dir, StoreLockFilename, s.lock, false)
}

func (s *storeSession) read(ctx context.Context) ([]Episode, *os.File, error) {
	if err := checkStoreContext(ctx); err != nil {
		return nil, nil, err
	}
	file, err := storeOpenAt(s.dir, StoreFilename, os.O_RDONLY, 0)
	if os.IsNotExist(err) {
		if !s.anchorsValid() {
			return nil, nil, ErrStoreUnsafe
		}
		return []Episode{}, nil, checkStoreContext(ctx)
	}
	if err != nil {
		return nil, nil, ErrStoreUnsafe
	}
	fail := func(err error) ([]Episode, *os.File, error) { _ = file.Close(); return nil, nil, err }
	info, err := file.Stat()
	if err != nil || !storePrivateRegular(info) {
		return fail(ErrStoreUnsafe)
	}
	if info.Size() < 0 || info.Size() > MaxStoreBytes {
		return fail(ErrStoreCorrupt)
	}
	body := make([]byte, 0, int(info.Size()))
	chunk := make([]byte, storeChunkBytes)
	for {
		if err := checkStoreContext(ctx); err != nil {
			return fail(err)
		}
		n, err := file.Read(chunk)
		if n > 0 {
			body = append(body, chunk[:n]...)
		}
		if contextErr := checkStoreContext(ctx); contextErr != nil {
			return fail(contextErr)
		}
		if len(body) > MaxStoreBytes {
			return fail(ErrStoreCorrupt)
		}
		if err == io.EOF {
			break
		}
		if err != nil || n == 0 {
			return fail(ErrStoreIO)
		}
	}
	after, err := file.Stat()
	if err != nil || info.Size() != int64(len(body)) || after.Size() != info.Size() || !after.ModTime().Equal(info.ModTime()) || !sameStoreEntry(s.dir, StoreFilename, file, false) {
		return fail(ErrStoreUnsafe)
	}
	records, err := decodeStore(body)
	if err != nil {
		return fail(err)
	}
	if !s.anchorsValid() {
		return fail(ErrStoreUnsafe)
	}
	if err := checkStoreContext(ctx); err != nil {
		return fail(err)
	}
	return records, file, nil
}

// List returns a complete canonical snapshot only on nil error. Missing state
// is empty after safe root inspection; unsafe or corrupt state is never empty.
func (s Store) List(ctx context.Context) ([]Episode, error) {
	ctx, cancel := boundedStoreContext(ctx)
	defer cancel()
	session, err := s.open(ctx, false)
	if err != nil {
		return nil, err
	}
	if session == nil {
		return []Episode{}, nil
	}
	defer session.close()
	records, file, err := session.read(ctx)
	if file != nil {
		defer file.Close()
	}
	if err != nil {
		return nil, err
	}
	return records, nil
}

func (s Store) Publish(ctx context.Context, episode Episode) (Episode, error) {
	ctx, cancel := boundedStoreContext(ctx)
	defer cancel()
	if episode.Validate() != nil || episode.Publication != Saved || episode.Descriptor.Retention != Standard || episode.ReviewState != Unreviewed {
		return Episode{}, ErrStoreConflict
	}
	session, err := s.open(ctx, true)
	if err != nil {
		return Episode{}, err
	}
	defer session.close()
	records, file, err := session.read(ctx)
	if file != nil {
		defer file.Close()
	}
	if err != nil {
		return Episode{}, err
	}
	for _, existing := range records {
		if existing.Descriptor.ID == episode.Descriptor.ID {
			if !SameDescriptor(existing.Descriptor, episode.Descriptor) {
				return Episode{}, ErrStoreConflict
			}
			return existing, nil
		}
	}
	records = append(records, episode)
	for {
		body, err := encodeStore(records)
		if err == nil {
			if err := session.write(ctx, body, file); err != nil {
				return Episode{}, err
			}
			return episode, nil
		}
		if !errors.Is(err, ErrStoreCapacity) {
			return Episode{}, err
		}
		oldest := -1
		for i, record := range records {
			if record.ReviewState == Reviewed && (oldest < 0 || record.ReviewedAt.Before(*records[oldest].ReviewedAt) || (record.ReviewedAt.Equal(*records[oldest].ReviewedAt) && record.Descriptor.ID < records[oldest].Descriptor.ID)) {
				oldest = i
			}
		}
		if oldest < 0 {
			return Episode{}, ErrStoreCapacity
		}
		records = append(records[:oldest], records[oldest+1:]...)
	}
}

func (s Store) Review(ctx context.Context, id string, now time.Time) (Episode, error) {
	ctx, cancel := boundedStoreContext(ctx)
	defer cancel()
	if !validID(id) || now.IsZero() {
		return Episode{}, ErrStoreConflict
	}
	session, err := s.open(ctx, false)
	if err != nil {
		return Episode{}, err
	}
	if session == nil {
		return Episode{}, ErrStoreMissing
	}
	defer session.close()
	records, file, err := session.read(ctx)
	if file != nil {
		defer file.Close()
	}
	if err != nil {
		return Episode{}, err
	}
	for i, episode := range records {
		if episode.Descriptor.ID != id {
			continue
		}
		if episode.ReviewState == Reviewed {
			return episode, nil
		}
		reviewedAt := now.UTC()
		episode.ReviewState = Reviewed
		episode.ReviewedAt = &reviewedAt
		if episode.Validate() != nil {
			return Episode{}, ErrStoreConflict
		}
		records[i] = episode
		body, err := encodeStore(records)
		if err != nil {
			return Episode{}, err
		}
		if err := session.write(ctx, body, file); err != nil {
			return Episode{}, err
		}
		return episode, nil
	}
	return Episode{}, ErrStoreMissing
}

func (s *storeSession) write(ctx context.Context, body []byte, prior *os.File) error {
	if err := checkStoreContext(ctx); err != nil {
		return err
	}
	var entropy [16]byte
	if _, err := io.ReadFull(rand.Reader, entropy[:]); err != nil {
		return &StoreError{Reason: IdentityFailed}
	}
	name := ".tmp-" + hex.EncodeToString(entropy[:])
	file, err := storeOpenAt(s.dir, name, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return ErrStoreIO
	}
	defer file.Close()
	// Cleanup only a leaf still naming this operation's admitted private inode.
	defer func() {
		if sameStoreEntry(s.dir, name, file, false) {
			_ = storeUnlinkAt(s.dir, name)
		}
	}()
	info, err := file.Stat()
	if err != nil || !storePrivateRegular(info) {
		return ErrStoreUnsafe
	}
	for offset := 0; offset < len(body); {
		if err := checkStoreContext(ctx); err != nil {
			return err
		}
		end := offset + storeChunkBytes
		if end > len(body) {
			end = len(body)
		}
		n, err := file.Write(body[offset:end])
		if err != nil || n != end-offset {
			return ErrStoreIO
		}
		offset = end
		if err := checkStoreContext(ctx); err != nil {
			return err
		}
	}
	if err := file.Sync(); err != nil {
		return ErrStoreIO
	}
	if err := checkStoreContext(ctx); err != nil {
		return err
	}
	if !sameStoreEntry(s.parent, StoreDirectory, s.dir, true) || !sameStoreEntry(s.dir, StoreLockFilename, s.lock, false) || !sameStoreEntry(s.dir, name, file, false) {
		return ErrStoreUnsafe
	}
	if prior != nil {
		if !sameStoreEntry(s.dir, StoreFilename, prior, false) {
			return ErrStoreUnsafe
		}
	} else {
		other, err := storeOpenAt(s.dir, StoreFilename, os.O_RDONLY, 0)
		if other != nil {
			_ = other.Close()
		}
		if !os.IsNotExist(err) {
			return ErrStoreUnsafe
		}
	}
	if err := checkStoreContext(ctx); err != nil {
		return err
	}
	if err := storeRenameAt(s.dir, name, StoreFilename); err != nil {
		return ErrStoreIO
	}
	if err := checkStoreContext(ctx); err != nil {
		return &StoreError{Reason: Deadline, PersistenceUnknown: true}
	}
	if err := s.dir.Sync(); err != nil {
		return &StoreError{Reason: IOFailed, PersistenceUnknown: true}
	}
	if err := checkStoreContext(ctx); err != nil {
		return &StoreError{Reason: Deadline, PersistenceUnknown: true}
	}
	// Sync the admitted parent as well: first publication may have created
	// the child directory, whose name is durable only after this step.
	if err := s.parent.Sync(); err != nil {
		return &StoreError{Reason: IOFailed, PersistenceUnknown: true}
	}
	if err := checkStoreContext(ctx); err != nil {
		return &StoreError{Reason: Deadline, PersistenceUnknown: true}
	}
	return nil
}
