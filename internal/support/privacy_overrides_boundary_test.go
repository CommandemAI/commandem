//go:build darwin || linux

package support

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

func TestProjectPrivacyReaderStrictRecords(t *testing.T) {
	path, root := privacySettingsFixture(t)
	good := "[privacy]\nproject_override_schema=1\n" + privacyRecord("Fixture", root)
	for _, tc := range []struct{ name, body string }{
		{"wrong_table_case", strings.ReplaceAll(good, "privacy", "Privacy")},
		{"wrong_key_case", strings.Replace(good, "project_name", "Project_Name", 1)},
		{"duplicate_toml_key", good + "allow_sensitive_review=false\n"},
		{"record_without_root", strings.Replace(good, fmt.Sprintf("canonical_root=%q\n", root), "", 1)},
		{"blank_name", strings.Replace(good, "project_name=\"Fixture\"", "project_name=' '", 1)},
		{"untyped_future_version", "schema_version=true\n" + good},
		{"bad_table_shape", "privacy=true\n"},
		{"bad_rows_shape", "[privacy]\nproject_override_schema=1\nproject_overrides=true\n"},
		{"noncanonical_root", strings.Replace(good, fmt.Sprintf("canonical_root=%q", root), fmt.Sprintf("canonical_root=%q", root+"/../alias"), 1)},
		{"invalid_utf8", good + "#\xff"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(tc.body), 0600); err != nil {
				t.Fatal(err)
			}
			got, err := ReadProjectPrivacyOverride("Fixture", root)
			var closed *PrivacyOverrideReadError
			if !errors.As(err, &closed) || got != (ProjectPrivacyOverride{}) {
				t.Fatalf("bad record returned selection: %+v %v", got, err)
			}
		})
	}
	for _, tc := range []struct {
		name, body string
		want       ProjectPrivacyOverride
	}{
		{"independent_classified", strings.Replace(good, "allow_sensitive_review=true", "allow_sensitive_review=false", 1), ProjectPrivacyOverride{ClassifiedPosture: true, Binding: PrivacyOverrideExact}},
		{"empty_rows", "[privacy]\nproject_override_schema=1\nproject_overrides=[]\n", ProjectPrivacyOverride{}},
		{"empty_table", "[privacy]\n", ProjectPrivacyOverride{}},
		{"unicode_is_exact", strings.Replace(good, "Fixture", "Fíxture", 1), ProjectPrivacyOverride{Binding: PrivacyOverrideStale}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(tc.body), 0600); err != nil {
				t.Fatal(err)
			}
			got, err := ReadProjectPrivacyOverride("Fixture", root)
			if err != nil || got != tc.want {
				t.Fatalf("healthy record=%+v err=%v want=%+v", got, err, tc.want)
			}
		})
	}
}

func TestProjectPrivacyReaderRecordCountBound(t *testing.T) {
	path, root := privacySettingsFixture(t)
	for _, count := range []int{256, 257} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			body := "[privacy]\nproject_override_schema=1\n" + privacyRecord("Fixture", root)
			for i := 1; i < count; i++ {
				body += privacyRecord(fmt.Sprintf("P%d", i), filepath.Join(root, fmt.Sprintf("p%d", i)))
			}
			if err := os.WriteFile(path, []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
			got, err := ReadProjectPrivacyOverride("Fixture", root)
			if count == 256 {
				if err != nil || got.Binding != PrivacyOverrideExact || !got.SensitiveReview {
					t.Fatalf("exact count refused: %+v %v", got, err)
				}
			} else {
				var cause *PrivacyOverrideReadError
				if !errors.As(err, &cause) || cause.Cause != PrivacyReadCount || got != (ProjectPrivacyOverride{}) {
					t.Fatalf("over count not closed: %+v %v", got, err)
				}
			}
		})
	}
}

type privacyFaultFile struct {
	*os.File
	readHook     func()
	readFailure  bool
	statCount    int
	statFailure  int
	closeFailure bool
	closeCount   int
}

func (f *privacyFaultFile) Read(p []byte) (int, error) {
	if f.readHook != nil {
		h := f.readHook
		f.readHook = nil
		h()
	}
	if f.readFailure {
		return 0, fmt.Errorf("CANARY-read")
	}
	return f.File.Read(p)
}
func (f *privacyFaultFile) Stat() (os.FileInfo, error) {
	f.statCount++
	if f.statCount == f.statFailure {
		return nil, fmt.Errorf("CANARY-stat")
	}
	return f.File.Stat()
}
func (f *privacyFaultFile) Close() error {
	f.closeCount++
	err := f.File.Close()
	if f.closeFailure {
		return fmt.Errorf("CANARY-close")
	}
	return err
}

func TestProjectPrivacyReaderDescriptorFailures(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(*testing.T, string, *privacyOverrideReadOps, *privacyFaultFile)
		want  PrivacyOverrideReadCause
	}{
		{"lstat_failure", func(t *testing.T, p string, ops *privacyOverrideReadOps, f *privacyFaultFile) {
			ops.lstat = func(string) (os.FileInfo, error) { return nil, fmt.Errorf("CANARY-lstat") }
		}, PrivacyReadUnavailable},
		{"unsupported", func(t *testing.T, p string, ops *privacyOverrideReadOps, f *privacyFaultFile) {
			ops.flags = func() (int, bool) { return 0, false }
		}, PrivacyReadUnsupported},
		{"open_failure", func(t *testing.T, p string, ops *privacyOverrideReadOps, f *privacyFaultFile) {
			ops.open = func(string, int) (privacyOverrideFile, error) { return nil, fmt.Errorf("CANARY-open") }
		}, PrivacyReadIO},
		{"initial_stat", func(t *testing.T, p string, ops *privacyOverrideReadOps, f *privacyFaultFile) { f.statFailure = 1 }, PrivacyReadChanged},
		{"read_failure", func(t *testing.T, p string, ops *privacyOverrideReadOps, f *privacyFaultFile) { f.readFailure = true }, PrivacyReadIO},
		{"final_stat", func(t *testing.T, p string, ops *privacyOverrideReadOps, f *privacyFaultFile) { f.statFailure = 2 }, PrivacyReadChanged},
		{"close_failure", func(t *testing.T, p string, ops *privacyOverrideReadOps, f *privacyFaultFile) { f.closeFailure = true }, PrivacyReadClose},
		{"observed_growth", func(t *testing.T, p string, ops *privacyOverrideReadOps, f *privacyFaultFile) {
			f.readHook = func() {
				x, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
				if err != nil {
					t.Fatal(err)
				}
				_, err = x.WriteString("\n#changed")
				c := x.Close()
				if err != nil || c != nil {
					t.Fatal("fixture growth failed")
				}
			}
		}, PrivacyReadChanged},
		{"replaced_after_read", func(t *testing.T, p string, ops *privacyOverrideReadOps, f *privacyFaultFile) {
			n := 0
			ops.lstat = func(s string) (os.FileInfo, error) {
				n++
				if n == 2 {
					tmp := p + ".replacement"
					data, err := os.ReadFile(p)
					if err != nil {
						t.Fatal(err)
					}
					if err = os.WriteFile(tmp, data, 0600); err != nil {
						t.Fatal(err)
					}
					if err = os.Rename(tmp, p); err != nil {
						t.Fatal(err)
					}
				}
				return os.Lstat(s)
			}
		}, PrivacyReadChanged},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path, root := privacySettingsFixture(t)
			body := "[privacy]\nproject_override_schema=1\n" + privacyRecord("Fixture", root)
			if err := os.WriteFile(path, []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
			f := &privacyFaultFile{}
			ops := privacyOverrideDefaultOps()
			ops.open = func(p string, flags int) (privacyOverrideFile, error) {
				var err error
				f.File, err = os.OpenFile(p, flags, 0)
				return f, err
			}
			tc.setup(t, path, &ops, f)
			got, err := readProjectPrivacyOverrideAt(path, "Fixture", root, ops)
			var cause *PrivacyOverrideReadError
			if !errors.As(err, &cause) || cause.Cause != tc.want || got != (ProjectPrivacyOverride{}) {
				t.Fatalf("closed boundary got=%+v err=%v want=%s", got, err, tc.want)
			}
			if strings.Contains(err.Error(), "CANARY") || strings.Contains(err.Error(), root) {
				t.Fatal("raw failure leaked")
			}
			if f.File != nil {
				if f.closeCount != 1 {
					t.Fatalf("owned file closed %d times", f.closeCount)
				}
				if _, err := f.File.Stat(); !errors.Is(err, os.ErrClosed) {
					t.Fatalf("owned file not closed: %v", err)
				}
			}
		})
	}
}

func TestProjectPrivacyReaderSpecialFileAndSwap(t *testing.T) {
	for _, kind := range []string{"directory", "fifo", "swap_fifo", "swap_symlink"} {
		t.Run(kind, func(t *testing.T) {
			path, root := privacySettingsFixture(t)
			good := "[privacy]\nproject_override_schema=1\n" + privacyRecord("Fixture", root)
			if err := os.WriteFile(path, []byte(good), 0600); err != nil {
				t.Fatal(err)
			}
			ops := privacyOverrideDefaultOps()
			opened := 0
			if kind == "directory" || kind == "fifo" {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				var err error
				if kind == "directory" {
					err = os.Mkdir(path, 0700)
				} else {
					err = syscall.Mkfifo(path, 0600)
				}
				if err != nil {
					t.Fatal(err)
				}
			} else {
				ops.open = func(p string, flags int) (privacyOverrideFile, error) {
					opened++
					if flags&syscall.O_NONBLOCK == 0 || flags&syscall.O_NOFOLLOW == 0 {
						t.Fatal("INVALID_SETUP: would perform unsafe swapped open")
					}
					if err := os.Remove(path); err != nil {
						t.Fatal(err)
					}
					if kind == "swap_fifo" {
						if err := syscall.Mkfifo(path, 0600); err != nil {
							t.Fatal(err)
						}
					} else {
						target := path + ".target"
						if err := os.WriteFile(target, []byte(good), 0600); err != nil {
							t.Fatal(err)
						}
						if err := os.Symlink(target, path); err != nil {
							t.Fatal(err)
						}
					}
					return os.OpenFile(p, flags, 0)
				}
			}
			got, err := readProjectPrivacyOverrideAt(path, "Fixture", root, ops)
			if err == nil || got != (ProjectPrivacyOverride{}) {
				t.Fatalf("special file returned selection: %+v %v", got, err)
			}
			if strings.HasPrefix(kind, "swap_") && opened != 1 {
				t.Fatal("swap treatment not delivered")
			}
		})
	}
}

func TestProjectPrivacyReaderInspectionDoesNotCreateOrMove(t *testing.T) {
	state := filepath.Join(t.TempDir(), "absent", "commandem")
	t.Setenv("COMMANDEM_HOME", state)
	got, err := ReadProjectPrivacyOverride("Fixture", filepath.Join(t.TempDir(), "project"))
	if err != nil || got != (ProjectPrivacyOverride{}) {
		t.Fatalf("missing state: %+v %v", got, err)
	}
	if _, err := os.Lstat(state); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("inspection created support state")
	}
	if runtime.GOOS != "darwin" {
		return
	}
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", "")
	t.Setenv("HOME", home)
	old := filepath.Join(home, "Library", "Application Support", legacyDirName)
	fresh := filepath.Join(home, "Library", "Application Support", dirName)
	if err := os.MkdirAll(old, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(old, "settings.toml"), []byte("default_mode='plan'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	got, err = ReadProjectPrivacyOverride("Fixture", filepath.Join(home, "project"))
	if err != nil || got != (ProjectPrivacyOverride{}) {
		t.Fatalf("legacy inspection: %+v %v", got, err)
	}
	if _, err := os.Stat(old); err != nil {
		t.Fatal("legacy directory moved")
	}
	if _, err := os.Lstat(fresh); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("inspection migrated legacy directory")
	}
}

// Keep the interface's finite Reader contract explicit without claiming that
// the serialized-input cap bounds every allocation made by TOML decoding.
var _ io.Reader = (*privacyFaultFile)(nil)
