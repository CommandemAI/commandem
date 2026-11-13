//go:build darwin || linux

package agents

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestPrivacyOverrideBackpressurePeer(t *testing.T) {
	if os.Getenv("COMMANDEM_TEST_OVERRIDE_BACKPRESSURE") != "1" {
		return
	}
	ready := os.NewFile(4, "private-ready")
	if _, err := ready.Write([]byte("r")); err != nil {
		os.Exit(9)
	}
	ready.Close()
	control := os.NewFile(3, "private-start")
	var b [1]byte
	if _, err := control.Read(b[:]); err != nil {
		os.Exit(2)
	}
	control.Close()
	marker := os.Getenv("COMMANDEM_TEST_OVERRIDE_BACKPRESSURE_MARKER")
	if os.WriteFile(marker, []byte("output_started"), 0600) != nil {
		os.Exit(3)
	}
	if json.NewEncoder(os.Stdout).Encode(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{map[string]string{"type": "text", "text": "peer output, not an owner send"}}}}) != nil {
		os.Exit(4)
	}
	// Deliberately fill stdout without ever reading stdin. A blocked tail lock
	// in the reader and an unbounded input write would form the two-pipe wedge.
	if err := json.NewEncoder(os.Stdout).Encode(map[string]any{"type": "stream_event", "event": map[string]any{"type": "content_block_delta", "delta": map[string]string{"type": "text_delta", "text": strings.Repeat("x", 2<<20)}}}); err != nil {
		os.Exit(5)
	}
	if os.WriteFile(marker, []byte("output_complete"), 0600) != nil {
		os.Exit(6)
	}
	os.Exit(0)
}

type runtimeNotifyingPipe struct {
	*os.File
	control *os.File
	once    sync.Once
}

func (p *runtimeNotifyingPipe) Write(b []byte) (int, error) {
	p.once.Do(func() { _, _ = p.control.Write([]byte("g")); p.control.Close() })
	return p.File.Write(b)
}

func TestPrivacyOverrideRuntimeBackpressureCannotWedgeReader(t *testing.T) {
	opts, _ := runtimeOverrideFixture(t, "categories = [\"customer_data\"]\n", true)
	opts.privacyOverrideStderr = io.Discard
	opts, _ = preparePrivacyOverrideOutput(opts, io.Discard)
	tail := &convTail{}
	roadmap := newSessionRoadmapRecorder(opts.Project, "claude", opts.Account)
	opts.privacyClaudeDispatch = &privacyClaudeDispatch{tail: tail, roadmap: roadmap, reseed: &reseedHolder{}}
	marker := filepath.Join(t.TempDir(), "progress")
	t.Setenv("COMMANDEM_TEST_OVERRIDE_BACKPRESSURE", "1")
	t.Setenv("COMMANDEM_TEST_OVERRIDE_BACKPRESSURE_MARKER", marker)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	controlRead, controlWrite, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer controlRead.Close()
	defer controlWrite.Close()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestPrivacyOverrideBackpressurePeer$")
	readyRead, readyWrite, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer readyRead.Close()
	defer readyWrite.Close()
	cmd.ExtraFiles = []*os.File{controlRead, readyWrite}
	cmd.Stderr = io.Discard
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	controlRead.Close()
	readyWrite.Close()
	var ready [1]byte
	if _, err := io.ReadFull(readyRead, ready[:]); err != nil || ready[0] != 'r' {
		cancel()
		_ = cmd.Wait()
		t.Fatal("INVALID peer READY")
	}
	defer in.Close()
	defer out.Close()
	q := make(chan []byte, 1)
	q <- runtimeQueued(t, "owner", "large-owner", strings.Repeat("synthetic ", 64<<10))
	close(q)
	var pending atomic.Int32
	pending.Store(1)
	var sent atomic.Bool
	var lock sync.Mutex
	done := make(chan struct{})
	readerDone := make(chan error, 1)
	go func() {
		_, err := pumpOutput(out, opts.WorkingDir, opts.Project, opts.Account, "", func(ChatEvent) {}, &pending, nil, tail, nil, nil, nil, roadmap)
		readerDone <- err
	}()
	start := time.Now()
	go sendTurns(ctx, &runtimeNotifyingPipe{File: in.(*os.File), control: controlWrite}, q, func(ChatEvent) {}, &sent, &pending, &lock, done, opts)
	<-done
	readErr := <-readerDone
	waitErr := cmd.Wait()
	progress, _ := os.ReadFile(marker)
	if ctx.Err() != nil || waitErr != nil || readErr != nil || string(progress) != "output_complete" {
		t.Errorf("BACKPRESSURE_WEDGE: reader/child did not finish naturally: ctx=%v wait=%v reader=%v progress=%q", ctx.Err(), waitErr, readErr, progress)
	}
	if time.Since(start) > 10*time.Second {
		t.Error("captured-grant write exceeded the declared local-pipe bound")
	}
	if sent.Load() {
		t.Error("peer never read stdin; blocked write cannot be marked delivered")
	}
	if len(roadmap.pending) != 0 {
		t.Error("failed write recorded an owner result slot")
	}
}
