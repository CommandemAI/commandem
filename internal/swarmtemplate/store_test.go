package swarmtemplate

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestTemplateStoreReadOnly(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "absent")
	st := OpenAt(dir)
	if list, err := st.List(); err != nil || len(list) != 0 {
		t.Fatalf("empty list: %v %v", list, err)
	}
	if history, _, err := st.History("dep-audit"); err != nil || len(history) != 0 {
		t.Fatalf("empty history: %v %v", history, err)
	}
	if _, _, _, err := st.Load("dep-audit", 0); err == nil {
		t.Fatal("missing load succeeded")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("reads created store: %v", err)
	}
	if _, err := st.Save("dep-audit", []byte(sample)); err != nil {
		t.Fatal(err)
	}
	snapshot := func() map[string]string {
		t.Helper()
		files := map[string]string{}
		err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			value := info.ModTime().String()
			if !entry.IsDir() {
				data, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				value += string(data)
			}
			files[path] = value
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return files
	}
	before := snapshot()
	loaded, _, _, err := st.Load("dep-audit", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Render(loaded, map[string]string{"group": "g"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.History("dep-audit"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.List(); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, snapshot()) {
		t.Fatal("valid reads or render wrote files")
	}
}

func TestTemplateStoreQuarantinesCorruption(t *testing.T) {
	st := OpenAt(t.TempDir())
	if _, err := st.Save("dep-audit", []byte(sample)); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(st.Dir(), "dep-audit", "v1.toml")
	if err := os.WriteFile(path, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := st.Load("dep-audit", 1); err == nil {
		t.Fatal("accepted corruption")
	}
	data, err := os.ReadFile(path + ".corrupt")
	if err != nil || string(data) != "broken" {
		t.Fatalf("quarantine: %q %v", data, err)
	}
	v, err := st.Save("dep-audit", []byte(sample))
	if err != nil || v.Version != 2 {
		t.Fatalf("reused quarantined number: %+v %v", v, err)
	}
}
