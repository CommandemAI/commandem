//go:build darwin || linux

package privacyreceipt

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestOverrideAuditFilesystemAdmission(t *testing.T) {
	for _, kind := range []string{"healthy", "missing_parent", "directory", "fifo", "symlink", "hardlink", "public_mode", "parent_symlink", "unsupported", "tail_read", "capacity", "exact_capacity"} {
		t.Run(kind, func(t *testing.T) {
			h := newAuditHarness(t, "healthy")
			b, _ := marshalOverrideAuthorization(auditFixtureRecord())
			switch kind {
			case "missing_parent":
				h.path = filepath.Join(filepath.Dir(h.path), "absent", "journal.jsonl")
			case "directory":
				if err := os.Mkdir(h.path, 0o700); err != nil {
					t.Fatal(err)
				}
			case "fifo":
				if err := syscall.Mkfifo(h.path, 0o600); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				target := filepath.Join(t.TempDir(), "private-target")
				if err := os.WriteFile(target, []byte("untouched\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, h.path); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					got, _ := os.ReadFile(target)
					if string(got) != "untouched\n" {
						t.Error("followed leaf symlink")
					}
				})
			case "hardlink":
				if err := os.WriteFile(h.path, nil, 0o600); err != nil {
					t.Fatal(err)
				}
				if err := os.Link(h.path, h.path+".alias"); err != nil {
					t.Fatal(err)
				}
			case "public_mode":
				if err := os.WriteFile(h.path, nil, 0o600); err != nil {
					t.Fatal(err)
				}
				if err := os.Chmod(h.path, 0o644); err != nil {
					t.Fatal(err)
				}
			case "parent_symlink":
				alias := filepath.Join(t.TempDir(), "alias")
				if err := os.Symlink(filepath.Dir(h.path), alias); err != nil {
					t.Fatal(err)
				}
				h.path = filepath.Join(alias, "journal.jsonl")
			case "unsupported":
				h.ops.supported = false
			case "tail_read":
				h = newAuditHarness(t, "tail")
				if err := os.WriteFile(h.path, []byte("{}\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			case "capacity", "exact_capacity":
				f, err := os.OpenFile(h.path, os.O_CREATE|os.O_RDWR, 0o600)
				if err != nil {
					t.Fatal(err)
				}
				size := overrideAuditLimit - int64(len(b)+1)
				if kind == "capacity" {
					size++
				}
				if err := f.Truncate(size); err != nil {
					t.Fatal(err)
				}
				if _, err := f.WriteAt([]byte{'\n'}, size-1); err != nil {
					t.Fatal(err)
				}
				if err := f.Close(); err != nil {
					t.Fatal(err)
				}
			}
			var err error
			if kind == "capacity" || kind == "exact_capacity" {
				// Reuse the exact serialized timestamp length used for the extent;
				// a separately sampled RFC3339Nano time may have fewer digits.
				err = appendOverrideAuthorizationAt(h.path, b, h.ops)
				for _, f := range h.files {
					if _, e := f.File.Stat(); !errors.Is(e, os.ErrClosed) {
						t.Fatalf("capacity descriptor retained: %v", e)
					}
				}
			} else {
				err = h.run(t)
			}
			if kind == "healthy" || kind == "exact_capacity" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || containsAuditTrace(h.trace, "file.write") || containsAuditTrace(h.trace, "fake.send") {
				t.Fatalf("unsafe fixture admitted: %v %v", err, h.trace)
			}
			if kind == "missing_parent" {
				if _, err := os.Lstat(filepath.Dir(h.path)); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("created missing support parent: %v", err)
				}
			}
		})
	}
}

type auditStatFault struct {
	overrideAuditFile
	onStat func() (os.FileInfo, error)
}

func (f auditStatFault) Stat() (os.FileInfo, error) { return f.onStat() }

func TestOverrideAuditObservedMetadataFailureClosesAndDenies(t *testing.T) {
	for _, kind := range []string{"directory_stat", "initial_file_stat", "final_file_stat", "replacement", "growth", "path_lookup", "parent_lookup"} {
		t.Run(kind, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "journal.jsonl")
			ops := defaultOverrideAuditOps()
			var files []*os.File
			openDir, openFile, lock, lstat := ops.openDir, ops.openFile, ops.lock, ops.lstat
			var rawFile *os.File
			ops.openDir = func(path string) (overrideAuditFile, error) {
				f, err := openDir(path)
				if err != nil {
					return nil, err
				}
				files = append(files, f.(*os.File))
				if kind == "directory_stat" {
					return auditStatFault{f, func() (os.FileInfo, error) { return nil, errors.New("private-canary") }}, nil
				}
				return f, nil
			}
			calls := 0
			ops.openFile = func(path string) (overrideAuditFile, error) {
				f, err := openFile(path)
				if err != nil {
					return nil, err
				}
				rawFile = f.(*os.File)
				files = append(files, rawFile)
				return auditStatFault{f, func() (os.FileInfo, error) {
					calls++
					if (kind == "initial_file_stat" && calls == 1) || (kind == "final_file_stat" && calls == 2) {
						return nil, errors.New("private-canary")
					}
					return f.Stat()
				}}, nil
			}
			ops.lock = func(overrideAuditFile) (bool, error) { return lock(rawFile) }
			pathCalls, parentCalls := 0, 0
			ops.lstat = func(name string) (os.FileInfo, error) {
				if name == path {
					pathCalls++
					if pathCalls == 2 {
						switch kind {
						case "replacement":
							if err := os.Rename(path, path+".old"); err != nil {
								t.Fatal(err)
							}
							if err := os.WriteFile(path, []byte("{}\n"), 0o600); err != nil {
								t.Fatal(err)
							}
						case "growth":
							if _, err := rawFile.Write([]byte("{}\n")); err != nil {
								t.Fatal(err)
							}
						case "path_lookup":
							return nil, errors.New("private-canary")
						}
					}
				} else {
					parentCalls++
					if kind == "parent_lookup" && parentCalls == 2 {
						return nil, errors.New("private-canary")
					}
				}
				return lstat(name)
			}
			b, _ := marshalOverrideAuthorization(auditFixtureRecord())
			err := appendOverrideAuthorizationAt(path, b, ops)
			if err == nil || strings.Contains(err.Error(), "private-canary") {
				t.Fatalf("metadata failure accepted or exposed: %v", err)
			}
			for _, f := range files {
				if _, err := f.Stat(); !errors.Is(err, os.ErrClosed) {
					t.Fatalf("descriptor retained %v", err)
				}
			}
		})
	}
}
