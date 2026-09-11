//go:build !darwin && !linux

package capbroker

import "net"

// The remaining-platform stub (not darwin, not linux -- e.g. a future windows
// port). socketPeerPID/peerProcessTable return errNoPeer so the lineage check
// is SKIPPED (the token + argv match + hardened exec remain). inLineage/handle
// distinguish this compile-time stub (errNoPeer -> skip) from a runtime failure
// on darwin/linux (-> deny), so the fail-open is confined to platforms that
// structurally cannot read the process table. darwin uses LOCAL_PEERPID + ps
// (peer_darwin.go); linux uses SO_PEERCRED + /proc (peer_linux.go).
func socketPeerPID(conn net.Conn) (int, error) { return 0, errNoPeer }

func peerProcessTable() (map[int]int, error) { return nil, errNoPeer }
