//go:build darwin || linux

package chatarchivepolicy

import (
	"io"
	"os"
	"syscall"
)

func platformSupported() bool { return true }

func privateOwned(info os.FileInfo, directory bool) bool {
	if info == nil || (directory && !info.IsDir()) || (!directory && !info.Mode().IsRegular()) {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != uint32(os.Geteuid()) || info.Mode()&(os.ModeSymlink|os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
		return false
	}
	if directory {
		return info.Mode().Perm() == 0o700 || info.Mode().Perm() == 0o500
	}
	return info.Mode().Perm() == 0o600
}

type observedReader struct {
	source io.Reader
	hit    func(int)
}

func (r observedReader) Read(buffer []byte) (int, error) {
	n, err := r.source.Read(buffer)
	if r.hit != nil {
		r.hit(n)
	}
	return n, err
}

func (r *Resolver) readPolicy() ([]byte, error) {
	if _, err := inspectParent(r.policyParent, r.policyRoot); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(r.policyParent)
	if err != nil {
		return nil, refused("policy_unavailable")
	}
	defer root.Close()
	parent, err := root.Stat(".")
	if err != nil || !privateOwned(parent, true) || !os.SameFile(parent, r.policyRoot) {
		return nil, refused("policy_unavailable")
	}
	before, err := root.Lstat(policyFile)
	if err != nil || !privateOwned(before, false) || before.Size() > policyBytes {
		return nil, refused("policy_unavailable")
	}
	file, err := root.OpenFile(policyFile, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, refused("policy_unavailable")
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !privateOwned(opened, false) || !sameFileState(before, opened) {
		return nil, refused("policy_unavailable")
	}
	raw, err := readPolicyPayload(file, r.observedRead)
	if err != nil || int64(len(raw)) != opened.Size() {
		return nil, refused("policy_unavailable")
	}
	finalFD, fdErr := file.Stat()
	after, afterErr := root.Lstat(policyFile)
	if fdErr != nil || afterErr != nil || !privateOwned(finalFD, false) || !privateOwned(after, false) ||
		!sameFileState(before, finalFD) || !sameFileState(before, after) {
		return nil, refused("policy_unavailable")
	}
	if _, err := inspectParent(r.policyParent, r.policyRoot); err != nil {
		return nil, err
	}
	return raw, nil
}

func sameFileState(a, b os.FileInfo) bool {
	return os.SameFile(a, b) && a.Size() == b.Size() && a.Mode() == b.Mode() && a.ModTime().Equal(b.ModTime())
}

func readPolicyPayload(source io.Reader, hit func(int)) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(observedReader{source, hit}, policyBytes+1))
	if err != nil || len(raw) > policyBytes {
		return nil, refused("policy_unavailable")
	}
	return raw, nil
}
