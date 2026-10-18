//go:build darwin || linux

package platformimport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/privacy"
)

// A private observational source overlay calls this test-only observer. No
// installed or committed production code refers to it. Capture never decides
// whether the original factory or predicate continues.
var archiveModeDeliveryObserver func(string, os.FileInfo)

type archiveModeObservation struct {
	Stage       string `json:"stage"`
	GoMode      uint32 `json:"go_mode"`
	NativeMode  uint32 `json:"native_mode"`
	UID         uint32 `json:"uid"`
	GID         uint32 `json:"gid"`
	Device      uint64 `json:"device"`
	Inode       uint64 `json:"inode"`
	ProcessUID  int    `json:"process_uid"`
	ProcessEUID int    `json:"process_euid"`
	ProcessGID  int    `json:"process_gid"`
	ProcessEGID int    `json:"process_egid"`
	Error       string `json:"error,omitempty"`
}

func archiveModeObserve(stage string, info os.FileInfo) archiveModeObservation {
	o := archiveModeObservation{Stage: stage, ProcessUID: os.Getuid(), ProcessEUID: os.Geteuid(), ProcessGID: os.Getgid(), ProcessEGID: os.Getegid()}
	if info == nil {
		o.Error = "observation_info_unavailable"
		return o
	}
	o.GoMode = uint32(info.Mode())
	s, ok := info.Sys().(*syscall.Stat_t)
	if !ok || s == nil {
		o.Error = "observation_native_stat_unavailable"
		return o
	}
	o.NativeMode, o.UID, o.GID = uint32(s.Mode), s.Uid, s.Gid
	o.Device, o.Inode = uint64(s.Dev), uint64(s.Ino)
	return o
}

func archiveModeStatDisagrees(o archiveModeObservation) bool {
	return o.Error == "" && ((o.GoMode&uint32(os.ModeSetgid) != 0) != (o.NativeMode&uint32(syscall.S_ISGID) != 0) ||
		(o.GoMode&uint32(os.ModeSticky) != 0) != (o.NativeMode&uint32(syscall.S_ISVTX) != 0))
}

type archiveModeArm struct {
	Label             string                   `json:"label"`
	Requested         uint32                   `json:"requested_go_mode"`
	Observations      []archiveModeObservation `json:"observations"`
	Errors            []string                 `json:"errors"`
	CaptureGrade      string                   `json:"capture_grade"`
	PolicyGrade       string                   `json:"policy_grade"`
	APIInvoked        bool                     `json:"api_invoked"`
	ErrorCode         string                   `json:"api_error_code"`
	Receipt           ArchiveSetupReceipt      `json:"receipt"`
	Before            any                      `json:"before_tree,omitempty"`
	After             any                      `json:"after_tree,omitempty"`
	OriginalUnchanged bool                     `json:"original_unchanged"`
	BaseBefore        archiveModeObservation   `json:"base_before"`
	BaseAfter         archiveModeObservation   `json:"base_after"`
	HealthyOneLeaf    bool                     `json:"healthy_exact_one_leaf"`
}

type archiveModeCapture struct {
	Meaning         string           `json:"meaning"`
	Kind            string           `json:"kind"`
	InstrumentValid bool             `json:"instrument_valid"`
	Mask            string           `json:"explicit_mask"`
	ActualMask      int              `json:"observed_mask"`
	Arms            []archiveModeArm `json:"arms"`
	StopUnknown     bool             `json:"stop_unknown"`
}

// Reports are immutable; the parent writes a separate join record after Wait.
func archiveModeWriteCapture(t *testing.T, path string, value any) {
	t.Helper()
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil || len(data) > 256<<10 {
		t.Fatal("bounded private capture unavailable")
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		t.Fatal("exclusive private capture unavailable")
	}
	_, writeErr := f.Write(append(data, '\n'))
	closeErr := f.Close()
	if writeErr != nil || closeErr != nil {
		t.Fatal("private capture write failed")
	}
}

func archiveModeReportDir() (string, error) {
	if os.Getenv("CM_SETGID_DIAGNOSTIC") != "1" {
		return "", errors.New("diagnostic_not_opted_in")
	}
	path := os.Getenv("CM_SETGID_REPORT_DIR")
	if !filepath.IsAbs(path) {
		return "", errors.New("report_directory_not_absolute")
	}
	info, err := os.Lstat(path)
	if err != nil || info == nil || info.Mode() != os.ModeDir|0700 {
		return "", errors.New("report_directory_not_private")
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != uint32(os.Getuid()) {
		return "", errors.New("report_directory_not_owned")
	}
	return path, nil
}

type archiveModeOutput struct {
	sync.Mutex
	data  []byte
	count int
}

func (w *archiveModeOutput) Write(p []byte) (int, error) {
	w.Lock()
	defer w.Unlock()
	w.count += len(p)
	if len(w.data) < 64<<10 {
		n := min(len(p), (64<<10)-len(w.data))
		w.data = append(w.data, p[:n]...)
	}
	return len(p), nil
}

// The ordinary suite does not launch a diagnostic or infer a policy verdict.
func TestArchiveSetupModeDeliveryCapture(t *testing.T) {
	if os.Getenv("CM_SETGID_DIAGNOSTIC") != "1" {
		t.Skip("explicit private diagnostic only; no capture or permission verdict")
	}
	archiveModeRunCapture(t, "mask", []string{"022", "077"})
}
func TestArchiveSetupModeDeliveryGroupContrast(t *testing.T) {
	if os.Getenv("CM_SETGID_DIAGNOSTIC") != "1" {
		t.Skip("explicit private group-delivery diagnostic only")
	}
	archiveModeRunCapture(t, "group", []string{"022"})
}
func archiveModeRunCapture(t *testing.T, kind string, masks []string) {
	t.Helper()
	reports, err := archiveModeReportDir()
	if err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal("test executable unavailable")
	}
	for _, mask := range masks {
		path := filepath.Join(reports, kind+"-"+mask+".json")
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		child := exec.CommandContext(ctx, self, "-test.run=^TestArchiveSetupModeDeliveryChild$", "-test.timeout=20s")
		child.WaitDelay = 100 * time.Millisecond
		child.Env = append(os.Environ(), "CM_SETGID_CHILD_MASK="+mask, "CM_SETGID_CHILD_KIND="+kind, "CM_SETGID_CHILD_REPORT="+path)
		output := &archiveModeOutput{}
		child.Stdout, child.Stderr = output, output
		if err := child.Start(); err != nil {
			cancel()
			t.Fatal("owned capture child start failed")
		}
		waitErr := child.Wait()
		timedOut := ctx.Err() != nil
		cancel()
		absentErr := syscall.Kill(child.Process.Pid, 0)
		absent := errors.Is(absentErr, syscall.ESRCH)
		joined := struct {
			PID         int  `json:"owned_pid"`
			Waited      bool `json:"waited"`
			PIDAbsent   bool `json:"pid_absent_esrch"`
			TimedOut    bool `json:"timed_out"`
			OutputBytes int  `json:"output_bytes"`
			ChildExit   int  `json:"child_exit"`
		}{child.Process.Pid, true, absent, timedOut, output.count, child.ProcessState.ExitCode()}
		archiveModeWriteCapture(t, filepath.Join(reports, kind+"-"+mask+"-join.json"), joined)
		if waitErr != nil || timedOut || !absent || output.count > 64<<10 {
			t.Fatal("owned capture child join invalid; no policy verdict")
		}
		f, err := os.Open(path)
		if err != nil {
			t.Fatal("owned capture child report missing")
		}
		data, readErr := io.ReadAll(io.LimitReader(f, (256<<10)+1))
		closeErr := f.Close()
		if readErr != nil || closeErr != nil || len(data) > 256<<10 {
			t.Fatal("bounded report read invalid")
		}
		var result archiveModeCapture
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.DisallowUnknownFields()
		if dec.Decode(&result) != nil || dec.Decode(new(any)) != io.EOF || result.Mask != mask || result.Kind != kind || !result.InstrumentValid {
			t.Fatal("capture instrument INVALID; consult immutable report")
		}
		if result.StopUnknown {
			t.Fatal("UNKNOWN_STOP native/Go disagreement; no later arms admitted")
		}
		expected := []string{"healthy", "parent_setgid", "parent_sticky", "group_write"}
		if kind == "group" {
			expected = []string{"inherited_healthy", "inherited_setgid", "matching_healthy", "matching_setgid"}
		}
		if len(result.Arms) != len(expected) || result.ActualMask != map[string]int{"022": 022, "077": 077}[mask] {
			t.Fatal("arm labels or mask INVALID")
		}
		for i, label := range expected {
			if result.Arms[i].Label != label {
				t.Fatal("arm label INVALID")
			}
		}
		t.Logf("kind=%s mask=%s arms=%d CAPTURE_ONLY=true", kind, mask, len(result.Arms))
	}
}

func TestArchiveSetupModeDeliveryChild(t *testing.T) {
	maskText := os.Getenv("CM_SETGID_CHILD_MASK")
	if maskText == "" {
		t.Skip("owned capture helper only; not a platform permission verdict")
	}
	if _, err := archiveModeReportDir(); err != nil {
		t.Fatal(err)
	}
	kind := os.Getenv("CM_SETGID_CHILD_KIND")
	if kind != "mask" && kind != "group" {
		t.Fatal("invalid diagnostic kind")
	}
	mask, err := strconv.ParseUint(maskText, 8, 9)
	if err != nil || maskText != "022" && maskText != "077" {
		t.Fatal("invalid private child mask")
	}
	old := syscall.Umask(int(mask))
	defer syscall.Umask(old)
	actual := syscall.Umask(int(mask))
	result := archiveModeCapture{Meaning: "Go PASS means capture only; per-arm grades control interpretation", Mask: maskText, ActualMask: actual, Kind: kind, InstrumentValid: actual == int(mask)}
	defer func() {
		archiveModeWriteCapture(t, os.Getenv("CM_SETGID_CHILD_REPORT"), result)
		if !result.InstrumentValid {
			t.Error("capture instrument invalid")
		}
	}()
	defer func() { archiveModeDeliveryObserver = nil }()
	type armSpec struct {
		label      string
		mode       os.FileMode
		bad        bool
		matchGroup bool
	}
	arms := []armSpec{{"healthy", 0700, false, false}, {"parent_setgid", os.ModeSetgid | 0700, true, false}, {"parent_sticky", os.ModeSticky | 0700, true, false}, {"group_write", 0770, true, false}}
	if kind == "group" {
		arms = []armSpec{{"inherited_healthy", 0700, false, false}, {"inherited_setgid", os.ModeSetgid | 0700, true, false}, {"matching_healthy", 0700, false, true}, {"matching_setgid", os.ModeSetgid | 0700, true, true}}
	}
	for _, arm := range arms {
		a := archiveModeArm{Label: arm.label, Requested: uint32(arm.mode), CaptureGrade: "CAPTURED", PolicyGrade: "NOT_GRADED"}
		archiveModeDeliveryObserver = func(stage string, info os.FileInfo) {
			if len(a.Observations) >= 64 {
				if len(a.Errors) == 0 {
					a.Errors = append(a.Errors, "observation_overflow")
				}
				return
			}
			a.Observations = append(a.Observations, archiveModeObserve(stage, info))
		}
		base := archiveFSRoot(t)
		baseInfo, statErr := os.Lstat(base)
		a.BaseBefore = archiveModeObserve("base_before", baseInfo)
		if statErr != nil {
			a.Errors = append(a.Errors, "base_stat_failed")
		}
		if arm.matchGroup {
			if os.Chown(base, -1, os.Getegid()) != nil {
				a.Errors = append(a.Errors, "owned_base_group_preparation_refused")
			}
		}
		baseInfo, statErr = os.Lstat(base)
		a.BaseAfter = archiveModeObserve("base_after", baseInfo)
		if statErr != nil || a.BaseBefore.Error != "" || a.BaseAfter.Error != "" || a.BaseBefore.UID != uint32(os.Getuid()) || a.BaseBefore.GoMode != uint32(os.ModeDir|0700) || a.BaseAfter.GoMode != uint32(os.ModeDir|0700) || a.BaseBefore.UID != a.BaseAfter.UID || a.BaseBefore.Device != a.BaseAfter.Device || a.BaseBefore.Inode != a.BaseAfter.Inode || (arm.matchGroup && a.BaseAfter.GID != uint32(os.Getegid())) {
			a.Errors = append(a.Errors, "owned_base_group_identity_invalid")
		}
		if len(a.Errors) > 0 {
			a.CaptureGrade = "INVALID_GROUP_PREPARATION"
			result.InstrumentValid = false
			result.Arms = append(result.Arms, a)
			return
		}
		parent := filepath.Join(base, "parent")
		archiveSetupDirectory(t, parent, arm.mode)
		info, statErr := os.Lstat(parent)
		if statErr != nil {
			info = nil
		}
		pre := archiveModeObserve("immediate_pre_api", info)
		archiveModeDeliveryObserver("immediate_pre_api", info)
		before := archiveFSTree(t, base)
		a.Before = before
		for _, o := range a.Observations {
			if archiveModeStatDisagrees(o) {
				a.CaptureGrade, a.PolicyGrade = "UNKNOWN_NATIVE_GO_MODE_DISAGREEMENT", "NOT_GRADED"
				result.StopUnknown = true
			}
		}
		if !result.StopUnknown {
			a.APIInvoked = true
			a.Receipt, err = SetupArchiveRoot(context.Background(), filepath.Join(parent, "archive"), privacy.ModeStandard)
			var refusal *ValidationError
			if err != nil {
				a.ErrorCode = "unexpected_error_type"
				if errors.As(err, &refusal) {
					a.ErrorCode = refusal.Code
				}
			}
		}
		after := archiveFSTree(t, base)
		a.After = after
		a.OriginalUnchanged = reflect.DeepEqual(a.Before, a.After)
		withoutLeaf := maps.Clone(after)
		delete(withoutLeaf, "parent/archive")
		a.HealthyOneLeaf = len(after) == len(before)+1 && after["parent/archive"].Mode == os.ModeDir|0700 && reflect.DeepEqual(before, withoutLeaf)
		stages := map[string][]archiveModeObservation{}
		for _, o := range a.Observations {
			stages[o.Stage] = append(stages[o.Stage], o)
			if o.Error != "" {
				a.Errors = append(a.Errors, o.Error)
			}
			if archiveModeStatDisagrees(o) {
				a.CaptureGrade, a.PolicyGrade = "UNKNOWN_NATIVE_GO_MODE_DISAGREEMENT", "NOT_GRADED"
				result.StopUnknown = true
			}
		}
		if !result.StopUnknown {
			if len(stages["post_mkdir"]) != 1 || len(stages["post_chmod"]) != 1 || len(stages["immediate_pre_api"]) != 1 || len(stages["predicate_entry"]) == 0 || len(a.Errors) != 0 {
				a.CaptureGrade = "INVALID_OBSERVATION"
				result.InstrumentValid = false
			} else if first := stages["predicate_entry"][0]; pre.Device != first.Device || pre.Inode != first.Inode || pre.GoMode != first.GoMode || pre.NativeMode != first.NativeMode || pre.UID != first.UID || pre.GID != first.GID {
				a.CaptureGrade = "INVALID_PREDICATE_IDENTITY"
				result.InstrumentValid = false
			} else if pre.GoMode != uint32(os.ModeDir|arm.mode) {
				a.CaptureGrade = "INVALID_FIXTURE_DELIVERY"
			} else {
				first := stages["predicate_entry"][0]
				if pre.Device != first.Device || pre.Inode != first.Inode || pre.GoMode != first.GoMode || pre.NativeMode != first.NativeMode {
					a.CaptureGrade = "INVALID_PREDICATE_IDENTITY"
					result.InstrumentValid = false
				} else if arm.bad {
					if a.ErrorCode == "storage_mode" && !a.Receipt.Created && !a.Receipt.Ready && a.OriginalUnchanged {
						a.PolicyGrade = "PASS_DELIVERED_UNSAFE_REFUSAL"
					} else {
						a.PolicyGrade = "FAIL_DELIVERED_UNSAFE_REFUSAL"
					}
				} else if err == nil && a.Receipt.Created && a.Receipt.Ready && a.HealthyOneLeaf {
					a.PolicyGrade = "PASS_DELIVERED_HEALTHY_CREATION"
				} else {
					a.PolicyGrade = "FAIL_DELIVERED_HEALTHY_CREATION"
				}
			}
		}
		for stage := range stages {
			if stage != "post_mkdir" && stage != "post_chmod" && stage != "immediate_pre_api" && stage != "predicate_entry" {
				result.InstrumentValid = false
				a.Errors = append(a.Errors, "unexpected_observer_stage")
			}
		}
		if len(stages["post_mkdir"]) != 1 || stages["post_mkdir"][0].GID != a.BaseAfter.GID || (arm.matchGroup && stages["post_mkdir"][0].GID != uint32(os.Getegid())) {
			result.InstrumentValid = false
			a.Errors = append(a.Errors, "group_not_delivered_to_parent")
		}
		if a.PolicyGrade == "FAIL_DELIVERED_UNSAFE_REFUSAL" || a.PolicyGrade == "FAIL_DELIVERED_HEALTHY_CREATION" {
			result.InstrumentValid = false
		}
		result.Arms = append(result.Arms, a)
		if result.StopUnknown {
			return
		}
	}
	if kind == "group" && len(result.Arms) == 4 {
		if result.Arms[0].BaseAfter.GID == result.Arms[2].BaseAfter.GID || result.Arms[1].BaseAfter.GID == result.Arms[3].BaseAfter.GID {
			result.InstrumentValid = false
			result.Arms[3].Errors = append(result.Arms[3].Errors, "NOT_DISCRIMINATING_GROUP_IDENTITY")
		}
	}
}

type archiveModeSyntheticInfo struct {
	os.FileInfo
	mode os.FileMode
}

func (info archiveModeSyntheticInfo) Mode() os.FileMode { return info.mode }

func TestArchiveSetupModeDeliveryPredicateControl(t *testing.T) {
	info, err := os.Lstat(archiveFSRoot(t))
	if err != nil {
		t.Fatal("private predicate fixture unavailable")
	}
	for _, arm := range []struct {
		name string
		mode os.FileMode
		bad  bool
	}{{"healthy", os.ModeDir | 0700, false}, {"setgid", os.ModeDir | os.ModeSetgid | 0700, true}, {"sticky", os.ModeDir | os.ModeSticky | 0700, true}, {"group_write", os.ModeDir | 0770, true}} {
		t.Run(arm.name, func(t *testing.T) {
			err := archiveSetupParentInfo(archiveModeSyntheticInfo{FileInfo: info, mode: arm.mode})
			if arm.bad {
				expectArchiveFSError(t, err, "mode")
			} else if err != nil {
				t.Fatal("healthy copied native ownership failed the predicate")
			}
		})
	}
}
