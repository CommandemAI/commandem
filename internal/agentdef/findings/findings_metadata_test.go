package findings

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The same test executable is a finite fake Git transport. In the overflow
// arm it cannot spawn actual Git until the entire prefix has been written;
// matching asserts that stage was never reached before cancellation.
func init() {
	if os.Getenv("COMMANDEM_FINDINGS_META_HELPER") != "1" {
		return
	}
	split := 0
	for i, s := range os.Args {
		if s == "--" {
			split = i + 1
			break
		}
	}
	if split == 0 {
		os.Exit(91)
	}
	args := os.Args[split:]
	isAnchor := len(args) > 4 && args[0] == "-C" && args[2] == "rev-parse" && args[3] == "--verify"
	if isAnchor {
		marker := os.Getenv("META_STAGE_MARKER")
		if os.WriteFile(marker, []byte("prefix_started\n"), 0600) != nil {
			os.Exit(92)
		}
		n, err := strconv.Atoi(os.Getenv("META_PADDING_BYTES"))
		if err != nil || n < 0 || n > 8*1024*1024 {
			os.Exit(93)
		}
		if written, err := os.Stdout.Write([]byte(strings.Repeat(" ", n))); err != nil || written != n {
			os.Exit(94)
		}
		if os.WriteFile(marker+".complete", []byte("prefix_complete\n"), 0600) != nil {
			os.Exit(95)
		}
	}
	c := exec.Command(os.Getenv("META_REAL_GIT"), args...)
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	err := c.Run()
	if err != nil {
		if e, ok := err.(*exec.ExitError); ok {
			os.Exit(e.ExitCode())
		}
		os.Exit(96)
	}
	if isAnchor {
		if os.WriteFile(os.Getenv("META_STAGE_MARKER")+".delegated", []byte("real_git_waited\n"), 0600) != nil {
			os.Exit(97)
		}
	}
	os.Exit(0)
}

func TestValidateAtHEADMetadataCapturePolicy(t *testing.T) {
	for _, tc := range []struct {
		name      string
		bytes     int
		wantLimit bool
	}{
		{"small_padding_healthy", 64, false},
		{"flood_prefix_refuses", 4 * 1024 * 1024, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newLocationFixture(t)
			binary, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			bin := t.TempDir()
			marker := filepath.Join(bin, "stage")
			script := "#!/bin/sh\nexec \"$META_TEST_BINARY\" -- \"$@\"\n"
			if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			for k, v := range map[string]string{"PATH": bin + string(os.PathListSeparator) + os.Getenv("PATH"), "COMMANDEM_FINDINGS_META_HELPER": "1", "META_TEST_BINARY": binary, "META_REAL_GIT": f.binary, "META_STAGE_MARKER": marker, "META_PADDING_BYTES": strconv.Itoa(tc.bytes)} {
				t.Setenv(k, v)
			}
			got, err := ValidateAtHEAD(context.Background(), f.dir, []Finding{{File: "regular.go", Line: 1, Grade: GradeConfirmed, Detail: "real fixture"}})
			started, e := os.ReadFile(marker)
			if e != nil || string(started) != "prefix_started\n" {
				t.Fatalf("instrument invalid: prefix transport not reached: %q %v", started, e)
			}
			complete, eComplete := os.ReadFile(marker + ".complete")
			delegated, eDelegated := os.ReadFile(marker + ".delegated")
			t.Logf("producer_padding_bytes=%d all_valid=%t error=%v prefix_complete=%t actual_Git_waited=%t", tc.bytes, AllValid(got), err, eComplete == nil, eDelegated == nil)
			if tc.wantLimit {
				if err == nil || got != nil {
					if err != nil || !AllValid(got) || string(complete) != "prefix_complete\n" || string(delegated) != "real_git_waited\n" {
						t.Fatalf("instrument invalid: non-limit legacy outcome without complete real delivery: valid=%t err=%v complete=%q delegated=%q", AllValid(got), err, complete, delegated)
					}
					t.Errorf("metadata beyond1MiB must not produce a finding verdict: valid=%t error=%v", AllValid(got), err)
					return
				}
				if !strings.Contains(err.Error(), "metadata capture limit exceeded") {
					t.Fatalf("instrument invalid: refused for another reason: %v", err)
				}
				if !os.IsNotExist(eComplete) || !os.IsNotExist(eDelegated) {
					t.Fatalf("instrument invalid: canceled producer reached child-spawn stage: %q %q %v %v", complete, delegated, eComplete, eDelegated)
				}
			} else {
				if err != nil || !AllValid(got) || string(complete) != "prefix_complete\n" || string(delegated) != "real_git_waited\n" {
					t.Fatalf("healthy delegated real Git: valid=%t error=%v complete=%q delegated=%q", AllValid(got), err, complete, delegated)
				}
			}
		})
	}
}

// Finite same-binary commands avoid a shell's child/wait behavior in the
// direct-command capture boundary tests. No descendant guarantee is tested.
func init() {
	if len(os.Args) < 3 || os.Args[1] != "--findings-capture-helper" {
		return
	}
	switch os.Args[2] {
	case "empty":
		os.Exit(0)
	case "bytes":
		if len(os.Args) != 4 {
			os.Exit(98)
		}
		n, err := strconv.Atoi(os.Args[3])
		if err != nil || n < 0 || n > 2*maxMetadataBytes {
			os.Exit(98)
		}
		if written, err := os.Stdout.Write(bytes.Repeat([]byte("x"), n)); err != nil || written != n {
			os.Exit(97)
		}
	case "partial-failure":
		_, _ = os.Stdout.Write([]byte("complete-looking-prefix"))
		os.Exit(8)
	case "exact":
		_, _ = os.Stdout.Write([]byte("abcd"))
	case "stderr":
		_, _ = os.Stderr.Write(bytes.Repeat([]byte("x"), 2*maxMetadataBytes))
	default:
		os.Exit(99)
	}
	os.Exit(0)
}

func TestMetadataCaptureWriterBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name           string
		local, report  int64
		chunks         []string
		want           string
		received, left int64
		over           bool
	}{
		{"exact", 4, 10, []string{"ab", "cd"}, "abcd", 4, 6, false},
		{"crossing_chunk", 4, 10, []string{"ab", "cdef"}, "abcd", 6, 6, true},
		{"report_exact", 10, 3, []string{"abc"}, "abc", 3, 0, false},
		{"report_plus_one", 10, 3, []string{"abcd"}, "abc", 4, 0, true},
		{"zero_empty", 4, 0, []string{""}, "", 0, 0, false},
		{"zero_nonempty", 4, 0, []string{"a"}, "", 1, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			remaining := tc.report
			local := tc.local
			if remaining < local {
				local = remaining
			}
			canceled := false
			c := metadataCapture{left: local, reportLeft: &remaining, cancel: func() { canceled = true }}
			var err error
			for _, chunk := range tc.chunks {
				_, err = c.Write([]byte(chunk))
				if err != nil {
					break
				}
			}
			if string(c.data) != tc.want || c.received != tc.received || remaining != tc.left || c.exceeded != tc.over || canceled != tc.over || errors.Is(err, errMetadataCaptureLimit) != tc.over {
				t.Fatalf("data=%q received=%d remaining=%d over=%t canceled=%t err=%v", c.data, c.received, remaining, c.exceeded, canceled, err)
			}
		})
	}
}

func TestMetadataCaptureDirectCommandOutcomes(t *testing.T) {
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name      string
		allowance int64
		mode      string
		fail      bool
	}{
		{"exact", 4, "exact", false}, {"plus_one", 3, "exact", true},
		{"zero_empty", 0, "empty", false}, {"zero_nonempty", 0, "exact", true},
		{"partial_nonzero", 64, "partial-failure", true}, {"discard_stderr", 0, "stderr", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			left := tc.allowance
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			out, err := captureMetadata(ctx, &left, binary, "--findings-capture-helper", tc.mode)
			if (err != nil) != tc.fail || tc.fail && out != nil {
				t.Fatalf("out=%q err=%v", out, err)
			}
			if tc.name == "exact" && (string(out) != "abcd" || left != 0) {
				t.Fatal(string(out), left)
			}
			if (tc.name == "plus_one" || tc.name == "zero_nonempty") && !errors.Is(err, errMetadataCaptureLimit) {
				t.Fatal(err)
			}
			if tc.name == "partial_nonzero" && left != 64-int64(len("complete-looking-prefix")) {
				t.Fatal("failed read not charged", left)
			}
		})
	}
	t.Run("start_failure", func(t *testing.T) {
		left := int64(10)
		out, err := captureMetadata(context.Background(), &left, filepath.Join(t.TempDir(), "missing"))
		if out != nil || err == nil || left != 10 {
			t.Fatal(out, err, left)
		}
	})
	t.Run("pre_cancel", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		left := int64(10)
		out, err := captureMetadata(ctx, &left, binary, "--findings-capture-helper", "exact")
		if out != nil || !errors.Is(err, context.Canceled) || left != 10 {
			t.Fatal(out, err, left)
		}
	})
	for _, allowance := range []*int64{nil, func() *int64 { x := int64(-1); return &x }()} {
		out, err := captureMetadata(context.Background(), allowance, binary, "--findings-capture-helper", "exact")
		if out != nil || err == nil {
			t.Fatal("invalid allowance accepted", out, err)
		}
	}
}

func TestMetadataCaptureSharesReportAllowance(t *testing.T) {
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	left := int64(4)
	first, err := captureMetadata(context.Background(), &left, binary, "--findings-capture-helper", "exact")
	if err != nil || string(first) != "abcd" || left != 0 {
		t.Fatal(first, err, left)
	}
	empty, err := captureMetadata(context.Background(), &left, binary, "--findings-capture-helper", "empty")
	if err != nil || len(empty) != 0 || left != 0 {
		t.Fatal(empty, err, left)
	}
	next, err := captureMetadata(context.Background(), &left, binary, "--findings-capture-helper", "exact")
	if next != nil || !errors.Is(err, errMetadataCaptureLimit) || left != 0 {
		t.Fatal(next, err, left)
	}
}

func TestMetadataCaptureRealGitSharedObservations(t *testing.T) {
	f := newLocationFixture(t)
	left := int64(maxReportMetadataBytes)
	revision, err := resolveHEADCommit(context.Background(), f.dir, &left)
	if err != nil {
		t.Fatal(err)
	}
	anchorBytes := int64(len(revision) + 1)
	if left != maxReportMetadataBytes-anchorBytes {
		t.Fatal("anchor not charged", left)
	}
	reason, err := classifyHEADLocation(context.Background(), f.dir, revision, "regular.go", &left)
	if err != nil || reason != "" {
		t.Fatal(reason, err)
	}
	treeBytes := int64(len(fmt.Sprintf("100644 blob %s\tregular.go%c", f.git("rev-parse", "HEAD:regular.go"), byte(0))))
	if left != maxReportMetadataBytes-anchorBytes-treeBytes {
		t.Fatal("tree not shared", left, treeBytes)
	}
	exact := anchorBytes + treeBytes
	_, err = resolveHEADCommit(context.Background(), f.dir, &exact)
	if err != nil {
		t.Fatal(err)
	}
	reason, err = classifyHEADLocation(context.Background(), f.dir, revision, "regular.go", &exact)
	if err != nil || reason != "" || exact != 0 {
		t.Fatal(reason, err, exact)
	}
	short := anchorBytes + treeBytes - 1
	_, err = resolveHEADCommit(context.Background(), f.dir, &short)
	if err != nil {
		t.Fatal(err)
	}
	reason, err = classifyHEADLocation(context.Background(), f.dir, revision, "regular.go", &short)
	if reason != "" || !errors.Is(err, errMetadataCaptureLimit) || short != 0 {
		t.Fatal(reason, err, short)
	}
}

func TestMetadataCaptureActualPolicyCeilings(t *testing.T) {
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Run("per_command_exact_and_plus_one", func(t *testing.T) {
		for _, n := range []int{maxMetadataBytes, maxMetadataBytes + 1} {
			left := int64(maxReportMetadataBytes)
			out, err := captureMetadata(context.Background(), &left, binary, "--findings-capture-helper", "bytes", strconv.Itoa(n))
			if n == maxMetadataBytes {
				if err != nil || len(out) != maxMetadataBytes {
					t.Fatal(len(out), err)
				}
			} else if out != nil || !errors.Is(err, errMetadataCaptureLimit) {
				t.Fatal(len(out), err)
			}
			if left != maxReportMetadataBytes-maxMetadataBytes {
				t.Fatal("wrong charged prefix", left)
			}
		}
	})
	t.Run("four_mebibyte_shared_ledger", func(t *testing.T) {
		left := int64(maxReportMetadataBytes)
		for i := 0; i < 4; i++ {
			out, err := captureMetadata(context.Background(), &left, binary, "--findings-capture-helper", "bytes", strconv.Itoa(maxMetadataBytes))
			if err != nil || len(out) != maxMetadataBytes || left != maxReportMetadataBytes-int64((i+1)*maxMetadataBytes) {
				t.Fatal(i, len(out), left, err)
			}
		}
		out, err := captureMetadata(context.Background(), &left, binary, "--findings-capture-helper", "empty")
		if err != nil || len(out) != 0 || left != 0 {
			t.Fatal(len(out), err, left)
		}
		out, err = captureMetadata(context.Background(), &left, binary, "--findings-capture-helper", "bytes", "1")
		if out != nil || !errors.Is(err, errMetadataCaptureLimit) || left != 0 {
			t.Fatal(len(out), err, left)
		}
	})
}
