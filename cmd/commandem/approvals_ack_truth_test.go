package main

import (
	"bufio"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/approvals"
)

type approvalAckWire struct {
	message map[string]string
	err     error
}

type approvalAckServer struct {
	socket string
	done   chan struct{}
	wire   approvalAckWire // published before done closes; no test calls in worker
}

func newApprovalAckServer(t *testing.T, reply string) *approvalAckServer {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("this control exercises the Unix approval rendezvous")
	}
	// The socket API has a short pathname ceiling. Use only an owned short
	// directory, resolve /tmp once, and never delete a caller-selected path.
	raw, err := os.MkdirTemp("/tmp", "approval-ack-")
	if err != nil {
		t.Fatal(err)
	}
	root, err := filepath.EvalSymlinks(raw)
	if err != nil {
		_ = os.RemoveAll(raw)
		t.Fatal(err)
	}
	sock := filepath.Join(root, "s.sock")
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: sock, Net: "unix"})
	if err != nil {
		_ = os.RemoveAll(root)
		t.Fatal(err)
	}
	s := &approvalAckServer{socket: sock, done: make(chan struct{})}
	if err := ln.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		_ = ln.Close()
		_ = os.RemoveAll(root)
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = ln.Close()
		select {
		case <-s.done:
			if err := os.RemoveAll(root); err != nil {
				t.Errorf("owned acknowledgment fixture cleanup: %v", err)
			}
		case <-time.After(3 * time.Second):
			// Retain the directory instead of racing deletion against a worker.
			t.Errorf("INSTRUMENT_INVALID: acknowledgment server did not join; retained %s", root)
		}
	})
	go func() {
		defer close(s.done)
		c, err := ln.AcceptUnix()
		if err != nil {
			s.wire.err = err
			return
		}
		defer c.Close()
		if err := c.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
			s.wire.err = err
			return
		}
		line, err := bufio.NewReader(c).ReadBytes('\n')
		if err != nil {
			s.wire.err = err
			return
		}
		if err := json.Unmarshal(line, &s.wire.message); err != nil {
			s.wire.err = err
			return
		}
		if reply != "" {
			_, s.wire.err = c.Write([]byte(reply))
		}
	}()
	return s
}

func (s *approvalAckServer) request(t *testing.T) map[string]string {
	t.Helper()
	select {
	case <-s.done:
		if s.wire.err != nil {
			t.Fatalf("INSTRUMENT_INVALID: owned acknowledgment server: %v", s.wire.err)
		}
		return s.wire.message
	case <-time.After(3 * time.Second):
		t.Fatal("INSTRUMENT_INVALID: acknowledgment request did not finish")
		return nil
	}
}

func TestDeliverDecisionRequiresPositiveAcknowledgment(t *testing.T) {
	for _, tc := range []struct {
		name, reply, reason string
		wantOK              bool
	}{
		{"decision-ok", "{\"decision\":\"ok\"}\n", "", true},
		{"legacy-ok", "{\"ok\":true}\n", "", true},
		{"additive-metadata", "{\"decision\":\"ok\",\"metadata\":\"future-field\"}\n", "", true},
		{"decision-deny", "{\"decision\":\"deny\",\"reason\":\"fixture policy source unavailable\"}\n", "fixture policy source unavailable", false},
		{"legacy-refusal", "{\"ok\":false,\"error\":\"fixture legacy refusal\"}\n", "fixture legacy refusal", false},
		{"malformed", "{not-json}\n", "", false},
		{"empty-object", "{}\n", "", false},
		{"empty-line", "\n", "", false},
		{"empty-eof", "", "", false},
		{"unknown-decision", "{\"decision\":\"maybe\"}\n", "", false},
		{"unrecognized-object", "{\"result\":\"accepted\"}\n", "", false},
		{"deny-conflicts-with-true", "{\"decision\":\"deny\",\"ok\":true,\"reason\":\"fixture deny wins\"}\n", "fixture deny wins", false},
		{"ok-conflicts-with-false", "{\"decision\":\"ok\",\"ok\":false,\"error\":\"fixture refusal wins\"}\n", "fixture refusal wins", false},
		{"ok-conflicts-with-error", "{\"decision\":\"ok\",\"error\":\"fixture conflicting error\"}\n", "fixture conflicting error", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newApprovalAckServer(t, tc.reply)
			err := deliverDecision(s.socket, "owned-request", "allow", "", "owned-nonce", "", "", "cli", time.Second)
			message := s.request(t)
			if message["type"] != "decision" || message["id"] != "owned-request" || message["decision"] != "allow" || message["nonce"] != "owned-nonce" || message["source"] != "cli" {
				t.Fatalf("INSTRUMENT_INVALID: actual request not delivered: %+v", message)
			}
			if tc.wantOK {
				if err != nil {
					t.Errorf("positive acknowledgment refused: %v", err)
				}
			} else if err == nil {
				t.Errorf("NEGATIVE_OR_UNKNOWN_ACK_REPORTED_SUCCESS: reply=%q", tc.reply)
			} else if tc.reason != "" && !strings.Contains(err.Error(), tc.reason) {
				t.Errorf("named server refusal lost: got %q want %q", err, tc.reason)
			}
		})
	}
}

func TestCmdApproveToolReportsOwningGateRefusal(t *testing.T) {
	for _, tc := range []struct {
		name, reply, reason string
		wantOK              bool
	}{
		{"gate-refusal", "{\"decision\":\"deny\",\"reason\":\"fixture grant save refused\"}\n", "fixture grant save refused", false},
		{"legacy-refusal", "{\"ok\":false,\"error\":\"fixture legacy rejected\"}\n", "fixture legacy rejected", false},
		{"healthy-decision", "{\"decision\":\"ok\"}\n", "", true},
		{"healthy-legacy", "{\"ok\":true}\n", "", true},
		{"unknown-result", "{\"decision\":\"maybe\"}\n", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			t.Setenv("COMMANDEM_NO_DOTENV", "1")
			t.Setenv("COMMANDEM_PLUGIN", "")
			t.Setenv("COMMANDEM_AGENT_RUN", "")
			s := newApprovalAckServer(t, tc.reply)
			id := "owned-ack-truth"
			if err := approvals.Write(approvals.Entry{ID: id, Project: "fixture-project", Tool: "Bash", Socket: s.socket, Nonce: "owned-nonce", OwnerPID: os.Getpid()}); err != nil {
				t.Fatal(err)
			}
			code, out, diagnostic := attributionCLIExec(t, "approve-tool", id, "--allow")
			message := s.request(t)
			if message["id"] != id || message["decision"] != "allow" || message["nonce"] != "owned-nonce" {
				t.Fatalf("INSTRUMENT_INVALID: cmdApproveTool did not reach owned gate: %+v", message)
			}
			if tc.wantOK {
				if code != 0 || !strings.Contains(out, "Allowed Bash in fixture-project.") || diagnostic != "" {
					t.Errorf("healthy actual CLI failed: code=%d out=%q diagnostic=%q", code, out, diagnostic)
				}
				return
			}
			if code == 0 || strings.TrimSpace(out) != "" || !strings.Contains(diagnostic, "deliver decision") {
				t.Errorf("GATE_REFUSAL_FALSE_CLI_SUCCESS: code=%d out=%q diagnostic=%q", code, out, diagnostic)
			}
			if tc.reason != "" && !strings.Contains(diagnostic, tc.reason) {
				t.Errorf("named owning-gate refusal missing: got %q want %q", diagnostic, tc.reason)
			}
		})
	}
}
