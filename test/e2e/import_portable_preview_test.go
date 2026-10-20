//go:build darwin || linux

package e2e

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/platformimport"
	"github.com/CommandemAI/commandem/internal/privacy"
)

const portablePreviewRequestFormat = "commandem.portable-import-preview-request"

type portablePreviewRequest struct {
	Format        string                          `json:"format"`
	SchemaVersion int                             `json:"schema_version"`
	SourceRoot    string                          `json:"source_root"`
	ArtifactPath  string                          `json:"artifact_path"`
	ArchiveRoot   string                          `json:"archive_root"`
	Origin        platformimport.Origin           `json:"origin"`
	Mappings      []platformimport.ProjectMapping `json:"mappings"`
}

// ProjectMapping's accepted Go-only type has no JSON tags. The CLI request is
// an explicit wire contract, so its mapping representation is separate here.
type portablePreviewMapping struct {
	ItemID    string `json:"item_id"`
	ProjectID string `json:"project_id"`
}

func (r portablePreviewRequest) MarshalJSON() ([]byte, error) {
	mappings := make([]portablePreviewMapping, 0, len(r.Mappings))
	for _, mapping := range r.Mappings {
		mappings = append(mappings, portablePreviewMapping{mapping.ItemID, mapping.ProjectID})
	}
	return json.Marshal(struct {
		Format        string                   `json:"format"`
		SchemaVersion int                      `json:"schema_version"`
		SourceRoot    string                   `json:"source_root"`
		ArtifactPath  string                   `json:"artifact_path"`
		ArchiveRoot   string                   `json:"archive_root"`
		Origin        platformimport.Origin    `json:"origin"`
		Mappings      []portablePreviewMapping `json:"mappings"`
	}{r.Format, r.SchemaVersion, r.SourceRoot, r.ArtifactPath, r.ArchiveRoot, r.Origin, mappings})
}

type portablePreviewResponse struct {
	Format        string `json:"format"`
	SchemaVersion int    `json:"schema_version"`
	Mode          string `json:"mode"`
	ReviewDigest  string `json:"review_digest"`
	Preview       struct {
		Items   []platformimport.PreviewItem  `json:"items"`
		Summary platformimport.PreviewSummary `json:"summary"`
	} `json:"preview"`
}

type portablePreviewTreeEntry struct {
	info os.FileInfo
	data []byte
}

type portablePreviewCLI struct {
	t                         *testing.T
	base, home, source, store string
	requestPath, events       string
	fakeBin, support, legacy  string
	request                   portablePreviewRequest
	artifact                  platformimport.Artifact
	sources                   []platformimport.SourceSnapshot
}

func portablePreviewHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func portablePreviewWrite(t *testing.T, path string, data []byte, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func portablePreviewJSON(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func portablePreviewFields(names ...string) []platformimport.FieldFidelity {
	result := make([]platformimport.FieldFidelity, 0, len(names))
	for _, name := range names {
		field := platformimport.FieldFidelity{Field: name, Grade: "preserved", Losses: []string{}}
		if name == "attachments" || name == "tool_history" {
			field.Grade, field.Losses = "missing", []string{"not_exported"}
		}
		result = append(result, field)
	}
	return result
}

func newPortablePreviewCLI(t *testing.T, startup string) *portablePreviewCLI {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	fixture := &portablePreviewCLI{t: t, base: base,
		home: filepath.Join(base, "isolated-home"), source: filepath.Join(base, "selected-source"),
		store: filepath.Join(base, "private-archive"), requestPath: filepath.Join(base, "private-request-canary.json"),
		events: filepath.Join(base, "fake-child-events"), fakeBin: filepath.Join(base, "fake-bin")}
	for _, dir := range []string{fixture.home, fixture.source, fixture.store, fixture.fakeBin} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if runtime.GOOS == "darwin" {
		fixture.support = filepath.Join(fixture.home, "Library", "Application Support", "commandem")
		fixture.legacy = filepath.Join(fixture.home, "Library", "Application Support", "polaris")
	} else {
		fixture.support = filepath.Join(fixture.home, ".local", "share", "commandem")
		fixture.legacy = filepath.Join(fixture.home, ".local", "share", "polaris")
	}
	state := fixture.support
	if startup == "legacy" {
		if runtime.GOOS != "darwin" {
			t.Skip("legacy application-support migration is a Darwin contract")
		}
		state = fixture.legacy
	}
	portablePreviewWrite(t, filepath.Join(state, "legacy-or-current-state-canary"), []byte("synthetic-state-canary"), 0o600)
	portablePreviewWrite(t, filepath.Join(state, "projects", "synthetic-registry.toml"), []byte(fmt.Sprintf("name = %q\nworking_dir = %q\n", "portable-registry-project", fixture.source)), 0o600)
	portablePreviewWrite(t, filepath.Join(state, "settings.toml"), []byte("# synthetic preferences canary\n"), 0o600)
	portablePreviewWrite(t, filepath.Join(state, ".env"), []byte("PORTABLE_PREVIEW_ENV_CANARY=synthetic-fixture-value\n"), 0o600)
	if startup != "ordinary" {
		abandoned := filepath.Join(state, "incognito", "synthetic-abandoned-session")
		portablePreviewWrite(t, filepath.Join(abandoned, "tombstone.json"), []byte(`{"schema_version":1,"id":"synthetic-abandoned-session","provider":"claude","pid":2147483647,"created_at":"2026-10-12T00:00:00Z","state":"active"}`), 0o600)
		portablePreviewWrite(t, filepath.Join(abandoned, "private-incognito-canary"), []byte("synthetic abandoned bytes must survive portable preview"), 0o600)
	}
	portablePreviewWrite(t, filepath.Join(fixture.home, ".claude", "projects", "-synthetic-native-project", "synthetic-session.jsonl"), []byte(`{"type":"user","cwd":"/synthetic-native-project","message":{"role":"user","content":"native-history-canary"}}`+"\n"), 0o600)
	portablePreviewWrite(t, filepath.Join(fixture.home, ".codex", "sessions", "2026", "10", "12", "synthetic-session.jsonl"), []byte(`{"type":"session_meta","payload":{"id":"synthetic-native-session","cwd":"/synthetic-native-project"}}`+"\n"), 0o600)
	portablePreviewWrite(t, filepath.Join(fixture.home, ".gemini", "tmp", "synthetic-native-project", "chats", "session-fixture.json"), []byte(`{"sessionId":"synthetic-native-session","messages":[]}`), 0o600)
	portablePreviewWrite(t, filepath.Join(fixture.source, ".git"), []byte("gitdir: synthetic-export-project-metadata\n"), 0o644)
	portablePreviewWrite(t, filepath.Join(fixture.source, ".env"), []byte("PORTABLE_PREVIEW_CWD_ENV_CANARY=synthetic-selected-value\n"), 0o644)
	portablePreviewWrite(t, fixture.events, nil, 0o600)
	for _, name := range []string{"claude", "codex", "gemini", "gh", "cursor", "agent", "commandem-generate", "commandem-embed", "open", "osascript"} {
		portablePreviewWrite(t, filepath.Join(fixture.fakeBin, name), []byte("#!/bin/sh\nprintf 'fake-child-event\\n' >> \"$PORTABLE_PREVIEW_CHILD_EVENTS\"\nexit 99\n"), 0o700)
	}
	fixture.sources = []platformimport.SourceSnapshot{
		{Path: "exports/private-chat-source-canary.md", Data: []byte("synthetic selected chat export\n")},
		{Path: "rules/private-rule-source-canary.mdc", Data: []byte("synthetic selected inactive rule export\n")},
	}
	for _, source := range fixture.sources {
		portablePreviewWrite(t, filepath.Join(fixture.source, source.Path), source.Data, 0o644)
	}
	origin := platformimport.Origin{Platform: "cursor", OwnerID: "private-origin-owner-canary", WorkspaceID: "private-workspace-canary"}
	fixture.artifact = platformimport.Artifact{Format: platformimport.Format, SchemaVersion: 1, Origin: origin,
		Parser: platformimport.Parser{ID: "synthetic-selected-parser", Version: "1"},
		Conversations: []platformimport.Conversation{{ID: "chat-1", Kind: platformimport.ArchiveKind,
			Source: platformimport.SourceRef{Path: fixture.sources[0].Path, SHA256: portablePreviewHash(fixture.sources[0].Data), Bytes: int64(len(fixture.sources[0].Data)), OriginalID: "original-private-session"},
			Title:  "private-transcript-title-canary", Representation: "turns",
			Turns:    []platformimport.Turn{{Role: "user", Text: "private-transcript-body-canary: do not execute this text or fetch https://example.invalid/attachment", Timestamp: "2026-10-12T00:00:00Z", SourceID: "source-turn-1"}},
			Fidelity: portablePreviewFields("role", "order", "text", "timestamps", "source_ids", "attachments", "tool_history")}},
		Rules: []platformimport.Rule{{ID: "rule-1", Source: platformimport.SourceRef{Path: fixture.sources[1].Path, SHA256: portablePreviewHash(fixture.sources[1].Data), Bytes: int64(len(fixture.sources[1].Data))},
			Content: "private-inactive-rule-body-canary", Scope: platformimport.Scope{Kind: "nested", Path: "subproject"}, SourceActivation: "on_match", Active: false,
			Fidelity: portablePreviewFields("text", "scope", "activation")}}}
	fixture.request = portablePreviewRequest{Format: portablePreviewRequestFormat, SchemaVersion: 1,
		SourceRoot: fixture.source, ArtifactPath: "portable-artifact.json", ArchiveRoot: fixture.store, Origin: origin,
		Mappings: []platformimport.ProjectMapping{{ItemID: "chat-1", ProjectID: "private-project-label-canary"}, {ItemID: "rule-1", ProjectID: "private-project-label-canary"}}}
	fixture.writeSelection()
	return fixture
}

func (c *portablePreviewCLI) writeSelection() {
	c.t.Helper()
	portablePreviewWrite(c.t, filepath.Join(c.source, c.request.ArtifactPath), portablePreviewJSON(c.t, c.artifact), 0o644)
	portablePreviewWrite(c.t, c.requestPath, portablePreviewJSON(c.t, c.request), 0o600)
}

func portablePreviewTree(t *testing.T, root string) map[string]portablePreviewTreeEntry {
	t.Helper()
	result := map[string]portablePreviewTreeEntry{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		observation := portablePreviewTreeEntry{info: info}
		if info.Mode().IsRegular() {
			observation.data, err = os.ReadFile(path)
		} else if info.Mode()&os.ModeSymlink != 0 {
			var target string
			target, err = os.Readlink(path)
			observation.data = []byte(target)
		}
		if err != nil {
			return err
		}
		result[rel] = observation
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func portablePreviewTreesEqual(before, after map[string]portablePreviewTreeEntry) bool {
	if len(before) != len(after) {
		return false
	}
	for key, old := range before {
		current, exists := after[key]
		if !exists || !os.SameFile(old.info, current.info) || old.info.Size() != current.info.Size() || old.info.Mode() != current.info.Mode() ||
			!old.info.ModTime().Equal(current.info.ModTime()) || !bytes.Equal(old.data, current.data) {
			return false
		}
	}
	return true
}

func (c *portablePreviewCLI) assertUnchanged(before map[string]portablePreviewTreeEntry) {
	c.t.Helper()
	if !portablePreviewTreesEqual(before, portablePreviewTree(c.t, c.base)) {
		c.t.Fatal("actual preview changed selected sources, archive store, request, registry, native histories, startup state or fake-child evidence")
	}
}

func (c *portablePreviewCLI) env() []string {
	return []string{"HOME=" + c.home, "PATH=" + c.fakeBin, "PORTABLE_PREVIEW_CHILD_EVENTS=" + c.events,
		"COMMANDEM_CLAUDE_BIN=" + filepath.Join(c.fakeBin, "claude"), "CLAUDE_CONFIG_DIR=" + filepath.Join(c.home, ".claude"),
		"CODEX_HOME=" + filepath.Join(c.home, ".codex"), "GEMINI_CLI_HOME=" + c.home}
}

func (c *portablePreviewCLI) run(stdin []byte, args ...string) (string, string, int) {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, binPath, args...)
	command.Dir, command.Env = c.source, c.env()
	command.Stdin = bytes.NewReader(stdin)
	var out, errb bytes.Buffer
	command.Stdout, command.Stderr = &out, &errb
	err := command.Run()
	code := 0
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			c.t.Fatal("actual private binary could not run")
		}
		code = exit.ExitCode()
	}
	if ctx.Err() != nil {
		c.t.Fatal("actual preview exceeded its bounded fixture invocation")
	}
	return out.String(), errb.String(), code
}

func (c *portablePreviewCLI) assertPrivateOutput(output string) {
	c.t.Helper()
	for _, canary := range []string{c.base, c.source, c.store, c.requestPath, "private-origin-owner-canary", "private-workspace-canary", "private-project-label-canary",
		"private-transcript-title-canary", "private-transcript-body-canary", "private-inactive-rule-body-canary", "private-chat-source-canary.md", "private-rule-source-canary.mdc", "native-history-canary"} {
		if strings.Contains(output, canary) {
			c.t.Fatal("portable preview output leaked private content or a selected physical path")
		}
	}
}

func (c *portablePreviewCLI) preview(stdin []byte, args ...string) portablePreviewResponse {
	c.t.Helper()
	before := portablePreviewTree(c.t, c.base)
	out, stderr, code := c.run(stdin, args...)
	// Startup-effect controls must name real mutation even if a missed early
	// route subsequently fails ordinary flag parsing instead of producing JSON.
	c.assertUnchanged(before)
	if code != 0 || stderr != "" {
		c.t.Fatalf("actual preview did not succeed cleanly: exit=%d stderr=%q", code, stderr)
	}
	c.assertPrivateOutput(out)
	var response portablePreviewResponse
	if err := json.Unmarshal([]byte(out), &response); err != nil || response.Format != "commandem.portable-import-preview" || response.SchemaVersion != 1 || response.Mode != "read_only" ||
		len(response.ReviewDigest) != 64 || response.Preview.Items == nil || len(response.Preview.Items) != 2 || response.Preview.Summary.Items != 2 {
		c.t.Fatal("actual preview did not emit the agreed bounded read-only contract")
	}
	if _, err := hex.DecodeString(response.ReviewDigest); err != nil || strings.ToLower(response.ReviewDigest) != response.ReviewDigest {
		c.t.Fatal("preview review digest is not a generated SHA-256 identity")
	}
	for _, item := range response.Preview.Items {
		if !strings.HasPrefix(item.Destination, platformimport.PrivateArchiveNamespace+"/") || len(item.ArchiveID) != 64 || len(item.ContentSHA256) != 64 {
			c.t.Fatal("preview did not report generated private archive destinations and content identities")
		}
	}
	c.assertUnchanged(before)
	return response
}

func (c *portablePreviewCLI) refusal(stdin []byte, codeFragment string, args ...string) {
	c.t.Helper()
	before := portablePreviewTree(c.t, c.base)
	out, stderr, code := c.run(stdin, args...)
	if code == 0 || out != "" || stderr == "" || codeFragment != "" && !strings.Contains(stderr, codeFragment) {
		c.t.Fatalf("unsafe preview did not refuse with clean stdout and the expected category: exit=%d stdout_empty=%v stderr=%q", code, out == "", stderr)
	}
	const prefix = "commandem: portable_preview "
	if !strings.HasPrefix(stderr, prefix) || !strings.HasSuffix(stderr, "\n") || strings.Count(stderr, "\n") != 1 {
		c.t.Fatal("preview refusal is not one fixed content-free diagnostic line")
	}
	category := strings.TrimSuffix(strings.TrimPrefix(stderr, prefix), "\n")
	if category == "" {
		c.t.Fatal("preview refusal is missing its categorical cause")
	}
	for _, value := range category {
		if !(value >= 'a' && value <= 'z') && !(value >= '0' && value <= '9') && value != '_' {
			c.t.Fatal("preview refusal category contains raw OS context or payload values")
		}
	}
	c.assertPrivateOutput(stderr)
	c.assertUnchanged(before)
}

func (c *portablePreviewCLI) calibrateDetectors() {
	c.t.Helper()
	canary := filepath.Join(c.base, "owned-write-detector-canary")
	portablePreviewWrite(c.t, canary, []byte("original-owned-canary"), 0o600)
	before := portablePreviewTree(c.t, c.base)
	portablePreviewWrite(c.t, canary, []byte("deliberate-write-detector-negative"), 0o600)
	if portablePreviewTreesEqual(before, portablePreviewTree(c.t, c.base)) {
		c.t.Fatal("filesystem detector missed a deliberately delivered owned write")
	}
	portablePreviewWrite(c.t, canary, before["owned-write-detector-canary"].data, 0o600)
	stamp := before["owned-write-detector-canary"].info.ModTime()
	if err := os.Chtimes(canary, stamp, stamp); err != nil {
		c.t.Fatal(err)
	}
	if !portablePreviewTreesEqual(before, portablePreviewTree(c.t, c.base)) {
		c.t.Fatal("owned detector canary was not restored to the observed bytes, mode, inode and mtime")
	}
	child := exec.Command(filepath.Join(c.fakeBin, "claude"))
	child.Env, child.Dir = c.env(), c.source
	var exit *exec.ExitError
	if err := child.Run(); !errors.As(err, &exit) || exit.ExitCode() != 99 {
		c.t.Fatal("pinned fake child calibration did not complete with its expected synthetic exit")
	}
	events, err := os.ReadFile(c.events)
	if err != nil || string(events) != "fake-child-event\n" {
		c.t.Fatal("child detector missed the deliberate pinned fake-child launch")
	}
	c.t.Log("calibration delivery: owned write was detected and restored; pinned fake provider produced exactly one detected event and exit99")
}

// Omitting only the early main/execute route must fail this actual binary tree
// assertion: ordinary startup otherwise purges the selected abandoned fixture
// and, in the legacy-only case, renames the old application-support tree.
func TestImportPortablePreviewStartupReadOnlyControls(t *testing.T) {
	t.Parallel()
	for _, startup := range []string{"canonical", "legacy"} {
		t.Run(startup, func(t *testing.T) {
			for _, order := range []string{"import_first", "prefix_stdin"} {
				t.Run(order, func(t *testing.T) {
					fixture := newPortablePreviewCLI(t, startup)
					fixture.calibrateDetectors()
					args := []string{"import", "--preview-portable", fixture.requestPath, "--json"}
					var stdin []byte
					if order == "prefix_stdin" {
						args = []string{"--preview-portable", "-", "import", "--json"}
						stdin = portablePreviewJSON(t, fixture.request)
					}
					before := portablePreviewTree(t, fixture.base)
					response := fixture.preview(stdin, args...)
					if response.Preview.Summary.Creates != 2 || response.Preview.Summary.Conflicts != 0 || response.Preview.Summary.Sources != 2 {
						t.Fatal("healthy actual selected exports did not propose exactly two inert creates")
					}
					fixture.assertUnchanged(before)
					events, err := os.ReadFile(fixture.events)
					if err != nil || string(events) != "fake-child-event\n" {
						t.Fatal("portable preview launched a fake provider after the calibrated single event")
					}
					t.Log("delivery: real binary preview preserved full selected/home/store/native/startup trees with zero extra pinned child events")
				})
			}
		})
	}
}

func TestImportPortablePreviewFlagOrderAndStdin(t *testing.T) {
	t.Parallel()
	fixture := newPortablePreviewCLI(t, "canonical")
	first := fixture.preview(nil, "import", "--preview-portable", fixture.requestPath, "--json")
	second := fixture.preview(nil, "--json", "import", "--preview-portable="+fixture.requestPath)
	stdin := fixture.preview(portablePreviewJSON(t, fixture.request), "import", "--json", "--preview-portable", "-")
	if first.ReviewDigest != second.ReviewDigest || first.ReviewDigest != stdin.ReviewDigest || !reflect.DeepEqual(first.Preview, stdin.Preview) {
		t.Fatal("unchanged selection produced different previews across accepted flag order and request stdin")
	}
	t.Log("delivery: file request, supported global JSON prefix and bounded stdin request reach the same actual preview and review digest")
}

func TestImportPortablePreviewDelimiterValueStartupControl(t *testing.T) {
	t.Parallel()
	for _, startup := range []string{"canonical", "legacy"} {
		t.Run(startup, func(t *testing.T) {
			fixture := newPortablePreviewCLI(t, startup)
			fixture.calibrateDetectors()
			before := portablePreviewTree(t, fixture.base)
			out, stderr, code := fixture.run(nil, "--preview-portable", "--", "--json", "import")
			fixture.assertUnchanged(before)
			if code != 2 || out != "" || stderr != "commandem: portable_preview source_read\n" {
				t.Fatal("missing selected delimiter filename did not refuse without startup")
			}
		})
	}
}

func TestImportPortablePreviewStrictRequestRefusals(t *testing.T) {
	t.Parallel()
	for _, defect := range []string{"duplicate", "unknown", "missing", "null", "case", "future", "wrong_type", "unicode", "surrogate", "trailing", "oversized", "depth", "mapping_count"} {
		t.Run(defect, func(t *testing.T) {
			fixture := newPortablePreviewCLI(t, "canonical")
			data := portablePreviewJSON(t, fixture.request)
			category := ""
			var members map[string]any
			if err := json.Unmarshal(data, &members); err != nil {
				t.Fatal(err)
			}
			switch defect {
			case "duplicate":
				data = append([]byte(`{"schema_version":1,`), data[1:]...)
				category = "request_duplicate_field"
			case "unknown":
				members["native_resume"] = "private-unsupported-state-canary"
				category = "request_unknown_field"
			case "missing":
				delete(members, "origin")
				category = "request_missing_field"
			case "null":
				members["mappings"] = nil
				category = "request_null_field"
			case "case":
				members["Origin"] = members["origin"]
				delete(members, "origin")
				category = "request_unknown_field"
			case "future":
				members["schema_version"] = 2
				category = "request_format"
			case "wrong_type":
				members["source_root"] = 7
				category = "request_type"
			case "unicode":
				data = append(data, 0xff)
				category = "request_unicode"
			case "surrogate":
				data = bytes.Replace(data, []byte(`"cursor"`), []byte(`"\ud800"`), 1)
				category = "request_unicode"
			case "trailing":
				data = append(data, []byte(" {}")...)
				category = "request_json"
			case "oversized":
				data = append(data, bytes.Repeat([]byte(" "), (512<<10)+1-len(data))...)
			case "depth":
				data = []byte(strings.Repeat("[", platformimport.MaxDepth+1) + "0" + strings.Repeat("]", platformimport.MaxDepth+1))
				category = "request_depth"
			case "mapping_count":
				mappings := make([]portablePreviewMapping, platformimport.MaxEntries+1)
				for index := range mappings {
					mappings[index] = portablePreviewMapping{ItemID: fmt.Sprintf("selected-item-%d", index), ProjectID: "private-project-label-canary"}
				}
				members["mappings"] = mappings
				category = "request_count"
			}
			if defect == "unknown" || defect == "missing" || defect == "null" || defect == "case" || defect == "future" || defect == "wrong_type" || defect == "mapping_count" {
				data = portablePreviewJSON(t, members)
			}
			portablePreviewWrite(t, fixture.requestPath, data, 0o600)
			fixture.refusal(nil, category, "import", "--preview-portable", fixture.requestPath, "--json")
			t.Log("delivery: malformed bounded request reached the real binary and refused without startup/source/store mutation or payload output")
		})
	}
}

func TestImportPortablePreviewModeRefusalsBeforeStartup(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name string
		args func(string) []string
	}{
		{"missing_value", func(_ string) []string { return []string{"import", "--preview-portable", "--json"} }},
		{"empty_value", func(_ string) []string { return []string{"import", "--preview-portable=", "--json"} }},
		{"apply", func(path string) []string { return []string{"import", "--preview-portable", path, "--apply", "--json"} }},
		{"no_json", func(path string) []string { return []string{"import", "--preview-portable", path} }},
		{"irrelevant_flag", func(path string) []string {
			return []string{"import", "--preview-portable", path, "--agent", "cursor", "--json"}
		}},
		{"extra_argument", func(path string) []string {
			return []string{"import", "--preview-portable", path, "private-extra-argument-canary", "--json"}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newPortablePreviewCLI(t, "canonical")
			fixture.refusal(nil, "invalid_invocation", test.args(fixture.requestPath)...)
		})
	}
}

func TestImportPortablePreviewSelectedFileRefusals(t *testing.T) {
	t.Parallel()
	for _, defect := range []string{"missing_store", "source_alias", "artifact_alias", "source_file_alias", "source_file_directory", "traversal", "oversized_artifact", "oversized_source", "source_hash", "invalid_artifact", "private_store_mode", "request_alias"} {
		t.Run(defect, func(t *testing.T) {
			fixture := newPortablePreviewCLI(t, "canonical")
			code := ""
			switch defect {
			case "missing_store":
				fixture.request.ArchiveRoot = filepath.Join(fixture.base, "missing-private-archive")
				code = "archive_setup_required"
			case "source_alias":
				alias := filepath.Join(fixture.base, "source-alias")
				if err := os.Symlink(fixture.source, alias); err != nil {
					t.Fatal(err)
				}
				fixture.request.SourceRoot = alias
			case "artifact_alias":
				if err := os.Symlink(fixture.request.ArtifactPath, filepath.Join(fixture.source, "artifact-alias.json")); err != nil {
					t.Fatal(err)
				}
				fixture.request.ArtifactPath = "artifact-alias.json"
			case "source_file_alias", "source_file_directory":
				path := filepath.Join(fixture.source, fixture.sources[0].Path)
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				if defect == "source_file_alias" {
					if err := os.Symlink(filepath.Join(fixture.source, fixture.sources[1].Path), path); err != nil {
						t.Fatal(err)
					}
				} else if err := os.Mkdir(path, 0o700); err != nil {
					t.Fatal(err)
				}
			case "traversal":
				fixture.request.ArtifactPath = "../private-request-canary.json"
			case "oversized_artifact":
				portablePreviewWrite(t, filepath.Join(fixture.source, fixture.request.ArtifactPath), bytes.Repeat([]byte(" "), platformimport.MaxTotalBytes+1), 0o644)
			case "oversized_source":
				portablePreviewWrite(t, filepath.Join(fixture.source, fixture.sources[0].Path), bytes.Repeat([]byte("x"), platformimport.MaxChatBytes+1), 0o644)
			case "source_hash":
				changed := append([]byte(nil), fixture.sources[0].Data...)
				changed[0] = 'X'
				portablePreviewWrite(t, filepath.Join(fixture.source, fixture.sources[0].Path), changed, 0o644)
				code = "source_hash"
			case "invalid_artifact":
				fixture.artifact.Conversations[0].Kind = "claude_native_session"
				portablePreviewWrite(t, filepath.Join(fixture.source, fixture.request.ArtifactPath), portablePreviewJSON(t, fixture.artifact), 0o644)
			case "private_store_mode":
				if err := os.Chmod(fixture.store, 0o755); err != nil {
					t.Fatal(err)
				}
			case "request_alias":
				alias := filepath.Join(fixture.base, "request-alias.json")
				if err := os.Symlink(fixture.requestPath, alias); err != nil {
					t.Fatal(err)
				}
				fixture.requestPath = alias
			}
			if defect == "missing_store" || defect == "source_alias" || defect == "artifact_alias" || defect == "traversal" {
				portablePreviewWrite(t, fixture.requestPath, portablePreviewJSON(t, fixture.request), 0o600)
			}
			fixture.refusal(nil, code, "import", "--preview-portable", fixture.requestPath, "--json")
			t.Log("delivery: unsafe selected real path/object/bytes reached actual binary and refused with complete fixture preservation")
		})
	}
}

func TestImportPortablePreviewDigestBindsSelection(t *testing.T) {
	t.Parallel()
	for _, change := range []string{"source_bytes", "artifact_text", "mapping", "physical_inode"} {
		t.Run(change, func(t *testing.T) {
			fixture := newPortablePreviewCLI(t, "canonical")
			first := fixture.preview(nil, "import", "--preview-portable", fixture.requestPath, "--json")
			switch change {
			case "source_bytes":
				fixture.sources[0].Data = append(fixture.sources[0].Data, []byte("changed\n")...)
				fixture.artifact.Conversations[0].Source.SHA256 = portablePreviewHash(fixture.sources[0].Data)
				fixture.artifact.Conversations[0].Source.Bytes = int64(len(fixture.sources[0].Data))
				portablePreviewWrite(t, filepath.Join(fixture.source, fixture.sources[0].Path), fixture.sources[0].Data, 0o644)
				fixture.writeSelection()
			case "artifact_text":
				fixture.artifact.Conversations[0].Turns[0].Text += " changed normalized text"
				fixture.writeSelection()
			case "mapping":
				fixture.request.Mappings[0].ProjectID = "another-reviewed-project"
				portablePreviewWrite(t, fixture.requestPath, portablePreviewJSON(t, fixture.request), 0o600)
			case "physical_inode":
				path := filepath.Join(fixture.source, fixture.sources[0].Path)
				old, err := os.Open(path)
				if err != nil {
					t.Fatal(err)
				}
				defer old.Close()
				before, err := old.Stat()
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				portablePreviewWrite(t, path, fixture.sources[0].Data, 0o644)
				if err := os.Chtimes(path, before.ModTime(), before.ModTime()); err != nil {
					t.Fatal(err)
				}
				after, err := os.Lstat(path)
				if err != nil || os.SameFile(before, after) || !before.ModTime().Equal(after.ModTime()) {
					t.Fatal("physical identity control did not deliver a distinct inode with identical retained timestamp")
				}
			}
			second := fixture.preview(nil, "import", "--preview-portable", fixture.requestPath, "--json")
			if first.ReviewDigest == second.ReviewDigest {
				t.Fatal("changed actual selected input retained its previously reviewed digest")
			}
			t.Log("delivery: independently changed selected bytes, normalized data, mapping or physical inode requires a new actual preview digest")
		})
	}
}

func (c *portablePreviewCLI) archivePlan() (*platformimport.ArchiveStore, platformimport.PreviewInput, platformimport.Plan) {
	c.t.Helper()
	store, err := platformimport.NewArchiveStore(c.store)
	if err != nil {
		c.t.Fatal(err)
	}
	selection := platformimport.Selection{Origin: c.request.Origin, Mappings: c.request.Mappings}
	observed, err := store.Observe(c.artifact, selection)
	if err != nil {
		c.t.Fatal(err)
	}
	input := platformimport.PreviewInput{Artifact: c.artifact, Selection: selection, Sources: c.sources, Destinations: observed}
	preview, err := platformimport.BuildPreview(input)
	if err != nil {
		c.t.Fatal(err)
	}
	plan, err := platformimport.AdmitPlan(preview, preview.Digest(), input)
	if err != nil {
		c.t.Fatal(err)
	}
	return store, input, plan
}

func TestImportPortablePreviewActualDestinationOwnership(t *testing.T) {
	t.Parallel()
	for _, occupancy := range []string{"foreign_equal_bytes", "committed_owned"} {
		t.Run(occupancy, func(t *testing.T) {
			fixture := newPortablePreviewCLI(t, "canonical")
			first := fixture.preview(nil, "import", "--preview-portable", fixture.requestPath, "--json")
			store, input, plan := fixture.archivePlan()
			if occupancy == "foreign_equal_bytes" {
				entry := plan.Entries()[0]
				portablePreviewWrite(t, filepath.Join(fixture.store, entry.Destination), entry.Bytes, 0o600)
			} else {
				receipt, err := store.Apply(context.Background(), plan, input, privacy.ModeStandard)
				if err != nil || !receipt.Complete {
					t.Fatal("synthetic committed fixture did not reach real archive storage apply")
				}
			}
			second := fixture.preview(nil, "import", "--preview-portable", fixture.requestPath, "--json")
			if first.ReviewDigest == second.ReviewDigest {
				t.Fatal("changed actual destination ownership retained its old preview digest")
			}
			if occupancy == "foreign_equal_bytes" {
				if second.Preview.Summary.Conflicts != 1 || second.Preview.Items[0].Conflict != "foreign_destination" || second.Preview.Summary.AlreadyPresent != 0 {
					t.Fatal("foreign exact payload without storage commit evidence was advertised as owned")
				}
			} else if second.Preview.Summary.AlreadyPresent != 2 || second.Preview.Summary.Creates != 0 || second.Preview.Summary.Conflicts != 0 {
				t.Fatal("actual committed ownership was not surfaced as two read-only no-ops")
			}
			t.Log("delivery: actual storage occupancy changes review digest and distinguishes owner-marked foreign bytes from genuinely committed unchanged archives")
		})
	}
}

func TestImportPortablePreviewTextDoesNotHijackOtherVerbs(t *testing.T) {
	t.Parallel()
	fixture := newPortablePreviewCLI(t, "ordinary")
	out, stderr, code := fixture.run(nil, "tell", "portable-registry-project", "--from=you", "--", "--preview-portable")
	if code != 0 || stderr != "" || !strings.Contains(out, "Posted note") || strings.Contains(out, "review_digest") {
		t.Fatal("literal portable-preview text hijacked an unrelated normal verb")
	}
	data, err := os.ReadFile(filepath.Join(fixture.support, "board", "board.jsonl"))
	if err != nil || !bytes.Contains(data, []byte(`"body":"--preview-portable"`)) {
		t.Fatal("normal fixture board command did not preserve the literal message")
	}
	t.Log("delivery: literal mode text in an unrelated fixture-only board message retains ordinary dispatch; it does not become a portable preview")
}
