package setupstate

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

const awsIdentityFixture777 = `{"UserId":"SYNTHETIC_USER_CANARY","Account":"SYNTHETIC_ACCOUNT_CANARY","Arn":"SYNTHETIC_ARN_CANARY"}`

func TestAWSIdentityObservedShape(t *testing.T) {
	observed := AWSStatusEvidence{State: "observed", Reason: "aws_identity_response_observed"}
	for _, tc := range []struct{ name, input string }{
		{"canonical", awsIdentityFixture777},
		{"case_alias", `{"userid":"U","ACCOUNT":"A","aRn":"R"}`},
		{"escaped_single", `{"User\u0049d":"U","Account":"A","Arn":"R"}`},
		{"future_fields", `{"UserId":"U","Account":"A","Arn":"R","future":{"Token":"TOKEN_CANARY"}}`},
		{"repeated_unknown", `{"UserId":"U","Account":"A","Arn":"R","future":1,"future":2}`},
		{"minimal_not_arn_validator", `{"UserId":"U","Account":"A","Arn":"R"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseAWSIdentity([]byte(tc.input))
			if got != observed {
				t.Fatalf("want authored observation, got %+v", got)
			}
			data, err := json.Marshal(got)
			if err != nil || string(data) != `{"state":"observed","reason":"aws_identity_response_observed"}` {
				t.Fatal("evidence must contain exactly two authored fields")
			}
		})
	}
}

func TestAWSIdentityRejectsAmbiguousOrInvalidShape(t *testing.T) {
	for _, tc := range []struct{ name, input string }{
		{"empty", ""}, {"null_root", "null"}, {"array_root", "[]"}, {"empty_object", "{}"},
		{"missing_user", `{"Account":"A","Arn":"R"}`},
		{"missing_account", `{"UserId":"U","Arn":"R"}`},
		{"missing_arn", `{"UserId":"U","Account":"A"}`},
		{"null_user", `{"UserId":null,"Account":"A","Arn":"R"}`},
		{"numeric_account", `{"UserId":"U","Account":1,"Arn":"R"}`},
		{"object_arn", `{"UserId":"U","Account":"A","Arn":{}}`},
		{"empty_user", `{"UserId":"","Account":"A","Arn":"R"}`},
		{"whitespace_account", `{"UserId":"U","Account":" \t\n","Arn":"R"}`},
		{"empty_arn", `{"UserId":"U","Account":"A","Arn":""}`},
		{"literal_user_duplicate", `{"UserId":"U","UserId":"V","Account":"A","Arn":"R"}`},
		{"escaped_account_duplicate", `{"UserId":"U","Account":"A","Acc\u006funt":"B","Arn":"R"}`},
		{"case_arn_duplicate", `{"UserId":"U","Account":"A","Arn":"R","ARN":"S"}`},
		{"duplicate_null_then_string", `{"UserId":null,"userid":"U","Account":"A","Arn":"R"}`},
		{"trailing_object", awsIdentityFixture777 + `{}`},
		{"trailing_junk", awsIdentityFixture777 + `broken`},
		{"malformed", `{"UserId":"U",`},
		{"invalid_utf8", string([]byte{'{', '"', 0xff, '"', ':', '1', '}'})},
		{"oversized", strings.Repeat(" ", maxProbeOutput+1) + awsIdentityFixture777},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ParseAWSIdentity([]byte(tc.input)); got != awsUnknown("aws_status_invalid") {
				t.Fatalf("want invalid unknown, got %+v", got)
			}
		})
	}
}

func TestAWSIdentityExactOutputSizeBoundary(t *testing.T) {
	base := `{"UserId":"U","Account":"A","Arn":"R","future":""}`
	padding := maxProbeOutput - len(base)
	input := strings.Replace(base, `"future":""`, `"future":"`+strings.Repeat("x", padding)+`"`, 1)
	if len(input) != maxProbeOutput || ParseAWSIdentity([]byte(input)).State != "observed" {
		t.Fatal("exact admitted byte boundary refused")
	}
	if got := ParseAWSIdentity([]byte(input + " ")); got != awsUnknown("aws_status_invalid") {
		t.Fatal("one byte beyond limit must be invalid")
	}
}

type awsFake777 struct {
	runner                         AWSProbeRunner
	home, receipt, pid, ready, env string
}

func makeAWSFake777(t *testing.T, mode, output string) awsFake777 {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("Unix fake process instrument; no Windows runtime claim")
	}
	root := t.TempDir()
	home := filepath.Join(root, "home")
	config := filepath.Join(home, "config")
	if err := os.MkdirAll(config, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(config, "synthetic-sentinel"), []byte("unchanged private fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	bin, data := filepath.Join(root, "owned-probe"), filepath.Join(root, "output")
	f := awsFake777{home: home, receipt: filepath.Join(root, "argv"), pid: filepath.Join(root, "pid"), ready: filepath.Join(root, "ready"), env: filepath.Join(root, "env")}
	script := `#!/bin/sh
printf '%s\n' "$@" > "$AWS_FAKE_ARGV"
printf '%s\n' "$$" > "$AWS_FAKE_PID"
printf '%s\n' "$HOME" "$AWS_CONFIG_FILE" > "$AWS_FAKE_ENV"
printf 'started\n' > "$AWS_FAKE_READY"
printf 'SYNTHETIC_STDERR_CANARY\n' >&2
case "$AWS_FAKE_MODE" in
  slow) while :; do :; done ;;
  stdin) if IFS= read -r line; then exit 19; fi ;;
esac
/bin/cat "$AWS_FAKE_OUTPUT"
if [ "$AWS_FAKE_MODE" = nonzero ]; then exit 17; fi
`
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(data, []byte(output), 0600); err != nil {
		t.Fatal(err)
	}
	f.runner = AWSProbeRunner{ExplicitVerify: true, Binary: bin, Env: []string{
		"HOME=" + home, "COMMANDEM_HOME=" + filepath.Join(home, "support"), "AWS_CONFIG_FILE=" + filepath.Join(config, "not-read"),
		"AWS_FAKE_MODE=" + mode, "AWS_FAKE_OUTPUT=" + data, "AWS_FAKE_ARGV=" + f.receipt,
		"AWS_FAKE_PID=" + f.pid, "AWS_FAKE_READY=" + f.ready, "AWS_FAKE_ENV=" + f.env,
	}}
	return f
}

func awsAssertWaited777(t *testing.T, pidfile string) {
	t.Helper()
	raw, err := os.ReadFile(pidfile)
	if err != nil {
		t.Fatal("instrument invalid: no exact child PID receipt")
	}
	if err := exec.Command("/bin/kill", "-0", strings.TrimSpace(string(raw))).Run(); err == nil {
		t.Fatal("instrument inconclusive: PID remains present after Wait")
	}
}

func TestAWSProbeExactCommandAndOutcome(t *testing.T) {
	for _, tc := range []struct{ name, mode, output, state, reason string }{
		{"observed", "normal", awsIdentityFixture777, "observed", "aws_identity_response_observed"},
		{"empty", "normal", `{}`, "unknown", "aws_status_invalid"},
		{"malformed", "normal", `{`, "unknown", "aws_status_invalid"},
		{"nonzero_admitted_shape", "nonzero", awsIdentityFixture777, "unknown", "aws_probe_failed"},
		{"overflow", "normal", strings.Repeat("x", maxProbeOutput+1), "unknown", "aws_status_invalid"},
		{"utf8", "normal", string([]byte{0xff}), "unknown", "aws_status_invalid"},
		{"stdin_closed", "stdin", awsIdentityFixture777, "observed", "aws_identity_response_observed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := makeAWSFake777(t, tc.mode, tc.output)
			before := setupTreeDigest777(t, f.home, "")
			got := f.runner.Probe(context.Background())
			if got != (AWSStatusEvidence{State: tc.state, Reason: tc.reason}) {
				t.Fatalf("evidence=%+v", got)
			}
			raw, err := os.ReadFile(f.receipt)
			if err != nil || string(raw) != "sts\nget-caller-identity\n--output\njson\n--no-cli-pager\n--no-cli-auto-prompt\n" {
				t.Fatal("instrument invalid: exact literal argv not delivered")
			}
			wantEnv := f.home + "\n" + filepath.Join(f.home, "config", "not-read") + "\n"
			if data, err := os.ReadFile(f.env); err != nil || string(data) != wantEnv {
				t.Fatal("instrument invalid: explicit private environment not delivered")
			}
			if !reflect.DeepEqual(before, setupTreeDigest777(t, f.home, "")) {
				t.Fatal("protected private fixture tree changed")
			}
			awsAssertWaited777(t, f.pid)
			data, _ := json.Marshal(got)
			if bytes.Contains(data, []byte("CANARY")) || bytes.Contains(data, []byte(f.home)) {
				t.Fatal("private output escaped")
			}
		})
	}
}

func TestAWSProbeExplicitAdmissionNeverLaunches(t *testing.T) {
	f := makeAWSFake777(t, "normal", awsIdentityFixture777)
	before := setupTreeDigest777(t, f.home, "")
	f.runner.ExplicitVerify = false
	got := f.runner.Probe(context.Background())
	if got != awsUnknown("aws_verify_not_requested") {
		t.Errorf("not-requested evidence changed: %+v", got)
	}
	for _, receipt := range []string{f.receipt, f.pid, f.env, f.ready} {
		if _, err := os.Stat(receipt); !os.IsNotExist(err) {
			t.Error("unrequested runner launched the exact owned fake")
		}
	}
	if !reflect.DeepEqual(before, setupTreeDigest777(t, f.home, "")) {
		t.Fatal("unrequested runner changed private tree")
	}
}

func TestAWSProbeUnavailableAndPrecancelledNeverLaunch(t *testing.T) {
	f := makeAWSFake777(t, "normal", awsIdentityFixture777)
	for _, tc := range []struct {
		name string
		edit func(*AWSProbeRunner)
	}{
		{"empty_binary", func(r *AWSProbeRunner) { r.Binary = "" }},
		{"relative_binary", func(r *AWSProbeRunner) { r.Binary = "owned-probe" }},
		{"nil_environment", func(r *AWSProbeRunner) { r.Env = nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := f.runner
			tc.edit(&r)
			if got := r.Probe(context.Background()); got != awsUnknown("aws_probe_unavailable") {
				t.Fatalf("evidence=%+v", got)
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := f.runner.Probe(ctx); got != awsUnknown("aws_probe_cancelled") {
		t.Fatalf("evidence=%+v", got)
	}
	if _, err := os.Stat(f.receipt); !os.IsNotExist(err) {
		t.Fatal("unavailable or pre-cancelled runner launched")
	}
	if got := (AWSProbeRunner{ExplicitVerify: true, Binary: filepath.Join(t.TempDir(), "absent"), Env: []string{}}).Probe(context.Background()); got != awsUnknown("aws_probe_failed") {
		t.Fatalf("failed Start evidence=%+v", got)
	}
}

func TestAWSProbeCancellationAndDeadline(t *testing.T) {
	for _, mode := range []string{"cancel", "deadline"} {
		t.Run(mode, func(t *testing.T) {
			f := makeAWSFake777(t, "slow", "")
			before := setupTreeDigest777(t, f.home, "")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if mode == "cancel" {
				if err := exec.Command("/usr/bin/mkfifo", f.ready).Run(); err != nil {
					t.Fatal(err)
				}
				reader, err := os.OpenFile(f.ready, os.O_RDWR, 0600)
				if err != nil {
					t.Fatal(err)
				}
				done := make(chan struct{})
				go func() {
					defer close(done)
					var witness [8]byte
					if _, err := reader.Read(witness[:]); err == nil {
						cancel()
					}
				}()
				defer func() { reader.Close(); <-done }()
			} else {
				f.runner.Timeout = time.Second
			}
			want := "aws_probe_cancelled"
			if mode == "deadline" {
				want = "aws_probe_timeout"
			}
			got := f.runner.Probe(ctx)
			if got != awsUnknown(want) {
				t.Fatalf("evidence=%+v", got)
			}
			if _, err := os.Stat(f.receipt); err != nil {
				t.Fatal("instrument invalid: cancellation preceded child start")
			}
			if mode == "deadline" {
				if raw, err := os.ReadFile(f.ready); err != nil || string(raw) != "started\n" {
					t.Fatal("instrument invalid: deadline preceded start witness")
				}
			}
			awsAssertWaited777(t, f.pid)
			if !reflect.DeepEqual(before, setupTreeDigest777(t, f.home, "")) {
				t.Fatal("protected private tree changed")
			}
		})
	}
}

func ExampleAWSStatusEvidence() {
	data, _ := json.Marshal(AWSStatusEvidence{State: "observed", Reason: "aws_identity_response_observed"})
	fmt.Println(string(data))
	// Output: {"state":"observed","reason":"aws_identity_response_observed"}
}
