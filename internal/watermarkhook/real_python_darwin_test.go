//go:build darwin

package watermarkhook

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
)

const realUpstreamManifestSHA = "2911101b50c1778e082f9314cfadda9e03a1fb4224473e2aaeca1b764d555477"
const realUpstreamCommit = "321d93d2efd6a8b26915c5eb5193d9d1701e2c4b"
const realPythonSHA = "5c3ea934d18a7979253ca08ff16151db78a896be29dbc37fd9bf7e7c549593b8"

type realTextCaseEvidence struct {
	Name                 string  `json:"name"`
	Mode                 string  `json:"mode"`
	Target               string  `json:"target"`
	Generation           string  `json:"generation_sha256"`
	Before               string  `json:"before_sha256"`
	After                string  `json:"after_sha256"`
	ReceiverExit         int     `json:"receiver_exit_code"`
	StdoutBytes          int     `json:"stdout_bytes"`
	StderrBytes          int     `json:"stderr_bytes"`
	FixedSummaryMatches  bool    `json:"fixed_summary_matches"`
	ExactBytesMatch      bool    `json:"exact_bytes_match"`
	PermissionsPreserved bool    `json:"permissions_preserved"`
	Seconds              float64 `json:"seconds"`
}

// This opt-in uses actual unmodified upstream source and the production Handle
// runner. It must never fall back to a shell fake, system PATH lookup, installer,
// network detector/service, owner HOME or unsandboxed Python.
func TestWatermarkRealPythonOfflineText(t *testing.T) {
	if os.Getenv("COMMANDEM_WATERMARK_REAL_TEXT_OPT_IN") != "1" {
		t.Skip("explicit offline real-Python fixture opt-in required")
	}
	bundle := os.Getenv("COMMANDEM_WATERMARK_REAL_BUNDLE")
	python := os.Getenv("COMMANDEM_WATERMARK_REAL_PYTHON")
	fixtureRoot := os.Getenv("COMMANDEM_WATERMARK_REAL_FIXTURE_ROOT")
	if _, err := canonicalDirectory(bundle); err != nil {
		t.Fatal("INSTRUMENT_INVALID: exact physical source bundle is required")
	}
	if _, err := canonicalDirectory(fixtureRoot); err != nil || ownedPrivate(fixtureRoot, true) != nil {
		t.Fatal("INSTRUMENT_INVALID: owned private physical fixture root is required")
	}
	entries, err := os.ReadDir(fixtureRoot)
	if err != nil || len(entries) != 0 {
		t.Fatal("INSTRUMENT_INVALID: fixture root must be empty")
	}
	if !sandboxReady() {
		t.Fatal("INSTRUMENT_INVALID: required macOS network-denial sandbox absent")
	}
	interpreter, err := snapshot(python, "python", maxInterpreter)
	if err != nil || interpreter.SHA256 != realPythonSHA || interpreter.Mode&0111 == 0 {
		t.Fatal("INSTRUMENT_INVALID: exact inspected physical Python pin required")
	}
	verifyRealUpstreamSource(t, bundle)
	// Preserve the entire owned fixture on PASS or INVALID, including any
	// UNKNOWN private runtime. No automatic TempDir cleanup masks descendants.
	home := filepath.Join(fixtureRoot, "home")
	state := filepath.Join(fixtureRoot, "state")
	workspace := filepath.Join(fixtureRoot, "workspace")
	temp := filepath.Join(fixtureRoot, "tmp")
	for _, path := range []string{home, state, workspace, temp} {
		if os.Mkdir(path, 0700) != nil {
			t.Fatal("INSTRUMENT_INVALID: isolated fixture directories unavailable")
		}
	}
	for key, value := range map[string]string{"HOME": home, "CFFIXED_USER_HOME": home, "USERPROFILE": home, "COMMANDEM_HOME": state, "COMMANDEM_SUPPORT_DIR": state, "POLARIS_HOME": "", "TMPDIR": temp} {
		t.Setenv(key, value)
	}
	bound, err := Bind(workspace, bundle, python)
	if err != nil || bound.State != "ready" || bound.Mode != "off" {
		t.Fatal("INSTRUMENT_INVALID: inspected real closure did not bind Off")
	}
	ordinary := []byte("ordinary fixture text\n")
	marked := []byte("alpha\u200bbeta\n")
	cleaned := []byte("alphabeta\n")
	opaque := []byte{0x00, 0xff, 0x10, 0x80}
	for name, body := range map[string][]byte{"ordinary.txt": ordinary, "marked.txt": marked, "opaque.bin": opaque} {
		if os.WriteFile(filepath.Join(workspace, name), body, 0600) != nil {
			t.Fatal("INSTRUMENT_INVALID: bounded synthetic targets unavailable")
		}
	}
	cases := []struct {
		name, mode, target, summary string
		before, after               []byte
	}{
		{"ordinary_check", "check", "ordinary.txt", "Watermark check completed: no actionable findings in this scanner's supported checks.", ordinary, ordinary},
		{"marked_check", "check", "marked.txt", "Watermark check completed: actionable findings were detected. The file was not modified.", marked, marked},
		{"marked_clean", "clean", "marked.txt", "Watermark clean attempt completed. Re-read the file before further edits; removal of every mark is not guaranteed.", marked, cleaned},
		{"post_clean_check", "check", "marked.txt", "Watermark check completed: no actionable findings in this scanner's supported checks.", cleaned, cleaned},
		{"opaque_skip", "check", "opaque.bin", "Watermark check skipped: the pinned scanner does not support this file.", opaque, opaque},
	}
	var evidence []realTextCaseEvidence
	for _, tc := range cases {
		// Mode changes issue a fresh generation. Capture its exact private config
		// before calling the production receiver; do not invoke Python directly.
		status, err := SetMode(workspace, tc.mode)
		if err != nil || status.State != "ready" {
			t.Fatal("INSTRUMENT_INVALID: explicit fixture mode not delivered")
		}
		cfg, raw, path, err := readConfig(workspace)
		if err != nil || cfg.Python.SHA256 != realPythonSHA || cfg.DriverSHA256 != digest([]byte(driverSource)) || len(cfg.Files) != 43 {
			t.Fatal("INSTRUMENT_INVALID: expected real runtime pins not delivered")
		}
		file := filepath.Join(workspace, tc.target)
		before, err := os.ReadFile(file)
		if err != nil || !reflect.DeepEqual(before, tc.before) {
			t.Fatal("INSTRUMENT_INVALID: exact precondition bytes differ")
		}
		beforeInfo, err := os.Lstat(file)
		if err != nil || !beforeInfo.Mode().IsRegular() {
			t.Fatal("INSTRUMENT_INVALID: fixture target identity unavailable")
		}
		payload, _ := json.Marshal(map[string]any{"hook_event_name": "PostToolUse", "tool_name": "Write", "cwd": workspace, "tool_input": map[string]string{"file_path": file, "content": "FIXTURE_CONTENT_FIELD_MUST_BE_DROPPED"}, "tool_response": map[string]bool{"success": true}})
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		start := time.Now()
		result := Handle(ctx, workspace, path, digest(raw), strings.NewReader(string(payload)))
		cancel()
		elapsed := time.Since(start)
		after, readErr := os.ReadFile(file)
		afterInfo, statErr := os.Lstat(file)
		var response struct {
			SystemMessage string `json:"systemMessage"`
			Hook          struct {
				Event   string `json:"hookEventName"`
				Context string `json:"additionalContext"`
			} `json:"hookSpecificOutput"`
		}
		decoder := json.NewDecoder(strings.NewReader(result.Stdout))
		decoder.DisallowUnknownFields()
		fixed := decoder.Decode(&response) == nil && decoder.Decode(new(any)) == io.EOF && response.SystemMessage == tc.summary && response.Hook.Event == "PostToolUse" && response.Hook.Context == tc.summary
		bytesMatch := readErr == nil && reflect.DeepEqual(after, tc.after)
		permissions := statErr == nil && afterInfo.Mode().IsRegular() && afterInfo.Mode().Perm() == beforeInfo.Mode().Perm()
		evidence = append(evidence, realTextCaseEvidence{Name: tc.name, Mode: tc.mode, Target: tc.target, Generation: digest(raw), Before: digest(before), After: digest(after), ReceiverExit: result.ExitCode, StdoutBytes: len(result.Stdout), StderrBytes: len(result.Stderr), FixedSummaryMatches: fixed, ExactBytesMatch: bytesMatch, PermissionsPreserved: permissions, Seconds: elapsed.Seconds()})
		record := map[string]any{"schema_version": 1, "scope": "production Handle with pinned real Python/upstream; no provider", "source_manifest_sha256": realUpstreamManifestSHA, "upstream_commit": realUpstreamCommit, "python_sha256": cfg.Python.SHA256, "bundle_pin_sha256": cfg.BundleSHA256, "driver_sha256": cfg.DriverSHA256, "cases": evidence}
		encoded, _ := json.MarshalIndent(record, "", "  ")
		if os.WriteFile(filepath.Join(fixtureRoot, "OBSERVED.json"), append(encoded, '\n'), 0600) != nil {
			t.Fatal("INSTRUMENT_INVALID: content-free case evidence unavailable")
		}
		if result.ExitCode != 0 || result.Stderr != "" || len(result.Stdout) > 2048 || !fixed || !bytesMatch || !permissions || elapsed > 14*time.Second {
			t.Fatalf("REAL_TEXT_CRITERION_FAILED: %s; bounded metadata retained in owned fixture", tc.name)
		}
		if tc.mode == "check" && (!os.SameFile(beforeInfo, afterInfo) || !beforeInfo.ModTime().Equal(afterInfo.ModTime())) {
			t.Fatalf("REAL_TEXT_CHECK_MUTATED_TARGET: %s", tc.name)
		}
	}
	expected := []string{"marked.txt", "opaque.bin", "ordinary.txt"}
	entries, err = os.ReadDir(workspace)
	if err != nil {
		t.Fatal("INSTRUMENT_INVALID: final fixture census unreadable")
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	if !reflect.DeepEqual(names, expected) {
		t.Fatal("REAL_TEXT_UNEXPECTED_SIDECAR: cleaner left an unexpected file")
	}
	entries, err = os.ReadDir(temp)
	if err != nil || len(entries) != 0 {
		t.Fatal("INSTRUMENT_INVALID: real runtime closure/cleanup is UNKNOWN; preserve fixture")
	}
	verifyRealUpstreamSource(t, bundle)
	t.Log("REAL_TEXT_COHORT_CLOSED: exact five outcomes, actual production receiver, fixed summaries and exact byte oracles; no provider claim")
}

func verifyRealUpstreamSource(t *testing.T, bundle string) {
	t.Helper()
	manifestPath := filepath.Join(bundle, "SOURCE.json")
	manifestPin, err := snapshot(manifestPath, "SOURCE.json", maxConfig)
	if err != nil || manifestPin.SHA256 != realUpstreamManifestSHA {
		t.Fatal("INSTRUMENT_INVALID: inspected source manifest pin differs")
	}
	reader, err := openReadNoFollow(manifestPath)
	if err != nil {
		t.Fatal("INSTRUMENT_INVALID: source manifest unreadable")
	}
	raw, readErr := io.ReadAll(io.LimitReader(reader, maxConfig+1))
	_ = reader.Close()
	if readErr != nil || len(raw) > maxConfig || digest(raw) != realUpstreamManifestSHA {
		t.Fatal("INSTRUMENT_INVALID: source manifest changed during bounded read")
	}
	var manifest struct {
		Commit string `json:"commit"`
		Files  []struct {
			Path  string `json:"path"`
			SHA   string `json:"sha256"`
			Bytes int64  `json:"bytes"`
		} `json:"files"`
		License string `json:"license_sha256"`
	}
	if json.Unmarshal(raw, &manifest) != nil || manifest.Commit != realUpstreamCommit || len(manifest.Files) != 43 {
		t.Fatal("INSTRUMENT_INVALID: source census/commit differs")
	}
	seen := map[string]bool{}
	var total int64
	for _, entry := range manifest.Files {
		if seen[entry.Path] || !strings.HasPrefix(entry.Path, "service/scripts/") || filepath.IsAbs(entry.Path) || filepath.ToSlash(filepath.Clean(entry.Path)) != entry.Path || hasDotDot(entry.Path) {
			t.Fatal("INSTRUMENT_INVALID: source manifest path is not confined")
		}
		seen[entry.Path] = true
		path := filepath.Join(bundle, filepath.FromSlash(entry.Path))
		p, err := snapshot(path, entry.Path, maxClosureFile)
		if err != nil || p.SHA256 != entry.SHA || p.Size != entry.Bytes {
			t.Fatal("INSTRUMENT_INVALID: immutable upstream member differs")
		}
		total += p.Size
	}
	pins, _, err := closure(bundle)
	if err != nil || len(pins) != 43 || total != 817923 {
		t.Fatal("INSTRUMENT_INVALID: full scripts closure differs")
	}
	license, err := snapshot(filepath.Join(bundle, "LICENSE"), "LICENSE", 65536)
	if err != nil || license.SHA256 != manifest.License {
		t.Fatal("INSTRUMENT_INVALID: source license pin differs")
	}
	// No raw source, target bytes, Python output or payload content is logged.
}
