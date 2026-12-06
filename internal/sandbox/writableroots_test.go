package sandbox

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestRoleWritableRootsSeatbeltEffect(t *testing.T) {
	requireSandbox(t)
	fixture := t.TempDir()
	project := filepath.Join(fixture, "project")
	support := filepath.Join(fixture, "support")
	mailbox := filepath.Join(support, "announce_named")
	worktrees := filepath.Join(fixture, "worktrees")
	scratch := filepath.Join(fixture, "scratch")
	sibling := filepath.Join(fixture, "sibling")
	for _, dir := range []string{project, support, mailbox, worktrees, scratch, sibling} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(baseline, approved, protected []string, dir, markerName string, allowed bool) {
		t.Helper()
		marker := filepath.Join(dir, markerName)
		name, args, err := WrapWithApprovedRoots("/usr/bin/touch", []string{marker}, baseline, approved, protected, false)
		if err != nil {
			t.Fatalf("could not apply Seatbelt: %v", err)
		}
		output, err := exec.Command(name, args...).CombinedOutput()
		if _, statErr := os.Stat(marker); allowed {
			if err != nil || statErr != nil {
				t.Errorf("write to %s must succeed: command=%v stat=%v output=%s", filepath.Base(dir), err, statErr, output)
			}
		} else if err == nil || !os.IsNotExist(statErr) {
			t.Errorf("write to %s must stay denied: command=%v stat=%v output=%s", filepath.Base(dir), err, statErr, output)
		}
	}

	policy := ExtraRootPolicy{
		Enabled: true,
		ApprovedByRole: map[string]WritableRootInputs{
			"worker": {SupportDir: support, SupportOperations: []SupportOperation{SupportNamedMailbox}, Worktrees: worktrees, Temp: scratch},
		},
	}
	baseline := []string{project}
	write(baseline, nil, nil, mailbox, ".before.lck", false)

	extras, err := policy.ForRole("worker")
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{project, mailbox, worktrees, scratch} {
		write(baseline, extras, nil, dir, ".probe.lck", true)
	}
	write(baseline, extras, nil, sibling, ".probe.lck", false)
	write(baseline, extras, nil, support, ".outside-mailbox.lck", false)
	policyFile := filepath.Join(support, "policy.toml")
	if err := os.WriteFile(policyFile, []byte("owner policy"), 0600); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(mailbox, "policy-link")
	if err := os.Symlink(policyFile, alias); err != nil {
		t.Fatal(err)
	}
	run := func(binary string, argv ...string) error {
		t.Helper()
		name, args, err := WrapWithApprovedRoots(binary, argv, baseline, extras, nil, false)
		if err != nil {
			t.Fatalf("could not apply Seatbelt: %v", err)
		}
		return exec.Command(name, args...).Run()
	}
	if err := run("/bin/sh", "-c", "printf corrupt > \"$1\"", "sh", policyFile); err == nil {
		t.Error("could write owner policy")
	}
	if err := run("/bin/sh", "-c", "printf corrupt > \"$1\"", "sh", alias); err == nil {
		t.Error("could write owner policy through a mailbox symlink")
	}
	if err := run("/bin/mv", support, filepath.Join(project, "support-moved")); err == nil {
		t.Error("could move the support directory")
	}
	if err := run("/bin/mv", policyFile, filepath.Join(mailbox, "policy.toml")); err == nil {
		t.Error("could move policy into the mailbox")
	}
	if data, err := os.ReadFile(policyFile); err != nil || string(data) != "owner policy" {
		t.Fatalf("owner policy changed: data=%q error=%v", data, err)
	}
}
