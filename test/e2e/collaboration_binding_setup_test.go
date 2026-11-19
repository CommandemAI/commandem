package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/privacy"
)

// These tests drive the real binary, with available fake providers rather
// than an empty PATH. An accidental provider dispatch would leave a sentinel
// and fail. No live account, registry, application or note is used.
type bindingSetupCLI struct {
	t       *testing.T
	c       *cli
	support string
	dir     string
	tools   string
	request collabsync.LocalMarkdownBindingSetupRequest
}

type bindingSetupCLIResponse struct {
	SchemaVersion int                                         `json:"schema_version"`
	Action        collabsync.SurfaceAction                    `json:"action"`
	Plan          *collabsync.LocalMarkdownBindingSetupPlan   `json:"local_markdown_setup_plan"`
	Result        *collabsync.LocalMarkdownBindingSetupResult `json:"local_markdown_setup"`
}

func newBindingSetupCLI(t *testing.T) *bindingSetupCLI {
	t.Helper()
	c := newCLI(t)
	f := &bindingSetupCLI{t: t, c: c, support: filepath.Join(c.home, "support"), dir: filepath.Join(c.home, "destination"), tools: filepath.Join(c.home, "tools")}
	for _, dir := range []string{f.dir, f.tools} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	f.write(filepath.Join(f.dir, "existing-note.md"), []byte("private-note-body-canary\n"))
	for _, tool := range []string{"claude", "codex", "gemini", "gh", "curl", "wget", "ollama", "git", "open", "osascript"} {
		path := filepath.Join(f.tools, tool)
		// The shell itself is absolute, and printf is a shell builtin. No
		// provider executable or external utility is called by this fixture.
		if err := os.WriteFile(path, []byte("#!/bin/sh\nprintf 'invoked\\n' >> \"$HOME/provider-called\"\nexit 97\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		check := exec.Command("/bin/sh", "-c", `command -v "$1"`, "binding-setup-path-check", tool)
		check.Env = f.env()
		out, err := check.Output()
		if err != nil || strings.TrimSpace(string(out)) != path {
			t.Fatalf("fake %s is not actually available on the tested PATH: %v", tool, err)
		}
	}
	f.noProvider()
	f.request = collabsync.LocalMarkdownBindingSetupRequest{
		SchemaVersion: collabsync.LocalMarkdownBindingSetupSchemaVersion,
		BindingID:     "standalone-folder", Account: "explicit-local-account", Profile: "Explicit Profile",
		ProjectID: "unregistered-project", Directory: f.dir,
		PrivacyMode: privacy.ModeStandard, Acknowledged: true,
	}
	return f
}

func (f *bindingSetupCLI) env() []string {
	return []string{"HOME=" + f.c.home, "PATH=" + f.tools, "COMMANDEM_HOME=" + f.support,
		// Claude discovery otherwise prefers a machine-global absolute path.
		"COMMANDEM_CLAUDE_BIN=" + filepath.Join(f.tools, "claude")}
}

func (f *bindingSetupCLI) write(path string, raw []byte) {
	f.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		f.t.Fatal(err)
	}
}

func bindingSetupJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func (f *bindingSetupCLI) run(stdin []byte, args ...string) (string, string, int) {
	f.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binPath, args...)
	cmd.Env, cmd.Stdin = f.env(), bytes.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if ctx.Err() != nil {
		f.t.Fatalf("CLI did not finish its bounded metadata operation: %v", ctx.Err())
	}
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		f.t.Fatal(err)
	}
	f.noProvider()
	return stdout.String(), stderr.String(), code
}

func (f *bindingSetupCLI) noProvider() {
	f.t.Helper()
	if _, err := os.Lstat(filepath.Join(f.c.home, "provider-called")); !os.IsNotExist(err) {
		f.t.Fatal("configuration-only setup invoked an available provider or dispatch tool")
	}
}

func (f *bindingSetupCLI) preview(request collabsync.LocalMarkdownBindingSetupRequest) (string, collabsync.LocalMarkdownBindingSetupPlan) {
	f.t.Helper()
	out, stderr, code := f.run(bindingSetupJSON(f.t, request), "sync", "collaboration", "--preview-local-markdown-setup", "-", "--json")
	var response bindingSetupCLIResponse
	if err := json.Unmarshal([]byte(out), &response); code != 0 || stderr != "" || err != nil || response.Plan == nil || response.Result != nil || response.Action != collabsync.SurfacePreview || response.SchemaVersion != collabsync.CollaborationSurfaceSchemaVersion {
		f.t.Fatalf("preview envelope: exit=%d stderr=%q decode=%v stdout=%s", code, stderr, err, out)
	}
	return out, *response.Plan
}

func (f *bindingSetupCLI) apply(plan collabsync.LocalMarkdownBindingSetupPlan) collabsync.LocalMarkdownBindingSetupResult {
	f.t.Helper()
	out, stderr, code := f.run(bindingSetupJSON(f.t, plan), "sync", "collaboration", "--apply-local-markdown-setup", "-", "--approve-digest", plan.Digest, "--json")
	var response bindingSetupCLIResponse
	if err := json.Unmarshal([]byte(out), &response); code != 0 || stderr != "" || err != nil || response.Result == nil || response.Plan != nil || response.Action != collabsync.SurfaceApply || response.SchemaVersion != collabsync.CollaborationSurfaceSchemaVersion {
		f.t.Fatalf("apply envelope: exit=%d stderr=%q decode=%v stdout=%s", code, stderr, err, out)
	}
	if response.Result.SchemaVersion != collabsync.LocalMarkdownBindingSetupSchemaVersion || response.Result.BindingID != plan.Binding.ID || response.Result.ReviewDigest != plan.Digest {
		f.t.Fatalf("apply lost its exact configuration identity: %+v", response.Result)
	}
	return *response.Result
}

func bindingSetupRequireRefusal(t *testing.T, stdout, stderr string, code, wantCode int) {
	t.Helper()
	if code != wantCode || stdout != "" || !strings.HasPrefix(stderr, "commandem: ") || strings.TrimSpace(stderr) == "commandem:" {
		t.Fatalf("expected clean refusal %d: exit=%d stdout=%q stderr=%q", wantCode, code, stdout, stderr)
	}
}

func TestCollaborationBindingSetupCLIPreviewFileAndStdinAreExactAndReadOnly(t *testing.T) {
	t.Parallel()
	for _, posture := range []string{"allowed", "missing_acknowledgement", "incognito"} {
		t.Run(posture, func(t *testing.T) {
			f := newBindingSetupCLI(t)
			request := f.request
			if posture == "missing_acknowledgement" {
				request.Acknowledged = false
			} else if posture == "incognito" {
				request.PrivacyMode = privacy.ModeIncognito
			}
			path := filepath.Join(f.c.home, "setup-request.json")
			f.write(path, bindingSetupJSON(t, request))
			before := collaborationFileModesTree(t, f.c.home)
			stdinOutput, plan := f.preview(request)
			out, stderr, code := f.run(nil, "sync", "collaboration", "--preview-local-markdown-setup", path, "--json")
			if code != 0 || stderr != "" || out != stdinOutput {
				t.Fatalf("file/stdin preview drift: exit=%d stderr=%q", code, stderr)
			}
			expected, err := collabsync.PrepareLocalMarkdownBindingSetup(request)
			if err != nil || !reflect.DeepEqual(expected, plan) || plan.Allowed != (posture == "allowed") || plan.Binding.Direction != collabsync.DirectionPush || plan.Binding.Authority != collabsync.AuthorityLocalPrimary || plan.FileMode != "directory" {
				t.Fatalf("CLI transformed or widened the pure configuration review: err=%v plan=%+v", err, plan)
			}
			var envelope map[string]json.RawMessage
			if err := json.Unmarshal([]byte(out), &envelope); err != nil {
				t.Fatal(err)
			}
			for _, forbidden := range []string{"local_markdown_plan", "local_markdown_write", "local_markdown_setup", "review", "source", "body"} {
				if _, exists := envelope[forbidden]; exists {
					t.Fatalf("configuration preview contains content-operation field %s", forbidden)
				}
			}
			if strings.Contains(out, "private-note-body-canary") || !reflect.DeepEqual(before, collaborationFileModesTree(t, f.c.home)) {
				t.Fatal("preview read/exported a note or changed HOME, support state or destination")
			}
		})
	}
}

func TestCollaborationBindingSetupCLIApplyCreatesOnlyApprovedMetadata(t *testing.T) {
	t.Parallel()
	f := newBindingSetupCLI(t)
	// Unrelated stores are deliberately not valid for their respective readers.
	// Setup must neither load/quarantine them nor change their bytes or mtimes.
	for path, body := range map[string]string{
		"collaboration.json":              "native-private-content-canary",
		"collaboration-watch-health.json": "watch-health-canary",
		"settings.toml":                   "# destination-default-canary\n",
		"projects/unrelated.toml":         "project-registry-canary",
	} {
		f.write(filepath.Join(f.support, path), []byte(body))
	}
	_, plan := f.preview(f.request)
	planPath := filepath.Join(f.c.home, "exact-plan.json")
	f.write(planPath, bindingSetupJSON(t, plan))
	before := collaborationFileModesTree(t, f.c.home)
	out, stderr, code := f.run(nil, "sync", "collaboration", "--apply-local-markdown-setup", planPath, "--approve-digest", plan.Digest, "--json")
	var response bindingSetupCLIResponse
	if err := json.Unmarshal([]byte(out), &response); code != 0 || stderr != "" || err != nil || response.Result == nil || !response.Result.Created || response.Result.BindingID != plan.Binding.ID || response.Result.ReviewDigest != plan.Digest || response.Action != collabsync.SurfaceApply {
		t.Fatalf("file apply: exit=%d stderr=%q decode=%v stdout=%s", code, stderr, err, out)
	}
	raw, err := os.ReadFile(filepath.Join(f.support, "collaboration-operations.json"))
	if err != nil {
		t.Fatal(err)
	}
	var state collabsync.OperationsState
	if err := json.Unmarshal(raw, &state); err != nil || collabsync.ValidateOperationsState(state) != nil || state.SchemaVersion != collabsync.OperationsStoreSchemaVersion || len(state.CapabilityBindings) != 1 || len(state.Checkpoints) != 1 {
		t.Fatalf("invalid configured store: decode=%v state=%+v", err, state)
	}
	binding, checkpoint := state.CapabilityBindings[0], state.Checkpoints[0]
	var contract collabsync.Binding
	if err := json.Unmarshal(binding.Contract, &contract); err != nil || !reflect.DeepEqual(contract, plan.Binding) || binding.Capability != collabsync.CollaborationCapability || binding.Account != plan.Request.Account || binding.Profile != plan.Request.Profile || binding.LocalProject != plan.Request.ProjectID || binding.RemoteContainer != plan.Binding.RemoteContainer || binding.Credential != plan.Credential || !binding.PushEnabled || binding.PullEnabled || binding.Direction != string(collabsync.DirectionPush) || binding.Authority != string(collabsync.AuthorityLocalPrimary) || binding.CreatedAt.IsZero() || binding.UpdatedAt.IsZero() {
		t.Fatalf("stored configuration does not match the exact typed review: %v %+v", err, binding)
	}
	if checkpoint.BindingID != "capability:"+collabsync.CollaborationCapability+":"+plan.Binding.ID || checkpoint.PushCursor != "" || checkpoint.PullCursor != "" || !checkpoint.RateLimitedUntil.IsZero() {
		t.Fatalf("setup created a nonempty or misidentified checkpoint: %+v", checkpoint)
	}
	state.CapabilityBindings, state.Checkpoints = nil, nil
	if !reflect.DeepEqual(state, collabsync.OperationsState{SchemaVersion: collabsync.OperationsStoreSchemaVersion}) {
		t.Fatalf("configuration setup created operational content/history: %+v", state)
	}
	info, err := os.Stat(filepath.Join(f.support, "collaboration-operations.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("configuration state is not private mode 0600: %v", err)
	}
	after := collaborationFileModesTree(t, f.c.home)
	allowed := map[string]bool{"support/collaboration-operations.json": true, "support/collaboration-operations.json.lck": true}
	for path, old := range before {
		if path == "support" {
			// Its mtime can change because this successful action adds state.
			old.ModTime = after[path].ModTime
		}
		if !reflect.DeepEqual(old, after[path]) {
			t.Fatalf("setup changed an unrelated source/default/watch/destination path: %s", path)
		}
	}
	for path := range after {
		if _, existed := before[path]; !existed && !allowed[path] {
			t.Fatalf("setup created content, defaults or watcher files: %s", path)
		}
	}
}

func TestCollaborationBindingSetupCLIReplayPreservesBytesAndMtimes(t *testing.T) {
	t.Parallel()
	f := newBindingSetupCLI(t)
	_, plan := f.preview(f.request)
	if result := f.apply(plan); !result.Created {
		t.Fatal("first setup did not create its binding")
	}
	before := collaborationFileModesTree(t, f.c.home)
	for i := 0; i < 2; i++ {
		if result := f.apply(plan); result.Created {
			t.Fatal("exact replay was reported as a fresh creation")
		}
	}
	if !reflect.DeepEqual(before, collaborationFileModesTree(t, f.c.home)) {
		t.Fatal("exact CLI replay rewrote durable bytes, timestamps, mode or directory entries")
	}
}

func TestCollaborationBindingSetupCLITamperingAndDigestRefuseBeforeState(t *testing.T) {
	t.Parallel()
	for _, fixture := range []struct {
		name   string
		mutate func(*collabsync.LocalMarkdownBindingSetupPlan)
		digest string
	}{
		{"request_account", func(p *collabsync.LocalMarkdownBindingSetupPlan) { p.Request.Account = "substituted-account" }, ""},
		{"binding_profile", func(p *collabsync.LocalMarkdownBindingSetupPlan) {
			p.Binding.Connection.Profile = "substituted-profile"
		}, ""},
		{"direction", func(p *collabsync.LocalMarkdownBindingSetupPlan) { p.Binding.Direction = collabsync.DirectionBoth }, ""},
		{"credential", func(p *collabsync.LocalMarkdownBindingSetupPlan) { p.Credential.Reference = "SUBSTITUTED_REFERENCE" }, ""},
		{"mapping", func(p *collabsync.LocalMarkdownBindingSetupPlan) { p.Binding.Mapping.Version = "substituted-mapping" }, ""},
		{"disclosure", func(p *collabsync.LocalMarkdownBindingSetupPlan) { p.Disclosures = nil }, ""},
		{"allowed", func(p *collabsync.LocalMarkdownBindingSetupPlan) { p.Allowed = false }, ""},
		{"wrong_digest", nil, "sha256:" + strings.Repeat("0", 64)},
		{"malformed_digest", nil, "not-a-review-digest"},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			f := newBindingSetupCLI(t)
			_, plan := f.preview(f.request)
			digest := plan.Digest
			if fixture.mutate != nil {
				fixture.mutate(&plan)
			}
			if fixture.digest != "" {
				digest = fixture.digest
			}
			before := collaborationFileModesTree(t, f.c.home)
			out, stderr, code := f.run(bindingSetupJSON(t, plan), "sync", "collaboration", "--apply-local-markdown-setup", "-", "--approve-digest", digest, "--json")
			bindingSetupRequireRefusal(t, out, stderr, code, 1)
			if !reflect.DeepEqual(before, collaborationFileModesTree(t, f.c.home)) {
				t.Fatal("unreviewed configuration or digest created state, a lock or destination files")
			}
		})
	}
}

func TestCollaborationBindingSetupCLIBlockedPlansCannotConfigure(t *testing.T) {
	t.Parallel()
	for _, posture := range []string{"missing_acknowledgement", "incognito"} {
		t.Run(posture, func(t *testing.T) {
			f := newBindingSetupCLI(t)
			request := f.request
			if posture == "incognito" {
				request.PrivacyMode = privacy.ModeIncognito
			} else {
				request.Acknowledged = false
			}
			_, plan := f.preview(request)
			before := collaborationFileModesTree(t, f.c.home)
			out, stderr, code := f.run(bindingSetupJSON(t, plan), "sync", "collaboration", "--apply-local-markdown-setup", "-", "--approve-digest", plan.Digest, "--json")
			bindingSetupRequireRefusal(t, out, stderr, code, 1)
			if !strings.Contains(strings.ToLower(stderr), "blocked") || !reflect.DeepEqual(before, collaborationFileModesTree(t, f.c.home)) {
				t.Fatal("a blocked configuration was persisted or its cause was hidden")
			}
		})
	}
}

func TestCollaborationBindingSetupCLIOccupiedIdentityIsNotReplaced(t *testing.T) {
	t.Parallel()
	f := newBindingSetupCLI(t)
	_, original := f.preview(f.request)
	f.apply(original)
	request := f.request
	request.Account, request.Profile = "different-account", "Different Profile"
	_, replacement := f.preview(request)
	before := collaborationFileModesTree(t, f.c.home)
	out, stderr, code := f.run(bindingSetupJSON(t, replacement), "sync", "collaboration", "--apply-local-markdown-setup", "-", "--approve-digest", replacement.Digest, "--json")
	bindingSetupRequireRefusal(t, out, stderr, code, 1)
	if !strings.Contains(stderr, "already exists") || !reflect.DeepEqual(before, collaborationFileModesTree(t, f.c.home)) {
		t.Fatal("create-only setup replaced an occupied configuration or rewrote its state")
	}
}

func TestCollaborationBindingSetupCLIRefusesIncompatibleStoresWithoutRecovery(t *testing.T) {
	t.Parallel()
	for _, fixture := range []struct{ name, raw string }{
		{"corrupt", `{"schema_version":6,"capability_bindings":[`},
		{"future", `{"schema_version":99,"future-canary":"retained-state-canary"}`},
		{"legacy", `{"schema_version":3}`},
		{"unknown_current", `{"schema_version":6,"unknown-canary":"retained-state-canary"}`},
		{"trailing", `{"schema_version":6} {"schema_version":6}`},
		{"invalid_utf8", "{\"schema_version\":6,\"future\":\"\xff\"}"},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			f := newBindingSetupCLI(t)
			f.write(filepath.Join(f.support, "collaboration-operations.json"), []byte(fixture.raw))
			// Preview must ignore incompatible stores instead of invoking a
			// compatibility inspector that migrates or quarantines them.
			before := collaborationFileModesTree(t, f.c.home)
			_, plan := f.preview(f.request)
			out, stderr, code := f.run(bindingSetupJSON(t, plan), "sync", "collaboration", "--apply-local-markdown-setup", "-", "--approve-digest", plan.Digest, "--json")
			bindingSetupRequireRefusal(t, out, stderr, code, 1)
			if !reflect.DeepEqual(before, collaborationFileModesTree(t, f.c.home)) {
				t.Fatal("refused setup migrated, quarantined, rewrote or acquired a lock on incompatible state")
			}
		})
	}
}

func TestCollaborationBindingSetupCLIDestinationCannotContainItsState(t *testing.T) {
	t.Parallel()
	for _, nested := range []bool{false, true} {
		t.Run(fmt.Sprintf("nested_%t", nested), func(t *testing.T) {
			f := newBindingSetupCLI(t)
			f.support = f.dir
			if nested {
				f.support = filepath.Join(f.dir, "absent-support")
			}
			_, plan := f.preview(f.request)
			before := collaborationFileModesTree(t, f.c.home)
			out, stderr, code := f.run(bindingSetupJSON(t, plan), "sync", "collaboration", "--apply-local-markdown-setup", "-", "--approve-digest", plan.Digest, "--json")
			bindingSetupRequireRefusal(t, out, stderr, code, 1)
			if !strings.Contains(stderr, "outside") || !reflect.DeepEqual(before, collaborationFileModesTree(t, f.c.home)) {
				t.Fatal("setup created state or a lock inside the selected Markdown destination")
			}
		})
	}
}

func TestCollaborationBindingSetupCLIStrictInputRejectsLossyOrAmbiguousJSON(t *testing.T) {
	t.Parallel()
	for _, action := range []string{"preview", "apply"} {
		t.Run(action, func(t *testing.T) {
			f := newBindingSetupCLI(t)
			_, plan := f.preview(f.request)
			valid := bindingSetupJSON(t, f.request)
			flag := "--preview-local-markdown-setup"
			if action == "apply" {
				valid = bindingSetupJSON(t, plan)
				flag = "--apply-local-markdown-setup"
			}
			duplicateAccount := strings.Replace(string(valid), `"account":`, `"account":"discarded-value-canary","account":`, 1)
			escapedDuplicate := strings.Replace(string(valid), `"account":`, `"\u0061ccount":"discarded-value-canary","account":`, 1)
			unknown := append([]byte(`{"imported-key-canary":"imported-value-canary",`), valid[1:]...)
			invalidUTF8 := bytes.Replace(valid, []byte(`"explicit-local-account"`), []byte{'"', 'x', 0xff, '"'}, 1)
			fixtures := []struct {
				name string
				raw  []byte
			}{
				{"duplicate_recognized", []byte(duplicateAccount)},
				{"escaped_duplicate_recognized", []byte(escapedDuplicate)},
				{"case_alias_shadow", []byte(strings.Replace(string(valid), `"account":`, `"Account":"discarded-value-canary","account":`, 1))},
				{"case_alias_only", []byte(strings.Replace(string(valid), `"account":`, `"ACCOUNT":`, 1))},
				{"unpaired_high_surrogate", bytes.Replace(valid, []byte(`"explicit-local-account"`), []byte(`"\ud800"`), 1)},
				{"unpaired_low_surrogate", bytes.Replace(valid, []byte(`"explicit-local-account"`), []byte(`"\udfff"`), 1)},
				{"unknown_imported_key", unknown},
				{"trailing_document", append(append([]byte{}, valid...), []byte(` {"imported-key-canary":"imported-value-canary"}`)...)},
				{"invalid_utf8", invalidUTF8},
				{"malformed", []byte(`{"imported-key-canary":"imported-value-canary"`)},
				{"nonobject_array", []byte(`[]`)},
				{"nonobject_null", []byte(`null`)},
				{"nonobject_string", []byte(`"imported-value-canary"`)},
				{"too_large", append(bytes.Repeat([]byte(" "), 2*1024*1024), valid...)},
				{"too_deep", []byte(`{"imported-key-canary":` + strings.Repeat("[", 65) + "0" + strings.Repeat("]", 65) + "}")},
			}
			if action == "apply" {
				fixtures = append(fixtures,
					struct {
						name string
						raw  []byte
					}{"whole_response_not_plan", bindingSetupJSON(t, bindingSetupCLIResponse{Plan: &plan})},
					struct {
						name string
						raw  []byte
					}{"duplicate_plan_root", []byte(strings.Replace(string(valid), `"allowed":true`, `"allowed":false,"allowed":true`, 1))},
					struct {
						name string
						raw  []byte
					}{"duplicate_binding_nested", []byte(strings.Replace(string(valid), `"provider":"local_markdown"`, `"provider":"discarded-value-canary","provider":"local_markdown"`, 1))},
					struct {
						name string
						raw  []byte
					}{"duplicate_mapping_nested", []byte(strings.Replace(string(valid), `"version":`+string(bindingSetupJSON(t, plan.Binding.Mapping.Version)), `"version":"discarded-value-canary","version":`+string(bindingSetupJSON(t, plan.Binding.Mapping.Version)), 1))},
				)
			}
			for _, fixture := range fixtures {
				t.Run(fixture.name, func(t *testing.T) {
					// Preview and apply input errors are tested through stdin and
					// a real file. Diagnostics must not echo imported JSON.
					path := filepath.Join(f.c.home, "input.json")
					f.write(path, fixture.raw)
					before := collaborationFileModesTree(t, f.c.home)
					for _, input := range []string{"-", path} {
						args := []string{"sync", "collaboration", flag, input, "--json"}
						if action == "apply" {
							args = append(args, "--approve-digest", plan.Digest)
						}
						out, stderr, code := f.run(fixture.raw, args...)
						bindingSetupRequireRefusal(t, out, stderr, code, 1)
						// Pin the cause so a later unknown-field or exact-plan
						// check cannot masquerade as the structural/byte guard.
						cause := ""
						switch {
						case strings.Contains(fixture.name, "duplicate"):
							cause = "contains duplicate object members"
						case fixture.name == "invalid_utf8":
							cause = "must be valid UTF-8"
						case strings.HasPrefix(fixture.name, "unpaired_"):
							cause = "contains malformed Unicode escapes"
						case strings.HasPrefix(fixture.name, "case_alias_"):
							cause = "does not match its required schema"
						case fixture.name == "too_deep":
							cause = "exceeds its nesting limit"
						case fixture.name == "too_large":
							cause = "exceeds 2097152 bytes"
						}
						if cause != "" && !strings.Contains(stderr, cause) {
							t.Fatalf("input was refused for the wrong mechanism; want %q, got %q", cause, stderr)
						}
						for _, canary := range []string{"imported-key-canary", "imported-value-canary", "discarded-value-canary"} {
							if strings.Contains(stderr, canary) {
								t.Fatal("input diagnostic echoed imported keys or values")
							}
						}
					}
					if !reflect.DeepEqual(before, collaborationFileModesTree(t, f.c.home)) {
						t.Fatal("strict input refusal changed support or destination state")
					}
				})
			}
		})
	}
}

func TestCollaborationBindingSetupCLIArgumentErrorsPrecedeInput(t *testing.T) {
	t.Parallel()
	for _, fixture := range []struct {
		name string
		args []string
	}{
		{"empty_preview", []string{"sync", "collaboration", "--preview-local-markdown-setup="}},
		{"padded_preview", []string{"sync", "collaboration", "--preview-local-markdown-setup=   "}},
		{"empty_apply", []string{"sync", "collaboration", "--apply-local-markdown-setup="}},
		{"target_argument", []string{"sync", "collaboration", "not-a-project-target", "--preview-local-markdown-setup", "absent-input-canary"}},
		{"wrong_target", []string{"sync", "planning", "--preview-local-markdown-setup", "absent-input-canary"}},
		{"missing_digest", []string{"sync", "collaboration", "--apply-local-markdown-setup", "absent-input-canary"}},
		{"empty_digest", []string{"sync", "collaboration", "--apply-local-markdown-setup", "absent-input-canary", "--approve-digest="}},
		{"padded_digest", []string{"sync", "collaboration", "--apply-local-markdown-setup", "absent-input-canary", "--approve-digest=   "}},
		{"dryrun_apply", []string{"sync", "collaboration", "--apply-local-markdown-setup", "absent-input-canary", "--approve-digest", "sha256:" + strings.Repeat("0", 64), "--dry-run"}},
		{"mixed_setups", []string{"sync", "collaboration", "--preview-local-markdown-setup", "absent-input-canary", "--apply-local-markdown-setup", "absent-input-canary"}},
		{"mixed_content", []string{"sync", "collaboration", "--preview-local-markdown-setup", "absent-input-canary", "--preview-local-markdown", "absent-input-canary"}},
		{"mixed_inspection", []string{"sync", "collaboration", "--preview-local-markdown-setup", "absent-input-canary", "--inspect-obsidian-vault", "absent-input-canary"}},
		{"mixed_planning", []string{"sync", "collaboration", "--preview-local-markdown-setup", "absent-input-canary", "--save-binding", "absent-input-canary"}},
		{"mixed_planning_task", []string{"sync", "collaboration", "--preview-local-markdown-setup", "absent-input-canary", "--preview-task", "absent-input-canary"}},
		{"empty_legacy_operation", []string{"sync", "collaboration", "--preview-local-markdown-setup", "absent-input-canary", "--save-binding="}},
		{"changed_planning_default", []string{"sync", "collaboration", "--preview-local-markdown-setup", "absent-input-canary", "--connection-account=default"}},
		{"preview_with_digest", []string{"sync", "collaboration", "--preview-local-markdown-setup", "absent-input-canary", "--approve-digest", "sha256:" + strings.Repeat("0", 64)}},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			f := newBindingSetupCLI(t)
			before := collaborationFileModesTree(t, f.c.home)
			out, stderr, code := f.run([]byte(`{"imported-value-canary":`), append(fixture.args, "--json")...)
			bindingSetupRequireRefusal(t, out, stderr, code, 2)
			if strings.Contains(stderr, "no such file") || strings.Contains(stderr, "imported-value-canary") || !reflect.DeepEqual(before, collaborationFileModesTree(t, f.c.home)) {
				t.Fatal("argument error read setup input or changed filesystem state")
			}
		})
	}
}

func TestCollaborationBindingSetupCLIValidUnicodeIsNotLossyOrRejected(t *testing.T) {
	t.Parallel()
	for _, fixture := range []struct{ name, account, escaped string }{
		{"literal_replacement_character", "literal-\ufffd", ""},
		{"valid_surrogate_pair", "paired-\U00010437", `\ud801\udc37`},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			f := newBindingSetupCLI(t)
			request := f.request
			request.Account = fixture.account
			raw := bindingSetupJSON(t, request)
			if fixture.escaped != "" {
				raw = bytes.Replace(raw, []byte("\U00010437"), []byte(fixture.escaped), 1)
			}
			before := collaborationFileModesTree(t, f.c.home)
			out, stderr, code := f.run(raw, "sync", "collaboration", "--preview-local-markdown-setup", "-", "--json")
			var response bindingSetupCLIResponse
			if err := json.Unmarshal([]byte(out), &response); code != 0 || stderr != "" || err != nil || response.Plan == nil || !response.Plan.Allowed || response.Plan.Request.Account != fixture.account || response.Plan.Binding.Connection.Account != fixture.account {
				t.Fatalf("valid Unicode identity was rejected or changed: exit=%d stderr=%q decode=%v", code, stderr, err)
			}
			expected, err := collabsync.PrepareLocalMarkdownBindingSetup(request)
			if err != nil || !reflect.DeepEqual(expected, *response.Plan) || !reflect.DeepEqual(before, collaborationFileModesTree(t, f.c.home)) {
				t.Fatalf("valid Unicode did not retain exact pure review/no-write semantics: %v", err)
			}
		})
	}
}

func TestCollaborationBindingSetupCLITextDescribesConfigurationNotDelivery(t *testing.T) {
	t.Parallel()
	f := newBindingSetupCLI(t)
	request := bindingSetupJSON(t, f.request)
	out, stderr, code := f.run(request, "sync", "collaboration", "--preview-local-markdown-setup", "-")
	if code != 0 || stderr != "" {
		t.Fatalf("text preview exit=%d stderr=%q", code, stderr)
	}
	for _, phrase := range []string{"configuration", "push-only", "local-primary", f.request.BindingID, f.dir, "privacy", "ACL"} {
		if !strings.Contains(strings.ToLower(out), strings.ToLower(phrase)) {
			t.Fatalf("configuration preview omits its scope or disclosure %q", phrase)
		}
	}
	_, plan := f.preview(f.request)
	for _, phrase := range []string{"created", "already configured"} {
		out, stderr, code := f.run(bindingSetupJSON(t, plan), "sync", "collaboration", "--apply-local-markdown-setup", "-", "--approve-digest", plan.Digest)
		if code != 0 || stderr != "" || !strings.Contains(strings.ToLower(out), phrase) || !strings.Contains(strings.ToLower(out), "configuration") {
			t.Fatalf("text apply must distinguish %q configuration: exit=%d stdout=%q stderr=%q", phrase, code, out, stderr)
		}
		for _, misleading := range []string{"content delivered", "delivery confirmed", "healthy folder", "sync enabled"} {
			if strings.Contains(strings.ToLower(out), misleading) {
				t.Fatalf("configuration-only setup claims %q", misleading)
			}
		}
	}
}
