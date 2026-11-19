//go:build !darwin && !linux

package agents

import "net"

// Platforms without kernel peer identity cannot accept socket decisions.
func socketPeerPID(conn net.Conn) int { return 0 }
