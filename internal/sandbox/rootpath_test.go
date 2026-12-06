package sandbox

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRoleWritableRootsAreOffByDefaultAndExemptLeadership(t *testing.T) {
	physical, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	approved := WritableRootInputs{Project: physical, Temp: physical}
	policy := ExtraRootPolicy{ApprovedByRole: map[string]WritableRootInputs{
		"worker": approved, "admiral": approved, "coordinator": approved, "side": approved,
	}}
	if roots, err := policy.ForRole("worker"); err != nil || len(roots) != 0 {
		t.Fatalf("disabled policy selected roots: %v, %v", roots, err)
	}
	policy.Enabled = true
	for _, role := range []string{"admiral", "Coordinator", "side", "", "new-worker"} {
		if roots, err := policy.ForRole(role); err != nil || len(roots) != 0 {
			t.Errorf("role %q received roots: %v, %v", role, roots, err)
		}
	}
	roots, err := policy.ForRole("worker")
	if err != nil || len(roots) != 1 || roots[0] != physical {
		t.Fatalf("worker has unexpected roots: %v, %v", roots, err)
	}
}

func TestWritableRootInputsRejectBroadOrInvalidDirectories(t *testing.T) {
	fixture := t.TempDir()
	file := filepath.Join(fixture, "file")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		"relative", filepath.VolumeName(fixture) + string(filepath.Separator),
		file, home, filepath.Join(fixture, "missing"), filepath.Join(fixture, "*"),
	} {
		if _, err := (WritableRootInputs{Project: path}).Canonical(); err == nil {
			t.Errorf("accepted a broad or invalid writable directory: %s", filepath.Base(path))
		}
	}
}

func TestWritableRootsRefuseOverridesOfSupportScope(t *testing.T) {
	fixture := t.TempDir()
	support := filepath.Join(fixture, "support")
	mailbox := filepath.Join(support, "announce_named")
	for _, dir := range []string{support, mailbox} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for name, input := range map[string]WritableRootInputs{
		"support parent": {SupportDir: support, Project: fixture},
		"support itself": {SupportDir: support, Worktrees: support},
		"support descendant through another field": {SupportDir: support, Temp: mailbox},
		"untyped operation":                        {SupportDir: support, SupportOperations: []SupportOperation{"policy.toml"}},
		"missing support directory":                {SupportOperations: []SupportOperation{SupportNamedMailbox}},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := input.Canonical(); err == nil {
				t.Fatal("accepted a root outside the selected operation scopes")
			}
		})
	}
	redirect := filepath.Join(support, "slots")
	if err := os.Symlink(mailbox, redirect); err != nil {
		t.Skipf("cannot create synthetic redirect: %v", err)
	}
	input := WritableRootInputs{SupportDir: support, SupportOperations: []SupportOperation{SupportBuildSlots}}
	if _, err := input.Canonical(); err == nil {
		t.Fatal("accepted a redirected support operation")
	}
}
