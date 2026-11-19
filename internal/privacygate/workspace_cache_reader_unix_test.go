//go:build darwin || linux

package privacygate

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/privacy"
)

// This frozen fixture budget predates the reader treatment. It is an optional
// serialized-cache admission bound, not a workspace-input or global memory cap.
const cacheReaderFixtureLimit = 16 << 20
const cacheReaderFixtureKey = "synthetic-cache-reader-key"

func cacheReaderIsolate(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "commandem"))
	if err := os.MkdirAll(filepath.Dir(workspaceCachePath()), 0700); err != nil {
		t.Fatal("INVALID private cache directory:", err)
	}
	return home
}

func cacheReaderEntry(t *testing.T) []byte {
	t.Helper()
	b, err := json.Marshal(workspaceCacheEntry{Key: cacheReaderFixtureKey,
		StoredAt: time.Date(2026, 10, 20, 0, 0, 0, 0, time.UTC),
		Scan: privacy.ScanResult{SchemaVersion: 1, FilesScanned: 7,
			Findings: []privacy.Finding{}, Counts: map[string]int{}}})
	if err != nil {
		t.Fatal("INVALID synthetic entry:", err)
	}
	return b
}

func TestWorkspaceCacheReaderHealthyAndMisses(t *testing.T) {
	for _, arm := range []string{"writer_regular", "missing", "malformed", "wrong_key", "directory"} {
		t.Run(arm, func(t *testing.T) {
			cacheReaderIsolate(t)
			switch arm {
			case "writer_regular":
				writeWorkspaceCache(cacheReaderFixtureKey, privacy.ScanResult{SchemaVersion: 1, FilesScanned: 7})
			case "malformed":
				if err := os.WriteFile(workspaceCachePath(), []byte("{not-json"), 0600); err != nil {
					t.Fatal("INVALID malformed fixture:", err)
				}
			case "wrong_key":
				writeWorkspaceCache("different-synthetic-key", privacy.ScanResult{SchemaVersion: 1, FilesScanned: 7})
			case "directory":
				if err := os.Mkdir(workspaceCachePath(), 0700); err != nil {
					t.Fatal("INVALID directory fixture:", err)
				}
			}
			got, hit := readWorkspaceCache(cacheReaderFixtureKey)
			wantHit := arm == "writer_regular"
			if hit != wantHit || hit && (got.SchemaVersion != 1 || got.FilesScanned != 7) {
				t.Errorf("cache arm %s: hit=%t files=%d, want hit=%t", arm, hit, got.FilesScanned, wantHit)
			}
		})
	}
}

func TestWorkspaceCacheReaderSerializedByteAdmission(t *testing.T) {
	for _, extra := range []int{0, 1} {
		t.Run(fmt.Sprintf("limit_plus_%d", extra), func(t *testing.T) {
			cacheReaderIsolate(t)
			entry := cacheReaderEntry(t)
			data := append(bytes.Repeat([]byte(" "), cacheReaderFixtureLimit+extra-len(entry)), entry...)
			if !json.Valid(data) || len(data) != cacheReaderFixtureLimit+extra {
				t.Fatal("INVALID exact-size JSON fixture")
			}
			if err := os.WriteFile(workspaceCachePath(), data, 0600); err != nil {
				t.Fatal("INVALID padded fixture:", err)
			}
			got, hit := readWorkspaceCache(cacheReaderFixtureKey)
			if extra == 0 && (!hit || got.FilesScanned != 7) {
				t.Error("exact serialized admission boundary must retain the healthy cache hit")
			}
			if extra == 1 && hit {
				t.Error("over-budget serialized cache was accepted instead of missing")
			}
		})
	}
}

func TestWorkspaceCacheReaderSymlinkMiss(t *testing.T) {
	home := cacheReaderIsolate(t)
	target := filepath.Join(home, "private-synthetic-sentinel.json")
	entry := cacheReaderEntry(t)
	if err := os.WriteFile(target, entry, 0600); err != nil {
		t.Fatal("INVALID target fixture:", err)
	}
	before, err := os.Stat(target)
	if err != nil {
		t.Fatal("INVALID target stat:", err)
	}
	if err := os.Symlink(target, workspaceCachePath()); err != nil {
		t.Fatal("INVALID symlink fixture:", err)
	}
	_, hit := readWorkspaceCache(cacheReaderFixtureKey)
	if hit {
		t.Error("static cache symlink was accepted instead of missing")
	}
	after, statErr := os.Stat(target)
	actual, readErr := os.ReadFile(target)
	if statErr != nil || readErr != nil || !os.SameFile(before, after) || !bytes.Equal(entry, actual) {
		t.Error("private sentinel changed")
	}
}

type cacheReaderProtocol struct {
	Stage string `json:"stage"`
	Hit   bool   `json:"hit,omitempty"`
	Files int    `json:"files,omitempty"`
}

// Helper remains inert in ordinary package runs. The parent uses dedicated
// protocol/control FDs, never stdout containing test framework chatter.
func TestWorkspaceCacheReaderFIFOHelper(t *testing.T) {
	if os.Getenv("COMMANDEM_CACHE_READER_HELPER") != "1" {
		return
	}
	home := os.Getenv("COMMANDEM_CACHE_READER_HOME")
	if home == "" || !filepath.IsAbs(home) {
		t.Fatal("INVALID helper private home")
	}
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "commandem"))
	protocol := os.NewFile(3, "owned-cache-protocol")
	control := os.NewFile(4, "owned-cache-control")
	defer protocol.Close()
	defer control.Close()
	enc := json.NewEncoder(protocol)
	if err := enc.Encode(cacheReaderProtocol{Stage: "ready"}); err != nil {
		t.Fatal("INVALID ready protocol:", err)
	}
	var start [1]byte
	if _, err := io.ReadFull(control, start[:]); err != nil || start[0] != 'G' {
		t.Fatal("INVALID start token")
	}
	got, hit := readWorkspaceCache(cacheReaderFixtureKey)
	if err := enc.Encode(cacheReaderProtocol{Stage: "result", Hit: hit, Files: got.FilesScanned}); err != nil {
		t.Fatal("INVALID result protocol:", err)
	}
}

func TestWorkspaceCacheReaderFIFORefusesBeforePeerRelease(t *testing.T) {
	home := cacheReaderIsolate(t)
	path := workspaceCachePath()
	if err := syscall.Mkfifo(path, 0600); err != nil {
		t.Fatal("INVALID private FIFO:", err)
	}
	protocolR, protocolW, err := os.Pipe()
	if err != nil {
		t.Fatal("INVALID protocol pipe:", err)
	}
	defer protocolR.Close()
	controlR, controlW, err := os.Pipe()
	if err != nil {
		protocolW.Close()
		t.Fatal("INVALID control pipe:", err)
	}
	defer controlW.Close()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal("INVALID helper executable:", err)
	}
	cmd := exec.Command(exe, "-test.run=^TestWorkspaceCacheReaderFIFOHelper$", "-test.count=1", "-test.timeout=30s")
	cmd.ExtraFiles = []*os.File{protocolW, controlR}
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + home, "USERPROFILE=" + home,
		"COMMANDEM_HOME=" + filepath.Join(home, "commandem"),
		"COMMANDEM_CACHE_READER_HELPER=1", "COMMANDEM_CACHE_READER_HOME=" + home}
	var childOutput bytes.Buffer
	cmd.Stdout, cmd.Stderr = &childOutput, &childOutput
	if err := cmd.Start(); err != nil {
		protocolW.Close()
		controlR.Close()
		t.Fatal("INVALID helper start:", err)
	}
	protocolW.Close()
	controlR.Close()
	wait := make(chan error, 1)
	go func() { wait <- cmd.Wait() }()
	joined := false
	defer func() {
		if !joined {
			_ = cmd.Process.Kill() // Owned helper only; this makes the instrument INVALID.
			<-wait
		}
	}()
	msgs := make(chan cacheReaderProtocol, 2)
	protocolErrors := make(chan error, 1)
	go func() {
		defer close(msgs)
		dec := json.NewDecoder(bufio.NewReader(protocolR))
		for {
			var msg cacheReaderProtocol
			if err := dec.Decode(&msg); err != nil {
				if !errors.Is(err, io.EOF) {
					protocolErrors <- err
				}
				return
			}
			msgs <- msg
		}
	}()
	watchdog := time.NewTimer(20 * time.Second)
	defer watchdog.Stop()
	select {
	case msg, ok := <-msgs:
		if !ok || msg.Stage != "ready" {
			t.Fatal("INVALID helper readiness")
		}
	case <-watchdog.C:
		t.Fatal("INVALID helper readiness watchdog")
	}
	if _, err := controlW.Write([]byte{'G'}); err != nil {
		t.Fatal("INVALID helper start token:", err)
	}
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	rendezvous := false
	peerWriteComplete := false
	var result cacheReaderProtocol
observe:
	for {
		select {
		case msg, ok := <-msgs:
			if !ok || msg.Stage != "result" {
				t.Fatal("INVALID helper result")
			}
			result = msg
			break observe
		case <-ticker.C:
			fd, openErr := syscall.Open(path, syscall.O_WRONLY|syscall.O_NONBLOCK, 0)
			if errors.Is(openErr, syscall.ENXIO) {
				continue // No reader; not a timeout-based product verdict.
			}
			if openErr != nil {
				t.Fatal("INVALID FIFO peer open:", openErr)
			}
			rendezvous = true // Kernel proves an actual reader has opened our FIFO.
			peer := os.NewFile(uintptr(fd), "owned-private-fifo-peer")
			_, writeErr := peer.Write(cacheReaderEntry(t))
			closeErr := peer.Close() // EOF releases the old blocking ReadFile.
			peerWriteComplete = writeErr == nil && closeErr == nil
			if writeErr != nil && !errors.Is(writeErr, syscall.EPIPE) || closeErr != nil {
				t.Fatal("INVALID FIFO peer release")
			}
			select {
			case msg, ok := <-msgs:
				if !ok || msg.Stage != "result" {
					t.Fatal("INVALID released helper result")
				}
				result = msg
				break observe
			case <-watchdog.C:
				t.Fatal("INVALID helper failed to return after witnessed FIFO release")
			}
		case <-watchdog.C:
			t.Fatal("INVALID no cache result or kernel FIFO rendezvous within watchdog")
		}
	}
	select {
	case err := <-wait:
		joined = true
		if err != nil {
			t.Fatalf("INVALID helper terminal: %v; output=%q", err, childOutput.String())
		}
	case <-watchdog.C:
		t.Fatal("INVALID helper did not join")
	}
	select {
	case err := <-protocolErrors:
		t.Fatal("INVALID helper protocol:", err)
	default:
	}
	t.Logf("FIFO_WITNESS ready=true kernel_rendezvous=%t peer_write_complete=%t released_and_joined=true cache_hit=%t files=%d", rendezvous, peerWriteComplete, result.Hit, result.Files)
	if result.Hit {
		if !rendezvous || !peerWriteComplete || result.Files != 7 {
			t.Fatal("INVALID claimed FIFO hit lacks exact synthetic delivery")
		}
		t.Error("FIFO content was admitted as a regular cache entry")
	}
}
