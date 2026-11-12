//go:build darwin || linux

package privacyrecovery

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func recoveryStoreFixture(t *testing.T) Store {
	t.Helper()
	root := t.TempDir()
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	return Store{Root: root}
}
func recoveryStoreEpisode(index int) Episode {
	return Episode{Descriptor: Descriptor{SchemaVersion: SchemaVersion, ID: fmt.Sprintf("pvr-%024x", index+1), Project: "Example", CreatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Kind: Blocked, Scope: Turn, Retention: Standard}, Publication: Saved, ReviewState: Unreviewed}
}
func recoveryStoreSeed(t *testing.T, s Store, records []Episode) string {
	t.Helper()
	dir := filepath.Join(s.Root, StoreDirectory)
	if err := os.Mkdir(dir, 0o700); err != nil && !os.IsExist(err) {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, StoreLockFilename), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	body, err := encodeStore(records)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, StoreFilename)
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
func requireStoreBytes(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("canonical bytes changed: read error %v", err)
	}
}

func TestStoreRestartPublishReview(t *testing.T) {
	s := recoveryStoreFixture(t)
	ctx := context.Background()
	episode := recoveryStoreEpisode(1)
	saved, err := s.Publish(ctx, episode)
	if err != nil || saved.Publication != Saved {
		t.Fatalf("publish: %+v %v", saved, err)
	}
	restarted := Store{Root: s.Root}
	records, err := restarted.List(ctx)
	if err != nil || len(records) != 1 || !SameDescriptor(records[0].Descriptor, episode.Descriptor) {
		t.Fatalf("restart list: %+v %v", records, err)
	}
	now := episode.Descriptor.CreatedAt.Add(time.Hour)
	reviewed, err := restarted.Review(ctx, episode.Descriptor.ID, now)
	if err != nil || reviewed.ReviewState != Reviewed || !reviewed.ReviewedAt.Equal(now) {
		t.Fatalf("review: %+v %v", reviewed, err)
	}
	records, err = (Store{Root: s.Root}).List(ctx)
	if err != nil || len(records) != 1 || records[0].ReviewState != Reviewed {
		t.Fatalf("review restart: %+v %v", records, err)
	}
	repeated, err := s.Publish(ctx, episode)
	if err != nil || repeated.ReviewState != Reviewed {
		t.Fatalf("repeat publication reset Reviewed: %+v %v", repeated, err)
	}
	dir := filepath.Join(s.Root, StoreDirectory)
	names, err := os.ReadDir(dir)
	if err != nil || len(names) != 2 {
		t.Fatalf("unexpected retained temp: %v %v", names, err)
	}
	for _, name := range names {
		info, err := name.Info()
		if err != nil || !storePrivateRegular(info) {
			t.Fatalf("unsafe output: %v %v", name, err)
		}
	}
}

func TestStoreListCreatesNothing(t *testing.T) {
	s := recoveryStoreFixture(t)
	records, err := s.List(context.Background())
	if err != nil || len(records) != 0 {
		t.Fatalf("empty: %v %v", records, err)
	}
	names, err := os.ReadDir(s.Root)
	if err != nil || len(names) != 0 {
		t.Fatalf("read created state: %v %v", names, err)
	}
	if err := os.Mkdir(filepath.Join(s.Root, StoreDirectory), 0o700); err != nil {
		t.Fatal(err)
	}
	records, err = s.List(context.Background())
	if err != nil || len(records) != 0 {
		t.Fatalf("empty child: %v %v", records, err)
	}
	names, err = os.ReadDir(filepath.Join(s.Root, StoreDirectory))
	if err != nil || len(names) != 0 {
		t.Fatalf("read created lock: %v %v", names, err)
	}
	missing := Store{Root: filepath.Join(s.Root, "missing")}
	if rows, err := missing.List(context.Background()); err != nil || len(rows) != 0 {
		t.Fatalf("missing parent read: %v %v", rows, err)
	}
	if _, err := os.Lstat(missing.Root); !os.IsNotExist(err) {
		t.Fatalf("missing parent created: %v", err)
	}
}

func TestStoreHeldLockRefusesWithoutWaiting(t *testing.T) {
	s := recoveryStoreFixture(t)
	path := recoveryStoreSeed(t, s, []Episode{recoveryStoreEpisode(1)})
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lock, err := os.OpenFile(filepath.Join(filepath.Dir(path), StoreLockFilename), os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	defer unix.Flock(int(lock.Fd()), unix.LOCK_UN)
	for _, operation := range []func() error{
		func() error { _, err := s.List(context.Background()); return err },
		func() error { _, err := s.Publish(context.Background(), recoveryStoreEpisode(2)); return err },
		func() error {
			_, err := s.Review(context.Background(), recoveryStoreEpisode(1).Descriptor.ID, time.Now().UTC())
			return err
		},
	} {
		started := time.Now()
		if err := operation(); !errors.Is(err, ErrStoreBusy) {
			t.Fatalf("held lock: %v", err)
		}
		if time.Since(started) >= StoreBudget {
			t.Fatal("held lock waited for inner budget")
		}
	}
	requireStoreBytes(t, path, before)
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_UN); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Publish(context.Background(), recoveryStoreEpisode(2)); err != nil {
		t.Fatalf("released lock remained blocked: %v", err)
	}
}

func TestStoreUnsafeSourcesArePreserved(t *testing.T) {
	for _, leaf := range []string{StoreFilename, StoreLockFilename} {
		for _, kind := range []string{"fifo", "symlink", "hardlink", "directory", "mode"} {
			t.Run(leaf+"/"+kind, func(t *testing.T) {
				s := recoveryStoreFixture(t)
				path := recoveryStoreSeed(t, s, []Episode{recoveryStoreEpisode(1)})
				target := filepath.Join(filepath.Dir(path), leaf)
				if err := os.Remove(target); err != nil {
					t.Fatal(err)
				}
				marker := filepath.Join(s.Root, "marker")
				markerBody := []byte("preserve me")
				if err := os.WriteFile(marker, markerBody, 0o600); err != nil {
					t.Fatal(err)
				}
				var err error
				switch kind {
				case "fifo":
					err = unix.Mkfifo(target, 0o600)
				case "symlink":
					err = os.Symlink(marker, target)
				case "hardlink":
					err = os.Link(marker, target)
				case "directory":
					err = os.Mkdir(target, 0o700)
				case "mode":
					err = os.WriteFile(target, []byte("unsafe"), 0o644)
				}
				if err != nil {
					t.Fatal(err)
				}
				before, err := os.Lstat(target)
				if err != nil {
					t.Fatal(err)
				}
				started := time.Now()
				if _, err := s.List(context.Background()); !errors.Is(err, ErrStoreUnsafe) {
					t.Fatalf("list accepted %s: %v", kind, err)
				}
				if _, err := s.Publish(context.Background(), recoveryStoreEpisode(2)); !errors.Is(err, ErrStoreUnsafe) {
					t.Fatalf("publish accepted %s: %v", kind, err)
				}
				if time.Since(started) >= StoreBudget {
					t.Fatal("special file blocked")
				}
				after, err := os.Lstat(target)
				if err != nil || !os.SameFile(before, after) || before.Mode() != after.Mode() {
					t.Fatalf("unexpected inode modified: %v", err)
				}
				requireStoreBytes(t, marker, markerBody)
			})
		}
	}
}

func TestStoreUnsafeDirectoriesRefused(t *testing.T) {
	for _, kind := range []string{"parent-mode", "parent-symlink", "child-mode", "child-symlink"} {
		t.Run(kind, func(t *testing.T) {
			s := recoveryStoreFixture(t)
			actualRoot := s.Root
			switch kind {
			case "parent-mode":
				if err := os.Chmod(s.Root, 0o777); err != nil {
					t.Fatal(err)
				}
			case "parent-symlink":
				s.Root = filepath.Join(s.Root, "alias")
				if err := os.Symlink(actualRoot, s.Root); err != nil {
					t.Fatal(err)
				}
			case "child-mode":
				if err := os.Mkdir(filepath.Join(s.Root, StoreDirectory), 0o755); err != nil {
					t.Fatal(err)
				}
			case "child-symlink":
				other := t.TempDir()
				if err := os.Symlink(other, filepath.Join(s.Root, StoreDirectory)); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := s.List(context.Background()); !errors.Is(err, ErrStoreUnsafe) {
				t.Fatalf("list: %v", err)
			}
			if _, err := s.Publish(context.Background(), recoveryStoreEpisode(1)); !errors.Is(err, ErrStoreUnsafe) {
				t.Fatalf("publish: %v", err)
			}
		})
	}
}

func TestStoreCorruptNewerAndOversizePreserved(t *testing.T) {
	episode := recoveryStoreEpisode(1)
	valid, err := encodeStore([]Episode{episode})
	if err != nil {
		t.Fatal(err)
	}
	fixtures := map[string][]byte{
		"corrupt":       []byte("{"),
		"newer":         bytes.Replace(valid, []byte(`"schema_version":1`), []byte(`"schema_version":2`), 1),
		"duplicate-key": bytes.Replace(valid, []byte(`"audit_failed":false`), []byte(`"audit_failed":false,"audit_failed":true`), 1),
		"unknown":       bytes.Replace(valid, []byte(`"scope":"turn"`), []byte(`"scope":"turn","prompt":"must reject"`), 1),
		"trailing":      append(append([]byte{}, valid...), []byte(` {}`)...),
		"oversize":      bytes.Repeat([]byte(" "), MaxStoreBytes+1),
	}
	for name, body := range fixtures {
		t.Run(name, func(t *testing.T) {
			s := recoveryStoreFixture(t)
			path := recoveryStoreSeed(t, s, nil)
			if err := os.WriteFile(path, body, 0o600); err != nil {
				t.Fatal(err)
			}
			want := error(ErrStoreCorrupt)
			if name == "newer" {
				want = ErrStoreUnsupported
			}
			records, err := s.List(context.Background())
			if !errors.Is(err, want) || records != nil {
				t.Fatalf("corrupt read became complete: %v %v", records, err)
			}
			if _, err := s.Publish(context.Background(), episode); !errors.Is(err, want) {
				t.Fatalf("publish: %v", err)
			}
			if _, err := s.Review(context.Background(), episode.Descriptor.ID, time.Now().UTC()); !errors.Is(err, want) {
				t.Fatalf("review: %v", err)
			}
			requireStoreBytes(t, path, body)
		})
	}
}

func TestStoreIdentityConflictAndPrivateRejection(t *testing.T) {
	s := recoveryStoreFixture(t)
	episode := recoveryStoreEpisode(1)
	path := recoveryStoreSeed(t, s, []Episode{episode})
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	conflict := episode
	conflict.Descriptor.Scope = Steer
	if _, err := s.Publish(context.Background(), conflict); !errors.Is(err, ErrStoreConflict) {
		t.Fatalf("collision: %v", err)
	}
	for _, change := range []func(*Episode){
		func(e *Episode) { e.Descriptor.Retention = Ephemeral; e.Publication = InMemory },
		func(e *Episode) { e.Publication = Unavailable; e.Reason = Busy },
		func(e *Episode) { e.Publication = PersistenceUnknown; e.Reason = Deadline },
		func(e *Episode) { e.Descriptor.Retention = Retention("unknown") },
	} {
		candidate := recoveryStoreEpisode(2)
		change(&candidate)
		if _, err := s.Publish(context.Background(), candidate); !errors.Is(err, ErrStoreConflict) {
			t.Fatalf("nonpersistent candidate accepted: %v", err)
		}
	}
	requireStoreBytes(t, path, before)
}

func TestStoreCapacityRetainsUnresolvedReclaimsOldestReviewed(t *testing.T) {
	s := recoveryStoreFixture(t)
	records := make([]Episode, MaxStoreRecords)
	for i := range records {
		records[i] = recoveryStoreEpisode(i)
	}
	path := recoveryStoreSeed(t, s, records)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	candidate := recoveryStoreEpisode(MaxStoreRecords + 1)
	if _, err := s.Publish(context.Background(), candidate); !errors.Is(err, ErrStoreCapacity) {
		t.Fatalf("full unresolved: %v", err)
	}
	requireStoreBytes(t, path, before)
	older := records[17].Descriptor.ID
	newer := records[3].Descriptor.ID
	if _, err := s.Review(context.Background(), older, records[17].Descriptor.CreatedAt.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Review(context.Background(), newer, records[3].Descriptor.CreatedAt.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Publish(context.Background(), candidate); err != nil {
		t.Fatal(err)
	}
	got, err := s.List(context.Background())
	if err != nil || len(got) != MaxStoreRecords {
		t.Fatalf("capacity list: %d %v", len(got), err)
	}
	foundNewer, foundCandidate := false, false
	for _, record := range got {
		if record.Descriptor.ID == older {
			t.Fatal("oldest Reviewed not reclaimed")
		}
		if record.Descriptor.ID == newer {
			foundNewer = true
		}
		if record.Descriptor.ID == candidate.Descriptor.ID {
			foundCandidate = true
		}
	}
	if !foundNewer || !foundCandidate {
		t.Fatal("wrong capacity survivor set")
	}
}

func TestStoreDeadlineReviewAndReadHealth(t *testing.T) {
	s := recoveryStoreFixture(t)
	episode := recoveryStoreEpisode(1)
	path := recoveryStoreSeed(t, s, []Episode{episode})
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if records, err := s.List(ctx); !errors.Is(err, ErrStoreDeadline) || records != nil {
		t.Fatalf("deadline became complete empty: %v %v", records, err)
	}
	if _, err := s.Publish(ctx, recoveryStoreEpisode(2)); !errors.Is(err, ErrStoreDeadline) {
		t.Fatalf("publish deadline: %v", err)
	}
	if _, err := s.Review(ctx, episode.Descriptor.ID, time.Now().UTC()); !errors.Is(err, ErrStoreDeadline) {
		t.Fatalf("review deadline: %v", err)
	}
	if _, err := s.List(nil); !errors.Is(err, ErrStoreDeadline) {
		t.Fatalf("nil context accepted: %v", err)
	}
	if _, err := s.Review(context.Background(), episode.Descriptor.ID, episode.Descriptor.CreatedAt.Add(-time.Second)); !errors.Is(err, ErrStoreConflict) {
		t.Fatalf("review before occurrence: %v", err)
	}
	requireStoreBytes(t, path, before)
	records, err := s.List(context.Background())
	if err != nil || len(records) != 1 || records[0].ReviewState != Unreviewed {
		t.Fatalf("failed Reviewed erased row: %v %v", records, err)
	}
}

func TestStoreMissingLockIsUnavailableWithRetainedLeaf(t *testing.T) {
	s := recoveryStoreFixture(t)
	path := recoveryStoreSeed(t, s, []Episode{recoveryStoreEpisode(1)})
	if err := os.Remove(filepath.Join(filepath.Dir(path), StoreLockFilename)); err != nil {
		t.Fatal(err)
	}
	if records, err := s.List(context.Background()); !errors.Is(err, ErrStoreUnsafe) || records != nil {
		t.Fatalf("missing lock hid leaf: %v %v", records, err)
	}
	if _, err := os.Lstat(filepath.Join(filepath.Dir(path), StoreLockFilename)); !os.IsNotExist(err) {
		t.Fatalf("list repaired lock: %v", err)
	}
}

func TestStoreErrorsContainNoRawPath(t *testing.T) {
	s := Store{Root: filepath.Join(recoveryStoreFixture(t).Root, "private-project-label")}
	if err := os.Mkdir(s.Root, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(s.Root, 0o777); err != nil {
		t.Fatal(err)
	}
	_, err := s.List(context.Background())
	if err == nil || strings.Contains(err.Error(), "private-project-label") {
		t.Fatalf("unsafe error: %v", err)
	}
	var typed *StoreError
	if !errors.As(err, &typed) || typed.Reason != UnsafeSource || typed.PersistenceUnknown {
		t.Fatalf("missing typed reason: %v", err)
	}
}

// This finite context observes the actual canonical rename, rather than a call
// count or a fake successful write. It expires exactly when the new bytes become
// visible, exercising the ambiguous commit boundary without a stalled syscall.
type afterRenameContext struct {
	context.Context
	path   string
	before []byte
}

func (c afterRenameContext) Err() error {
	body, err := os.ReadFile(c.path)
	if err == nil && !bytes.Equal(body, c.before) {
		return context.DeadlineExceeded
	}
	return nil
}

func TestStoreAfterRenameDeadlineIsUnknown(t *testing.T) {
	s := recoveryStoreFixture(t)
	initial := recoveryStoreEpisode(1)
	path := recoveryStoreSeed(t, s, []Episode{initial})
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	session, err := s.open(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	defer session.close()
	records, prior, err := session.read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer prior.Close()
	candidate := recoveryStoreEpisode(2)
	records = append(records, candidate)
	body, err := encodeStore(records)
	if err != nil {
		t.Fatal(err)
	}
	err = session.write(afterRenameContext{Context: context.Background(), path: path, before: before}, body, prior)
	var typed *StoreError
	if !errors.As(err, &typed) || typed.Reason != Deadline || !typed.PersistenceUnknown {
		t.Fatalf("committed timeout claimed unsaved: %v", err)
	}
	actual, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := decodeStore(actual)
	if err != nil || len(got) != 2 || !SameDescriptor(got[1].Descriptor, candidate.Descriptor) {
		t.Fatalf("rename control not delivered: %v %v", got, err)
	}
}

func TestStorePrecommitRefusalPreservesCanonicalBytesAndForeignTemp(t *testing.T) {
	s := recoveryStoreFixture(t)
	path := recoveryStoreSeed(t, s, []Episode{recoveryStoreEpisode(1)})
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	session, err := s.open(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	defer session.close()
	foreignName := ".tmp-foreign-owned"
	foreignPath := filepath.Join(filepath.Dir(path), foreignName)
	foreign := []byte("keep foreign temp")
	if err := os.WriteFile(foreignPath, foreign, 0o600); err != nil {
		t.Fatal(err)
	}
	// An admitted file from a different inode cannot authorize replacing the
	// canonical leaf, even while the operation owns the legitimate store lock.
	otherPath := filepath.Join(s.Root, "different-inode")
	if err := os.WriteFile(otherPath, before, 0o600); err != nil {
		t.Fatal(err)
	}
	prior, err := os.Open(otherPath)
	if err != nil {
		t.Fatal(err)
	}
	defer prior.Close()
	body, err := encodeStore([]Episode{recoveryStoreEpisode(2)})
	if err != nil {
		t.Fatal(err)
	}
	if err := session.write(context.Background(), body, prior); !errors.Is(err, ErrStoreUnsafe) {
		t.Fatalf("precommit inode mismatch accepted: %v", err)
	}
	requireStoreBytes(t, path, before)
	requireStoreBytes(t, foreignPath, foreign)
	names, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if strings.HasPrefix(name.Name(), ".tmp-") && name.Name() != foreignName {
			t.Fatal("own failed temp was not removed")
		}
	}
}

func TestStoreSupportRootPermissions(t *testing.T) {
	ctx := context.Background()
	t.Run("ordinary-0755-root", func(t *testing.T) {
		s := recoveryStoreFixture(t)
		if err := os.Chmod(s.Root, 0o755); err != nil {
			t.Fatal(err)
		}
		rows, err := s.List(ctx)
		if err != nil || len(rows) != 0 {
			t.Fatalf("ordinary root empty read: %v, %v", rows, err)
		}
		if _, err := s.Publish(ctx, recoveryStoreEpisode(1)); err != nil {
			t.Fatalf("ordinary root publish: %v", err)
		}
		rows, err = s.List(ctx)
		if err != nil || len(rows) != 1 {
			t.Fatalf("published notice read: %v, %v", rows, err)
		}
		info, err := os.Stat(filepath.Join(s.Root, StoreDirectory))
		if err != nil || info.Mode().Perm() != 0o700 {
			t.Fatalf("store must remain private: %v", err)
		}
	})
	t.Run("missing-root", func(t *testing.T) {
		s := Store{Root: filepath.Join(t.TempDir(), "missing")}
		rows, err := s.List(ctx)
		if err != nil || len(rows) != 0 {
			t.Fatalf("missing root empty read: %v, %v", rows, err)
		}
		if _, err := os.Lstat(s.Root); !os.IsNotExist(err) {
			t.Fatal("read created support root")
		}
		if _, err := s.Publish(ctx, recoveryStoreEpisode(1)); !errors.Is(err, ErrStoreUnsafe) {
			t.Fatalf("missing root write: %v", err)
		}
		if _, err := os.Lstat(s.Root); !os.IsNotExist(err) {
			t.Fatal("write created support root")
		}
	})
	for _, mode := range []os.FileMode{0o775, 0o777} {
		t.Run(fmt.Sprintf("unsafe-root-%o", mode), func(t *testing.T) {
			s := recoveryStoreFixture(t)
			if err := os.Chmod(s.Root, mode); err != nil {
				t.Fatal(err)
			}
			if _, err := s.List(ctx); !errors.Is(err, ErrStoreUnsafe) {
				t.Fatalf("unsafe root read: %v", err)
			}
			if _, err := s.Publish(ctx, recoveryStoreEpisode(1)); !errors.Is(err, ErrStoreUnsafe) {
				t.Fatalf("unsafe root write: %v", err)
			}
		})
	}
	t.Run("public-store-subdirectory", func(t *testing.T) {
		s := recoveryStoreFixture(t)
		if err := os.Mkdir(filepath.Join(s.Root, StoreDirectory), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := s.List(ctx); !errors.Is(err, ErrStoreUnsafe) {
			t.Fatalf("public store read: %v", err)
		}
		if _, err := s.Publish(ctx, recoveryStoreEpisode(1)); !errors.Is(err, ErrStoreUnsafe) {
			t.Fatalf("public store write: %v", err)
		}
	})
}
