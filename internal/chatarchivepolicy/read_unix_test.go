//go:build darwin || linux

package chatarchivepolicy

import (
	"context"
	"errors"
	"os"
	"syscall"
	"testing"
)

func TestHostPolicyFileAdmission(t *testing.T) {
	for _, arm := range []string{"symlink", "fifo", "directory", "public_file", "public_parent", "parent_replaced", "state_parent_replaced"} {
		t.Run(arm, func(t *testing.T) {
			f := makeFixture(t)
			switch arm {
			case "symlink":
				raw, err := os.ReadFile(f.path)
				if err != nil {
					t.Fatal(err)
				}
				other := f.path + ".other"
				if err = os.WriteFile(other, raw, 0o600); err != nil {
					t.Fatal(err)
				}
				if err = os.Remove(f.path); err != nil {
					t.Fatal(err)
				}
				if err = os.Symlink(other, f.path); err != nil {
					t.Fatal(err)
				}
			case "fifo":
				if err := os.Remove(f.path); err != nil {
					t.Fatal(err)
				}
				if err := syscall.Mkfifo(f.path, 0o600); err != nil {
					t.Fatal(err)
				}
			case "directory":
				if err := os.Remove(f.path); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(f.path, 0o700); err != nil {
					t.Fatal(err)
				}
			case "public_file":
				if err := os.Chmod(f.path, 0o644); err != nil {
					t.Fatal(err)
				}
			case "public_parent":
				if err := os.Chmod(f.policy, 0o755); err != nil {
					t.Fatal(err)
				}
			case "parent_replaced":
				if err := os.Rename(f.policy, f.policy+".held"); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(f.policy, 0o700); err != nil {
					t.Fatal(err)
				}
				f.write(t, f.document())
			case "state_parent_replaced":
				if err := os.Rename(f.state, f.state+".held"); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(f.state, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			a, err := f.resolver.Resolve(context.Background(), f.principal, f.selection)
			denied(t, a, err)
		})
	}
}

func TestHostPolicySameDescriptorAndPhysicalOverflow(t *testing.T) {
	for _, arm := range []string{"named_file_replaced", "parent_replaced", "file_grows_after_size_preflight"} {
		t.Run(arm, func(t *testing.T) {
			f := makeFixture(t)
			original, err := os.ReadFile(f.path)
			if err != nil {
				t.Fatal(err)
			}
			delivered := false
			f.resolver.observedRead = func(n int) {
				f.readBytes += n
				if delivered || n == 0 {
					return
				}
				delivered = true
				switch arm {
				case "named_file_replaced":
					next := f.path + ".next"
					if err := os.WriteFile(next, original, 0o600); err != nil {
						t.Fatal(err)
					}
					if err := os.Rename(next, f.path); err != nil {
						t.Fatal(err)
					}
				case "parent_replaced":
					if err := os.Rename(f.policy, f.policy+".held"); err != nil {
						t.Fatal(err)
					}
					if err := os.Mkdir(f.policy, 0o700); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(f.path, original, 0o600); err != nil {
						t.Fatal(err)
					}
				case "file_grows_after_size_preflight":
					file, err := os.OpenFile(f.path, os.O_APPEND|os.O_WRONLY, 0)
					if err != nil {
						t.Fatal(err)
					}
					_, err = file.Write(bytesOf(' ', 2*policyBytes))
					closeErr := file.Close()
					if err != nil || closeErr != nil {
						t.Fatal("fixture growth failed")
					}
				}
			}
			a, err := f.resolver.Resolve(context.Background(), f.principal, f.selection)
			denied(t, a, err)
			if !delivered || f.readBytes == 0 {
				t.Fatal("descriptor mutation was not delivered")
			}
			if f.readBytes > policyBytes+1 {
				t.Fatal("physical read ceiling exceeded")
			}
			if arm == "file_grows_after_size_preflight" && f.readBytes != policyBytes+1 {
				t.Fatal("actual overflow probe was not delivered")
			}
		})
	}
}

type failedReader struct{}

func (failedReader) Read(p []byte) (int, error) {
	p[0] = '{'
	return 1, errors.New("synthetic I/O failure")
}

func TestHostPolicyReadErrorPrefixIsNotInterpreted(t *testing.T) {
	observed := 0
	raw, err := readPolicyPayload(failedReader{}, func(n int) { observed += n })
	if err == nil || raw != nil || observed != 1 {
		t.Fatal("failed read prefix was returned for interpretation")
	}
}

type overriddenInfo struct {
	os.FileInfo
	stat *syscall.Stat_t
}

func (s overriddenInfo) Sys() any { return s.stat }

func TestHostPolicyOwnerPredicate(t *testing.T) {
	f := makeFixture(t)
	info, err := os.Stat(f.path)
	if err != nil {
		t.Fatal(err)
	}
	if !privateOwned(info, false) {
		t.Fatal("real owner-private file rejected")
	}
	stat := *info.Sys().(*syscall.Stat_t)
	stat.Uid++
	if privateOwned(overriddenInfo{info, &stat}, false) {
		t.Fatal("foreign UID predicate accepted")
	}
	// This is an injected stat-predicate control, not a real chown/foreign-user
	// filesystem or hostile-local-owner qualification.
}

func TestHostPolicyStateParentLifetime(t *testing.T) {
	for _, replace := range []bool{false, true} {
		name := "healthy"
		if replace {
			name = "replaced_during_policy_read"
		}
		t.Run(name, func(t *testing.T) {
			f := makeFixture(t)
			delivered := false
			var before, after os.FileInfo
			f.resolver.observedRead = func(n int) {
				f.readBytes += n
				if delivered || n == 0 {
					return
				}
				delivered = true
				var err error
				before, err = os.Stat(f.state)
				if err != nil {
					t.Fatal(err)
				}
				if replace {
					if err = os.Rename(f.state, f.state+".held"); err != nil {
						t.Fatal(err)
					}
					if err = os.Mkdir(f.state, 0o700); err != nil {
						t.Fatal(err)
					}
				}
				after, err = os.Stat(f.state)
				if err != nil {
					t.Fatal(err)
				}
			}
			a, err := f.resolver.Resolve(context.Background(), f.principal, f.selection)
			if !delivered || f.readBytes == 0 || before == nil || after == nil || os.SameFile(before, after) == replace {
				t.Fatal("state-parent identity treatment not delivered")
			}
			if replace {
				denied(t, a, err)
			} else if err != nil || a == nil {
				t.Fatal("unchanged parent refused")
			}
		})
	}
}
