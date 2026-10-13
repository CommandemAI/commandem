//go:build !darwin && !linux

package main

import "errors"

// Stdin remains supported; selected file reads require the nonblocking,
// no-final-symlink platform implementation rather than a weaker fallback.
func readClisCapabilityFile(_ string, _ int) ([]byte, error) {
	return nil, errors.New("selected capability files are unsupported on this platform")
}
