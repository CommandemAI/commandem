//go:build darwin || linux

package swarm

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"
)

const readOnlyID = "sw-1700000000-000000000001"
const readOnlyOtherID = "sw-1700000000-000000000002"

type readOnlyStamp struct {
	Mode     os.FileMode
	Size     int64
	Modified time.Time
	Digest   [32]byte
	Link     string
}

func readOnlyTree(t *testing.T, root string) map[string]readOnlyStamp {
	t.Helper()
	out := map[string]readOnlyStamp{}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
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
		s := readOnlyStamp{Mode: info.Mode(), Size: info.Size(), Modified: info.ModTime()}
		if info.Mode().IsRegular() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			s.Digest = sha256.Sum256(data)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			s.Link, err = os.Readlink(path)
			if err != nil {
				return err
			}
		}
		out[rel] = s
		return nil
	})
	if err != nil {
		t.Fatal("synthetic tree observation failed")
	}
	return out
}
func readOnlyUnchanged(t *testing.T, root string, before map[string]readOnlyStamp) {
	t.Helper()
	if !reflect.DeepEqual(before, readOnlyTree(t, root)) {
		t.Error("read-only selection changed relative paths, bytes, modes or mtimes")
	}
}
func readOnlyWrite(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}
func readOnlyFixture(t *testing.T, data []byte) (string, *Store, string) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "records")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, readOnlyID+".json")
	readOnlyWrite(t, p, data)
	readOnlyWrite(t, filepath.Join(dir, readOnlyOtherID+".json"), []byte("{unrelated-bad"))
	readOnlyWrite(t, p+".corrupt", []byte("existing-quarantine-canary"))
	if err := os.Mkdir(filepath.Join(dir, "unrelated-directory"), 0700); err != nil {
		t.Fatal(err)
	}
	return root, OpenAt(dir), p
}
func readOnlyRecord(t *testing.T, schema int) []byte {
	t.Helper()
	data, err := json.Marshal(map[string]any{"id": readOnlyID, "schema_version": schema, "name": "selected-canary", "workers": nil, "future_additive": map[string]any{"opaque": "preserve-on-disk"}})
	if err != nil {
		t.Fatal(err)
	}
	return data
}
func readOnlyRefusal(t *testing.T, got *Swarm, err error, root string) {
	t.Helper()
	if got != nil || !errors.Is(err, ErrNotFound) {
		t.Error("selected invalid record did not return a named not-found refusal")
	}
	if err != nil && (strings.Contains(err.Error(), root) || strings.Contains(err.Error(), "selected-payload-canary")) {
		t.Error("read-only error exposed private input")
	}
}

// The initial compilable delegate baseline runs only these regular-file cases.
func TestStoreLoadReadOnlySelectedCorruption(t *testing.T) {
	for _, test := range []struct {
		name string
		data []byte
	}{
		{"malformed", []byte("{selected-payload-canary")}, {"empty", nil}, {"missing_id", []byte(`{"schema_version":1}`)},
		{"invalid_id", []byte(`{"id":"selected-payload-canary"}`)}, {"filename_id_mismatch", []byte(`{"id":"` + readOnlyOtherID + `","schema_version":1}`)},
	} {
		t.Run(test.name, func(t *testing.T) {
			root, st, _ := readOnlyFixture(t, test.data)
			before := readOnlyTree(t, root)
			got, err := st.LoadReadOnly(readOnlyID)
			readOnlyUnchanged(t, root, before)
			readOnlyRefusal(t, got, err, root)
		})
	}
}
func TestStoreLoadReadOnlyHealthyAndMissing(t *testing.T) {
	for _, schema := range []int{0, CurrentSchemaVersion, CurrentSchemaVersion + 1} {
		t.Run(string(rune('0'+schema)), func(t *testing.T) {
			root, st, _ := readOnlyFixture(t, readOnlyRecord(t, schema))
			before := readOnlyTree(t, root)
			got, err := st.LoadReadOnly(readOnlyID)
			if err != nil || got == nil {
				t.Fatal("healthy selected observation failed")
			}
			if got.ID != readOnlyID || got.SchemaVersion != schema || got.Workers == nil || len(got.Workers) != 0 {
				t.Error("legacy/current/future observation or worker normalization changed")
			}
			readOnlyUnchanged(t, root, before)
		})
	}
	t.Run("missing_record", func(t *testing.T) {
		root, st, _ := readOnlyFixture(t, readOnlyRecord(t, 1))
		before := readOnlyTree(t, root)
		got, err := st.LoadReadOnly("sw-1700000000-000000000003")
		readOnlyRefusal(t, got, err, root)
		readOnlyUnchanged(t, root, before)
	})
	t.Run("missing_store", func(t *testing.T) {
		root := t.TempDir()
		st := OpenAt(filepath.Join(root, "absent"))
		before := readOnlyTree(t, root)
		got, err := st.LoadReadOnly(readOnlyID)
		readOnlyRefusal(t, got, err, root)
		readOnlyUnchanged(t, root, before)
	})
}
func TestStoreLoadReadOnlyLegacyQuarantineOpposite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, readOnlyID+".json")
	raw := []byte("{legacy-quarantine-canary")
	readOnlyWrite(t, path, raw)
	if got, err := OpenAt(dir).Load(readOnlyID); got != nil || !errors.Is(err, ErrNotFound) {
		t.Fatal("legacy corruption policy changed")
	}
	got, err := os.ReadFile(path + ".corrupt")
	if err != nil || !bytes.Equal(got, raw) {
		t.Fatal("legacy quarantine no longer preserves bytes")
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("legacy malformed original was not quarantined")
	}
}

// Matching-only controls: never run these against the legacy delegate, whose
// FIFO read can block before a controlled read. They are not claimed as RED.
func TestStoreLoadReadOnlyMatchingAdmission(t *testing.T) {
	t.Run("invalid_refs_before_store_io", func(t *testing.T) {
		root := t.TempDir()
		poison := filepath.Join(root, "not-a-directory")
		readOnlyWrite(t, poison, []byte("poison-store-canary"))
		before := readOnlyTree(t, root)
		for _, id := range []string{"", "sw-", "selected-canary", readOnlyID[:len(readOnlyID)-1], "../selected-payload-canary", " " + readOnlyID, strings.ToUpper(readOnlyID)} {
			got, err := OpenAt(poison).LoadReadOnly(id)
			readOnlyRefusal(t, got, err, root)
			if err == nil || !strings.Contains(err.Error(), "read_only_invalid_id") {
				t.Error("invalid reference did not refuse before selecting a path")
			}
		}
		readOnlyUnchanged(t, root, before)
	})
	for _, kind := range []string{"directory", "symlink", "fifo"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "records")
			if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			p := filepath.Join(dir, readOnlyID+".json")
			switch kind {
			case "directory":
				if err := os.Mkdir(p, 0700); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				target := filepath.Join(root, "owned-target.json")
				readOnlyWrite(t, target, readOnlyRecord(t, 1))
				if err := os.Symlink(target, p); err != nil {
					t.Fatal(err)
				}
			case "fifo":
				if err := syscall.Mkfifo(p, 0600); err != nil {
					t.Fatal(err)
				}
			}
			before := readOnlyTree(t, root)
			got, err := OpenAt(dir).LoadReadOnly(readOnlyID)
			readOnlyRefusal(t, got, err, root)
			if err == nil || !strings.Contains(err.Error(), "read_only_nonregular") {
				t.Error("nonregular selection was not refused before opening")
			}
			readOnlyUnchanged(t, root, before)
		})
	}
}
func TestStoreLoadReadOnlyMatchingByteBound(t *testing.T) {
	for _, extra := range []int{0, 1} {
		t.Run([]string{"exact_limit", "over_limit"}[extra], func(t *testing.T) {
			data := readOnlyRecord(t, 1)
			data = append(data, bytes.Repeat([]byte(" "), MaxReadOnlyBytes+extra-len(data))...)
			root, st, _ := readOnlyFixture(t, data)
			before := readOnlyTree(t, root)
			got, err := st.LoadReadOnly(readOnlyID)
			if extra == 0 {
				if err != nil || got == nil || got.ID != readOnlyID {
					t.Error("exact inspection byte limit rejected healthy record")
				}
			} else {
				readOnlyRefusal(t, got, err, root)
				if err == nil || !strings.Contains(err.Error(), "read_only_size") {
					t.Error("over-limit selection was not explicitly refused")
				}
			}
			readOnlyUnchanged(t, root, before)
		})
	}
	r := &readOnlyCounter{Reader: io.MultiReader(bytes.NewReader(readOnlyRecord(t, 1)), io.LimitReader(readOnlySpaces{}, MaxReadOnlyBytes*2))}
	got, err := decodeReadOnlySwarm(r, readOnlyID)
	if got != nil || err == nil || !strings.Contains(err.Error(), "read_only_size") {
		t.Error("counted decoder did not refuse overflow")
	}
	if r.bytes != MaxReadOnlyBytes+1 {
		t.Errorf("decoder read %d bytes, want exact limit+1", r.bytes)
	}
}

type readOnlyCounter struct {
	io.Reader
	bytes int
}

func (r *readOnlyCounter) Read(p []byte) (int, error) {
	n, e := r.Reader.Read(p)
	r.bytes += n
	return n, e
}

type readOnlySpaces struct{}

func (readOnlySpaces) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = ' '
	}
	return len(p), nil
}
