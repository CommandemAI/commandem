//go:build !darwin

package chattransport

import (
	"net"
	"os"
)

// Unsupported platforms fail closed rather than granting caller-supplied
// identity. Ordinary stdio callers are outside this opt-in package.
func DefaultPeerIdentity(*net.UnixConn) (Peer, error) { return Peer{}, problem(ErrAuth) }
func processPresence(int) ProcessState                { return ProcessUnknown }
func fileIdentity(os.FileInfo) (FileIdentity, error)  { return FileIdentity{}, problem(ErrAuth) }
func openCredential(string) (*os.File, error)         { return nil, problem(ErrAuth) }
