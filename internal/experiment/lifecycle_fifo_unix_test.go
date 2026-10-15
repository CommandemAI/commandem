//go:build darwin || linux

package experiment

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// A plain existing FIFO must be rejected before a blocking Open. The rescue
// descriptor makes even a failing preflight-omission test return and join its
// reader; this is not a claim about adversarial path replacement races.
func TestLifecycleManifestRejectsExistingFIFO(t *testing.T) {
	path := filepath.Join(t.TempDir(), "manifest.fifo")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	returned := make(chan error, 1)
	go func() {
		_, err := ReadLifecycle(path, "fixture")
		returned <- err
	}()
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	select {
	case err := <-returned:
		if err == nil {
			t.Fatal("FIFO accepted as metadata manifest")
		}
		return
	case <-timer.C:
		t.Error("metadata reader blocked opening an existing FIFO before regular-file preflight")
	}
	// O_RDWR does not wait for a peer on Darwin/Linux FIFOs. Keep it alive
	// until the blocked reader completes its descriptor regular-file check.
	rescue, err := os.OpenFile(path, os.O_RDWR, 0o600)
	if err != nil {
		t.Fatalf("FIFO rescue descriptor failed; reader join unqualified: %v", err)
	}
	defer rescue.Close()
	select {
	case <-returned:
		t.Log("FIFO refusal failure reader joined after rescue")
	case <-time.After(5 * time.Second):
		t.Fatal("FIFO reader did not join after rescue; cleanup unqualified")
	}
}
