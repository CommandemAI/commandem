package expseal

import "errors"

// ErrDropNotEnabled is returned by Drop. The deletion step is specified
// (the experiment seal design note (internal)) but deliberately unbuilt until the owner
// approves a drop list for a verified seal.
var ErrDropNotEnabled = errors.New("drop is not enabled: sealing deletes nothing, and no deletion step exists until the owner approves a drop list")

// Drop refuses unconditionally.
func Drop(string) error { return ErrDropNotEnabled }
