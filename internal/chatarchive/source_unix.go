//go:build darwin || linux

package chatarchive

import (
	"os"
	"path/filepath"
	"reflect"
	"syscall"

	claudesrc "github.com/CommandemAI/commandem/internal/sources/claude"
)

const platformSupported = true

func identity(info os.FileInfo) (fileIdentity, error) {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fileIdentity{}, fail("unsupported_identity")
	}
	result := fileIdentity{Device: uint64(stat.Dev), Inode: uint64(stat.Ino)}
	// Darwin has birth identity; Linux stat need not. Do not fabricate it there.
	v := reflect.ValueOf(stat).Elem().FieldByName("Birthtimespec")
	if v.IsValid() {
		result.BirthSeconds = v.FieldByName("Sec").Int()
		result.BirthNanos = v.FieldByName("Nsec").Int()
	}
	return result, nil
}
func currentUID() uint32 { return uint32(os.Geteuid()) }
func owned(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && st.Uid == currentUID()
}
func noFollowFlags() int { return syscall.O_NONBLOCK | syscall.O_NOFOLLOW }

func openSource(scope Scope) (*sourceFile, error) {
	return openSourceAfterInspection(scope, nil)
}

// The private seam lets a synthetic owned-child control replace the inspected
// regular leaf before this SAME protected open. Production never supplies it.
func openSourceAfterInspection(scope Scope, beforeOpen func()) (*sourceFile, error) {
	root, err := os.OpenRoot(scope.ProfileHome)
	if err != nil {
		return nil, fail("source_unavailable")
	}
	result := &sourceFile{root: root, rootPath: scope.ProfileHome}
	success := false
	defer func() {
		if !success {
			if result.file != nil {
				result.file.Close()
			}
			root.Close()
		}
	}()
	parts := []string{"projects", filepath.Join("projects", claudesrc.EncodePath(scope.WorkingDir))}
	for _, part := range parts {
		info, e := root.Lstat(part)
		if e != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil, fail("unsafe_source")
		}
		result.parents = append(result.parents, pathIdentity{part, info})
	}
	relative := filepath.Join(parts[1], scope.SessionID+".jsonl")
	expected, e := root.Lstat(relative)
	if e != nil {
		return nil, fail("source_unavailable")
	}
	if !expected.Mode().IsRegular() || expected.Mode()&os.ModeSymlink != 0 {
		return nil, fail("unsafe_source")
	}
	if beforeOpen != nil {
		beforeOpen()
	}
	file, e := root.OpenFile(relative, os.O_RDONLY|noFollowFlags(), 0)
	if e != nil {
		return nil, fail("source_unavailable")
	}
	result.file = file
	actual, e := file.Stat()
	if e != nil || !actual.Mode().IsRegular() || !os.SameFile(expected, actual) {
		return nil, fail("unsafe_source")
	}
	result.initial = actual
	result.parents = append(result.parents, pathIdentity{relative, actual})
	result.identity, e = identity(actual)
	if e != nil {
		return nil, e
	}
	if e = result.recheck(); e != nil {
		return nil, e
	}
	success = true
	return result, nil
}
