//go:build darwin || linux

package swarmmerge

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Fake classifications enter the actual subprocess runners after Wait. These
// tests do not claim to synthesize a physical EPERM or kernel lifecycle cause.
func TestSiblingGroupPostWaitProcessControls(t *testing.T) {
	for _, runner := range []string{"guard", "branch"} {
		t.Run(runner, func(t *testing.T) {
			for _, tc := range []struct {
				name, body, reason string
				calls              int
			}{
				{"unknown_then_absent", "printf 1234", "", 2},
				{"immediate_absent", "printf 1234", "", 1},
				{"initial_present", "printf 1234", "owned_group_not_absent", 1},
				{"unknown_then_present", "printf 1234", "owned_group_not_absent", 2},
				{"persistent_unknown", "printf 1234", "owned_group_not_absent", 0},
				{"canceled_before_absent", "printf 1234", "command_canceled", 2},
				{"bounded_overflow", "printf 12345", "output_limit", 1},
				{"known_nonzero", "printf 1234; exit 7", "", 1},
				{"unknown_then_absent_nonzero", "printf 1234; exit 7", "", 2},
			} {
				t.Run(tc.name, func(t *testing.T) {
					root := t.TempDir()
					receipt := filepath.Join(root, "synthetic-child-pid")
					quoted := "'" + strings.ReplaceAll(receipt, "'", "'\\''") + "'"
					body := "printf '%s\\n' \"$$\" > " + quoted + "\n" + tc.body + "\n"
					// A private real shell writes its identity before finite stdout/exit.
					// Commands remain admitted object reads; the fake executable ignores argv.
					ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
					defer cancel()
					var probes []int
					probe := func(pid int) string {
						probes = append(probes, pid)
						switch tc.name {
						case "unknown_then_absent", "unknown_then_absent_nonzero":
							if len(probes) == 1 {
								return "unknown"
							}
							return "absent"
						case "initial_present":
							return "present"
						case "unknown_then_present":
							if len(probes) == 1 {
								return "unknown"
							}
							if len(probes) == 2 {
								return "present"
							}
							return "absent"
						case "persistent_unknown":
							return "unknown"
						case "canceled_before_absent":
							if len(probes) == 1 {
								return "unknown"
							}
							cancel()
							return "absent"
						default:
							return "absent"
						}
					}
					var pid int
					var started, waited, exitKnown bool
					var exit int
					var data []byte
					var reason string
					var read int64
					if runner == "guard" {
						limits := committedGuardLimits
						g := guardGit{root, guardScriptBinary(t, body), limits}
						r := g.runWithGroupProbe(ctx, 4, probe, "cat-file", "-t", strings.Repeat("a", 40))
						pid, started, waited, data, reason, read = r.startedPID, r.startedPID > 0, r.waited, r.data, r.reason, r.read
					} else {
						limits := branchObserverLimits
						g := branchGit{root, branchFakeBinary(t, body), limits}
						r := g.runWithGroupProbe(ctx, 4, probe, "rev-parse", "--show-toplevel")
						pid, started, waited, data, reason, read = r.pid, r.started, r.waited, r.data, r.reason, r.read
						exitKnown, exit = r.exitKnown, r.exit
					}
					if pid <= 0 || !started || !waited {
						t.Fatalf("instrument_invalid: direct child not started and waited: pid=%d started=%v waited=%v", pid, started, waited)
					}
					if !awaitGuardGroupAbsent(pid, 2*time.Second) {
						t.Fatal("instrument_invalid: exact owned process group cleanup not established")
					}
					raw, err := os.ReadFile(receipt)
					if err != nil {
						t.Fatal("instrument_invalid: actual child receipt missing")
					}
					receiptPID, err := strconv.Atoi(strings.TrimSpace(string(raw)))
					if err != nil || receiptPID != pid {
						t.Fatal("instrument_invalid: receipt does not bind actual started child")
					}
					if len(probes) == 0 {
						t.Fatal("instrument_invalid: post-Wait callback not delivered")
					}
					for _, probed := range probes {
						if probed != pid {
							t.Fatal("instrument_invalid: callback escaped exact started/waited PID")
						}
					}
					wantReason := tc.reason
					if strings.HasSuffix(tc.name, "nonzero") && runner == "guard" {
						wantReason = "command_failed"
					}
					if reason != wantReason {
						t.Fatalf("post-Wait classification: reason=%q want=%q calls=%d", reason, wantReason, len(probes))
					}
					if tc.calls > 0 && len(probes) != tc.calls {
						t.Fatalf("post-Wait callback path not delivered: calls=%d want=%d", len(probes), tc.calls)
					}
					if len(data) > 4 {
						t.Fatal("bounded stdout capture exceeded limit")
					}
					if reason != "" {
						if len(data) != 0 {
							t.Fatal("refused metadata exposed partial stdout")
						}
					} else if string(data) != "1234" {
						t.Fatalf("admitted metadata changed: %q", data)
					}
					if tc.name == "bounded_overflow" {
						if read < 5 {
							t.Fatal("overflow control did not deliver excess stdout")
						}
					} else if read != 4 {
						t.Fatalf("finite stdout accounting changed: %d", read)
					}
					if runner == "branch" && tc.name != "bounded_overflow" && tc.name != "canceled_before_absent" {
						wantExit := 0
						if strings.HasSuffix(tc.name, "nonzero") {
							wantExit = 7
						}
						if !exitKnown || exit != wantExit {
							t.Fatalf("known branch exit changed: known=%v exit=%d want=%d", exitKnown, exit, wantExit)
						}
					}
					t.Logf("SIBLING_POSTWAIT_CONTROL runner=%s mode=%s exact_started_waited_pid=true probes=%d reason=%s retained_bytes=%d owned_group_absent=true", runner, tc.name, len(probes), reason, len(data))
				})
			}
		})
	}
}
