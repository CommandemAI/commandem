//go:build !windows

package watermarkhook

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"syscall"
)

func owned(st os.FileInfo) bool {
	v, ok := st.Sys().(*syscall.Stat_t)
	return ok && v.Uid == uint32(os.Geteuid())
}
func trustedOwner(st os.FileInfo) bool {
	v, ok := st.Sys().(*syscall.Stat_t)
	return ok && (v.Uid == 0 || v.Uid == uint32(os.Geteuid()))
}
func openReadNoFollow(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
}
func fileIdentity(st os.FileInfo) (uint64, uint64, uint32) {
	v := st.Sys().(*syscall.Stat_t)
	return uint64(v.Dev), uint64(v.Ino), v.Uid
}
func newRevision() (string, error) {
	var b [16]byte
	_, err := rand.Read(b[:])
	return hex.EncodeToString(b[:]), err
}
