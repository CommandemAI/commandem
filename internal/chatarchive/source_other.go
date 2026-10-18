//go:build !darwin && !linux

package chatarchive

import "os"

const platformSupported = false

func identity(os.FileInfo) (fileIdentity, error) { return fileIdentity{}, fail("unsupported_identity") }
func currentUID() uint32                         { return 0 }
func owned(os.FileInfo) bool                     { return false }
func noFollowFlags() int                         { return 0 }
func openSource(Scope) (*sourceFile, error)      { return nil, fail("unsupported_identity") }
