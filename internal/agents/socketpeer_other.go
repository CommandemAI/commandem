//go:build !darwin

package agents

import "net"

// socketPeerPID is a best-effort diagnostic; non-Darwin returns 0 (the
// decision nonce is the auth regardless of platform).
func socketPeerPID(conn net.Conn) int { return 0 }
