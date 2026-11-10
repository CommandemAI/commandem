//go:build darwin || linux

package claude

import (
	"os"
	"reflect"
	"syscall"
)

func claudeHistoryPageIdentity(info os.FileInfo) (historyPageFileIdentity, error) {
	s, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return historyPageFileIdentity{}, historyPageFailure("unsupported_identity", "source file identity unavailable")
	}
	id := historyPageFileIdentity{Device: uint64(s.Dev), Inode: uint64(s.Ino)}
	if birth := reflect.ValueOf(s).Elem().FieldByName("Birthtimespec"); birth.IsValid() {
		id.BirthSeconds = birth.FieldByName("Sec").Int()
		id.BirthNanos = birth.FieldByName("Nsec").Int()
	}
	return id, nil
}
