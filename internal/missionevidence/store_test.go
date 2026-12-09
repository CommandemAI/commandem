package missionevidence_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/CommandemAI/commandem/internal/missionevidence"
)

const mission = "m-001abced"

func TestWriteReadAndResolveMissionEvidence(t *testing.T) {
	root := filepath.Join(t.TempDir(), "support directory")
	s := missionevidence.New(root)
	name := "review-a.json"
	want := []byte("{\"grade\":\"behavioral_red\"}\n")
	link, err := s.Write(mission, name, want)
	if err != nil {
		t.Fatal(err)
	}
	wantLink := "missions/m-001abced/evidence/review-a.json"
	if link != wantLink {
		t.Fatalf("link = %q, want %q", link, wantLink)
	}
	if fromParts, err := missionevidence.Link(mission, name); err != nil || fromParts != link {
		t.Fatalf("Link = %q, %v; want %q", fromParts, err, link)
	}
	fresh := missionevidence.New(root)
	if got, err := fresh.List(mission); err != nil || !reflect.DeepEqual(got, []string{link}) {
		t.Fatalf("List = %q, %v; want [%q]", got, err, link)
	}
	if got, err := fresh.Read(link); err != nil || string(got) != string(want) {
		t.Fatalf("Read = %q, %v; want %q", got, err, want)
	}
	path, err := fresh.Resolve(link)
	if err != nil || path != filepath.Join(root, filepath.FromSlash(wantLink)) {
		t.Fatalf("Resolve = %q, %v; want the evidence path under %q", path, err, root)
	}
	if runtime.GOOS == "windows" {
		return // Mode bits are synthetic; access follows the inherited ACL.
	}
	directory := filepath.Dir(path)
	for _, pair := range []struct {
		path string
		want os.FileMode
	}{
		{directory, 0o700},
		{path, 0o600},
		{filepath.Join(directory, "index.json"), 0o600},
		{filepath.Join(directory, "index.json.lck"), 0o600},
	} {
		fi, err := os.Stat(pair.path)
		if err != nil {
			t.Fatal(err)
		}
		if got := fi.Mode().Perm(); got != pair.want {
			t.Errorf("%s mode = %04o, want %04o", filepath.Base(pair.path), got, pair.want)
		}
	}
}

func TestDefaultUsesConfiguredSupportDirectory(t *testing.T) {
	root := t.TempDir()
	t.Setenv("COMMANDEM_SUPPORT_DIR", root)
	s := missionevidence.Default()
	link, err := s.Write(mission, "receipt.json", []byte("{}"))
	if err != nil {
		t.Fatal(err)
	}
	path, err := s.Resolve(link)
	if err != nil || filepath.Dir(path) != filepath.Dir(fixtureIndex(root)) {
		t.Fatalf("Resolve = %q, %v; want evidence under configured support", path, err)
	}
}

func TestCorruptIndexIsQuarantinedAndLinksStillResolve(t *testing.T) {
	root := t.TempDir()
	s := missionevidence.New(root)
	oldLink, err := s.Write(mission, "old.log", []byte("old"))
	if err != nil {
		t.Fatal(err)
	}
	path := fixtureIndex(root)
	broken := []byte("{\"schema_version\":1,\"files\":")
	if err := os.WriteFile(path, broken, 0o600); err != nil {
		t.Fatal(err)
	}
	if links, err := s.List(mission); err != nil || len(links) != 0 {
		t.Fatalf("List corrupt index = %q, %v; want empty", links, err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("corrupt index still exists: %v", err)
	}
	if got, err := os.ReadFile(path + ".corrupt"); err != nil || string(got) != string(broken) {
		t.Fatalf("quarantine = %q, %v; want exact original bytes", got, err)
	}
	if got, err := s.Read(oldLink); err != nil || string(got) != "old" {
		t.Fatalf("existing receipt link failed after quarantine: %q, %v", got, err)
	}
	newLink, err := s.Write(mission, "new.log", []byte("new"))
	if err != nil {
		t.Fatal(err)
	}
	if links, err := s.List(mission); err != nil || !reflect.DeepEqual(links, []string{newLink}) {
		t.Fatalf("List after rebuild = %q, %v; want [%q]", links, err, newLink)
	}
}

func TestFutureIndexVersionRefusesWrite(t *testing.T) {
	root := t.TempDir()
	s := missionevidence.New(root)
	path := fixtureIndex(root)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	future := []byte(`{"schema_version":99,"files":["older.log"],"new_field":{"value":true}}`)
	if err := os.WriteFile(path, future, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Write(mission, "must-not-appear.log", []byte("unexpected")); !errors.Is(err, missionevidence.ErrNewerSchema) {
		t.Fatalf("Write on future index = %v; want ErrNewerSchema", err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != string(future) {
		t.Fatalf("future index changed: %q, %v", got, err)
	}
	for _, name := range []string{"must-not-appear.log", "index.json.corrupt"} {
		if _, err := os.Stat(filepath.Join(filepath.Dir(path), name)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("unexpected %s: %v", name, err)
		}
	}
}

func TestEvidenceLinksCannotEscapeOrNameIndexFiles(t *testing.T) {
	s := missionevidence.New(t.TempDir())
	for _, name := range []string{"../secret", "a/b", `a\b`, ".", "index.json", "INDEX.JSON", "index.json.corrupt", "index.json.lck", "with\nnewline"} {
		if _, err := s.Write(mission, name, []byte("x")); err == nil {
			t.Errorf("Write accepted %q", name)
		}
	}
	for _, id := range []string{"", "..", "another@m-001abced", "m-001abced/.."} {
		if _, err := missionevidence.Link(id, "review.json"); err == nil {
			t.Errorf("Link accepted Mission %q", id)
		}
	}
	for _, link := range []string{"/etc/passwd", "missions/" + mission + "/evidence/../secret", "missions/" + mission + "/evidence//artifact", "missions/" + mission + "/evidence/index.json"} {
		if _, err := s.Resolve(link); err == nil {
			t.Errorf("Resolve accepted %q", link)
		}
	}
}

func TestEvidenceLinkRefusesSymlink(t *testing.T) {
	root := t.TempDir()
	s := missionevidence.New(root)
	other := t.TempDir()
	external := filepath.Join(other, "outside.log")
	if err := os.WriteFile(external, []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(fixtureIndex(root))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(external, filepath.Join(dir, "evidence.log")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	link, err := missionevidence.Link(mission, "evidence.log")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Read(link); err == nil {
		t.Error("Read followed a symlink")
	}
	if _, err := s.Write(mission, "evidence.log", []byte("replacement")); err == nil {
		t.Error("Write accepted a symlink")
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Write(mission, "new.log", []byte("x")); err == nil {
		t.Error("Write followed a symlinked evidence directory")
	}
}

func TestLstatMissionRefusesSymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink mode bits differ on Windows")
	}
	root := t.TempDir()
	s := missionevidence.New(root)
	if err := s.LstatMission(mission); err != nil {
		t.Fatalf("missing Mission directory: %v", err)
	}
	if err := s.LstatMission("not-a-mission"); err == nil {
		t.Fatal("LstatMission accepted an invalid Mission id")
	}

	missions := filepath.Join(root, "missions")
	if err := os.MkdirAll(missions, 0o700); err != nil {
		t.Fatal(err)
	}
	fileID := "m-11111111"
	if err := os.WriteFile(filepath.Join(missions, fileID), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.LstatMission(fileID); err == nil {
		t.Fatal("LstatMission accepted a file where the Mission directory should be")
	}

	wideID := "m-22222222"
	wide := filepath.Join(missions, wideID)
	if err := os.MkdirAll(wide, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(wide, 0o770); err != nil {
		t.Fatal(err)
	}
	if err := s.LstatMission(wideID); err == nil {
		t.Fatal("LstatMission accepted a group-writable Mission directory")
	}

	outside := t.TempDir()
	link := filepath.Join(missions, mission)
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if err := s.LstatMission(mission); err == nil {
		t.Fatal("LstatMission accepted a symlink Mission directory")
	}
}

func TestConcurrentWritesAndImmutableRetries(t *testing.T) {
	root := t.TempDir()
	s := missionevidence.New(root)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			name := fmt.Sprintf("head-%d.log", i)
			if _, err := s.Write(mission, name, []byte(name)); err != nil {
				t.Errorf("Write %s: %v", name, err)
			}
		})
	}
	wg.Wait()
	links, err := s.List(mission)
	if err != nil || len(links) != 8 {
		t.Fatalf("List = %q, %v; want all 8 writes", links, err)
	}
	if _, err := s.Write(mission, "head-0.log", []byte("head-0.log")); err != nil {
		t.Fatalf("retry of same bytes: %v", err)
	}
	if _, err := s.Write(mission, "head-0.log", []byte("other")); !errors.Is(err, missionevidence.ErrConflict) {
		t.Fatalf("write conflicting bytes = %v; want ErrConflict", err)
	}
	if got, err := s.List(mission); err != nil || !reflect.DeepEqual(got, links) {
		t.Fatalf("retry or conflict changed entries: %q, %v", got, err)
	}
	for _, link := range links {
		name := link[strings.LastIndex(link, "/")+1:]
		if got, err := s.Read(link); err != nil || string(got) != name {
			t.Errorf("Read %s = %q, %v", link, got, err)
		}
	}
}

func TestFailedIndexWriteCanBeRetried(t *testing.T) {
	s := missionevidence.New(t.TempDir())
	t.Setenv("COMMANDEM_TEST_FAIL_ATOMIC_WRITE", "index.json")
	if _, err := s.Write(mission, "proof.log", []byte("proof")); err == nil {
		t.Fatal("Write unexpectedly succeeded with index commit fault")
	}
	if got, err := s.List(mission); err != nil || len(got) != 0 {
		t.Fatalf("partial write published an index entry: %q, %v", got, err)
	}
	t.Setenv("COMMANDEM_TEST_FAIL_ATOMIC_WRITE", "")
	link, err := s.Write(mission, "proof.log", []byte("proof"))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.List(mission); err != nil || !reflect.DeepEqual(got, []string{link}) {
		t.Fatalf("List after retry = %q, %v; want [%q]", got, err, link)
	}
}

func fixtureIndex(root string) string {
	return filepath.Join(root, "missions", mission, "evidence", "index.json")
}
