//go:build darwin || linux

package platformimport

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

type archiveSetupParent struct {
	root      *os.Root
	path      string
	ancestors map[string]selectedStamp
}

func archiveSetupParentInfo(info os.FileInfo) error {
	if info == nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return storageError("type")
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != uint32(os.Getuid()) {
		return storageError("ownership")
	}
	if info.Mode()&^(os.ModeDir|os.ModePerm) != 0 || info.Mode().Perm()&0o022 != 0 {
		return storageError("mode")
	}
	return nil
}

func archiveSetupGit(ancestors map[string]selectedStamp) error {
	for _, name := range selectedNames(ancestors) {
		if _, err := os.Lstat(filepath.Join(name, ".git")); err == nil {
			return storageError("git")
		} else if !errors.Is(err, os.ErrNotExist) {
			return storageError("root")
		}
	}
	return nil
}

func openArchiveSetupParent(name string) (*archiveSetupParent, error) {
	ancestors, err := selectedAncestors(name)
	if err != nil {
		return nil, storageError("root")
	}
	if err := archiveSetupGit(ancestors); err != nil {
		return nil, err
	}
	info, err := os.Lstat(name)
	if err != nil {
		return nil, storageError("root")
	}
	if err := archiveSetupParentInfo(info); err != nil {
		return nil, err
	}
	stamp, ok := selectedInfo(info, true)
	if !ok || stamp != ancestors[name] {
		return nil, storageError("identity")
	}
	root, err := os.OpenRoot(name)
	if err != nil {
		return nil, storageError("root")
	}
	parent := &archiveSetupParent{root: root, path: name, ancestors: ancestors}
	if err := parent.check(); err != nil {
		_ = root.Close()
		return nil, err
	}
	return parent, nil
}

func (parent *archiveSetupParent) check() error {
	current, err := selectedAncestors(parent.path)
	if err != nil || len(current) != len(parent.ancestors) {
		return storageError("identity")
	}
	for name, expected := range parent.ancestors {
		if current[name] != expected {
			return storageError("identity")
		}
	}
	if err := archiveSetupGit(current); err != nil {
		return err
	}
	for _, stat := range []func() (os.FileInfo, error){
		func() (os.FileInfo, error) { return os.Lstat(parent.path) },
		func() (os.FileInfo, error) { return parent.root.Stat(".") },
	} {
		info, err := stat()
		if err != nil {
			return storageError("identity")
		}
		if err := archiveSetupParentInfo(info); err != nil {
			return err
		}
		stamp, ok := selectedInfo(info, true)
		if !ok || stamp != parent.ancestors[parent.path] {
			return storageError("identity")
		}
	}
	return nil
}

func (parent *archiveSetupParent) child(leaf string, expected archiveIdentity) (archiveIdentity, error) {
	info, err := parent.root.Lstat(leaf)
	if err != nil {
		return archiveIdentity{}, storageError("root")
	}
	if err := archivePrivateInfo(info, true, 0); err != nil {
		return archiveIdentity{}, err
	}
	identity, ok := archiveStatIdentity(info)
	if !ok || expected != (archiveIdentity{}) && identity != expected {
		return archiveIdentity{}, storageError("identity")
	}
	return identity, nil
}

func setupArchiveRootOnPlatform(ctx context.Context, rootPath string, hooks archiveSetupHooks) (ArchiveSetupReceipt, error) {
	receipt := ArchiveSetupReceipt{Outcome: "not_created"}
	if hooks.beforeIO != nil {
		hooks.beforeIO()
	}
	if _, err := os.Lstat(rootPath); err == nil {
		store, err := NewArchiveStore(rootPath)
		if err != nil {
			return receipt, err
		}
		if ctx.Err() != nil {
			return receipt, storageError("cancelled")
		}
		receipt.Outcome = "already_ready"
		return archiveSetupReady(receipt, store.identity), nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return receipt, storageError("root")
	}
	parent, err := openArchiveSetupParent(filepath.Dir(rootPath))
	if err != nil {
		return receipt, err
	}
	defer parent.root.Close()
	leaf := filepath.Base(rootPath)
	if err := hooks.fault("before_create"); err != nil {
		return receipt, err
	}
	// R3 omission target: removing this immediate check must make the delivered
	// parent-retarget control fail its actual no-directory-effects assertion.
	if err := parent.check(); err != nil {
		return receipt, err
	}
	if ctx.Err() != nil {
		return receipt, storageError("cancelled")
	}
	if _, err := parent.root.Lstat(leaf); err == nil {
		return receipt, storageError("collision")
	} else if !errors.Is(err, os.ErrNotExist) {
		return receipt, storageError("root")
	}
	if err := parent.root.Mkdir(leaf, 0o700); err != nil {
		if errors.Is(err, os.ErrExist) {
			return receipt, storageError("collision")
		}
		return receipt, storageError("create")
	}
	// Mkdir succeeded even if a later mode, identity, sync or readiness check
	// fails. Never delete or chmod the retained directory to hide that effect.
	receipt.Outcome, receipt.Created = "created_not_ready", true
	identity, err := parent.child(leaf, archiveIdentity{})
	if err != nil {
		return receipt, err
	}
	if err := hooks.fault("after_create"); err != nil {
		return receipt, err
	}
	if ctx.Err() != nil {
		return receipt, storageError("cancelled")
	}
	if err := parent.check(); err != nil {
		return receipt, err
	}
	if _, err := parent.child(leaf, identity); err != nil {
		return receipt, err
	}
	if err := hooks.fault("before_sync"); err != nil {
		return receipt, err
	}
	if err := parent.check(); err != nil {
		return receipt, err
	}
	if _, err := parent.child(leaf, identity); err != nil {
		return receipt, err
	}
	if err := archiveSyncDirectory(parent.root); err != nil {
		return receipt, err
	}
	if ctx.Err() != nil {
		return receipt, storageError("cancelled")
	}
	if err := parent.check(); err != nil {
		return receipt, err
	}
	if _, err := parent.child(leaf, identity); err != nil {
		return receipt, err
	}
	store, err := NewArchiveStore(rootPath)
	if err != nil {
		return receipt, err
	}
	if store.identity != identity {
		return receipt, storageError("identity")
	}
	if err := parent.check(); err != nil {
		return receipt, err
	}
	if ctx.Err() != nil {
		return receipt, storageError("cancelled")
	}
	receipt.Outcome = "created"
	return archiveSetupReady(receipt, identity), nil
}
