//go:build windows

package screenlock

// Terminal holders are macOS-only; there is nothing to serialize.
func acquire(string) (func(), error) { return func() {}, nil }
