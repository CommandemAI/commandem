//go:build darwin || linux

package cliupdate

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestMaintenanceFixtureModeOpposition(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(root)
	if err != nil {
		t.Fatal(err)
	}
	physical, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("initial testing.TempDir leaf permissions: %04o; physical path equality: %t", info.Mode().Perm(), physical == root)
	if err := os.Chmod(root, 0755); err != nil {
		t.Fatal(err)
	}
	if lease, err := AcquireLaunch(root, "grok"); !errors.Is(err, ErrMaintenanceUnknown) || lease != nil {
		t.Fatal("0755 root admitted")
	}
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	lease, err := AcquireLaunch(root, "grok")
	if err != nil {
		t.Fatal(err)
	}
	closeMaintenance(t, lease)
}

func TestMaintenanceUnsafeRootAndFileOpposites(t *testing.T) {
	for _, kind := range []string{"symlink", "fifo", "directory", "hardlink", "wrong_mode", "nonempty"} {
		t.Run(kind, func(t *testing.T) {
			root := maintenanceTestRoot(t)
			path := filepath.Join(root, "agent-grok.lock")
			switch kind {
			case "symlink":
				target := filepath.Join(root, "target")
				if err := os.WriteFile(target, nil, 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, path); err != nil {
					t.Fatal(err)
				}
			case "fifo":
				if err := syscall.Mkfifo(path, 0600); err != nil {
					t.Fatal(err)
				}
			case "directory":
				if err := os.Mkdir(path, 0700); err != nil {
					t.Fatal(err)
				}
			case "hardlink":
				target := filepath.Join(root, "target")
				if err := os.WriteFile(target, nil, 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Link(target, path); err != nil {
					t.Fatal(err)
				}
			case "wrong_mode":
				if err := os.WriteFile(path, nil, 0644); err != nil {
					t.Fatal(err)
				}
			case "nonempty":
				if err := os.WriteFile(path, []byte("unsafe"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			before, err := os.Lstat(path)
			if err != nil {
				t.Fatal(err)
			}
			if lease, err := AcquireLaunch(root, "grok"); !errors.Is(err, ErrMaintenanceUnknown) || lease != nil {
				t.Fatal("unsafe file admitted")
			}
			after, err := os.Lstat(path)
			if err != nil || !os.SameFile(before, after) || after.Mode() != before.Mode() || after.Size() != before.Size() {
				t.Fatal("unsafe lock entry repaired, replaced or removed")
			}
		})
	}
	root := maintenanceTestRoot(t)
	link := filepath.Join(root, "linked-root")
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	if lease, err := AcquireLaunch(link, "grok"); !errors.Is(err, ErrMaintenanceUnknown) || lease != nil {
		t.Fatal("symlink root admitted")
	}
	unsafe := filepath.Join(root, "wide-root")
	if err := os.Mkdir(unsafe, 0755); err != nil {
		t.Fatal(err)
	}
	if lease, err := AcquireLaunch(unsafe, "grok"); !errors.Is(err, ErrMaintenanceUnknown) || lease != nil {
		t.Fatal("nonprivate root admitted")
	}
	for _, bad := range []string{"relative", filepath.Join(root, "absent"), root + "/.."} {
		if lease, err := AcquireLaunch(bad, "grok"); !errors.Is(err, ErrMaintenanceUnknown) || lease != nil {
			t.Fatal("invalid root admitted")
		}
	}
}

type maintenanceUIDInfo struct {
	os.FileInfo
	identity *syscall.Stat_t
}

func (info maintenanceUIDInfo) Sys() any { return info.identity }

func TestMaintenanceUIDAndFlockErrorsFailClosed(t *testing.T) {
	root := maintenanceTestRoot(t)
	lease, err := AcquireLaunch(root, "grok")
	if err != nil {
		t.Fatal(err)
	}
	closeMaintenance(t, lease)
	for _, path := range []string{root, filepath.Join(root, "agent-grok.lock")} {
		info, err := os.Lstat(path)
		if err != nil {
			t.Fatal(err)
		}
		identity := *info.Sys().(*syscall.Stat_t)
		identity.Uid++
		wrong := maintenanceUIDInfo{info, &identity}
		if info.IsDir() {
			if maintenanceDirectorySafe(wrong) {
				t.Fatal("wrong UID root admitted")
			}
		} else if maintenanceFileSafe(wrong) {
			t.Fatal("wrong UID file admitted")
		}
	}
	if got := maintenanceFlockError(syscall.EWOULDBLOCK); !errors.Is(got, ErrMaintenanceBusy) {
		t.Fatal("contention not busy")
	}
	if got := maintenanceFlockError(syscall.Flock(-1, syscall.LOCK_EX|syscall.LOCK_NB)); !errors.Is(got, ErrMaintenanceUnknown) || errors.Is(got, ErrMaintenanceBusy) {
		t.Fatal("actual invalid descriptor error became busy/healthy")
	}
}

func TestMaintenanceReplacementAndCloseErrorAreUnknown(t *testing.T) {
	root := maintenanceTestRoot(t)
	lease, err := AcquireLaunch(root, "grok")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "agent-grok.lock")
	if err := os.Rename(path, path+".retained"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	replacement, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := lease.check(); !errors.Is(err, ErrMaintenanceUnknown) {
		t.Fatal("named inode replacement was accepted")
	}
	closeMaintenance(t, lease)
	after, err := os.Lstat(path)
	if err != nil || !os.SameFile(replacement, after) {
		t.Fatal("release altered replacement inode")
	}
	lease, err = AcquireLaunch(root, "grok")
	if err != nil {
		t.Fatal(err)
	}
	if err := lease.handle.files[0].file.Close(); err != nil {
		t.Fatal(err)
	}
	if err := lease.Close(); !errors.Is(err, ErrMaintenanceUnknown) {
		t.Fatal("unlock/close error became healthy")
	}
	if err := lease.Close(); err != nil {
		t.Fatal("repeated Close retried old descriptor")
	}
}
