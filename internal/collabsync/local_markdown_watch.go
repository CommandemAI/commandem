package collabsync

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

const (
	localMarkdownWatchPageLimit      = 100
	localMarkdownWatchDirectoryLimit = 256
)

var errLocalMarkdownWatchUnsafeTree = errors.New("Local Markdown managed watch tree must contain real directories and no symlinks")
var errLocalMarkdownWatchReplace = errors.New("Local Markdown directory watch generation requires replacement")

const (
	localMarkdownWatchSettleDelay = 75 * time.Millisecond
	localMarkdownWatchMaxDelay    = 500 * time.Millisecond
	localMarkdownWatchCloseLimit  = 5 * time.Second
)

// LocalMarkdownWatchEvidence is the content-free result of reconciling one
// filesystem signal through the ordinary typed pull boundary. The durable
// evidence remains in OperationsStore; this value is only for status and
// tests, so it deliberately contains neither paths nor artifact content.
type LocalMarkdownWatchEvidence struct {
	Cause           string `json:"cause"`
	Reconciliations int    `json:"reconciliations"`
	Added           int    `json:"added"`
	FailureCode     string `json:"failure_code,omitempty"`
}

// LocalMarkdownWatcher turns OS filesystem notifications into the same typed,
// cursor-bound collaboration pull used by explicit synchronization. Watches
// are installed before the initial pull, so a write racing startup remains in
// fsnotify's queue and is reconciled after that pull. One goroutine serializes
// every reconciliation; semantic digests and the durable pull cursor suppress
// duplicate logical events when an editor emits several raw notifications.
type LocalMarkdownWatcher struct {
	cancel context.CancelFunc
	done   chan struct{}
	once   sync.Once
}

// Close stops the watcher and waits for its filesystem handle and worker to
// close. It is safe to call more than once.
func (w *LocalMarkdownWatcher) Close() {
	if w == nil {
		return
	}
	w.once.Do(func() { w.cancel() })
	<-w.done
}

// StartLocalMarkdownWatcher installs watches on the Local Markdown root and
// real directories beneath both managed kinds before the initial typed pull. The
// callback receives content-free evidence for the initial reconciliation,
// every relevant filesystem signal, and watcher failures. A successful return
// guarantees the initial pull was durably applied to OperationsStore.
func StartLocalMarkdownWatcher(ctx context.Context, store *OperationsStore, bindingID string, adapter *LocalMarkdownAdapter, onEvidence func(LocalMarkdownWatchEvidence)) (*LocalMarkdownWatcher, error) {
	if store == nil {
		return nil, errors.New("collaboration operations store is required")
	}
	if adapter == nil {
		return nil, errors.New("Local Markdown adapter is required")
	}
	if strings.TrimSpace(bindingID) == "" {
		return nil, errors.New("Local Markdown binding id is required")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := adapter.ensureRoot(); err != nil {
		return nil, err
	}
	filesystem, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, errors.New("start Local Markdown filesystem watcher")
	}
	closeOnError := true
	defer func() {
		if closeOnError {
			_ = filesystem.Close()
		}
	}()
	directories := newLocalMarkdownWatchSet(filesystem)
	if err := directories.sync(adapter.root); err != nil {
		return nil, err
	}
	initial, err := reconcileLocalMarkdownWatch(ctx, store, bindingID, adapter, "initial")
	if err != nil {
		return nil, err
	}
	if onEvidence != nil {
		onEvidence(initial)
	}

	wctx, cancel := context.WithCancel(ctx)
	watcher := &LocalMarkdownWatcher{cancel: cancel, done: make(chan struct{})}
	closeOnError = false
	go func() {
		defer close(watcher.done)
		defer directories.close()
		var settleTimer *time.Timer
		var settled <-chan time.Time
		var burstDeadline time.Time
		defer func() {
			if settleTimer != nil {
				settleTimer.Stop()
			}
		}()
		for {
			select {
			case <-wctx.Done():
				// Always make one bounded final pass. This closes the race in
				// which the owner stops immediately after a write, before the
				// backend has delivered its notification.
				flushContext, flushCancel := context.WithTimeout(context.Background(), localMarkdownWatchCloseLimit)
				evidence, flushErr := reconcileLocalMarkdownWatch(flushContext, store, bindingID, adapter, "shutdown")
				flushCancel()
				if flushErr != nil {
					evidence.FailureCode = "pull_failed"
				}
				emitLocalMarkdownWatchEvidence(onEvidence, evidence)
				return
			case _, ok := <-filesystem.Errors:
				if !ok {
					return
				}
				emitLocalMarkdownWatchEvidence(onEvidence, LocalMarkdownWatchEvidence{Cause: "filesystem", FailureCode: "watch_failed"})
			case event, ok := <-filesystem.Events:
				if !ok {
					return
				}
				if !localMarkdownWatchEventRelevant(adapter.root, event) {
					continue
				}
				// Editors often implement one save as a temporary write,
				// removal, rename, and create burst. Reconcile only after the
				// burst is quiet; otherwise the transient absence can become a
				// false tombstone followed by a resurrection. An event arriving
				// during reconciliation remains queued for the next pass.
				now := time.Now()
				if settled == nil {
					burstDeadline = now.Add(localMarkdownWatchMaxDelay)
				}
				delay := localMarkdownWatchSettleDelay
				if remaining := time.Until(burstDeadline); remaining < delay {
					delay = remaining
				}
				if delay < 0 {
					delay = 0
				}
				if settleTimer == nil {
					settleTimer = time.NewTimer(delay)
				} else {
					if !settleTimer.Stop() {
						select {
						case <-settleTimer.C:
						default:
						}
					}
					settleTimer.Reset(delay)
				}
				settled = settleTimer.C
			case <-settled:
				settled = nil
				burstDeadline = time.Time{}
				// Register new/replaced directories before scanning artifacts.
				// A later save then either appears in this pull or leaves an
				// event queued for the next one. An unsafe tree still goes
				// through the ordinary typed refusal, without new watches.
				watchErr := directories.sync(adapter.root)
				filesystem = directories.watcher
				if watchErr != nil && !errors.Is(watchErr, errLocalMarkdownWatchUnsafeTree) {
					emitLocalMarkdownWatchEvidence(onEvidence, LocalMarkdownWatchEvidence{Cause: "filesystem", FailureCode: "watch_rearm_failed"})
					continue
				}
				evidence, pullErr := reconcileLocalMarkdownWatch(wctx, store, bindingID, adapter, "filesystem")
				if pullErr != nil {
					evidence.FailureCode = "pull_failed"
					emitLocalMarkdownWatchEvidence(onEvidence, evidence)
					continue
				}
				if watchErr != nil {
					evidence.FailureCode = "watch_rearm_failed"
				}
				emitLocalMarkdownWatchEvidence(onEvidence, evidence)
			}
		}
	}()
	return watcher, nil
}

func emitLocalMarkdownWatchEvidence(callback func(LocalMarkdownWatchEvidence), evidence LocalMarkdownWatchEvidence) {
	if callback != nil {
		callback(evidence)
	}
}

func reconcileLocalMarkdownWatch(ctx context.Context, store *OperationsStore, bindingID string, adapter *LocalMarkdownAdapter, cause string) (LocalMarkdownWatchEvidence, error) {
	evidence := LocalMarkdownWatchEvidence{Cause: cause}
	for {
		added, err := store.RunCollaborationPullPage(ctx, bindingID, localMarkdownWatchPageLimit, adapter)
		evidence.Reconciliations++
		if err != nil {
			return evidence, err
		}
		evidence.Added += len(added)
		if len(added) < localMarkdownWatchPageLimit {
			return evidence, nil
		}
	}
}

// This bounds explicit directory registrations, including empty directories.
// Backends may hold additional descriptors for child files. FileInfo is only
// ephemeral identity evidence; it is neither persisted nor emitted to callers.
type localMarkdownWatchSet struct {
	watcher     *fsnotify.Watcher
	directories map[string]os.FileInfo
	newWatcher  func() (*fsnotify.Watcher, error)
}

func newLocalMarkdownWatchSet(watcher *fsnotify.Watcher) *localMarkdownWatchSet {
	return &localMarkdownWatchSet{watcher: watcher, directories: make(map[string]os.FileInfo), newWatcher: fsnotify.NewWatcher}
}

func (w *localMarkdownWatchSet) close() {
	_ = w.watcher.Close()
}

func (w *localMarkdownWatchSet) replace(root string) error {
	filesystem, err := w.newWatcher()
	if err != nil || filesystem == nil {
		if filesystem != nil {
			_ = filesystem.Close()
		}
		return errors.New("start replacement Local Markdown filesystem watcher")
	}
	candidate := newLocalMarkdownWatchSet(filesystem)
	if err := candidate.sync(root); err != nil {
		candidate.close()
		return err
	}
	retired := w.watcher
	w.watcher, w.directories = candidate.watcher, candidate.directories
	// The new generation is fully armed before adoption. Closing the entire
	// retired backend releases hidden child-file descriptors that automatic
	// directory removal can leave behind on kqueue. Each generation has at
	// most 256 explicit directories; their brief overlap is bounded by 512.
	_ = retired.Close()
	return nil
}

func (w *localMarkdownWatchSet) sync(root string) error {
	// Preflight before adding any new directory. Some backends enumerate its
	// child files internally, so a known symlink must be refused first.
	wanted := make(map[string]os.FileInfo)
	if err := walkLocalMarkdownWatchDirectories(root, func(path string, info os.FileInfo) error {
		wanted[path] = info
		return nil
	}); err != nil {
		return err
	}
	active := make(map[string]bool)
	for _, path := range w.watcher.WatchList() {
		active[path] = true
	}
	for path, prior := range w.directories {
		current, exists := wanted[path]
		if !exists || !os.SameFile(prior, current) || !active[path] {
			// A path-only remove/re-add cannot retire hidden child-file
			// watches after the backend already removed the directory.
			return w.replace(root)
		}
	}

	// Scan again and register each ancestor before enumerating its children.
	// Merely adding the preflight snapshot leaves a gap for a child created
	// between that snapshot and its parent's registration.
	seen := make(map[string]bool)
	err := walkLocalMarkdownWatchDirectories(root, func(path string, info os.FileInfo) error {
		seen[path] = true
		if prior, exists := w.directories[path]; exists {
			if os.SameFile(prior, info) {
				return nil
			}
			return errLocalMarkdownWatchReplace
		}
		if len(w.directories) >= localMarkdownWatchDirectoryLimit {
			return errors.New("Local Markdown managed directory watch limit exceeded")
		}
		current, err := os.Lstat(path)
		if err != nil || !current.IsDir() || current.Mode()&os.ModeSymlink != 0 || !os.SameFile(info, current) {
			return errors.New("Local Markdown managed directory changed during watch registration")
		}
		if err := w.watcher.Add(path); err != nil {
			return errors.New("watch Local Markdown managed directory")
		}
		w.directories[path] = current
		return nil
	})
	if err != nil {
		if errors.Is(err, errLocalMarkdownWatchReplace) {
			return w.replace(root)
		}
		return err
	}
	for path := range w.directories {
		if !seen[path] {
			return w.replace(root)
		}
	}
	return nil
}

func walkLocalMarkdownWatchDirectories(root string, visit func(string, os.FileInfo) error) error {
	info, err := os.Lstat(root)
	if err != nil {
		return errors.New("inspect Local Markdown managed watch root")
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errLocalMarkdownWatchUnsafeTree
	}
	count := 1
	if err := visit(root, info); err != nil {
		return err
	}
	for _, name := range []string{"notes", "comments"} {
		managed := filepath.Join(root, name)
		err := filepath.WalkDir(managed, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				// The retained root watch observes a removed kind directory;
				// ordinary pull recreates it and its Create queues another pass.
				if path == managed && errors.Is(walkErr, fs.ErrNotExist) {
					return nil
				}
				return errors.New("inspect Local Markdown managed watch tree")
			}
			if entry.Type()&os.ModeSymlink != 0 {
				return errLocalMarkdownWatchUnsafeTree
			}
			if !entry.IsDir() {
				if path == managed {
					return errLocalMarkdownWatchUnsafeTree
				}
				return nil
			}
			count++
			if count > localMarkdownWatchDirectoryLimit {
				return errors.New("Local Markdown managed directory watch limit exceeded")
			}
			info, err := entry.Info()
			if err != nil {
				return errors.New("inspect Local Markdown managed watch directory")
			}
			return visit(path, info)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func localMarkdownWatchEventRelevant(root string, event fsnotify.Event) bool {
	relative, err := filepath.Rel(root, event.Name)
	if err != nil || relative == "." || relative == "" || filepath.IsAbs(relative) || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return false
	}
	parts := strings.Split(filepath.Clean(relative), string(filepath.Separator))
	if len(parts) == 1 {
		return parts[0] == "notes" || parts[0] == "comments"
	}
	if parts[0] != "notes" && parts[0] != "comments" {
		return false
	}
	// Removed/renamed directories cannot be classified by inspecting the old
	// path. Topology signals within the managed tree therefore re-arm watches
	// regardless of extension; ordinary writes still require Markdown names.
	if event.Has(fsnotify.Create) || event.Has(fsnotify.Remove) || event.Has(fsnotify.Rename) {
		return true
	}
	return strings.EqualFold(filepath.Ext(parts[len(parts)-1]), ".md")
}
