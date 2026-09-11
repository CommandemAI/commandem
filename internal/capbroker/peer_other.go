//go:build !darwin

package capbroker

import "net"

// socketPeerPID/peerPgid are best-effort; non-Darwin returns 0/err so the
// group check is skipped (the token + argv match + hardened exec remain).
func socketPeerPID(conn net.Conn) int { return 0 }

func peerPgid(pid int) (int, error) { return 0, errNoPeer }

var errNoPeer = &peerErr{}

type peerErr struct{}

func (*peerErr) Error() string { return "peer pgid unavailable on this platform" }
