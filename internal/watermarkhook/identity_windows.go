//go:build windows

package watermarkhook

import "os"

func owned(os.FileInfo) bool                            { return false }
func trustedOwner(os.FileInfo) bool                     { return false }
func openReadNoFollow(string) (*os.File, error)         { return nil, ErrUnavailable }
func fileIdentity(os.FileInfo) (uint64, uint64, uint32) { return 0, 0, 0 }
func newRevision() (string, error)                      { return "", ErrUnavailable }
