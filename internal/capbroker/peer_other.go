//go:build !darwin && !linux

package capbroker

import "net"

// The remaining-platform stub (not darwin, not linux, e.g. windows).
// socketPeerPID/peerProcessTable return errNoPeer and the broker REFUSES the
// peer (fail closed, see peerDenyReason) until a real implementation exists:
// without a lineage check the token alone would be the only caller binding.
// darwin uses LOCAL_PEERPID + ps (peer_darwin.go); linux uses SO_PEERCRED +
// /proc (peer_linux.go).
func socketPeerPID(conn net.Conn) (int, error) { return 0, errNoPeer }

func peerProcessTable() (map[int]int, error) { return nil, errNoPeer }
