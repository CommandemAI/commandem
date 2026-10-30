//go:build unix

package main

import (
	"errors"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

type consumerPortReadResult struct {
	n   int
	err error
}

func consumerPortFixtureRead(file *os.File, result chan<- consumerPortReadResult) {
	var byte [1]byte
	n, err := file.Read(byte[:])
	result <- consumerPortReadResult{n, err}
}
func consumerPortBlockedWitness(t *testing.T, marker string) {
	t.Helper()
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for {
		stack := make([]byte, 1<<20)
		size := runtime.Stack(stack, true)
		for _, block := range strings.Split(string(stack[:size]), "\n\n") {
			if strings.Contains(block, "consumerPortFixtureRead") && strings.Contains(block, marker) {
				return
			}
		}
		select {
		case <-deadline.C:
			t.Fatalf("INSTRUMENT_INVALID missing actual blocked read stack %s", marker)
		case <-ticker.C:
		}
	}
}

func TestConsumerInheritedFDInterruptionOpposites(t *testing.T) {
	for _, arm := range []string{"inherited-blocking", "runtime-pollable"} {
		t.Run(arm, func(t *testing.T) {
			fds := make([]int, 2)
			if err := unix.Pipe(fds); err != nil {
				t.Fatal(err)
			}
			unix.CloseOnExec(fds[0])
			unix.CloseOnExec(fds[1])
			pollable := arm == "runtime-pollable"
			if pollable {
				if err := unix.SetNonblock(fds[0], true); err != nil {
					unix.Close(fds[0])
					unix.Close(fds[1])
					t.Fatal(err)
				}
			}
			reader := os.NewFile(uintptr(fds[0]), "owned-consumer-reader")
			writer := os.NewFile(uintptr(fds[1]), "owned-consumer-writer")
			t.Cleanup(func() { writer.Close(); reader.Close() })
			deadlineErr := reader.SetReadDeadline(time.Time{})
			if pollable && deadlineErr != nil || !pollable && !errors.Is(deadlineErr, os.ErrNoDeadline) {
				t.Fatalf("INSTRUMENT_INVALID unexpected deadline capability: %v", deadlineErr)
			}
			result := make(chan consumerPortReadResult, 1)
			readDone := make(chan struct{})
			go func() { defer close(readDone); consumerPortFixtureRead(reader, result) }()
			marker := "syscall.Read"
			if pollable {
				marker = "runtime_pollWait"
			}
			consumerPortBlockedWitness(t, marker)
			if err := reader.Close(); err != nil {
				t.Fatal(err)
			}
			if !pollable {
				// A post-Close kernel-read stack is a causal witness, not an elapsed-time
				// guess that the worker joined. Only this owned opposite writer releases it.
				consumerPortBlockedWitness(t, "syscall.Read")
				if _, err := writer.Write([]byte{1}); err != nil {
					t.Fatal(err)
				}
			}
			select {
			case actual := <-result:
				if pollable && (actual.n != 0 || actual.err == nil) || !pollable && (actual.n != 1 || actual.err != nil) {
					t.Fatalf("wrong opposed read result n=%d err=%v", actual.n, actual.err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("INSTRUMENT_INVALID owned read worker did not join after release")
			}
			select {
			case <-readDone:
			case <-time.After(3 * time.Second):
				t.Fatal("INSTRUMENT_INVALID owned read closure missing")
			}
			t.Logf("CONSUMER_FD_FACTS arm=%s actual_blocked_read_witness=true close_interrupted=%t deliberate_release_byte=%t owned_read_joined=true", arm, pollable, !pollable)
		})
	}
}

// Append to the Unix-only consumer_port_test.go after reviewed product apply.
func consumerPortFixtureWrite(file *os.File, result chan<- consumerPortReadResult) {
	n, err := file.Write(make([]byte, 4<<20))
	result <- consumerPortReadResult{n, err}
}
func consumerPortBlockedWriteWitness(t *testing.T) {
	t.Helper()
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for {
		stack := make([]byte, 1<<20)
		size := runtime.Stack(stack, true)
		for _, block := range strings.Split(string(stack[:size]), "\n\n") {
			if strings.Contains(block, "consumerPortFixtureWrite") && strings.Contains(block, "runtime_pollWait") {
				return
			}
		}
		select {
		case <-deadline.C:
			t.Fatal("INSTRUMENT_INVALID missing actual blocked Write stack")
		case <-ticker.C:
		}
	}
}
func TestConsumerOwnedFilePortInterruptsReadAndWrite(t *testing.T) {
	for _, arm := range []string{"read", "write"} {
		t.Run(arm, func(t *testing.T) {
			fds := make([]int, 2)
			if err := unix.Pipe(fds); err != nil {
				t.Fatal(err)
			}
			unix.CloseOnExec(fds[0])
			unix.CloseOnExec(fds[1])
			reader := os.NewFile(uintptr(fds[0]), "owned-port-read")
			writer := os.NewFile(uintptr(fds[1]), "owned-port-write")
			t.Cleanup(func() { reader.Close(); writer.Close() })
			original := reader
			if arm == "write" {
				original = writer
			}
			port, err := newConsumerFilePort(original)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { port.Close() })
			raw, err := port.SyscallConn()
			if err != nil {
				t.Fatal(err)
			}
			var cloexec bool
			if err := raw.Control(func(fd uintptr) {
				flags, err := unix.FcntlInt(fd, unix.F_GETFD, 0)
				cloexec = err == nil && flags&unix.FD_CLOEXEC != 0
			}); err != nil || !cloexec {
				t.Fatal("owned duplicate not CLOEXEC")
			}
			if err := port.SetDeadline(time.Time{}); err != nil {
				t.Fatal("owned duplicate not runtime-pollable")
			}
			result := make(chan consumerPortReadResult, 1)
			joined := make(chan struct{})
			go func() {
				defer close(joined)
				if arm == "read" {
					consumerPortFixtureRead(port.File, result)
				} else {
					consumerPortFixtureWrite(port.File, result)
				}
			}()
			if arm == "read" {
				consumerPortBlockedWitness(t, "runtime_pollWait")
			} else {
				consumerPortBlockedWriteWitness(t)
			}
			if err := port.Close(); err != nil {
				t.Fatal(err)
			}
			var actual consumerPortReadResult
			select {
			case actual = <-result:
			case <-time.After(3 * time.Second):
				t.Fatal("owned port I/O did not return")
			}
			select {
			case <-joined:
			case <-time.After(3 * time.Second):
				t.Fatal("owned port worker did not join")
			}
			if actual.err == nil || arm == "read" && actual.n != 0 || arm == "write" && (actual.n < 0 || actual.n >= 4<<20) {
				t.Fatalf("wrong interrupted I/O result n=%d err=%v", actual.n, actual.err)
			}
			if _, err := original.Stat(); !errors.Is(err, os.ErrClosed) {
				t.Fatalf("transferred original not closed: %v", err)
			}
			if _, err := port.Stat(); !errors.Is(err, os.ErrClosed) {
				t.Fatalf("owned duplicate not closed: %v", err)
			}
			if err := port.Close(); err != nil {
				t.Fatal("repeat close not idempotent")
			}
			t.Logf("CONSUMER_OWNED_PORT_FACTS arm=%s actual_blocked_io=true cloexec=true deadline_supported=true partial_bytes=%d original_closed=true duplicate_closed=true worker_joined=true", arm, actual.n)
		})
	}
}
func TestConsumerOwnedFilePortRefusesRegularAndClosedFiles(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "regular")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if port, err := newConsumerFilePort(file); err == nil || port != nil {
		t.Fatal("nonpollable regular file accepted")
	}
	if _, err := file.Stat(); err != nil {
		t.Fatal("helper took original ownership on failed construction")
	}
	file.Close()
	if port, err := newConsumerFilePort(file); err == nil || port != nil {
		t.Fatal("closed file accepted")
	}
}

func TestConsumerOwnedFilePortSocketPairHealthy(t *testing.T) {
	fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	unix.CloseOnExec(fds[0])
	unix.CloseOnExec(fds[1])
	originals := []*os.File{os.NewFile(uintptr(fds[0]), "owned-socket-a"), os.NewFile(uintptr(fds[1]), "owned-socket-b")}
	t.Cleanup(func() {
		for _, file := range originals {
			file.Close()
		}
	})
	var ports [2]*consumerFilePort
	for i, file := range originals {
		ports[i], err = newConsumerFilePort(file)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { ports[i].Close() })
	}
	for _, direction := range [][2]int{{0, 1}, {1, 0}} {
		result := make(chan consumerPortReadResult, 1)
		joined := make(chan struct{})
		go func() { defer close(joined); consumerPortFixtureRead(ports[direction[1]].File, result) }()
		if n, err := ports[direction[0]].Write([]byte{1}); n != 1 || err != nil {
			t.Fatalf("socket write n=%d err=%v", n, err)
		}
		select {
		case actual := <-result:
			if actual.n != 1 || actual.err != nil {
				t.Fatalf("socket read n=%d err=%v", actual.n, actual.err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("socket read did not return")
		}
		select {
		case <-joined:
		case <-time.After(3 * time.Second):
			t.Fatal("socket worker closure missing")
		}
	}
	for _, port := range ports {
		if err := port.Close(); err != nil {
			t.Fatal(err)
		}
	}
	t.Log("CONSUMER_SOCKET_FACTS directions=2 bytes_each=1 actual_socket_pair=true owned_workers_joined=true ports_closed=true")
}
