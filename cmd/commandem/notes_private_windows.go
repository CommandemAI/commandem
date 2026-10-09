//go:build windows

package main

import "fmt"

func appendPrivateScratchpadLine(path, line string) error {
	return fmt.Errorf("append private scratchpad: owner and alias validation: not supported on Windows yet")
}
