//go:build !darwin

package capbroker

import "net"

// socketPeerPID/peerProcessTable are best-effort; non-Darwin returns 0/errNoPeer
// so the lineage check is skipped (the token + argv match + hardened exec
// remain). inLineage distinguishes this compile-time stub (errNoPeer -> skip)
// from a runtime `ps` failure on darwin (-> deny), so the fail-open is confined
// to platforms that structurally cannot read the process table.
func socketPeerPID(conn net.Conn) (int, error) { return 0, errNoPeer }

func peerProcessTable() (map[int]int, error) { return nil, errNoPeer }
