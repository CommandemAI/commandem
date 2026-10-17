//go:build unix

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

const (
	patchIDFixtureRole = "COMMANDEM_PATCHID_FIXTURE_ROLE"
	patchIDFixtureRoot = "COMMANDEM_PATCHID_FIXTURE_ROOT"
	patchIDFixtureCase = "COMMANDEM_PATCHID_FIXTURE_CASE"
	patchIDFixtureEnd  = "COMMANDEM_PATCHID_FIXTURE_DEADLINE"
	patchIDFixtureID   = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	patchIDFixtureSize = 8 << 20
	patchIDFixtureAck  = "consumer-read-producer-bytes"
)

type patchIDFixtureReceipt struct {
	Role      string `json:"role"`
	Case      string `json:"case"`
	PID       int    `json:"pid"`
	ParentPID int    `json:"parent_pid"`
	Outcome   string `json:"outcome"`
	Bytes     int64  `json:"bytes,omitempty"`
	PatchID   string `json:"patch_id,omitempty"`
	Error     string `json:"error,omitempty"`
	ErrorKind string `json:"error_kind,omitempty"`
	ExitCode  int    `json:"exit_code"`
	At        string `json:"at"`
}

// Dispatch before TestMain changes HOME. These helpers receive only the private
// environment below; neither their shell wrapper nor gitPatchID can find Git.
func init() {
	role := os.Getenv(patchIDFixtureRole)
	if role == "" {
		return
	}
	root := os.Getenv(patchIDFixtureRoot)
	info, err := os.Lstat(root)
	if err != nil || !filepath.IsAbs(root) || !info.IsDir() || info.Mode().Perm() != 0700 {
		os.Exit(70)
	}
	deadline, err := strconv.ParseInt(os.Getenv(patchIDFixtureEnd), 10, 64)
	if err != nil || time.Now().After(time.Unix(0, deadline)) {
		os.Exit(70)
	}
	var code int
	switch role {
	case "driver":
		code = patchIDFixtureDriver(root)
	case "git":
		code = patchIDFixtureGit(root, time.Unix(0, deadline))
	default:
		code = 70
	}
	os.Exit(code)
}

func TestGitPatchIDProducerCleanup(t *testing.T) {
	for _, name := range []string{"healthy", "consumer_failure", "startup_failure"} {
		t.Run(name, func(t *testing.T) {
			// Keep the socket below Darwin's Unix-domain pathname limit.
			root, err := os.MkdirTemp("/tmp", "cm-patchid-")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(root) })
			for _, dir := range []string{"bin", "home", "support", "tmp"} {
				if err := os.Mkdir(filepath.Join(root, dir), 0700); err != nil {
					t.Fatal(err)
				}
			}
			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			if name != "startup_failure" {
				quotedExe := "'" + strings.ReplaceAll(exe, "'", "'\"'\"'") + "'"
				wrapper := "#!/bin/sh\n" + patchIDFixtureRole + "=git exec " + quotedExe + " -- \"$@\"\n"
				if err := os.WriteFile(filepath.Join(root, "bin", "git"), []byte(wrapper), 0700); err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, exe)
			cmd.Dir = root
			cmd.Env = []string{
				"HOME=" + filepath.Join(root, "home"), "PATH=" + filepath.Join(root, "bin"),
				"TMPDIR=" + filepath.Join(root, "tmp"), "COMMANDEM_HOME=" + filepath.Join(root, "support"),
				patchIDFixtureRole + "=driver", patchIDFixtureRoot + "=" + root,
				patchIDFixtureCase + "=" + name,
				patchIDFixtureEnd + "=" + strconv.FormatInt(time.Now().Add(8*time.Second).UnixNano(), 10),
			}
			output, runErr := cmd.CombinedOutput()
			receipts := map[string]patchIDFixtureReceipt{}
			for _, file := range []string{"driver", "producer-start", "producer", "notification", "consumer-start", "consumer"} {
				data, err := os.ReadFile(filepath.Join(root, file+".json"))
				if errors.Is(err, os.ErrNotExist) {
					continue
				}
				if err != nil {
					t.Fatal(err)
				}
				var receipt patchIDFixtureReceipt
				if err := json.Unmarshal(data, &receipt); err != nil {
					t.Fatalf("invalid %s receipt: %v", file, err)
				}
				receipts[file] = receipt
			}
			data, err := json.Marshal(receipts)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("patch-id fixture receipts: %s", data)
			if runErr != nil || ctx.Err() != nil || cmd.ProcessState == nil || !cmd.ProcessState.Exited() {
				t.Fatalf("INVALID instrument: owned driver was not naturally reaped: err=%v context=%v output=%q", runErr, ctx.Err(), output)
			}
			driver, ok := receipts["driver"]
			if !ok || driver.PID != cmd.Process.Pid || driver.Role != "driver" || driver.Case != name {
				t.Fatalf("INVALID instrument: missing or mismatched driver receipt: %#v", driver)
			}
			for key, receipt := range receipts {
				if receipt.Case != name || receipt.PID <= 0 {
					t.Fatalf("INVALID instrument: mismatched %s receipt: %#v", key, receipt)
				}
				if key != "driver" {
					if receipt.ParentPID != driver.PID {
						t.Fatalf("INVALID instrument: %s was not owned by driver", key)
					}
					// Signal 0 only observes existence; no receipt PID is ever killed.
					if err := syscall.Kill(receipt.PID, 0); !errors.Is(err, syscall.ESRCH) {
						t.Fatalf("INVALID instrument: %s child remains or identity cannot be cleared: %v", key, err)
					}
				}
			}
			if name == "startup_failure" {
				if driver.ErrorKind != "lookup" || len(receipts) != 1 || driver.PatchID != "" {
					t.Fatalf("startup refusal did not remain child-free: %#v", receipts)
				}
				return
			}
			producer, pok := receipts["producer"]
			consumer, cok := receipts["consumer"]
			if !pok || !cok || receipts["producer-start"].PID != producer.PID || receipts["consumer-start"].PID != consumer.PID {
				t.Fatal("INVALID instrument: both helper starts and terminal receipts are required")
			}
			if name == "healthy" {
				if producer.Outcome != "complete" || producer.Bytes != patchIDFixtureSize || producer.ExitCode != 0 ||
					consumer.Outcome != "complete" || consumer.Bytes != patchIDFixtureSize || consumer.ExitCode != 0 ||
					driver.Error != "" || driver.PatchID != patchIDFixtureID || len(receipts) != 5 {
					t.Fatalf("healthy full-stream opposite control failed: %#v", receipts)
				}
				return
			}
			notification, notified := receipts["notification"]
			if consumer.Outcome != "consumer_failure" || consumer.Bytes != 4096 || consumer.ExitCode != 23 ||
				!notified || notification.PID != producer.PID || notification.Outcome != "consumer-read-confirmed" ||
				producer.Bytes <= 0 || producer.Bytes >= patchIDFixtureSize || producer.ExitCode != 0 ||
				driver.ErrorKind != "exit" || driver.ExitCode != 23 || driver.PatchID != "" {
				t.Fatalf("INVALID instrument: consumer failure/delivery/error precedence not proven: %#v", receipts)
			}
			switch producer.Outcome {
			case "epipe":
				// An explicit kernel error, not elapsed time, proves reader release.
			case "watchdog_cleanup":
				t.Fatal("QUALIFIED RED: delivered consumer failure left producer blocked until its fixture watchdog; driver and both children naturally reaped")
			default:
				t.Fatalf("INVALID instrument: unexpected producer outcome %q", producer.Outcome)
			}
		})
	}
}

func patchIDFixtureDriver(root string) int {
	id, err := gitPatchID(root, "synthetic-patch")
	r := patchIDFixtureRecord("driver", "returned")
	r.PatchID = id
	if err != nil {
		r.Error = err.Error()
		var exitErr *exec.ExitError
		var lookupErr *exec.Error
		switch {
		case errors.As(err, &exitErr):
			r.ErrorKind, r.ExitCode = "exit", exitErr.ExitCode()
		case errors.As(err, &lookupErr):
			r.ErrorKind = "lookup"
		default:
			r.ErrorKind = "other"
		}
	}
	return patchIDFixtureWrite(root, "driver", r)
}

func patchIDFixtureGit(root string, deadline time.Time) int {
	args := os.Args[1:]
	if len(args) != 5 || args[0] != "--" || args[1] != "-C" || args[2] != root {
		return 70
	}
	switch {
	case args[3] == "show" && args[4] == "synthetic-patch":
		return patchIDFixtureProducer(root, deadline)
	case args[3] == "patch-id" && args[4] == "--stable":
		return patchIDFixtureConsumer(root, deadline)
	default:
		return 70
	}
}

func patchIDFixtureProducer(root string, deadline time.Time) int {
	signal.Ignore(syscall.SIGPIPE) // Only this owned fake producer needs an EPIPE receipt.
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(root, "notify.sock"), Net: "unix"})
	if err != nil {
		return 70
	}
	defer listener.Close()
	_ = listener.SetDeadline(deadline)
	if patchIDFixtureWrite(root, "producer-start", patchIDFixtureRecord("producer", "started")) != 0 {
		return 70
	}
	notified := make(chan error, 1)
	go func() {
		conn, err := listener.AcceptUnix()
		if err == nil {
			defer conn.Close()
			_ = conn.SetDeadline(deadline)
			buf := make([]byte, len(patchIDFixtureAck))
			_, err = io.ReadFull(conn, buf)
			if err == nil && string(buf) != patchIDFixtureAck {
				err = errors.New("invalid private notification")
			}
			if err == nil && patchIDFixtureWrite(root, "notification", patchIDFixtureRecord("producer", "consumer-read-confirmed")) != 0 {
				err = errors.New("notification receipt write failed")
			}
			if err == nil {
				_, err = conn.Write([]byte("ack"))
			}
		}
		notified <- err
	}()
	var progress atomic.Int64
	written := make(chan error, 1)
	go func() {
		chunk := bytes.Repeat([]byte("p"), 4096)
		for progress.Load() < patchIDFixtureSize {
			n, err := os.Stdout.Write(chunk)
			progress.Add(int64(n))
			if err != nil {
				written <- err
				return
			}
		}
		written <- nil
	}()
	end := time.NewTimer(time.Until(deadline))
	defer end.Stop()
	var watchdog *time.Timer
	var watchdogC <-chan time.Time
	for {
		select {
		case err := <-notified:
			if err != nil {
				return 70
			}
			// The delivery handshake, not process startup, arms this fixture bound.
			watchdog = time.NewTimer(4 * time.Second)
			defer watchdog.Stop()
			watchdogC = watchdog.C
		case err := <-written:
			outcome := "complete"
			if err != nil {
				if !errors.Is(err, syscall.EPIPE) {
					return 70
				}
				outcome = "epipe"
			}
			r := patchIDFixtureRecord("producer", outcome)
			r.Bytes = progress.Load()
			return patchIDFixtureWrite(root, "producer", r)
		case <-watchdogC:
			r := patchIDFixtureRecord("producer", "watchdog_cleanup")
			r.Bytes = progress.Load()
			return patchIDFixtureWrite(root, "producer", r)
		case <-end.C:
			return 70
		}
	}
}

func patchIDFixtureConsumer(root string, deadline time.Time) int {
	if patchIDFixtureWrite(root, "consumer-start", patchIDFixtureRecord("consumer", "started")) != 0 {
		return 70
	}
	type result struct {
		n   int64
		err error
	}
	read := make(chan result, 1)
	go func() {
		if os.Getenv(patchIDFixtureCase) == "healthy" {
			n, err := io.Copy(io.Discard, os.Stdin)
			read <- result{n, err}
			return
		}
		n, err := io.ReadFull(os.Stdin, make([]byte, 4096))
		read <- result{int64(n), err}
	}()
	end := time.NewTimer(time.Until(deadline))
	defer end.Stop()
	select {
	case got := <-read:
		if got.err != nil {
			return 70
		}
		r := patchIDFixtureRecord("consumer", "complete")
		r.Bytes = got.n
		if os.Getenv(patchIDFixtureCase) == "consumer_failure" {
			conn, err := net.DialTimeout("unix", filepath.Join(root, "notify.sock"), time.Until(deadline))
			if err != nil {
				return 70
			}
			defer conn.Close()
			_ = conn.SetDeadline(deadline)
			if _, err := io.WriteString(conn, patchIDFixtureAck); err != nil {
				return 70
			}
			ack := make([]byte, 3)
			if _, err := io.ReadFull(conn, ack); err != nil || string(ack) != "ack" {
				return 70
			}
			r.Outcome, r.ExitCode = "consumer_failure", 23
			if patchIDFixtureWrite(root, "consumer", r) != 0 {
				return 70
			}
			return 23
		}
		if patchIDFixtureWrite(root, "consumer", r) != 0 {
			return 70
		}
		_, err := fmt.Fprintln(os.Stdout, patchIDFixtureID+" synthetic")
		if err != nil {
			return 70
		}
		return 0
	case <-end.C:
		return 70
	}
}

func patchIDFixtureRecord(role, outcome string) patchIDFixtureReceipt {
	return patchIDFixtureReceipt{
		Role: role, Case: os.Getenv(patchIDFixtureCase), PID: os.Getpid(), ParentPID: os.Getppid(),
		Outcome: outcome, At: time.Now().UTC().Format(time.RFC3339Nano),
	}
}

func patchIDFixtureWrite(root, name string, r patchIDFixtureReceipt) int {
	data, err := json.Marshal(r)
	if err != nil || os.WriteFile(filepath.Join(root, name+".json"), data, 0600) != nil {
		return 70
	}
	return 0
}
