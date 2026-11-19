//go:build darwin || linux

package platformimport

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"

	"github.com/CommandemAI/commandem/internal/privacy"
)

func archiveSetupDirectory(t *testing.T, name string, mode os.FileMode) {
	t.Helper()
	if err := os.Mkdir(name, mode.Perm()); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(name, mode); err != nil {
		t.Fatal(err)
	}
}

func archiveSetupExpectReceipt(t *testing.T, receipt ArchiveSetupReceipt, outcome string, created, ready bool) {
	t.Helper()
	if receipt.Outcome != outcome || receipt.Created != created || receipt.Ready != ready || ready != hash.MatchString(receipt.BindingDigest) || !ready && receipt.BindingDigest != "" {
		t.Fatalf("setup receipt does not describe the actual directory outcome: %#v", receipt)
	}
}

func TestArchiveSetupAdmissionBeforeIO(t *testing.T) {
	base := archiveFSRoot(t)
	root := filepath.Join(base, "archive")
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	credential := "sk-" + strings.Repeat("a", 48)
	for _, test := range []struct {
		name, root, category string
		ctx                  context.Context
		mode                 privacy.Mode
	}{
		{"nil_context", root, "cancelled", nil, privacy.ModeStandard},
		{"cancelled", root, "cancelled", cancelled, privacy.ModeStrict},
		{"empty_mode", root, "retention", context.Background(), ""},
		{"incognito", root, "retention", context.Background(), privacy.ModeIncognito},
		{"unknown_mode", root, "retention", context.Background(), "synthetic-mode-canary"},
		{"empty_root", "", "path", context.Background(), privacy.ModeStandard},
		{"relative", "synthetic-private-root", "path", context.Background(), privacy.ModeStandard},
		{"unclean", root + "/.", "path", context.Background(), privacy.ModeStrict},
		{"filesystem_root", "/", "path", context.Background(), privacy.ModeStandard},
		{"git_leaf", filepath.Join(base, ".git"), "path", context.Background(), privacy.ModeStandard},
		{"backslash", root + "\\alias", "path", context.Background(), privacy.ModeStandard},
		{"nul", root + "\x00", "path", context.Background(), privacy.ModeStandard},
		{"newline", root + "\n", "path", context.Background(), privacy.ModeStandard},
		{"control", root + "\t", "path", context.Background(), privacy.ModeStandard},
		{"invalid_unicode", root + string([]byte{0xff}), "path", context.Background(), privacy.ModeStandard},
		{"oversized", "/" + strings.Repeat("a", 4096), "path", context.Background(), privacy.ModeStandard},
		{"known_credential", filepath.Join(base, credential), "path", context.Background(), privacy.ModeStrict},
	} {
		t.Run(test.name, func(t *testing.T) {
			before := archiveFSTree(t, base)
			ioCalls, stageCalls := 0, 0
			receipt, err := setupArchiveRoot(test.ctx, test.root, test.mode, archiveSetupHooks{
				beforeIO: func() { ioCalls++ },
				stage:    func(string) error { stageCalls++; return nil },
			})
			expectArchiveFSError(t, err, test.category)
			archiveSetupExpectReceipt(t, receipt, "not_created", false, false)
			if ioCalls != 0 || stageCalls != 0 || !reflect.DeepEqual(before, archiveFSTree(t, base)) {
				t.Fatal("pure setup refusal entered filesystem admission or changed a synthetic tree")
			}
			encoded, encodeErr := json.Marshal(receipt)
			if encodeErr != nil || strings.Contains(string(encoded)+err.Error(), "synthetic-private-root") || strings.Contains(string(encoded)+err.Error(), credential) || strings.Contains(string(encoded)+err.Error(), base) {
				t.Fatal("setup refusal exposed a private path or known credential")
			}
		})
	}
	ioCalls, createCalls := 0, 0
	receipt, err := setupArchiveRoot(context.Background(), root, privacy.ModeStandard, archiveSetupHooks{
		beforeIO: func() { ioCalls++ },
		stage: func(stage string) error {
			if stage == "before_create" {
				createCalls++
			}
			return nil
		},
	})
	if err != nil || ioCalls != 1 || createCalls != 1 {
		t.Fatal("healthy setup did not calibrate the actual filesystem observer and create boundary")
	}
	archiveSetupExpectReceipt(t, receipt, "created", true, true)
	t.Log("delivery: invalid context/privacy/path/credential cases recorded zero filesystem-observer calls; healthy actual creation recorded one observer and one create-boundary call")
}

func TestArchiveSetupCreatesOnePrivateLeaf(t *testing.T) {
	for _, mode := range []os.FileMode{0o700, 0o750, 0o755} {
		for _, privacyMode := range []privacy.Mode{privacy.ModeStandard, privacy.ModeStrict} {
			t.Run(mode.String()+"_"+string(privacyMode), func(t *testing.T) {
				base := archiveFSRoot(t)
				parent := filepath.Join(base, "selected-parent")
				archiveSetupDirectory(t, parent, mode)
				archiveFSWrite(t, filepath.Join(parent, "unrelated.txt"), []byte("synthetic unrelated original"), 0o640)
				before := archiveFSTree(t, parent)
				root := filepath.Join(parent, "archive")
				receipt, err := SetupArchiveRoot(context.Background(), root, privacyMode)
				if err != nil {
					t.Fatal(err)
				}
				archiveSetupExpectReceipt(t, receipt, "created", true, true)
				info, err := os.Lstat(root)
				if err != nil || archivePrivateInfo(info, true, 0) != nil {
					t.Fatal("created leaf did not have actual current-user ownership and exact 0700 mode")
				}
				children, err := os.ReadDir(root)
				if err != nil || len(children) != 0 {
					t.Fatal("setup retained payload, namespace, lock or journal state")
				}
				after := archiveFSTree(t, parent)
				if len(after) != len(before)+1 || after["archive"].Mode != os.ModeDir|0o700 {
					t.Fatal("setup did not create exactly one private directory")
				}
				delete(after, "archive")
				if !reflect.DeepEqual(before, after) {
					t.Fatal("setup changed the selected parent or unrelated original")
				}
				if _, err := NewArchiveStore(root); err != nil {
					t.Fatal("created root failed unchanged archive constructor admission")
				}
				beforeRetry := archiveFSTree(t, parent)
				retry, err := SetupArchiveRoot(context.Background(), root, privacyMode)
				if err != nil {
					t.Fatal(err)
				}
				archiveSetupExpectReceipt(t, retry, "already_ready", false, true)
				if retry.BindingDigest != receipt.BindingDigest || !reflect.DeepEqual(beforeRetry, archiveFSTree(t, parent)) {
					t.Fatal("existing readiness changed the root binding or synthetic tree")
				}
			})
		}
	}
	t.Log("delivery: actual 0700/0750/0755 selected parents and Standard/Strict admission created only an empty exact0700 current-user child; unchanged constructor and read-only retry admitted it")
}

func TestArchiveSetupExistingReadinessDoesNotCertifyPayload(t *testing.T) {
	base := archiveFSRoot(t)
	parent := filepath.Join(base, "parent")
	archiveSetupDirectory(t, parent, 0o777)
	root := filepath.Join(parent, "existing")
	archiveSetupDirectory(t, root, 0o700)
	archiveFSWrite(t, filepath.Join(root, "foreign.txt"), []byte("ordinary content with no importer provenance"), 0o644)
	before := archiveFSTree(t, base)
	stages := 0
	receipt, err := setupArchiveRoot(context.Background(), root, privacy.ModeStrict, archiveSetupHooks{stage: func(string) error {
		stages++
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	archiveSetupExpectReceipt(t, receipt, "already_ready", false, true)
	if stages != 0 || !reflect.DeepEqual(before, archiveFSTree(t, base)) {
		t.Fatal("existing constructor admission entered creation stages or changed foreign content")
	}
	t.Log("delivery: existing admitted0700 root with unrelated0644 content under writable parent remained byte/mode exact; readiness certifies root admission only")
}

func TestArchiveSetupUnsafeObjectsRemainUnchanged(t *testing.T) {
	for _, test := range []struct {
		name, category string
		prepare        func(*testing.T, string) string
	}{
		{"missing_parent", "root", func(_ *testing.T, base string) string { return filepath.Join(base, "missing-parent", "archive") }},
		{"existing_file", "root", func(t *testing.T, base string) string {
			name := filepath.Join(base, "archive")
			archiveFSWrite(t, name, []byte("foreign original bytes"), 0o600)
			return name
		}},
		{"existing_fifo", "root", func(t *testing.T, base string) string {
			name := filepath.Join(base, "archive")
			if err := syscall.Mkfifo(name, 0o600); err != nil {
				t.Fatal(err)
			}
			return name
		}},
		{"existing_0755", "mode", func(t *testing.T, base string) string {
			name := filepath.Join(base, "archive")
			archiveSetupDirectory(t, name, 0o755)
			archiveFSWrite(t, filepath.Join(name, "original.txt"), []byte("foreign directory bytes"), 0o644)
			return name
		}},
		{"root_symlink", "root", func(t *testing.T, base string) string {
			archiveSetupDirectory(t, filepath.Join(base, "original"), 0o700)
			name := filepath.Join(base, "archive")
			if err := os.Symlink("original", name); err != nil {
				t.Fatal(err)
			}
			return name
		}},
		{"ancestor_symlink", "root", func(t *testing.T, base string) string {
			archiveSetupDirectory(t, filepath.Join(base, "original"), 0o755)
			if err := os.Symlink("original", filepath.Join(base, "alias")); err != nil {
				t.Fatal(err)
			}
			return filepath.Join(base, "alias", "archive")
		}},
		{"group_write", "mode", func(t *testing.T, base string) string {
			name := filepath.Join(base, "parent")
			archiveSetupDirectory(t, name, 0o770)
			return filepath.Join(name, "archive")
		}},
		{"world_write", "mode", func(t *testing.T, base string) string {
			name := filepath.Join(base, "parent")
			archiveSetupDirectory(t, name, 0o702)
			return filepath.Join(name, "archive")
		}},
		{"parent_sticky", "mode", func(t *testing.T, base string) string {
			name := filepath.Join(base, "parent")
			archiveSetupDirectory(t, name, os.ModeSticky|0o700)
			return filepath.Join(name, "archive")
		}},
		{"parent_setgid", "mode", func(t *testing.T, base string) string {
			// A successful Chmod can drop setgid when the inherited group is
			// not our effective group. Deliver the unsafe fixture, then verify it.
			if err := os.Chown(base, -1, os.Getegid()); err != nil {
				t.Fatal("private setgid fixture group preparation failed")
			}
			name := filepath.Join(base, "parent")
			archiveSetupDirectory(t, name, os.ModeSetgid|0o700)
			info, err := os.Lstat(name)
			if err != nil {
				t.Fatal("private setgid fixture observation failed")
			}
			stat, ok := info.Sys().(*syscall.Stat_t)
			if !ok || stat == nil || stat.Gid != uint32(os.Getegid()) || info.Mode()&os.ModeSetgid == 0 {
				t.Fatal("private setgid fixture was not delivered")
			}
			return filepath.Join(name, "archive")
		}},
		{"git_directory", "git", func(t *testing.T, base string) string {
			archiveSetupDirectory(t, filepath.Join(base, ".git"), 0o700)
			return filepath.Join(base, "archive")
		}},
		{"worktree_git_file", "git", func(t *testing.T, base string) string {
			archiveFSWrite(t, filepath.Join(base, ".git"), []byte("gitdir: synthetic-only"), 0o600)
			archiveSetupDirectory(t, filepath.Join(base, "parent"), 0o755)
			return filepath.Join(base, "parent", "archive")
		}},
		{"existing_root_git", "git", func(t *testing.T, base string) string {
			name := filepath.Join(base, "archive")
			archiveSetupDirectory(t, name, 0o700)
			archiveFSWrite(t, filepath.Join(name, ".git"), []byte("synthetic git marker"), 0o600)
			return name
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			base := archiveFSRoot(t)
			root := test.prepare(t, base)
			before := archiveFSTree(t, base)
			receipt, err := SetupArchiveRoot(context.Background(), root, privacy.ModeStandard)
			expectArchiveFSError(t, err, test.category)
			archiveSetupExpectReceipt(t, receipt, "not_created", false, false)
			if !reflect.DeepEqual(before, archiveFSTree(t, base)) {
				t.Fatal("unsafe admission repaired, recursively created or changed a synthetic original")
			}
		})
	}
	t.Log("delivery: missing parents, file/FIFO/alias occupants, unsafe modes and actual Git directory/worktree-file markers reached setup; all names/modes/bytes remained exact")
}

type archiveSetupInfo struct {
	os.FileInfo
	stat syscall.Stat_t
}

func (info archiveSetupInfo) Sys() any { return &info.stat }

func TestArchiveSetupParentOwnershipPredicate(t *testing.T) {
	base := archiveFSRoot(t)
	info, err := os.Lstat(base)
	if err != nil {
		t.Fatal(err)
	}
	stat := *info.Sys().(*syscall.Stat_t)
	stat.Uid = uint32(os.Getuid()) + 1
	expectArchiveFSError(t, archiveSetupParentInfo(archiveSetupInfo{FileInfo: info, stat: stat}), "ownership")
	if err := archiveSetupParentInfo(info); err != nil {
		t.Fatal("actual current-user parent failed ownership calibration")
	}
	t.Log("delivery: copied stat with distinct synthetic UID fails the real parent predicate; actual current-user stat passes, no privileged ownership mutation claimed")
}

func TestArchiveSetupParentRetargetBeforeCreateNoDirectoryEffects(t *testing.T) {
	base := archiveFSRoot(t)
	parent, moved := filepath.Join(base, "parent"), filepath.Join(base, "moved-parent")
	archiveSetupDirectory(t, parent, 0o755)
	archiveFSWrite(t, filepath.Join(parent, "original.txt"), []byte("admitted parent original"), 0o640)
	root := filepath.Join(parent, "archive")
	var beforeMoved, beforeReplacement any
	delivered := 0
	receipt, err := setupArchiveRoot(context.Background(), root, privacy.ModeStandard, archiveSetupHooks{stage: func(stage string) error {
		if stage != "before_create" {
			return nil
		}
		if err := os.Rename(parent, moved); err != nil {
			t.Fatal(err)
		}
		archiveSetupDirectory(t, parent, 0o755)
		archiveFSWrite(t, filepath.Join(parent, "replacement.txt"), []byte("replacement parent original"), 0o600)
		oldInfo, oldErr := os.Lstat(moved)
		newInfo, newErr := os.Lstat(parent)
		if oldErr != nil || newErr != nil || os.SameFile(oldInfo, newInfo) || oldInfo.Mode() != newInfo.Mode() {
			t.Fatal("parent-retarget fixture did not deliver distinct inodes at equal modes")
		}
		beforeMoved, beforeReplacement = archiveFSTree(t, moved), archiveFSTree(t, parent)
		delivered++
		t.Log("delivery before verdict: admitted parent was renamed after descriptor admission; named replacement has distinct physical inode and equal0755 mode")
		return nil
	}})
	if delivered != 1 {
		t.Fatal("parent-retarget treatment did not reach the actual before-create boundary")
	}
	// This actual-effects assertion is deliberately first. Omitting only the R3
	// immediate checker still returns an identity error later, but mkdir has then
	// retained a new child through the descriptor in the moved admitted parent.
	if !reflect.DeepEqual(beforeMoved, archiveFSTree(t, moved)) || !reflect.DeepEqual(beforeReplacement, archiveFSTree(t, parent)) {
		t.Fatal("R3 no-directory-effects: parent retarget allowed creation in the admitted or replacement directory")
	}
	expectArchiveFSError(t, err, "identity")
	archiveSetupExpectReceipt(t, receipt, "not_created", false, false)
}

func TestArchiveSetupAncestorRetargetBeforeCreateNoDirectoryEffects(t *testing.T) {
	base := archiveFSRoot(t)
	ancestor, moved := filepath.Join(base, "ancestor"), filepath.Join(base, "moved-ancestor")
	archiveSetupDirectory(t, ancestor, 0o755)
	parent := filepath.Join(ancestor, "parent")
	archiveSetupDirectory(t, parent, 0o755)
	parentBefore, err := os.Lstat(parent)
	if err != nil {
		t.Fatal(err)
	}
	var before any
	delivered := false
	receipt, err := setupArchiveRoot(context.Background(), filepath.Join(parent, "archive"), privacy.ModeStrict, archiveSetupHooks{stage: func(stage string) error {
		if stage != "before_create" {
			return nil
		}
		if err := os.Rename(ancestor, moved); err != nil {
			t.Fatal(err)
		}
		archiveSetupDirectory(t, ancestor, 0o755)
		if err := os.Rename(filepath.Join(moved, "parent"), parent); err != nil {
			t.Fatal(err)
		}
		parentAfter, err := os.Lstat(parent)
		if err != nil || !os.SameFile(parentBefore, parentAfter) {
			t.Fatal("ancestor treatment did not preserve the selected parent's physical identity")
		}
		before, delivered = archiveFSTree(t, base), true
		t.Log("delivery before verdict: a named ancestor was replaced at equal mode while the admitted immediate-parent inode was preserved")
		return nil
	}})
	if !delivered || !reflect.DeepEqual(before, archiveFSTree(t, base)) {
		t.Fatal("ancestor replacement was not delivered or allowed directory effects")
	}
	expectArchiveFSError(t, err, "identity")
	archiveSetupExpectReceipt(t, receipt, "not_created", false, false)
}

func TestArchiveSetupLateCollisionNeverAdopts(t *testing.T) {
	for _, occupant := range []string{"file", "symlink", "directory"} {
		t.Run(occupant, func(t *testing.T) {
			base := archiveFSRoot(t)
			parent := filepath.Join(base, "parent")
			archiveSetupDirectory(t, parent, 0o755)
			archiveSetupDirectory(t, filepath.Join(parent, "foreign"), 0o700)
			root := filepath.Join(parent, "archive")
			var before any
			delivered := false
			receipt, err := setupArchiveRoot(context.Background(), root, privacy.ModeStandard, archiveSetupHooks{stage: func(stage string) error {
				if stage != "before_create" {
					return nil
				}
				switch occupant {
				case "file":
					archiveFSWrite(t, root, []byte("late foreign collision"), 0o600)
				case "symlink":
					if err := os.Symlink("foreign", root); err != nil {
						t.Fatal(err)
					}
				case "directory":
					archiveSetupDirectory(t, root, 0o700)
				}
				before, delivered = archiveFSTree(t, parent), true
				return nil
			}})
			if !delivered || !reflect.DeepEqual(before, archiveFSTree(t, parent)) {
				t.Fatal("late collision was not delivered or its occupant changed")
			}
			expectArchiveFSError(t, err, "collision")
			archiveSetupExpectReceipt(t, receipt, "not_created", false, false)
		})
	}
	t.Log("delivery: actual file, symlink and valid0700 directory appeared after initial absence and descriptor admission; each remained unchanged and none became already_ready")
}

func TestArchiveSetupDeliveredPreCreateRestrictions(t *testing.T) {
	for _, treatment := range []string{"cancelled", "parent_mode", "git_marker", "interrupted"} {
		t.Run(treatment, func(t *testing.T) {
			base := archiveFSRoot(t)
			parent := filepath.Join(base, "parent")
			archiveSetupDirectory(t, parent, 0o755)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var before any
			category := ""
			receipt, err := setupArchiveRoot(ctx, filepath.Join(parent, "archive"), privacy.ModeStrict, archiveSetupHooks{stage: func(stage string) error {
				if stage != "before_create" {
					return nil
				}
				switch treatment {
				case "cancelled":
					cancel()
					category = "cancelled"
				case "parent_mode":
					if err := os.Chmod(parent, 0o777); err != nil {
						t.Fatal(err)
					}
					category = "identity"
				case "git_marker":
					archiveFSWrite(t, filepath.Join(parent, ".git"), []byte("late synthetic git marker"), 0o600)
					category = "git"
				case "interrupted":
					category = "interrupted"
				}
				before = archiveFSTree(t, parent)
				if treatment == "interrupted" {
					return errors.New("synthetic private error payload")
				}
				return nil
			}})
			expectArchiveFSError(t, err, category)
			archiveSetupExpectReceipt(t, receipt, "not_created", false, false)
			if !reflect.DeepEqual(before, archiveFSTree(t, parent)) || strings.Contains(err.Error(), "synthetic private error payload") {
				t.Fatal("late pre-create refusal retained a leaf or leaked the fault's payload")
			}
		})
	}
}

func TestArchiveSetupPostCreateFailuresRetainHonestOutcomes(t *testing.T) {
	for _, treatment := range []string{"root_retarget", "root_mode", "parent_retarget", "cancelled", "git_marker", "after_create_fault", "before_sync_fault"} {
		t.Run(treatment, func(t *testing.T) {
			base := archiveFSRoot(t)
			parent := filepath.Join(base, "parent")
			archiveSetupDirectory(t, parent, 0o755)
			root := filepath.Join(parent, "archive")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var before any
			category, delivered := "", false
			receipt, err := setupArchiveRoot(ctx, root, privacy.ModeStandard, archiveSetupHooks{stage: func(stage string) error {
				if treatment == "before_sync_fault" && stage == "before_sync" {
					category, delivered = "interrupted", true
					before = archiveFSTree(t, base)
					return errors.New("synthetic private sync-stage error")
				}
				if stage != "after_create" || treatment == "before_sync_fault" {
					return nil
				}
				createdInfo, err := os.Lstat(root)
				if err != nil || archivePrivateInfo(createdInfo, true, 0) != nil {
					t.Fatal("post-create fixture did not receive an actual private created leaf")
				}
				switch treatment {
				case "root_retarget":
					if err := os.Rename(root, filepath.Join(parent, "retained-created-root")); err != nil {
						t.Fatal(err)
					}
					archiveSetupDirectory(t, root, 0o700)
					archiveFSWrite(t, filepath.Join(root, "foreign.txt"), []byte("replacement root original"), 0o600)
					replacement, err := os.Lstat(root)
					if err != nil || os.SameFile(createdInfo, replacement) {
						t.Fatal("root replacement did not deliver a distinct physical inode")
					}
					category = "identity"
				case "root_mode":
					if err := os.Chmod(root, 0o755); err != nil {
						t.Fatal(err)
					}
					category = "mode"
				case "parent_retarget":
					if err := os.Rename(parent, filepath.Join(base, "retained-parent")); err != nil {
						t.Fatal(err)
					}
					archiveSetupDirectory(t, parent, 0o755)
					category = "identity"
				case "cancelled":
					cancel()
					category = "cancelled"
				case "git_marker":
					archiveFSWrite(t, filepath.Join(parent, ".git"), []byte("late post-create git marker"), 0o600)
					category = "git"
				case "after_create_fault":
					category = "interrupted"
				}
				before, delivered = archiveFSTree(t, base), true
				t.Log("delivery before verdict: actual empty current-user0700 leaf existed before the post-create treatment")
				if treatment == "after_create_fault" {
					return errors.New("synthetic private post-create error")
				}
				return nil
			}})
			if !delivered {
				t.Fatal("post-create treatment did not reach its actual stage")
			}
			expectArchiveFSError(t, err, category)
			archiveSetupExpectReceipt(t, receipt, "created_not_ready", true, false)
			if !reflect.DeepEqual(before, archiveFSTree(t, base)) {
				t.Fatal("post-create failure repaired, deleted or changed retained evidence")
			}
			encoded, encodeErr := json.Marshal(receipt)
			if encodeErr != nil || strings.Contains(string(encoded)+err.Error(), base) || strings.Contains(err.Error(), "synthetic private") {
				t.Fatal("partial setup receipt or error exposed private path/fault data")
			}
		})
	}
	t.Log("delivery: physical root/parent replacement, unsafe child mode, cancellation and Git insertion produced truthful retained partial outcomes; private interruption hooks certify the named stages, not an injected Sync syscall failure")
}

func TestArchiveSetupRestrictiveUmaskSubprocess(t *testing.T) {
	const childFlag = "COMMANDEM_ARCHIVE_SETUP_UMASK_CHILD"
	const rootVariable = "COMMANDEM_ARCHIVE_SETUP_UMASK_ROOT"
	if os.Getenv(childFlag) == "1" {
		root := os.Getenv(rootVariable)
		oldMask := syscall.Umask(0o700)
		defer syscall.Umask(oldMask)
		receipt, err := SetupArchiveRoot(context.Background(), root, privacy.ModeStrict)
		expectArchiveFSError(t, err, "mode")
		archiveSetupExpectReceipt(t, receipt, "created_not_ready", true, false)
		info, statErr := os.Lstat(root)
		if statErr != nil || info.Mode() != os.ModeDir {
			t.Fatal("restrictive umask did not retain the actual unmodified zero-permission child")
		}
		t.Log("delivery: isolated process umask0700 produced actual retained mode0000 child; setup reported created_not_ready without chmod or rollback")
		return
	}
	base := archiveFSRoot(t)
	root := filepath.Join(base, "archive")
	command := exec.Command(os.Args[0], "-test.run=^TestArchiveSetupRestrictiveUmaskSubprocess$", "-test.v")
	command.Env = []string{childFlag + "=1", rootVariable + "=" + root}
	output, err := command.CombinedOutput()
	if err != nil || !strings.Contains(string(output), "isolated process umask0700 produced actual retained mode0000 child") {
		t.Fatalf("isolated restrictive-umask control did not complete: %v\n%s", err, output)
	}
	info, err := os.Lstat(root)
	if err != nil || info.Mode() != os.ModeDir {
		t.Fatal("subprocess's refused created directory was not retained unchanged")
	}
	// Fixture cleanup has a separate owner from setup; let TempDir remove its
	// synthetic unreadable child without attributing cleanup to the API.
	t.Cleanup(func() { _ = os.Chmod(root, 0o700) })
	t.Log("delivery: real setup ran only in an isolated child with restrictive umask and a synthetic selected root; parent's process umask was never changed")
}
