package collabsync

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

const localMarkdownWatchPageLimit = 100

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
// both managed kind directories before performing an initial typed pull. The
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
	if err := addLocalMarkdownWatches(filesystem, adapter.root); err != nil {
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
		defer filesystem.Close()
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
				evidence, pullErr := reconcileLocalMarkdownWatch(wctx, store, bindingID, adapter, "filesystem")
				if pullErr != nil {
					evidence.FailureCode = "pull_failed"
					emitLocalMarkdownWatchEvidence(onEvidence, evidence)
					continue
				}
				if err := addLocalMarkdownWatches(filesystem, adapter.root); err != nil {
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

func addLocalMarkdownWatches(watcher *fsnotify.Watcher, root string) error {
	for _, path := range []string{root, filepath.Join(root, "notes"), filepath.Join(root, "comments")} {
		if err := watcher.Add(path); err != nil {
			// Adding an existing watch is harmless on supported fsnotify
			// backends. Other failures remain fail-closed and content-free.
			if strings.Contains(strings.ToLower(err.Error()), "already") {
				continue
			}
			return errors.New("watch Local Markdown managed directory")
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
	return strings.EqualFold(filepath.Ext(parts[len(parts)-1]), ".md")
}
