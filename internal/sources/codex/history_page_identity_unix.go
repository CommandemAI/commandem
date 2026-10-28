//go:build darwin || linux

package codex

import (
	"os"
	"reflect"
	"syscall"
)

func historyPageIdentity(info os.FileInfo) (pageFileIdentity, error) {
	s, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return pageFileIdentity{}, pageError("unsupported_identity", "source file identity unavailable")
	}
	id := pageFileIdentity{Device: uint64(s.Dev), Inode: uint64(s.Ino)}
	if birth := reflect.ValueOf(s).Elem().FieldByName("Birthtimespec"); birth.IsValid() {
		id.BirthSeconds = birth.FieldByName("Sec").Int()
		id.BirthNanos = birth.FieldByName("Nsec").Int()
	}
	return id, nil
}
