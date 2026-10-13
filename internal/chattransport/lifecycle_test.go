package chattransport

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestOwnedEndpointCleanupPreservesReplacementAndRefusesPreexistingFiles(t *testing.T) {
	for _, kind := range []string{"credential", "socket"} {
		t.Run("replacement-"+kind, func(t *testing.T) {
			f := newTransportFixture(t, Limits{}, idleSession)
			d := f.server.Descriptor()
			path, counterpart, originalID := d.CredentialPath, d.SocketPath, d.CredentialIdentity
			if kind == "socket" {
				path, counterpart, originalID = d.SocketPath, d.CredentialPath, d.SocketIdentity
			}
			// Retain the original inode at a different private name, so immediate
			// inode reuse cannot make this replacement treatment ambiguous.
			if err := os.Rename(path, path+".original"); err != nil {
				t.Fatal(err)
			}
			if kind == "socket" {
				listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
				if err != nil {
					t.Fatal(err)
				}
				listener.SetUnlinkOnClose(false)
				t.Cleanup(func() { _ = listener.Close() })
				if err := os.Chmod(path, 0600); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := os.WriteFile(path, []byte("replacement-fixture-state"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			info, err := os.Lstat(path)
			if err != nil {
				t.Fatal(err)
			}
			replacementID, err := fileIdentity(info)
			if err != nil || replacementID == originalID {
				t.Fatal("different-inode replacement treatment not established")
			}
			if err := f.server.Close(); err != nil {
				t.Fatal(err)
			}
			if !waitChannel(t, f.server.CallbackDone(), "unstarted callback permanently joined") {
				t.FailNow()
			}
			remaining, err := os.Lstat(path)
			if err != nil {
				t.Fatalf("Close removed or lost foreign replacement: %v", err)
			}
			remainingID, err := fileIdentity(remaining)
			if err != nil || remainingID != replacementID {
				t.Fatal("Close changed replacement identity")
			}
			if kind == "credential" {
				bytes, err := os.ReadFile(path)
				if err != nil || string(bytes) != "replacement-fixture-state" {
					t.Fatal("Close modified replacement bytes")
				}
			}
			if _, err := os.Lstat(counterpart); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("Close did not remove exact owned counterpart: %v", err)
			}
		})
	}
	for _, kind := range []string{"credential", "socket"} {
		t.Run("preexisting-"+kind, func(t *testing.T) {
			if runtime.GOOS != "darwin" {
				t.Skip("default protected transport is currently Darwin only")
			}
			dir, err := os.MkdirTemp("/tmp", "ct-existing-")
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(dir, 0700); err != nil {
				_ = os.RemoveAll(dir)
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			var server *Server
			t.Cleanup(func() {
				cancel()
				joined := true
				if server != nil {
					_ = server.Close()
					joined = waitChannel(t, server.CallbackDone(), "unexpected constructor callback joined")
				}
				if joined {
					if err := os.RemoveAll(dir); err != nil {
						t.Error(err)
					}
				}
			})
			filename := kind
			if kind == "socket" {
				filename = "session.sock"
			}
			path := filepath.Join(dir, filename)
			if err := os.WriteFile(path, []byte("preexisting-private-fixture"), 0600); err != nil {
				t.Fatal(err)
			}
			before, err := os.Lstat(path)
			if err != nil {
				t.Fatal(err)
			}
			identity, err := fileIdentity(before)
			if err != nil {
				t.Fatal(err)
			}
			server, err = NewServer(ctx, Config{Directory: dir, Scope: Scope{Namespace: "fixture", Project: "project", Tab: "tab", Provider: "fixture", Account: "account", Home: "private-fixture-home", Privacy: "standard"}, Session: idleSession})
			expectProblem(t, err, ErrAuth)
			if server != nil {
				t.Fatal("constructor adopted a preexisting endpoint")
			}
			after, err := os.Lstat(path)
			if err != nil {
				t.Fatal("constructor removed preexisting state")
			}
			afterID, err := fileIdentity(after)
			if err != nil || afterID != identity {
				t.Fatal("constructor replaced preexisting identity")
			}
			bytes, err := os.ReadFile(path)
			if err != nil || string(bytes) != "preexisting-private-fixture" {
				t.Fatal("constructor changed preexisting bytes")
			}
		})
	}
}
