//go:build linux

package capbroker

import (
	"net"
	"os"
	"path/filepath"
	"testing"
)

// On Linux the lineage check is real: SO_PEERCRED yields this process's pid
// over a real unix socket, /proc yields the table, and a supervisor that is
// not an ancestor is refused while the true parent is admitted.
func TestLinuxPeerLineageIsReal(t *testing.T) {
	dir, err := os.MkdirTemp("", "capbroker-peer")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	ln, err := net.Listen("unix", filepath.Join(dir, "s"))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	acc := make(chan net.Conn, 1)
	go func() { c, _ := ln.Accept(); acc <- c }()
	cl, err := net.Dial("unix", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	srv := <-acc
	defer srv.Close()

	pid, perr := socketPeerPID(srv)
	tbl, terr := peerProcessTable()
	if perr != nil || pid != os.Getpid() {
		t.Fatalf("socketPeerPID = %d, %v; want %d", pid, perr, os.Getpid())
	}
	if r := peerDenyReason(pid, perr, tbl, terr, os.Getppid()); r != "" {
		t.Errorf("true ancestor refused: %s", r)
	}
	if peerDenyReason(pid, perr, tbl, terr, 999999) == "" {
		t.Error("non-descendant caller admitted on linux")
	}
}
