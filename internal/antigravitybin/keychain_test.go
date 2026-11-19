package antigravitybin

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Owner report 2026-11-17: opening an Antigravity chat on a named account pops
// "Keychain Not Found: A keychain cannot be found to store 'antigravity'".
// The account runs with HOME replaced by its managed home, and macOS looks for
// the default keychain under that HOME. These tests use temp homes and
// throwaway keychains only; the owner's real keychain is never opened.

func securityAt(t *testing.T, home string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("/usr/bin/security", args...)
	cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin"}
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func keychainFixture(t *testing.T) string {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("macOS keychain behavior")
	}
	if _, err := os.Stat("/usr/bin/security"); err != nil {
		t.Skip("no security tool")
	}
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	root, err := os.MkdirTemp("", "agy-keychain-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	return root
}

func managedHome(t *testing.T, root, name string) string {
	t.Helper()
	home := filepath.Join(root, "agent-accounts", "antigravity", name)
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	return home
}

func TestNamedAccountHomeHasADefaultKeychainOfItsOwn(t *testing.T) {
	root := keychainFixture(t)
	home := managedHome(t, root, "work")
	// Control: without provisioning, macOS finds no default keychain under it.
	if out, err := securityAt(t, home, "default-keychain"); err == nil {
		t.Fatalf("control: a bare managed home already has a default keychain: %s", out)
	}
	if err := EnsureHome(home); err != nil {
		t.Fatal(err)
	}
	out, err := securityAt(t, home, "default-keychain")
	if err != nil {
		t.Fatalf("the managed home has no default keychain after EnsureHome: %v %s", err, out)
	}
	if !strings.Contains(out, home) {
		t.Fatalf("default keychain %q is not inside the managed home %s", out, home)
	}
}

func TestTwoAccountsKeepSeparateKeychains(t *testing.T) {
	root := keychainFixture(t)
	a, b := managedHome(t, root, "work"), managedHome(t, root, "personal")
	for _, h := range []string{a, b} {
		if err := EnsureHome(h); err != nil {
			t.Fatal(err)
		}
	}
	kcA := filepath.Join(a, "Library", "Keychains", "login.keychain-db")
	if _, err := securityAt(t, a, "add-generic-password", "-s", "antigravity-test", "-a", "acct", "-w", "secret-a", kcA); err != nil {
		t.Fatalf("add to account A: %v", err)
	}
	if out, err := securityAt(t, a, "find-generic-password", "-s", "antigravity-test", "-a", "acct", "-w"); err != nil || out != "secret-a" {
		t.Fatalf("A cannot read its own item: %q %v", out, err)
	}
	if out, err := securityAt(t, b, "find-generic-password", "-s", "antigravity-test", "-a", "acct", "-w"); err == nil {
		t.Fatalf("account B can see account A's credential: %q", out)
	}
}

func TestEnsureHomeKeychainIsIdempotentAndItsPasswordStaysOutsideTheHome(t *testing.T) {
	root := keychainFixture(t)
	home := managedHome(t, root, "work")
	if err := EnsureHome(home); err != nil {
		t.Fatal(err)
	}
	kc := filepath.Join(home, "Library", "Keychains", "login.keychain-db")
	first, err := os.Stat(kc)
	if err != nil {
		t.Fatal(err)
	}
	if err := EnsureHome(home); err != nil {
		t.Fatal(err)
	}
	second, err := os.Stat(kc)
	if err != nil || !os.SameFile(first, second) || !first.ModTime().Equal(second.ModTime()) {
		t.Fatalf("a second EnsureHome rebuilt the keychain: %v", err)
	}
	pw := filepath.Join(filepath.Dir(home), "."+filepath.Base(home)+".keychain-pw")
	info, err := os.Stat(pw)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("password file missing or not 0600: %v %v", err, info)
	}
	if _, err := os.Stat(filepath.Join(home, ".keychain-pw")); err == nil {
		t.Fatal("the password must not live inside the agent-visible home")
	}
}

// The tests never open or query the owner's keychain, not even read-only: the
// guarantee is asserted through the seam every security call passes through.
func TestProvisioningOnlyEverRunsSecurityUnderTheManagedHome(t *testing.T) {
	root := keychainFixture(t)
	home := managedHome(t, root, "work")
	var calls []string
	securityObserver = func(h string, args []string) {
		calls = append(calls, h+" "+strings.Join(args[:1], ""))
		if h != home {
			t.Errorf("security ran under %q, not the managed home %q (args %v)", h, home, args)
		}
		for _, a := range args {
			if strings.HasPrefix(a, "/") && !strings.HasPrefix(a, home) {
				t.Errorf("security was pointed outside the managed home: %q", a)
			}
		}
	}
	t.Cleanup(func() { securityObserver = nil })
	if err := EnsureHome(home); err != nil {
		t.Fatal(err)
	}
	if err := EnsureHome(home); err != nil { // a second launch: unlock path
		t.Fatal(err)
	}
	if len(calls) == 0 {
		t.Fatal("control: the seam saw no security calls, so the assertions above prove nothing")
	}
}
