package agentdef

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseRefGrammar(t *testing.T) {
	ok := map[string]Ref{
		"project:reviewer":    {Source: RefProject, Slug: "reviewer"},
		"library:a-b1":        {Source: RefLibrary, Slug: "a-b1"},
		"library:reviewer@3":  {Source: RefLibrary, Slug: "reviewer", Version: 3},
		"library:reviewer@12": {Source: RefLibrary, Slug: "reviewer", Version: 12},
	}
	for in, want := range ok {
		got, err := ParseRef(in)
		if err != nil || got != want {
			t.Fatalf("ParseRef(%q) = %+v, %v; want %+v", in, got, err, want)
		}
		if got.String() != in {
			t.Fatalf("String round trip %q -> %q", in, got.String())
		}
	}
	for _, in := range []string{
		"", "reviewer", "project:", "project:x@2", "project:x@1", "library:x@0", "library:x@01",
		"library:x@", "library:x@-1", "library:X", "library:x_y", "other:x", "Project:x",
		"project:x ", " project:x", "project:x\n", "library:x@2@3", "library:../x", "library:x/y",
		"library:x@99999999999999999999",
	} {
		if r, err := ParseRef(in); err == nil {
			t.Fatalf("ParseRef(%q) accepted: %+v", in, r)
		}
	}
}

func writeProjectDef(t *testing.T, repo, slug, body string) string {
	t.Helper()
	dir := filepath.Join(repo, ".commandem", "agents")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, slug+".toml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func listTree(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	_ = filepath.Walk(root, func(p string, i os.FileInfo, err error) error {
		if err == nil {
			out = append(out, p)
		}
		return nil
	})
	return out
}

func TestLoadProjectReadOnly(t *testing.T) {
	repo := t.TempDir()
	body := strings.Replace(coreFixture, "version = 1", "version = 1", 1)
	writeProjectDef(t, repo, "reviewer", body)
	def, data, err := LoadProjectReadOnly(repo, "reviewer")
	if err != nil || def == nil || def.Slug != "reviewer" || string(data) != body {
		t.Fatalf("load: %v def=%v", err, def)
	}
}

func TestProjectMissing(t *testing.T) {
	repo := t.TempDir()
	before := listTree(t, repo)
	if _, _, err := LoadProjectReadOnly(repo, "ghost"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	if _, err := ResolveReadOnly(Ref{Source: RefProject, Slug: "ghost"}, repo); !errors.Is(err, ErrNotFound) {
		t.Fatalf("resolve want ErrNotFound, got %v", err)
	}
	if after := listTree(t, repo); strings.Join(before, "|") != strings.Join(after, "|") {
		t.Fatalf("missing lookup created files: %v", after)
	}
}

func TestProjectCorruptNotQuarantined(t *testing.T) {
	repo := t.TempDir()
	bad := []byte("this = [not toml\n")
	p := writeProjectDef(t, repo, "reviewer", string(bad))
	_, err := ResolveReadOnly(Ref{Source: RefProject, Slug: "reviewer"}, repo)
	if !errors.Is(err, ErrCorrupt) {
		t.Fatalf("want ErrCorrupt, got %v", err)
	}
	if _, serr := os.Stat(p + ".corrupt"); !os.IsNotExist(serr) {
		t.Fatalf(".corrupt created: %v", serr)
	}
	got, _ := os.ReadFile(p)
	if !bytes.Equal(got, bad) {
		t.Fatal("corrupt bytes changed")
	}
	for _, f := range listTree(t, repo) {
		if strings.HasSuffix(f, ".corrupt") {
			t.Fatalf("quarantine file %s", f)
		}
	}
}

func TestLibraryCorruptNotQuarantined(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	lib := OpenLibrary()
	if _, err := lib.SaveLibrary("reviewer", []byte(coreFixture)); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(lib.Dir(), "reviewer", "v1.toml")
	bad := []byte("this = [not toml\n")
	if err := os.WriteFile(p, bad, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := LoadLibraryReadOnly("reviewer", 1); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("want ErrCorrupt, got %v", err)
	}
	if _, serr := os.Stat(p + ".corrupt"); !os.IsNotExist(serr) {
		t.Fatalf(".corrupt created: %v", serr)
	}
	if got, _ := os.ReadFile(p); !bytes.Equal(got, bad) {
		t.Fatal("bytes changed")
	}
}

func TestNewerSchemaRefused(t *testing.T) {
	repo := t.TempDir()
	future := strings.Replace(coreFixture, "version = 1", "version = 2", 1)
	p := writeProjectDef(t, repo, "reviewer", future)
	_, err := ResolveReadOnly(Ref{Source: RefProject, Slug: "reviewer"}, repo)
	if !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("want ErrNewerSchema, got %v", err)
	}
	if got, _ := os.ReadFile(p); string(got) != future {
		t.Fatal("future source modified")
	}
}

func TestOneByteEditChangesSHA(t *testing.T) {
	repo := t.TempDir()
	p := writeProjectDef(t, repo, "reviewer", coreFixture)
	a, err := ResolveReadOnly(Ref{Source: RefProject, Slug: "reviewer"}, repo)
	if err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf("%x", sha256.Sum256([]byte(coreFixture))); a.Pin.SHA256 != want {
		t.Fatalf("sha %s want %s", a.Pin.SHA256, want)
	}
	if a.Pin.Source != "project" || a.Pin.Ref != "project:reviewer" || a.Pin.SchemaVersion != 1 || a.Pin.LibraryVersion != 0 {
		t.Fatalf("pin %+v", a.Pin)
	}
	edited := strings.Replace(coreFixture, "version = 1", "version = 1 ", 1) // 1 byte
	if len(edited) != len(coreFixture)+1 {
		t.Fatal("edit is not one byte")
	}
	if err := os.WriteFile(p, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	b, err := ResolveReadOnly(Ref{Source: RefProject, Slug: "reviewer"}, repo)
	if err != nil {
		t.Fatal(err)
	}
	if a.Pin.SHA256 == b.Pin.SHA256 {
		t.Fatal("sha unchanged after 1-byte edit")
	}
}

func TestLibraryVersionsImmutableAndLatest(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	lib := OpenLibrary()
	v2src := coreFixture + "\n# second\n"
	if _, err := lib.SaveLibrary("reviewer", []byte(coreFixture)); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.SaveLibrary("reviewer", []byte(v2src)); err != nil {
		t.Fatal(err)
	}
	_, d1, n1, err := LoadLibraryReadOnly("reviewer", 1)
	if err != nil || n1 != 1 || string(d1) != coreFixture {
		t.Fatalf("v1: %v n=%d", err, n1)
	}
	_, d0, n0, err := LoadLibraryReadOnly("reviewer", 0)
	if err != nil || n0 != 2 || string(d0) != v2src {
		t.Fatalf("latest: %v n=%d", err, n0)
	}
	// A third save does not alter v1 or v2, and a pinned ref stays on its version.
	if _, err := lib.SaveLibrary("reviewer", []byte(coreFixture+"\n# third\n")); err != nil {
		t.Fatal(err)
	}
	s, err := ResolveReadOnly(Ref{Source: RefLibrary, Slug: "reviewer", Version: 1}, t.TempDir())
	if err != nil || s.Pin.LibraryVersion != 1 || string(s.Data) != coreFixture || s.Pin.Source != "library" || s.Pin.Ref != "library:reviewer@1" {
		t.Fatalf("pinned: %v %+v", err, s.Pin)
	}
	u, err := ResolveReadOnly(Ref{Source: RefLibrary, Slug: "reviewer"}, t.TempDir())
	if err != nil || u.Pin.LibraryVersion != 3 || u.Pin.Ref != "library:reviewer" {
		t.Fatalf("unpinned: %v %+v", err, u.Pin)
	}
	if _, _, _, err := LoadLibraryReadOnly("reviewer", 9); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing version: %v", err)
	}
	if _, _, _, err := LoadLibraryReadOnly("nobody", 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing slug: %v", err)
	}
}

func TestLibraryMissingCreatesNothing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	if _, _, _, err := LoadLibraryReadOnly("reviewer", 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v", err)
	}
	if got := listTree(t, home); len(got) != 1 {
		t.Fatalf("created entries: %v", got)
	}
}

func TestSymlinkedDirsRefused(t *testing.T) {
	// project: .commandem/agents is a symlink
	repo := t.TempDir()
	real := t.TempDir()
	if err := os.WriteFile(filepath.Join(real, "reviewer.toml"), []byte(coreFixture), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, ".commandem"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(repo, ".commandem", "agents")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LoadProjectReadOnly(repo, "reviewer"); err == nil {
		t.Fatal("symlinked project agents dir accepted")
	}
	// library: slug dir is a symlink
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	lib := OpenLibrary()
	if err := os.MkdirAll(lib.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	target := t.TempDir()
	if err := os.WriteFile(filepath.Join(target, "v1.toml"), []byte(coreFixture), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(lib.Dir(), "reviewer")); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := LoadLibraryReadOnly("reviewer", 1); err == nil {
		t.Fatal("symlinked library slug dir accepted")
	}
}

// Review item 4: an unpinned library ref must not silently skip a newer
// quarantined version.
func TestLibraryUnpinnedRefusesNewerQuarantined(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	lib := OpenLibrary()
	if _, err := lib.SaveLibrary("reviewer", []byte(coreFixture)); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(lib.Dir(), "reviewer")
	if err := os.WriteFile(filepath.Join(dir, "v2.toml.corrupt"), []byte("junk"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, _, err := LoadLibraryReadOnly("reviewer", 0)
	if err == nil || !strings.Contains(err.Error(), "v2") || !strings.Contains(err.Error(), "library:reviewer@1") {
		t.Fatalf("want refusal naming v2 and the pin, got %v", err)
	}
	if _, _, v, err := LoadLibraryReadOnly("reviewer", 1); err != nil || v != 1 {
		t.Fatalf("explicit pin must still work: %v %d", err, v)
	}
}

// Review item 6: parse errors never echo file content.
func TestParseErrorsDoNotEchoContent(t *testing.T) {
	repo := t.TempDir()
	writeProjectDef(t, repo, "reviewer", "name = \"x\"\nskills = [\"sk-SECRETFRAGMENT\" sk]\n")
	_, err := ResolveReadOnly(Ref{Source: RefProject, Slug: "reviewer"}, repo)
	if err == nil {
		t.Fatal("expected error")
	}
	msg := err.Error()
	if strings.Contains(msg, "SECRETFRAGMENT") || strings.Contains(msg, "found") || !strings.Contains(msg, "line 2") || !strings.Contains(msg, "reviewer.toml") {
		t.Fatalf("error must give path and line only: %s", msg)
	}
	if !errors.Is(err, ErrCorrupt) {
		t.Fatalf("classification lost: %v", err)
	}
}

// Re-review leak: a hostile value must never reach the error text, whatever
// it contains, in any encoding.
func TestHostileValueNeverEchoed(t *testing.T) {
	const secret = "quarantined ( sk-YAMLSECRET"
	for ext, body := range map[string]string{
		"toml": "schema = \"commandem.agent\"\nversion = 1\nname = \"R\"\nslug = \"reviewer\"\n[permissions]\nmode = \"" + secret + "\"\npolicy = \"fleet\"\n",
		"yaml": "schema: commandem.agent\nversion: 1\nname: R\nslug: reviewer\npermissions:\n  mode: \"" + secret + "\"\n  policy: fleet\n",
		"json": `{"schema":"commandem.agent","version":1,"name":"R","slug":"reviewer","permissions":{"mode":"` + secret + `","policy":"fleet"}}`,
	} {
		repo := t.TempDir()
		dir := filepath.Join(repo, ".commandem", "agents")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "reviewer."+ext), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := ResolveReadOnly(Ref{Source: RefProject, Slug: "reviewer"}, repo)
		if err == nil {
			t.Fatalf("%s: expected an error", ext)
		}
		if strings.Contains(err.Error(), "YAMLSECRET") || strings.Contains(err.Error(), "sk-") {
			t.Fatalf("%s: value echoed: %v", ext, err)
		}
	}
}
