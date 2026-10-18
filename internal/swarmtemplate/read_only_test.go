package swarmtemplate

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

type readOnlyFile struct {
	Mode     os.FileMode
	Modified time.Time
	Data     string
}

func readOnlyTree(t *testing.T, dir string) map[string]readOnlyFile {
	t.Helper()
	result := map[string]readOnlyFile{}
	err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if os.IsNotExist(err) && path == dir {
			return nil
		}
		if err != nil {
			return err
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		v := readOnlyFile{Mode: info.Mode(), Modified: info.ModTime()}
		if info.Mode().IsRegular() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			v.Data = string(data)
		} else if info.Mode()&os.ModeSymlink != 0 {
			v.Data, err = os.Readlink(path)
			if err != nil {
				return err
			}
		}
		result[rel] = v
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func readOnlyWrite(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestTemplateReadOnlyCorruptPreservation(t *testing.T) {
	for _, kind := range []string{"malformed", "empty"} {
		for _, action := range []string{"load", "history", "list"} {
			t.Run(kind+"/"+action, func(t *testing.T) {
				st := OpenAt(t.TempDir())
				if _, err := st.Save("dep-audit", []byte(sample)); err != nil {
					t.Fatal(err)
				}
				dir := filepath.Join(st.Dir(), "dep-audit")
				bad := "broken = ["
				if kind == "empty" {
					bad = ""
				}
				readOnlyWrite(t, filepath.Join(dir, "v2.toml"), bad)
				readOnlyWrite(t, filepath.Join(dir, "v7.toml.corrupt"), "preserve old quarantine")
				readOnlyWrite(t, filepath.Join(st.Dir(), "unrelated"), "untouched")
				before := readOnlyTree(t, st.Dir())
				switch action {
				case "load":
					if _, _, _, err := st.LoadReadOnly("dep-audit", 0); err == nil || !strings.Contains(err.Error(), "invalid template version 2") {
						t.Fatalf("latest did not refuse invalid version: %v", err)
					}
				case "history":
					history, problems, err := st.HistoryReadOnly("dep-audit")
					if err != nil || len(history) != 1 || history[0].Version != 1 || len(problems) != 2 || problems[0].Version != 2 || problems[1].Version != 7 {
						t.Fatalf("history: %+v %+v %v", history, problems, err)
					}
				case "list":
					list, err := st.ListReadOnly()
					if err != nil || len(list) != 1 || list[0].Latest.Version != 1 || len(list[0].Problems) != 2 || list[0].Problems[0].Version != 2 {
						t.Fatalf("list: %+v %v", list, err)
					}
				}
				if after := readOnlyTree(t, st.Dir()); !reflect.DeepEqual(before, after) {
					t.Fatalf("read-only %s changed paths, bytes, modes or mtimes: before=%+v after=%+v", action, before, after)
				}
			})
		}
	}
}

func TestTemplateReadOnlyHealthyPinnedParity(t *testing.T) {
	st := OpenAt(t.TempDir())
	first, err := st.Save("dep-audit", []byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	second, err := st.Save("dep-audit", []byte(sample+"# second\n"))
	if err != nil {
		t.Fatal(err)
	}
	before := readOnlyTree(t, st.Dir())
	for _, n := range []int{0, 1, 2} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			old, ov, ob, oe := st.Load("dep-audit", n)
			got, gv, gb, ge := st.LoadReadOnly("dep-audit", n)
			if oe != nil || ge != nil || !reflect.DeepEqual(old, got) || ov != gv || !bytes.Equal(ob, gb) {
				t.Fatalf("pinned load differs: %v %v %+v %+v", oe, ge, ov, gv)
			}
			want := second
			if n == 1 {
				want = first
			}
			plan, err := Render(got, map[string]string{"group": "synthetic"})
			if err != nil || plan.Template == nil || *plan.Template != want.Ref() {
				t.Fatalf("source pin lost: %+v %v", plan, err)
			}
		})
	}
	oldHistory, oldProblems, err := st.History("dep-audit")
	if err != nil {
		t.Fatal(err)
	}
	history, problems, err := st.HistoryReadOnly("dep-audit")
	if err != nil || !reflect.DeepEqual(oldHistory, history) || !reflect.DeepEqual(oldProblems, problems) {
		t.Fatalf("history differs: %+v %+v %v", history, problems, err)
	}
	oldList, err := st.List()
	if err != nil {
		t.Fatal(err)
	}
	list, err := st.ListReadOnly()
	if err != nil || !reflect.DeepEqual(oldList, list) {
		t.Fatalf("list differs: %+v %v", list, err)
	}
	if !reflect.DeepEqual(before, readOnlyTree(t, st.Dir())) {
		t.Fatal("healthy reads mutated tree")
	}
}

func TestTemplateReadOnlyFutureNeverFallsBack(t *testing.T) {
	st := OpenAt(t.TempDir())
	if _, err := st.Save("dep-audit", []byte(sample)); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(st.Dir(), "dep-audit", "v2.toml")
	readOnlyWrite(t, path, "future_field = true\n"+sample)
	before := readOnlyTree(t, st.Dir())
	for _, n := range []int{0, 2} {
		if _, _, _, err := st.LoadReadOnly("dep-audit", n); err == nil || !strings.Contains(err.Error(), "not supported") {
			t.Fatalf("future version %d not refused: %v", n, err)
		}
	}
	history, problems, err := st.HistoryReadOnly("dep-audit")
	if err != nil || len(history) != 1 || history[0].Version != 1 || len(problems) != 1 || problems[0].Name != "dep-audit" || problems[0].Version != 2 {
		t.Fatalf("future history: %+v %+v %v", history, problems, err)
	}
	list, err := st.ListReadOnly()
	if err != nil || len(list) != 1 || list[0].Latest.Version != 1 || len(list[0].Problems) != 1 {
		t.Fatalf("future list: %+v %v", list, err)
	}
	if !reflect.DeepEqual(before, readOnlyTree(t, st.Dir())) {
		t.Fatal("future reads mutated tree")
	}
}

func TestTemplateReadOnlyMissingAndRefusals(t *testing.T) {
	for _, existing := range []bool{false, true} {
		t.Run(fmt.Sprint(existing), func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "store")
			if existing {
				if err := os.Mkdir(dir, 0700); err != nil {
					t.Fatal(err)
				}
			}
			st := OpenAt(dir)
			before := readOnlyTree(t, dir)
			if list, err := st.ListReadOnly(); err != nil || len(list) != 0 {
				t.Fatalf("missing list: %+v %v", list, err)
			}
			if h, p, err := st.HistoryReadOnly("dep-audit"); err != nil || len(h) != 0 || len(p) != 0 {
				t.Fatalf("missing history: %+v %+v %v", h, p, err)
			}
			for _, tc := range []struct {
				name    string
				version int
				cause   string
			}{{"dep-audit", 0, ""}, {"../escape", 0, "name"}, {"dep-audit", -1, "non-negative"}} {
				_, _, _, err := st.LoadReadOnly(tc.name, tc.version)
				if err == nil || (tc.cause != "" && !strings.Contains(err.Error(), tc.cause)) {
					t.Fatalf("refusal %v: %v", tc, err)
				}
			}
			if !reflect.DeepEqual(before, readOnlyTree(t, dir)) {
				t.Fatal("missing/refused reads created or changed store")
			}
		})
	}
	for _, kind := range []string{"directory", "symlink"} {
		t.Run(kind, func(t *testing.T) {
			st := OpenAt(t.TempDir())
			if _, err := st.Save("dep-audit", []byte(sample)); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(st.Dir(), "dep-audit", "v2.toml")
			if kind == "directory" {
				if err := os.Mkdir(path, 0700); err != nil {
					t.Fatal(err)
				}
			} else if err := os.Symlink("v1.toml", path); err != nil {
				t.Fatal(err)
			}
			before := readOnlyTree(t, st.Dir())
			if _, _, _, err := st.LoadReadOnly("dep-audit", 0); err == nil || !strings.Contains(err.Error(), "regular file") {
				t.Fatalf("nonregular selected: %v", err)
			}
			if !reflect.DeepEqual(before, readOnlyTree(t, st.Dir())) {
				t.Fatal("nonregular refusal mutated tree")
			}
		})
	}
}

func TestTemplateReadOnlyKeepsLegacyQuarantine(t *testing.T) {
	st := OpenAt(t.TempDir())
	if _, err := st.Save("dep-audit", []byte(sample)); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(st.Dir(), "dep-audit", "v1.toml")
	readOnlyWrite(t, path, "broken = [")
	if _, _, _, err := st.Load("dep-audit", 1); err == nil {
		t.Fatal("legacy corruption accepted")
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("legacy did not rename corrupt path: %v", err)
	}
	if data, err := os.ReadFile(path + ".corrupt"); err != nil || string(data) != "broken = [" {
		t.Fatalf("legacy quarantine lost: %q %v", data, err)
	}
	if v, err := st.Save("dep-audit", []byte(sample)); err != nil || v.Version != 2 {
		t.Fatalf("legacy quarantined slot reused: %+v %v", v, err)
	}
}
