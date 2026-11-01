//go:build darwin || linux

package agentattribution

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

type directoryPin struct {
	file     *os.File
	name     string
	identity fileIdentity
}
type platformLocation struct{ chain []directoryPin }

func identity(f *os.File) (fileIdentity, error) {
	var st unix.Stat_t
	if e := unix.Fstat(int(f.Fd()), &st); e != nil {
		return fileIdentity{}, SafeError{IORefused}
	}
	info, e := f.Stat()
	if e != nil {
		return fileIdentity{}, SafeError{IORefused}
	}
	return fileIdentity{dev: uint64(st.Dev), ino: uint64(st.Ino), mode: uint32(st.Mode), uid: st.Uid, links: uint64(st.Nlink), size: st.Size, modified: info.ModTime().UnixNano()}, nil
}
func sameNode(a, b fileIdentity) bool {
	return a.dev == b.dev && a.ino == b.ino && a.mode == b.mode && a.uid == b.uid && a.links == b.links
}

// APFS directory link counts change when sibling files (including our lock)
// are created. Pin directory identity/ownership/mode, not its entry count.
// Regular-file comparisons retain the strict one-link identity policy.
func sameDirectory(a, b fileIdentity) bool {
	return a.dev == b.dev && a.ino == b.ino && a.mode == b.mode && a.uid == b.uid
}

func openAt(dir *os.File, name string, flags int, mode uint32) (*os.File, error) {
	fd, e := unix.Openat(int(dir.Fd()), name, flags|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, mode)
	if e != nil {
		return nil, e
	}
	return os.NewFile(uintptr(fd), name), nil
}
func openPlatformLocation(path string) (*platformLocation, error) {
	fd, e := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if e != nil {
		return nil, SafeError{UnsafePath}
	}
	root := os.NewFile(uintptr(fd), "/")
	id, e := identity(root)
	if e != nil {
		root.Close()
		return nil, e
	}
	p := &platformLocation{chain: []directoryPin{{file: root, name: "/", identity: id}}}
	for _, component := range strings.Split(strings.TrimPrefix(path, "/"), "/") {
		if component == "" || component == "." || component == ".." {
			p.close()
			return nil, SafeError{UnsafePath}
		}
		f, err := openAt(p.dir(), component, unix.O_RDONLY|unix.O_DIRECTORY, 0)
		if err != nil {
			p.close()
			return nil, SafeError{UnsafePath}
		}
		ident, err := identity(f)
		if err != nil {
			f.Close()
			p.close()
			return nil, err
		}
		p.chain = append(p.chain, directoryPin{file: f, name: component, identity: ident})
	}
	last := p.chain[len(p.chain)-1].identity
	if last.uid != uint32(os.Getuid()) || last.mode&0022 != 0 {
		p.close()
		return nil, SafeError{UnsafePath}
	}
	return p, nil
}
func (p *platformLocation) dir() *os.File { return p.chain[len(p.chain)-1].file }
func (p *platformLocation) close() error {
	var bad bool
	for i := len(p.chain) - 1; i >= 0; i-- {
		if p.chain[i].file.Close() != nil {
			bad = true
		}
	}
	p.chain = nil
	if bad {
		return SafeError{IORefused}
	}
	return nil
}
func (p *platformLocation) checkParents() error {
	for i, pin := range p.chain {
		actual, e := identity(pin.file)
		if e != nil || !sameDirectory(actual, pin.identity) {
			return SafeError{PreimageChanged}
		}
		if i > 0 {
			f, e := openAt(p.chain[i-1].file, pin.name, unix.O_RDONLY|unix.O_DIRECTORY, 0)
			if e != nil {
				return SafeError{PreimageChanged}
			}
			named, e := identity(f)
			f.Close()
			if e != nil || !sameDirectory(named, pin.identity) {
				return SafeError{PreimageChanged}
			}
		}
	}
	return nil
}
func regularSettings(id fileIdentity) bool {
	return id.mode&unix.S_IFMT == unix.S_IFREG && id.links == 1 && id.uid == uint32(os.Getuid()) && id.mode&07000 == 0 && id.mode&0022 == 0
}
func (p *platformLocation) read(ctx context.Context, name string, max int64) (fileImage, error) {
	if ctx.Err() != nil {
		return fileImage{}, SafeError{Cancelled}
	}
	if e := p.checkParents(); e != nil {
		return fileImage{}, e
	}
	f, e := openAt(p.dir(), name, unix.O_RDONLY, 0)
	if errors.Is(e, unix.ENOENT) {
		if e = p.checkParents(); e != nil {
			return fileImage{}, e
		}
		return fileImage{}, nil
	}
	if e != nil {
		return fileImage{}, SafeError{UnsafePath}
	}
	defer f.Close()
	before, e := identity(f)
	if e != nil {
		return fileImage{}, e
	}
	if !regularSettings(before) {
		return fileImage{}, SafeError{UnsafePath}
	}
	var b bytes.Buffer
	buf := make([]byte, 32*1024)
	for int64(b.Len()) <= max {
		if ctx.Err() != nil {
			return fileImage{}, SafeError{Cancelled}
		}
		limit := max + 1 - int64(b.Len())
		chunk := buf
		if int64(len(chunk)) > limit {
			chunk = chunk[:limit]
		}
		n, err := f.Read(chunk)
		if n > 0 {
			b.Write(chunk[:n])
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return fileImage{}, SafeError{IORefused}
		}
	}
	if int64(b.Len()) > max {
		return fileImage{}, SafeError{LimitExceeded}
	}
	after, e := identity(f)
	if e != nil {
		return fileImage{}, e
	}
	if before != after {
		return fileImage{}, SafeError{PreimageChanged}
	}
	// A descriptor's inode may survive a replaced leaf. Re-open the fixed name
	// and compare identity, rather than treating the held descriptor as the name.
	named, e := openAt(p.dir(), name, unix.O_RDONLY, 0)
	if e != nil {
		return fileImage{}, SafeError{PreimageChanged}
	}
	current, e := identity(named)
	named.Close()
	if e != nil || current != after {
		return fileImage{}, SafeError{PreimageChanged}
	}
	if e = p.checkParents(); e != nil {
		return fileImage{}, e
	}
	return fileImage{present: true, identity: after, document: b.Bytes()}, nil
}
func changedKeys(edits []LeafEdit) []string {
	out := []string{}
	for _, e := range edits {
		switch e {
		case ClaudeCommitEmpty:
			out = append(out, "attribution.commit")
		case ClaudePREmpty:
			out = append(out, "attribution.pr")
		}
	}
	return out
}
func (s *FileStore) event(point string) error {
	if s.testHook != nil {
		return s.testHook(point)
	}
	return nil
}
func (p *platformLocation) commit(ctx context.Context, s *FileStore, l *fileLocation, plan EditPlan, expected fileImage) (out ApplyOutcome, retErr error) {
	fail := func(r Reason) (ApplyOutcome, error) {
		return ApplyOutcome{State: Refused, ChangedKeys: []string{}, Reason: r}, SafeError{r}
	}
	check := func() error {
		if ctx.Err() != nil {
			return SafeError{Cancelled}
		}
		now, e := p.read(ctx, l.name, MaxSettingsBytes)
		if e != nil {
			return e
		}
		if !sameImage(now, expected) {
			return SafeError{PreimageChanged}
		}
		return nil
	}
	if e := check(); e != nil {
		return fail(reasonOf(e))
	}
	if plan.disposition == AlreadyDisabled {
		if !bytes.Equal(plan.replacement, expected.document) {
			return fail(ApplyNotSupported)
		}
		return ApplyOutcome{State: Unchanged, ChangedKeys: []string{}}, nil
	}
	if bytes.Equal(plan.replacement, expected.document) {
		return fail(ApplyNotSupported)
	}
	// Persistent sibling lock: never unlink it to defeat another writer. The
	// opened inode and fixed name must still agree after the lock is acquired.
	lockName := "." + l.name + ".commandem-attribution.lock"
	lock, e := openAt(p.dir(), lockName, unix.O_RDWR|unix.O_CREAT|unix.O_EXCL, 0600)
	if errors.Is(e, unix.EEXIST) {
		lock, e = openAt(p.dir(), lockName, unix.O_RDWR, 0)
	}
	if e != nil {
		return fail(LockRefused)
	}
	defer lock.Close()
	li, e := identity(lock)
	if e != nil || !regularSettings(li) || li.mode&0777 != 0600 {
		return fail(LockRefused)
	}
	if e = unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); e != nil {
		return fail(LockRefused)
	}
	defer unix.Flock(int(lock.Fd()), unix.LOCK_UN)
	named, e := openAt(p.dir(), lockName, unix.O_RDONLY, 0)
	if e != nil {
		return fail(LockRefused)
	}
	ni, e := identity(named)
	named.Close()
	if e != nil || !sameNode(ni, li) {
		return fail(LockRefused)
	}
	if e = check(); e != nil {
		return fail(reasonOf(e))
	}
	var random [16]byte
	if _, e = rand.Read(random[:]); e != nil {
		return fail(IORefused)
	}
	stageName := ".commandem-attribution-" + hex.EncodeToString(random[:]) + ".tmp"
	stage, e := openAt(p.dir(), stageName, unix.O_RDWR|unix.O_CREAT|unix.O_EXCL, 0600)
	if e != nil {
		return fail(IORefused)
	}
	stageID, e := identity(stage)
	if e != nil {
		stage.Close()
		return fail(IORefused)
	}
	published := false
	defer func() {
		// Remove only the stage inode we created. A foreign replacement is never
		// removed, including when publication has already succeeded.
		f, err := openAt(p.dir(), stageName, unix.O_RDONLY, 0)
		if err == nil {
			id, ie := identity(f)
			f.Close()
			if ie == nil && sameNode(id, stageID) {
				unix.Unlinkat(int(p.dir().Fd()), stageName, 0)
			}
		}
		if stage.Close() != nil && retErr == nil {
			if published {
				out = ApplyOutcome{State: PossiblyChanged, ChangedKeys: changedKeys(plan.edits), Reason: DurabilityUnknown}
				retErr = SafeError{DurabilityUnknown}
			} else {
				out, retErr = fail(IORefused)
			}
		}
	}()
	mode := uint32(0600)
	if expected.present {
		mode = expected.identity.mode & 0777
	}
	if e = stage.Chmod(os.FileMode(mode)); e != nil {
		return fail(IORefused)
	}
	// Refresh the owned stage identity after the explicitly preserved mode.
	stageID, e = identity(stage)
	if e != nil {
		return fail(IORefused)
	}
	if e = s.event("stage_write"); e != nil {
		return fail(IORefused)
	}
	remaining := plan.replacement
	for len(remaining) > 0 {
		if ctx.Err() != nil {
			return fail(Cancelled)
		}
		n, err := stage.Write(remaining)
		if err != nil || n == 0 {
			return fail(IORefused)
		}
		remaining = remaining[n:]
	}
	if e = s.event("stage_sync"); e != nil {
		return fail(IORefused)
	}
	if e = stage.Sync(); e != nil {
		return fail(IORefused)
	}
	if e = s.event("before_publish"); e != nil {
		return fail(IORefused)
	}
	if e = check(); e != nil {
		return fail(reasonOf(e))
	}
	// Stage name must still reference the owned inode. This is a recheck, not an
	// atomic CAS against a writer who ignores the cooperative lock.
	f, e := openAt(p.dir(), stageName, unix.O_RDONLY, 0)
	if e != nil {
		return fail(PreimageChanged)
	}
	staged, e := identity(f)
	f.Close()
	if e != nil || !sameNode(staged, stageID) {
		return fail(PreimageChanged)
	}
	if expected.present {
		e = unix.Renameat(int(p.dir().Fd()), stageName, int(p.dir().Fd()), l.name)
	} else {
		e = unix.Linkat(int(p.dir().Fd()), stageName, int(p.dir().Fd()), l.name, 0)
	}
	if e != nil {
		if errors.Is(e, unix.EEXIST) {
			return fail(PreimageChanged)
		}
		return fail(IORefused)
	}
	published = true
	partial := func() (ApplyOutcome, error) {
		return ApplyOutcome{State: PossiblyChanged, ChangedKeys: changedKeys(plan.edits), Reason: DurabilityUnknown}, SafeError{DurabilityUnknown}
	}
	if !expected.present {
		// The atomic no-clobber hard-link publication temporarily has two links.
		// Remove our stage name before validating the selected one-link leaf.
		if e = unix.Unlinkat(int(p.dir().Fd()), stageName, 0); e != nil {
			return partial()
		}
	}
	if e = s.event("after_publish"); e != nil {
		return partial()
	}
	if ctx.Err() != nil {
		return partial()
	}
	if e = s.event("directory_sync"); e != nil {
		return partial()
	}
	if e = p.dir().Sync(); e != nil {
		return partial()
	}
	actual, e := p.read(ctx, l.name, MaxSettingsBytes)
	if e != nil || !actual.present || !sameNode(actual.identity, stageID) || !bytes.Equal(actual.document, plan.replacement) {
		return partial()
	}
	return ApplyOutcome{State: Applied, ChangedKeys: changedKeys(plan.edits)}, nil
}
func reasonOf(e error) Reason {
	var safe SafeError
	if errors.As(e, &safe) {
		return safe.Reason
	}
	return IORefused
}
