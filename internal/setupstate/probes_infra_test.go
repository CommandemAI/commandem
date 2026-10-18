package setupstate

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

func ghFixture(state string) string {
	return `{"hosts":{"github.example":[{"active":true,"host":"github.example","state":"` + state + `","login":"private@example.invalid","token":"ghp-SYNTHETIC-CANARY","error":"private failure text"}]}}`
}

func TestGHStatusEvidence(t *testing.T) {
	for _, tc := range []struct{ name, input, state, reason string }{
		{"healthy", ghFixture("success"), "ok", "gh_active_status_success"},
		{"empty", `{"hosts":{}}`, "needs_setup", "gh_no_configured_hosts"},
		{"error", ghFixture("error"), "unknown", "gh_active_status_error"},
		{"timeout", ghFixture("timeout"), "unknown", "gh_active_status_timeout"},
		{"inactive_error", `{"hosts":{"x":[{"active":false,"host":"x","state":"error"},{"active":true,"host":"x","state":"success"}]}}`, "ok", "gh_active_status_success"},
		{"future_unknown_duplicate", `{"future":1,"future":2,"hosts":{"x":[{"active":true,"host":"x","state":"success","extra":1,"extra":2}]}}`, "ok", "gh_active_status_success"},
		{"single_case_alias", `{"HOSTS":{"x":[{"ACTIVE":true,"HOST":"x","STATE":"success"}]}}`, "ok", "gh_active_status_success"},
		{"multiple_success", `{"hosts":{"x":[{"active":true,"host":"x","state":"success"}],"X":[{"active":true,"host":"X","state":"success"}]}}`, "ok", "gh_active_status_success"},
		{"mixed_timeout", `{"hosts":{"x":[{"active":true,"host":"x","state":"success"}],"y":[{"active":true,"host":"y","state":"timeout"}]}}`, "unknown", "gh_active_status_timeout"},
		{"mixed_error_precedence", `{"hosts":{"x":[{"active":true,"host":"x","state":"timeout"}],"y":[{"active":true,"host":"y","state":"error"}]}}`, "unknown", "gh_active_status_error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseGHStatus([]byte(tc.input))
			if got != (GHStatusEvidence{State: tc.state, Reason: tc.reason}) {
				t.Fatalf("evidence=%+v", got)
			}
			data, _ := json.Marshal(got)
			for _, secret := range []string{"private@", "SYNTHETIC", "failure text", "github.example"} {
				if strings.Contains(string(data), secret) {
					t.Fatal("input content escaped")
				}
			}
		})
	}
}

func TestGHStatusInvalidShapes(t *testing.T) {
	good := ghFixture("success")
	cases := map[string]string{
		"missing": "{}", "root_null": "null", "root_array": "[]", "hosts_null": `{"hosts":null}`, "hosts_array": `{"hosts":[]}`, "empty_hostname": `{"hosts":{"":[]}}`, "empty_list": `{"hosts":{"x":[]}}`, "null_list": `{"hosts":{"x":null}}`,
		"trailing": good + ` {}`, "unknown_state": ghFixture("new"), "missing_active": `{"hosts":{"x":[{"host":"x","state":"success"}]}}`, "null_active": strings.Replace(good, `"active":true`, `"active":null`, 1), "string_active": strings.Replace(good, `"active":true`, `"active":"true"`, 1), "no_active": strings.Replace(good, `"active":true`, `"active":false`, 1), "wrong_host": strings.Replace(good, `"host":"github.example"`, `"host":"other"`, 1), "missing_host": strings.Replace(good, `"host":"github.example",`, "", 1), "null_state": strings.Replace(good, `"state":"success"`, `"state":null`, 1), "missing_state": strings.Replace(good, `"state":"success",`, "", 1), "wrong_state_type": strings.Replace(good, `"state":"success"`, `"state":true`, 1),
		"duplicate_active": strings.Replace(good, `"active":true`, `"active":false,"active":true`, 1), "case_active": strings.Replace(good, `"active":true`, `"ACTIVE":false,"active":true`, 1), "escaped_active": strings.Replace(good, `"active":true`, `"\u0061ctive":false,"active":true`, 1), "duplicate_host": strings.Replace(good, `"host":`, `"host":"other","host":`, 1), "duplicate_state": strings.Replace(good, `"state":`, `"state":"error","state":`, 1),
		"duplicate_hosts": `{"hosts":{},"HOSTS":{}}`, "escaped_hosts": `{"hosts":{},"\u0068osts":{}}`, "duplicate_hostmap": `{"hosts":{"x":[],"x":[]}}`, "escaped_hostmap": `{"hosts":{"x":[],"\u0078":[]}}`,
		"two_active": `{"hosts":{"x":[{"active":true,"host":"x","state":"success"},{"active":true,"host":"x","state":"success"}]}}`, "inactive_invalid_active": `{"hosts":{"x":[{"active":true,"host":"x","state":"success"},{"active":null}]}}`, "inactive_duplicate": `{"hosts":{"x":[{"active":true,"host":"x","state":"success"},{"active":false,"state":"error","STATE":"success"}]}}`, "utf8": good + string([]byte{0xff}), "oversized": good + strings.Repeat(" ", maxProbeOutput),
	}
	for name, input := range cases {
		t.Run(name, func(t *testing.T) {
			if got := ParseGHStatus([]byte(input)); got != ghUnknown("gh_status_invalid") {
				t.Fatalf("evidence=%+v", got)
			}
		})
	}
	t.Run("exact_size_boundary", func(t *testing.T) {
		input := good + strings.Repeat(" ", maxProbeOutput-len(good))
		if got := ParseGHStatus([]byte(input)); got.State != "ok" {
			t.Fatalf("evidence=%+v", got)
		}
	})
}

func ghFake777(t *testing.T, mode, output string) (GHProbeRunner, string, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fake executable instrument; pure parser coverage is portable")
	}
	root := t.TempDir()
	home := filepath.Join(root, "home")
	if err := os.Mkdir(home, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "settings-canary"), []byte("unchanged"), 0600); err != nil {
		t.Fatal(err)
	}
	bin, receipt := filepath.Join(root, "fake-gh"), filepath.Join(root, "received")
	script := `#!/bin/sh
printf '%s\n' "$@" > "$GH_RECEIPT"
printf '%s\n' "$$" > "$GH_PID"
case "$GH_MODE" in
 slow) printf 'started\n' > "$GH_READY"; exec /bin/sleep 30 ;;
 nonzero) printf '%s' "$GH_OUTPUT"; printf 'ghp-STDERR-CANARY' >&2; exit 7 ;;
 *) printf '%s' "$GH_OUTPUT"; printf 'ghp-STDERR-CANARY' >&2 ;;
esac
`
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	env := []string{"HOME=" + home, "COMMANDEM_HOME=" + filepath.Join(home, "support"), "GH_MODE=" + mode, "GH_OUTPUT=" + output, "GH_RECEIPT=" + receipt, "GH_PID=" + filepath.Join(root, "pid"), "GH_READY=" + filepath.Join(root, "ready")}
	return GHProbeRunner{Binary: bin, Env: env}, home, receipt
}

func TestGHProbeExactCommandAndOutcome(t *testing.T) {
	for _, tc := range []struct{ name, mode, output, state, reason string }{
		{"healthy", "healthy", ghFixture("success"), "ok", "gh_active_status_success"},
		{"zero_exit_error", "healthy", ghFixture("error"), "unknown", "gh_active_status_error"},
		{"no_hosts", "healthy", `{"hosts":{}}`, "needs_setup", "gh_no_configured_hosts"},
		{"nonzero_healthy", "nonzero", ghFixture("success"), "unknown", "gh_probe_failed"},
		{"overflow", "healthy", strings.Repeat("x", maxProbeOutput+1), "unknown", "gh_status_invalid"},
		{"invalid_utf8", "healthy", string([]byte{0xff}), "unknown", "gh_status_invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, home, receipt := ghFake777(t, tc.mode, tc.output)
			before := setupTreeDigest777(t, home, "")
			got := r.Probe(context.Background())
			if got != (GHStatusEvidence{State: tc.state, Reason: tc.reason}) {
				t.Fatalf("evidence=%+v", got)
			}
			raw, err := os.ReadFile(receipt)
			if err != nil {
				t.Fatal("instrument invalid: no started child witness")
			}
			if string(raw) != "auth\nstatus\n--json\nhosts\n--active\n" {
				t.Fatal("wrong free-status argv")
			}
			if !reflect.DeepEqual(before, setupTreeDigest777(t, home, "")) {
				t.Fatal("private home changed")
			}
			ghAssertReaped777(t, filepath.Join(filepath.Dir(receipt), "pid"))
			data, _ := json.Marshal(got)
			if strings.Contains(string(data), "CANARY") || strings.Contains(string(data), home) {
				t.Fatal("private output escaped")
			}
		})
	}
}

func ghAssertReaped777(t *testing.T, pidfile string) {
	t.Helper()
	raw, err := os.ReadFile(pidfile)
	if err != nil {
		t.Fatal("instrument invalid: no direct-child pid receipt")
	}
	// kill -0 only checks existence; it never sends a signal to the child or a
	// possibly reused PID. A present PID makes this receipt inconclusive.
	if err := exec.Command("/bin/kill", "-0", strings.TrimSpace(string(raw))).Run(); err == nil {
		t.Fatal("instrument inconclusive: exact child PID still present")
	}
}

func TestGHProbeCancellationAndDeadline(t *testing.T) {
	for _, mode := range []string{"cancel", "deadline"} {
		t.Run(mode, func(t *testing.T) {
			r, home, receipt := ghFake777(t, "slow", "")
			before := setupTreeDigest777(t, home, "")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			// A named pipe supplies an event-driven launch witness before cancellation.
			ready := filepath.Join(filepath.Dir(receipt), "ready")
			if mode == "cancel" {
				if err := exec.Command("/usr/bin/mkfifo", ready).Run(); err != nil {
					t.Fatal(err)
				}
				reader, err := os.OpenFile(ready, os.O_RDWR, 0600)
				if err != nil {
					t.Fatal(err)
				}
				done := make(chan struct{})
				go func() {
					defer close(done)
					var b [8]byte
					if _, err := reader.Read(b[:]); err == nil {
						cancel()
					}
				}()
				defer func() { reader.Close(); <-done }()
			} else {
				r.Timeout = time.Second
			}
			got := r.Probe(ctx)
			reason := "gh_probe_cancelled"
			if mode == "deadline" {
				reason = "gh_probe_timeout"
			}
			if got != ghUnknown(reason) {
				t.Fatalf("evidence=%+v", got)
			}
			if _, err := os.Stat(receipt); err != nil {
				t.Fatal("instrument invalid: fake never started")
			}
			if mode == "deadline" {
				if raw, err := os.ReadFile(ready); err != nil || string(raw) != "started\n" {
					t.Fatal("instrument invalid: deadline preceded startup")
				}
			}
			ghAssertReaped777(t, filepath.Join(filepath.Dir(receipt), "pid"))
			if !reflect.DeepEqual(before, setupTreeDigest777(t, home, "")) {
				t.Fatal("private home changed")
			}
		})
	}
}

func TestGHProbeUnavailableAndFailedLaunch(t *testing.T) {
	for _, r := range []GHProbeRunner{{}, {Binary: "/unavailable", Env: nil}, {Binary: "gh", Env: []string{}}} {
		if got := r.Probe(context.Background()); got != ghUnknown("gh_probe_unavailable") {
			t.Fatalf("evidence=%+v", got)
		}
	}
	if got := (GHProbeRunner{Binary: "/unavailable", Env: []string{}}).Probe(context.Background()); got != ghUnknown("gh_probe_failed") {
		t.Fatalf("evidence=%+v", got)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := (GHProbeRunner{}).Probe(ctx); got != ghUnknown("gh_probe_cancelled") {
		t.Fatalf("evidence=%+v", got)
	}
}
