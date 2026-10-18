//go:build !darwin && !linux

package chatarchivepolicy

import "os"

func platformSupported() bool                   { return false }
func privateOwned(os.FileInfo, bool) bool       { return false }
func (r *Resolver) readPolicy() ([]byte, error) { return nil, refused("unsupported_platform") }
