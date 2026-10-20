//go:build darwin || linux

package e2e

import (
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

type archiveSetupCLIResponse struct {
	Format        string `json:"format"`
	SchemaVersion int    `json:"schema_version"`
	Mode          string `json:"mode"`
	Receipt       struct {
		Outcome       string `json:"outcome"`
		Created       bool   `json:"created"`
		Ready         bool   `json:"ready"`
		BindingDigest string `json:"binding_digest,omitempty"`
	} `json:"receipt"`
	Error string `json:"error,omitempty"`
}

func archiveSetupCLIArgs(root, mode string) []string {
	return []string{"import", "--setup-archive", root, "--privacy", mode, "--json"}
}

func archiveSetupCLIPrivate(c *portablePreviewCLI, output string) {
	c.t.Helper()
	c.assertPrivateOutput(output)
	for _, canary := range []string{"private-setup-root-canary", "private-setup-parent-canary", "private-foreign-root-content-canary", "private-auth-file-canary"} {
		if strings.Contains(output, canary) {
			c.t.Fatal("archive setup output contains a selected root label or private fixture content")
		}
	}
}

func archiveSetupCLIDecode(c *portablePreviewCLI, output, diagnostics string, code int, outcome string, created, ready bool) archiveSetupCLIResponse {
	c.t.Helper()
	archiveSetupCLIPrivate(c, output+diagnostics)
	decoder := json.NewDecoder(strings.NewReader(output))
	decoder.DisallowUnknownFields()
	var response archiveSetupCLIResponse
	if err := decoder.Decode(&response); err != nil {
		c.t.Fatal("called archive setup API did not emit its versioned content-free receipt")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		c.t.Fatal("archive setup receipt contains trailing output")
	}
	if response.Format != "commandem.archive-root-setup" || response.SchemaVersion != 1 || response.Mode != "explicit_setup" ||
		response.Receipt.Outcome != outcome || response.Receipt.Created != created || response.Receipt.Ready != ready {
		c.t.Fatal("archive setup receipt does not describe the actual directory outcome")
	}
	if ready {
		if code != 0 || diagnostics != "" || response.Error != "" || len(response.Receipt.BindingDigest) != 64 || strings.ToLower(response.Receipt.BindingDigest) != response.Receipt.BindingDigest {
			c.t.Fatal("ready archive root lacks a clean successful bound receipt")
		}
		if _, err := hex.DecodeString(response.Receipt.BindingDigest); err != nil {
			c.t.Fatal("archive setup binding is not an opaque SHA-256 digest")
		}
	} else {
		if code != 1 || response.Error == "" || response.Receipt.BindingDigest != "" || diagnostics != "commandem: archive_setup "+response.Error+"\n" {
			c.t.Fatal("failed called archive setup API lost its actual outcome or categorical error")
		}
		for _, char := range response.Error {
			if !(char >= 'a' && char <= 'z') && !(char >= '0' && char <= '9') && char != '_' {
				c.t.Fatal("archive setup error contains raw OS context or selected values")
			}
		}
	}
	return response
}

func archiveSetupCLIParent(c *portablePreviewCLI, mode os.FileMode) string {
	c.t.Helper()
	parent := filepath.Join(c.base, "private-setup-parent-canary")
	if err := os.Mkdir(parent, 0o700); err != nil {
		c.t.Fatal(err)
	}
	if err := os.Chmod(parent, mode); err != nil {
		c.t.Fatal(err)
	}
	return parent
}

// One new leaf changes its parent's size/mtime. Those two metadata fields are
// the only existing-entry exception; parent identity/mode and all other source,
// original store, startup, request and child-evidence entries stay exact.
func archiveSetupCLIAssertCreation(c *portablePreviewCLI, root string, before map[string]portablePreviewTreeEntry) {
	c.t.Helper()
	rootName, err := filepath.Rel(c.base, root)
	if err != nil || rootName == "." || strings.HasPrefix(rootName, "..") {
		c.t.Fatal("setup creation exception is not one narrowly selected fixture leaf")
	}
	parentName := filepath.Dir(rootName)
	after := portablePreviewTree(c.t, c.base)
	expected, actual := make(map[string]portablePreviewTreeEntry), make(map[string]portablePreviewTreeEntry)
	for name, entry := range before {
		expected[name] = entry
	}
	for name, entry := range after {
		if name != rootName && !strings.HasPrefix(name, rootName+string(filepath.Separator)) {
			actual[name] = entry
		}
	}
	oldParent, oldOK := expected[parentName]
	newParent, newOK := actual[parentName]
	if !oldOK || !newOK || !os.SameFile(oldParent.info, newParent.info) || oldParent.info.Mode() != newParent.info.Mode() {
		c.t.Fatal("archive setup replaced or changed the admitted parent")
	}
	delete(expected, parentName)
	delete(actual, parentName)
	if !portablePreviewTreesEqual(expected, actual) {
		c.t.Fatal("actual archive setup changed protected sources, original store, request, native histories, startup state or provider evidence")
	}
	info, err := os.Lstat(root)
	if err != nil || info.Mode() != os.ModeDir|0o700 {
		c.t.Fatal("archive setup did not create exactly one ordinary 0700 directory")
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != uint32(os.Getuid()) {
		c.t.Fatal("archive setup root is not owned by the current user")
	}
	children, err := os.ReadDir(root)
	if err != nil || len(children) != 0 {
		c.t.Fatal("directory-only setup retained a payload, namespace, lock, journal or another child")
	}
}

func archiveSetupCLIRefused(c *portablePreviewCLI, environment []string, category string, args ...string) {
	c.t.Helper()
	before := portablePreviewTree(c.t, c.base)
	output, diagnostics, code := portableApplyRun(c, nil, environment, args...)
	// Inspect real effects first: an omitted early main route must fail on
	// abandoned-state deletion even when ordinary parsing subsequently refuses.
	c.assertUnchanged(before)
	if code != 2 || output != "" || !strings.HasSuffix(diagnostics, "\n") || strings.Count(diagnostics, "\n") != 1 {
		c.t.Fatal("invalid setup invocation or privacy did not refuse before the directory API")
	}
	matched := false
	for _, family := range []string{"archive_setup", "portable_preview", "portable_apply", "cursor_preview", "cursor_apply"} {
		if diagnostics == "commandem: "+family+" "+category+"\n" {
			matched = true
		}
	}
	if !matched {
		c.t.Fatal("setup preflight refusal is not the agreed fixed import-family category")
	}
	archiveSetupCLIPrivate(c, diagnostics)
}

func TestImportArchiveSetupCreatesOnlyEmptyPrivateLeaf(t *testing.T) {
	t.Parallel()
	for _, scenario := range []struct {
		name, privacy, order string
		parentMode           os.FileMode
		environment          []string
	}{
		{"standard_parent0755", "standard", "import_first", 0o755, nil},
		{"strict_parent0700", "strict", "prefix", 0o700, nil},
		{"inherited_strict_parent0750", "strict", "equals", 0o750, []string{"COMMANDEM_PRIVACY_MODE=strict"}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			fixture := newPortablePreviewCLI(t, "canonical")
			fixture.calibrateDetectors()
			root := filepath.Join(archiveSetupCLIParent(fixture, scenario.parentMode), "private-setup-root-canary")
			args := archiveSetupCLIArgs(root, scenario.privacy)
			if scenario.order == "prefix" {
				args = []string{"--setup-archive", root, "--privacy", scenario.privacy, "--json", "import"}
			} else if scenario.order == "equals" {
				args = []string{"--json", "import", "--setup-archive=" + root, "--privacy=" + scenario.privacy}
			}
			before := portablePreviewTree(t, fixture.base)
			output, diagnostics, code := portableApplyRun(fixture, nil, scenario.environment, args...)
			archiveSetupCLIAssertCreation(fixture, root, before)
			archiveSetupCLIDecode(fixture, output, diagnostics, code, "created", true, true)
			unchanged := portablePreviewTree(t, fixture.base)
			output, diagnostics, code = portableApplyRun(fixture, nil, scenario.environment, archiveSetupCLIArgs(root, scenario.privacy)...)
			fixture.assertUnchanged(unchanged)
			archiveSetupCLIDecode(fixture, output, diagnostics, code, "already_ready", false, true)
			t.Log("delivery: actual binary created one empty current-user 0700 leaf; fresh setup became an unchanged admitted-root no-op")
		})
	}
}

// The canonical/import_first leaf is the actual-main omission control. Valid
// existing-root admission authorizes no writes, so ordinary abandoned-session
// cleanup cannot hide behind an expected setup directory creation.
func TestImportArchiveSetupStartupBoundaryControls(t *testing.T) {
	t.Parallel()
	for _, startup := range []string{"canonical", "legacy"} {
		t.Run(startup, func(t *testing.T) {
			for _, order := range []string{"import_first", "prefix"} {
				t.Run(order, func(t *testing.T) {
					fixture := newPortablePreviewCLI(t, startup)
					fixture.calibrateDetectors()
					portablePreviewWrite(t, filepath.Join(fixture.store, "foreign-root-content"), []byte("private-foreign-root-content-canary"), 0o644)
					args := archiveSetupCLIArgs(fixture.store, "strict")
					if order == "prefix" {
						args = []string{"--setup-archive", fixture.store, "--privacy", "strict", "--json", "import"}
					}
					before := portablePreviewTree(t, fixture.base)
					output, diagnostics, code := portableApplyRun(fixture, nil, nil, args...)
					fixture.assertUnchanged(before)
					archiveSetupCLIDecode(fixture, output, diagnostics, code, "already_ready", false, true)
					t.Log("delivery: calibrated real binary admitted existing directory while preserving foreign contents and original/native/startup/provider trees")
				})
			}
		})
	}
}

func TestImportArchiveSetupInvocationAndPrivacyRefusals(t *testing.T) {
	t.Parallel()
	for _, defect := range []string{"missing_root", "blank_root", "missing_privacy", "blank_privacy", "missing_json", "false_json", "unknown_flag", "extra_positional", "native_apply", "review_digest", "explicit_unknown", "explicit_incognito", "ambient_incognito", "ambient_unknown", "ambient_strict_downgrade", "chat_incognito"} {
		t.Run(defect, func(t *testing.T) {
			fixture := newPortablePreviewCLI(t, "canonical")
			root := filepath.Join(archiveSetupCLIParent(fixture, 0o700), "private-setup-root-canary")
			args, environment, category := archiveSetupCLIArgs(root, "standard"), []string(nil), "invalid_invocation"
			switch defect {
			case "missing_root":
				args = []string{"import", "--setup-archive"}
			case "blank_root":
				args[2] = ""
			case "missing_privacy":
				args = []string{"import", "--setup-archive", root, "--json"}
			case "blank_privacy":
				args[4] = ""
			case "missing_json":
				args = args[:5]
			case "false_json":
				args[5] = "--json=false"
			case "unknown_flag":
				args = append(args, "--unknown-setup-flag")
			case "extra_positional":
				args = append(args, "private-extra-root-canary")
			case "native_apply":
				args = append(args, "--apply")
			case "review_digest":
				args = append(args, "--review-digest", strings.Repeat("a", 64))
			case "explicit_unknown", "explicit_incognito":
				args[4], category = strings.TrimPrefix(defect, "explicit_"), "retention"
			case "ambient_incognito":
				environment, category = []string{"COMMANDEM_PRIVACY_MODE=incognito"}, "retention"
			case "ambient_unknown":
				environment, category = []string{"COMMANDEM_PRIVACY_MODE=unknown"}, "retention"
			case "ambient_strict_downgrade":
				environment, category = []string{"COMMANDEM_PRIVACY_MODE=strict"}, "retention"
			case "chat_incognito":
				environment, category = []string{"COMMANDEM_CHAT_INCOGNITO=1"}, "retention"
			}
			archiveSetupCLIRefused(fixture, environment, category, args...)
		})
	}
}

func TestImportArchiveSetupOperandAndMixedModeBoundary(t *testing.T) {
	t.Parallel()
	for _, operand := range []string{"-", "--", "import"} {
		t.Run("literal_root_"+strings.ReplaceAll(operand, "-", "dash"), func(t *testing.T) {
			fixture := newPortablePreviewCLI(t, "canonical")
			args := []string{"--setup-archive", operand, "--privacy", "strict", "--json", "import"}
			before := portablePreviewTree(t, fixture.base)
			output, diagnostics, code := portableApplyRun(fixture, nil, nil, args...)
			fixture.assertUnchanged(before)
			archiveSetupCLIDecode(fixture, output, diagnostics, code, "not_created", false, false)
		})
	}
	for _, family := range []string{"preview-portable", "apply-portable", "preview-cursor", "apply-cursor", "review-digest"} {
		t.Run(family+"_consumed_delimiter", func(t *testing.T) {
			fixture := newPortablePreviewCLI(t, "canonical")
			root := filepath.Join(archiveSetupCLIParent(fixture, 0o700), "private-setup-root-canary")
			archiveSetupCLIRefused(fixture, nil, "invalid_invocation", "--"+family, "--", "import", "--setup-archive", root, "--privacy", "strict", "--json")
		})
		t.Run(family+"_after_setup_delimiter_operand", func(t *testing.T) {
			fixture := newPortablePreviewCLI(t, "canonical")
			archiveSetupCLIRefused(fixture, nil, "invalid_invocation", "--setup-archive", "--", "--"+family, "-", "import", "--privacy", "strict", "--json")
		})
	}
}

func TestImportArchiveSetupUnsafeRootsRemainUnchanged(t *testing.T) {
	t.Parallel()
	for _, defect := range []string{"public_existing_root", "foreign_file", "symlink_root", "fifo_root", "missing_parent", "writable_parent", "special_parent_mode", "git_parent", "git_ancestor", "symlink_parent", "git_leaf", "root_directory", "noncanonical", "control_character", "existing_auth_file"} {
		t.Run(defect, func(t *testing.T) {
			fixture := newPortablePreviewCLI(t, "canonical")
			parent := archiveSetupCLIParent(fixture, 0o700)
			root := filepath.Join(parent, "private-setup-root-canary")
			switch defect {
			case "public_existing_root":
				if err := os.Mkdir(root, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.Chmod(root, 0o755); err != nil {
					t.Fatal(err)
				}
			case "foreign_file":
				portablePreviewWrite(t, root, []byte("private-foreign-root-content-canary"), 0o600)
			case "symlink_root":
				if err := os.Symlink(fixture.store, root); err != nil {
					t.Fatal(err)
				}
			case "fifo_root":
				if err := syscall.Mkfifo(root, 0o600); err != nil {
					t.Fatal(err)
				}
			case "missing_parent":
				root = filepath.Join(parent, "absent-intermediate", "private-setup-root-canary")
			case "writable_parent", "special_parent_mode":
				mode := os.FileMode(0o777)
				if defect == "special_parent_mode" {
					mode = 0o700 | os.ModeSticky
				}
				if err := os.Chmod(parent, mode); err != nil {
					t.Fatal(err)
				}
			case "git_parent":
				portablePreviewWrite(t, filepath.Join(parent, ".git"), []byte("gitdir: synthetic-linked-worktree\n"), 0o644)
			case "git_ancestor":
				root = filepath.Join(fixture.source, "private-setup-root-canary")
			case "symlink_parent":
				alias := filepath.Join(fixture.base, "private-setup-parent-alias")
				if err := os.Symlink(parent, alias); err != nil {
					t.Fatal(err)
				}
				root = filepath.Join(alias, "private-setup-root-canary")
			case "git_leaf":
				root = filepath.Join(parent, ".git")
			case "root_directory":
				root = string(filepath.Separator)
			case "noncanonical":
				root = parent + "//private-setup-root-canary"
			case "control_character":
				root += "\nprivate-root-line-canary"
			case "existing_auth_file":
				root = filepath.Join(fixture.home, ".codex", "auth.json")
				portablePreviewWrite(t, root, []byte("private-auth-file-canary"), 0o600)
			}
			before := portablePreviewTree(t, fixture.base)
			output, diagnostics, code := portableApplyRun(fixture, nil, nil, archiveSetupCLIArgs(root, "strict")...)
			fixture.assertUnchanged(before)
			archiveSetupCLIDecode(fixture, output, diagnostics, code, "not_created", false, false)
		})
	}
}

func TestImportArchiveSetupEnablesSeparateFreshImportPreviews(t *testing.T) {
	t.Parallel()
	for _, family := range []string{"portable", "cursor"} {
		t.Run(family, func(t *testing.T) {
			var fixture *portablePreviewCLI
			var cursorFixture *cursorPreviewCLI
			if family == "cursor" {
				cursorFixture = newCursorPreviewCLI(t, "canonical")
				fixture = cursorFixture.portablePreviewCLI
			} else {
				fixture = newPortablePreviewCLI(t, "canonical")
			}
			root := filepath.Join(archiveSetupCLIParent(fixture, 0o755), "private-setup-root-canary")
			if cursorFixture != nil {
				cursorFixture.selected.ArchiveRoot = root
				cursorFixture.writeRequest()
				cursorFixture.refusal(nil, nil, "archive_setup_required", cursorPreviewArgs(fixture.requestPath)...)
			} else {
				fixture.request.ArchiveRoot = root
				fixture.writeSelection()
				fixture.refusal(nil, "archive_setup_required", "import", "--preview-portable", fixture.requestPath, "--json")
			}
			before := portablePreviewTree(t, fixture.base)
			output, diagnostics, code := portableApplyRun(fixture, nil, nil, archiveSetupCLIArgs(root, "strict")...)
			archiveSetupCLIAssertCreation(fixture, root, before)
			archiveSetupCLIDecode(fixture, output, diagnostics, code, "created", true, true)
			if cursorFixture != nil {
				response := cursorFixture.preview(nil, nil, cursorPreviewArgs(fixture.requestPath)...)
				if response.Preview.Summary.Creates != 2 || response.Preview.Summary.Conflicts != 0 {
					t.Fatal("separate fresh Cursor preview did not consume the explicitly provisioned empty root")
				}
			} else {
				response := fixture.preview(nil, "import", "--preview-portable", fixture.requestPath, "--json")
				if response.Preview.Summary.Creates != 2 || response.Preview.Summary.Conflicts != 0 {
					t.Fatal("separate fresh portable preview did not consume the explicitly provisioned empty root")
				}
			}
			t.Log("delivery: missing-root preview refused without writes, explicit setup made only an empty directory, separate fresh selected-source preview then succeeded")
		})
	}
}
