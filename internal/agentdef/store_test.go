package agentdef

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/CommandemAI/commandem/internal/filelock"
)

const coreFixture = `# owner comment stays byte-for-byte
schema = "commandem.agent"
version = 1
name = "Reviewer"
slug = "reviewer"
description = "Before"
system = "Review the code."
future_root = "preserve"

[model]
id = "claude-opus-5-5"
effort = "low"
future_model = "preserve this too"

[permissions]
mode = "ask"
policy = "fleet"

[future]
list = [1, 2, 3]
`

func TestLoadSaveRoundTrip(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "uncreated", "agents")
	st := OpenProjectAt(dir)
	if _, err := st.LoadProject("reviewer"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing read: %v", err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("read created store: %v", err)
	}
	if err := st.SaveProject("reviewer", []byte(coreFixture)); err != nil {
		t.Fatal(err)
	}
	doc, err := st.LoadProject("reviewer")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(doc.Data, []byte(coreFixture)) || doc.Definition.Name != "Reviewer" || doc.Definition.Model.ID != "claude-opus-5-5" || doc.Definition.Version != 1 {
		t.Fatalf("round-trip lost source or typed fields: %+v", doc.Definition)
	}
	info, err := os.Stat(doc.Path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("source mode %o", info.Mode().Perm())
	}
	if err := st.PatchProject("reviewer", ScalarPatch{"description": "After", "model.id": "claude-haiku-5-5"}); err != nil {
		t.Fatal(err)
	}
	doc, err = st.LoadProject("reviewer")
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(coreFixture, `description = "Before"`, `description = "After"`, 1)
	want = strings.Replace(want, `id = "claude-opus-5-5"`, `id = "claude-haiku-5-5"`, 1)
	if !bytes.Equal(doc.Data, []byte(want)) {
		t.Fatal("scalar edit changed comments, unknown fields, or unrelated source")
	}
	if err := st.SaveProject("reviewer", doc.Data); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(doc.Path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, doc.Data) {
		t.Fatal("no-op save rewrote exact source")
	}
}

func TestRefusesNewerSchemaOnWrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "reviewer.toml")
	future := []byte(strings.Replace(coreFixture, "version = 1", "version = 2", 1))
	if err := os.WriteFile(path, []byte(coreFixture), 0600); err != nil {
		t.Fatal(err)
	}
	st := OpenProjectAt(dir)
	stale, err := st.LoadProject("reviewer")
	if err != nil || stale.Definition.Version != 1 {
		t.Fatalf("initial read: %v", err)
	}
	if err := os.WriteFile(path, future, 0600); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveProject("reviewer", stale.Data); !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("downgrade rewrite must refuse newer schema, got %v", err)
	}
	if err := st.PatchProject("reviewer", ScalarPatch{"description": "replace"}); !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("patch must refuse newer schema, got %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, future) {
		t.Fatal("future source was modified")
	}
	doc, err := st.LoadProject("reviewer")
	if err != nil || doc.Definition.Version != 2 {
		t.Fatalf("newer read: version=%d err=%v", doc.Definition.Version, err)
	}
}

func TestLibraryVersionImmutable(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "library")
	st := OpenLibraryAt(dir)
	first, err := st.SaveLibrary("reviewer", []byte(coreFixture))
	if err != nil {
		t.Fatal(err)
	}
	if first.Version != 1 {
		t.Fatalf("first version=%d, want1", first.Version)
	}
	changed := []byte(strings.Replace(coreFixture, `description = "Before"`, `description = "Second"`, 1))
	second, err := st.SaveLibrary("reviewer", changed)
	if err != nil {
		t.Fatal(err)
	}
	if second.Version != 2 || first.SHA256 == second.SHA256 {
		t.Fatalf("second version must be distinct immutable v2: first=%+v second=%+v", first, second)
	}
	old, version, err := st.LoadLibrary("reviewer", 1)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(old.Data, []byte(coreFixture)) || version != first {
		t.Fatal("v1 was overwritten")
	}
	latest, version, err := st.LoadLibrary("reviewer", 0)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(latest.Data, changed) || version != second {
		t.Fatal("latest did not return immutable v2")
	}
}

func TestProjectCorruptSourceRetained(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "reviewer.toml")
	bad := []byte("schema = [broken")
	if err := os.WriteFile(path, bad, 0600); err != nil {
		t.Fatal(err)
	}
	st := OpenProjectAt(dir)
	if _, err := st.LoadProject("reviewer"); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("corrupt load=%v", err)
	}
	if err := st.SaveProject("reviewer", []byte(coreFixture)); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("corrupt rewrite=%v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, bad) {
		t.Fatalf("corrupt committed source lost: %v", err)
	}
	if _, err := os.Stat(path + ".corrupt"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("project was quarantined: %v", err)
	}
}

func TestLibrarySyntaxQuarantineReservesVersion(t *testing.T) {
	dir := t.TempDir()
	entry := filepath.Join(dir, "reviewer")
	if err := os.Mkdir(entry, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(entry, "v1.toml")
	bad := []byte("schema = [broken")
	if err := os.WriteFile(path, bad, 0600); err != nil {
		t.Fatal(err)
	}
	st := OpenLibraryAt(dir)
	if _, _, err := st.LoadLibrary("reviewer", 1); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("corrupt library load=%v", err)
	}
	got, err := os.ReadFile(path + ".corrupt")
	if err != nil || !bytes.Equal(got, bad) {
		t.Fatalf("quarantine lost bytes: %v", err)
	}
	next, err := st.SaveLibrary("reviewer", []byte(coreFixture))
	if err != nil || next.Version != 2 {
		t.Fatalf("quarantined v1 slot reused: version=%d err=%v", next.Version, err)
	}
	// Valid TOML with an unsupported typed field must not be quarantined.
	typed := []byte(strings.Replace(coreFixture, `id = "claude-opus-5-5"`, "id = 123", 1))
	unsupported := filepath.Join(entry, "v3.toml")
	if err := os.WriteFile(unsupported, typed, 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.LoadLibrary("reviewer", 3); err == nil {
		t.Fatal("invalid typed field accepted")
	}
	got, err = os.ReadFile(unsupported)
	if err != nil || !bytes.Equal(got, typed) {
		t.Fatal("valid unsupported TOML was quarantined")
	}
}

func TestProjectLockFailureRefusesWrite(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "reviewer.toml.lck"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := OpenProjectAt(dir).SaveProject("reviewer", []byte(coreFixture)); err == nil {
		t.Fatal("required lock failure authorized write")
	}
	if _, err := os.Stat(filepath.Join(dir, "reviewer.toml")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unlocked source created: %v", err)
	}
}

func TestProjectUnsupportedStructuralEditRetainsSource(t *testing.T) {
	dir := t.TempDir()
	st := OpenProjectAt(dir)
	if err := st.SaveProject("reviewer", []byte(coreFixture)); err != nil {
		t.Fatal(err)
	}
	if err := st.PatchProject("reviewer", ScalarPatch{"metadata.template": "replace"}); !errors.Is(err, ErrUnsupportedEdit) {
		t.Fatalf("unsupported edit=%v", err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "reviewer.toml"))
	if err != nil || !bytes.Equal(got, []byte(coreFixture)) {
		t.Fatal("unsupported edit modified source")
	}
	multiline := []byte(strings.Replace(coreFixture, `system = "Review the code."`, "system = \"\"\"Review\ncode\"\"\"", 1))
	if err := st.SaveProject("reviewer", multiline); err != nil {
		t.Fatal(err)
	}
	if err := st.PatchProject("reviewer", ScalarPatch{"name": "Changed"}); !errors.Is(err, ErrUnsupportedEdit) {
		t.Fatalf("multiline patch=%v", err)
	}
	got, err = os.ReadFile(filepath.Join(dir, "reviewer.toml"))
	if err != nil || !bytes.Equal(got, multiline) {
		t.Fatal("multiline source was modified")
	}
}

func TestTemplatesReadOnlyLoader(t *testing.T) {
	templates := fstest.MapFS{"reviewer.toml": &fstest.MapFile{Data: []byte(coreFixture)}}
	st := OpenTemplates(templates)
	slugs, err := st.ListTemplates()
	if err != nil || len(slugs) != 1 || slugs[0] != "reviewer" {
		t.Fatalf("template list=%v err=%v", slugs, err)
	}
	doc, err := st.LoadTemplate("reviewer")
	if err != nil || !bytes.Equal(doc.Data, []byte(coreFixture)) {
		t.Fatalf("template load=%v", err)
	}
	if _, err := st.LoadTemplate("../reviewer"); err == nil {
		t.Fatal("traversal template slug accepted")
	}
}

func TestProjectPredictableTemporaryLinksPreserveForeignFiles(t *testing.T) {
	for _, kind := range []string{"symlink", "hardlink"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			foreign := filepath.Join(t.TempDir(), "foreign.txt")
			sentinel := []byte("foreign bytes remain intact")
			if err := os.WriteFile(foreign, sentinel, 0600); err != nil {
				t.Fatal(err)
			}
			temporary := filepath.Join(dir, "reviewer.toml.tmp")
			var err error
			if kind == "symlink" {
				err = os.Symlink(foreign, temporary)
			} else {
				err = os.Link(foreign, temporary)
			}
			if err != nil {
				t.Fatal(err)
			}
			before, err := os.Lstat(temporary)
			if err != nil {
				t.Fatal(err)
			}
			if err := OpenProjectAt(dir).SaveProject("reviewer", []byte(coreFixture)); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(foreign)
			if err != nil || !bytes.Equal(got, sentinel) {
				t.Fatal("predictable temporary link truncated foreign bytes")
			}
			after, err := os.Lstat(temporary)
			if err != nil || !os.SameFile(before, after) {
				t.Fatal("foreign temporary entry was removed or replaced")
			}
		})
	}
}

func TestProjectLinkedLockRefusesAndRetainsForeignFile(t *testing.T) {
	dir := t.TempDir()
	foreign := filepath.Join(t.TempDir(), "foreign-lock")
	sentinel := []byte("foreign lock content")
	if err := os.WriteFile(foreign, sentinel, 0600); err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(dir, "reviewer.toml.lck")
	if err := os.Symlink(foreign, lock); err != nil {
		t.Fatal(err)
	}
	if err := OpenProjectAt(dir).SaveProject("reviewer", []byte(coreFixture)); err == nil {
		t.Fatal("symlink lock authorized a write")
	}
	got, err := os.ReadFile(foreign)
	if err != nil || !bytes.Equal(got, sentinel) {
		t.Fatal("foreign lock bytes changed")
	}
	if _, err := os.Lstat(lock); err != nil {
		t.Fatal("foreign lock entry removed")
	}
	if _, err := os.Stat(filepath.Join(dir, "reviewer.toml")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("source written through linked lock: %v", err)
	}
}

func TestStoreDirectoryLinksRefuseWithoutForeignMutation(t *testing.T) {
	t.Run("project root", func(t *testing.T) {
		foreign := t.TempDir()
		path := filepath.Join(foreign, "reviewer.toml")
		if err := os.WriteFile(path, []byte(coreFixture), 0600); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(t.TempDir(), "agents")
		if err := os.Symlink(foreign, link); err != nil {
			t.Fatal(err)
		}
		st := OpenProjectAt(link)
		if _, err := st.LoadProject("reviewer"); err == nil {
			t.Fatal("linked project root read accepted")
		}
		if err := st.SaveProject("reviewer", []byte(coreFixture)); err == nil {
			t.Fatal("linked project root write accepted")
		}
		got, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(got, []byte(coreFixture)) {
			t.Fatal("foreign project bytes changed")
		}
	})
	t.Run("project ancestor", func(t *testing.T) {
		repo := t.TempDir()
		foreign := t.TempDir()
		if err := os.Symlink(foreign, filepath.Join(repo, ".commandem")); err != nil {
			t.Fatal(err)
		}
		if err := OpenProject(repo).SaveProject("reviewer", []byte(coreFixture)); err == nil {
			t.Fatal("linked project ancestor write accepted")
		}
		entries, err := os.ReadDir(foreign)
		if err != nil || len(entries) != 0 {
			t.Fatalf("linked ancestor created foreign entries: %v", err)
		}
	})
	t.Run("library root", func(t *testing.T) {
		foreign := t.TempDir()
		entry := filepath.Join(foreign, "reviewer")
		if err := os.Mkdir(entry, 0700); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(entry, "v1.toml")
		if err := os.WriteFile(path, []byte("schema = [broken"), 0600); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(t.TempDir(), "library")
		if err := os.Symlink(foreign, link); err != nil {
			t.Fatal(err)
		}
		st := OpenLibraryAt(link)
		if _, _, err := st.LoadLibrary("reviewer", 1); err == nil {
			t.Fatal("linked library root read/quarantine accepted")
		}
		if _, err := st.SaveLibrary("reviewer", []byte(coreFixture)); err == nil {
			t.Fatal("linked library root write accepted")
		}
		got, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(got, []byte("schema = [broken")) {
			t.Fatal("foreign corrupt source moved or changed")
		}
		if _, err := os.Stat(path + ".corrupt"); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("foreign source quarantined: %v", err)
		}
	})
}

func TestQuarantineChangedIdentityRetainsReplacement(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "v1.toml")
	bad := []byte("schema = [broken")
	if err := os.WriteFile(path, bad, 0600); err != nil {
		t.Fatal(err)
	}
	sampled, err := readDocument(path)
	if !errors.Is(err, ErrCorrupt) {
		t.Fatal(err)
	}
	// Keep the old inode alive so the replacement cannot reuse its identity.
	if err := os.Rename(path, path+".original"); err != nil {
		t.Fatal(err)
	}
	replacement := []byte("foreign replacement bytes")
	if err := os.WriteFile(path, replacement, 0600); err != nil {
		t.Fatal(err)
	}
	if err := quarantineSampled(sampled); err == nil {
		t.Fatal("changed source identity was quarantined")
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, replacement) {
		t.Fatal("replacement source moved or changed")
	}
	if _, err := os.Stat(path + ".corrupt"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("replacement quarantined: %v", err)
	}
}

func TestRegisteredRepositoryRootCanonicalizesBeforeOwnedDescendants(t *testing.T) {
	actual := t.TempDir()
	link := filepath.Join(t.TempDir(), "selected-repo")
	if err := os.Symlink(actual, link); err != nil {
		t.Fatal(err)
	}
	st := OpenProject(link)
	canonical, err := filepath.EvalSymlinks(actual)
	if err != nil {
		t.Fatal(err)
	}
	if st.Base() != canonical || st.Dir() != filepath.Join(canonical, ".commandem", "agents") {
		t.Fatal("selected repository root was not recorded canonically")
	}
	if err := st.SaveProject("reviewer", []byte(coreFixture)); err != nil {
		t.Fatal(err)
	}
	doc, err := st.LoadProject("reviewer")
	if err != nil || !bytes.Equal(doc.Data, []byte(coreFixture)) {
		t.Fatalf("canonical repository save/load: %v", err)
	}
}

func TestPostAcquisitionLockIdentityRevalidation(t *testing.T) {
	for _, directory := range []bool{false, true} {
		name := "record"
		if directory {
			name = "library"
		}
		t.Run(name, func(t *testing.T) {
			parent := t.TempDir()
			path := filepath.Join(parent, "lock-entry")
			var f *os.File
			var err error
			if directory {
				if err := os.Mkdir(path, 0700); err != nil {
					t.Fatal(err)
				}
				f, err = os.Open(path)
			} else {
				f, err = os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
			}
			if err != nil {
				t.Fatal(err)
			}
			opened, err := f.Stat()
			if err != nil {
				_ = f.Close()
				t.Fatal(err)
			}
			sentinel := []byte("replacement stays untouched")
			// Model replacement during acquisition through the production helper,
			// and take the real advisory lock on the original fd before returning.
			acquire := func(original *os.File) error {
				if err := os.Rename(path, path+".held"); err != nil {
					return err
				}
				if directory {
					if err := os.Mkdir(path, 0700); err != nil {
						return err
					}
					if err := os.WriteFile(filepath.Join(path, "foreign"), sentinel, 0600); err != nil {
						return err
					}
				} else {
					if err := os.WriteFile(path, sentinel, 0600); err != nil {
						return err
					}
				}
				return filelock.Lock(original)
			}
			release, err := holdVerifiedFileLock(f, path, opened, directory, acquire)
			if release != nil {
				defer release()
			}
			if err == nil {
				t.Fatal("post-acquisition replacement authorized protected access")
			}
			target := path
			if directory {
				target = filepath.Join(path, "foreign")
			}
			got, readErr := os.ReadFile(target)
			if readErr != nil || !bytes.Equal(got, sentinel) {
				t.Fatal("replacement lock/root entry changed")
			}
		})
	}
}

func TestTargetedCommentAndQuotedHashBindingsRefuseWithoutRewrite(t *testing.T) {
	cases := []struct{ name, old, replacement, key, value string }{
		{"inline root", `description = "Before"`, `description = "Before" # owner reason`, "description", "After"},
		{"quoted root hash", `description = "Before"`, `description = "Before # retained data"`, "description", "After"},
		{"inline section", `id = "claude-opus-5-5"`, `id = "claude-opus-5-5" # chosen model`, "model.id", "claude-haiku-5-5"},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			source := []byte(strings.Replace(coreFixture, tt.old, tt.replacement, 1))
			dir := t.TempDir()
			st := OpenProjectAt(dir)
			if err := st.SaveProject("reviewer", source); err != nil {
				t.Fatal(err)
			}
			if err := st.PatchProject("reviewer", ScalarPatch{tt.key: tt.value}); !errors.Is(err, ErrUnsupportedEdit) {
				t.Fatalf("comment-sensitive binding accepted: %v", err)
			}
			got, err := os.ReadFile(filepath.Join(dir, "reviewer.toml"))
			if err != nil || !bytes.Equal(got, source) {
				t.Fatal("comment/hash binding was rewritten")
			}
		})
	}
	// TestLoadSaveRoundTrip supplies the corresponding normal scalar positive
	// with unrelated leading comments and unknown root/section fields retained.
}

func TestStoreRefusesNonJSONTOMLValuesWithoutSourceRewrite(t *testing.T) {
	forms := map[string]string{
		"offset datetime": "2026-10-13T00:00:00Z",
		"local datetime":  "2026-10-13T00:00:00",
		"local date":      "2026-10-13",
		"local time":      "00:00:00",
	}
	for _, field := range []string{"metadata", "tools.custom"} {
		for form, value := range forms {
			t.Run(field+"/"+form, func(t *testing.T) {
				source := coreFixture
				if field == "metadata" {
					source += "\n[metadata]\nobserved = " + value + "\n"
				} else {
					source = strings.Replace(source, "[permissions]", "[[tools.custom]]\nobserved = "+value+"\n\n[permissions]", 1)
				}
				dir := t.TempDir()
				st := OpenProjectAt(dir)
				if err := st.SaveProject("reviewer", []byte(source)); err == nil || errors.Is(err, ErrCorrupt) {
					t.Fatalf("native TOML date/time must be unsupported data, got %v", err)
				}
				path := filepath.Join(dir, "reviewer.toml")
				if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("unsupported source was created: %v", err)
				}
				// An existing committed source is reported and preserved byte-for-byte.
				if err := os.WriteFile(path, []byte(source), 0600); err != nil {
					t.Fatal(err)
				}
				if _, err := st.LoadProject("reviewer"); err == nil || errors.Is(err, ErrCorrupt) {
					t.Fatalf("native date/time source was coerced or marked corrupt: %v", err)
				}
				if err := st.SaveProject("reviewer", []byte(coreFixture)); err == nil {
					t.Fatal("unsupported existing source was overwritten")
				}
				got, err := os.ReadFile(path)
				if err != nil || !bytes.Equal(got, []byte(source)) {
					t.Fatal("unsupported committed source changed")
				}
			})
		}
	}
	t.Run("ordinary numbers and negative zero", func(t *testing.T) {
		source := strings.Replace(coreFixture, "[permissions]", "[[tools.custom]]\ncount = 42\nratio = 1.25\n\n[permissions]", 1) + "\n[metadata]\ncount = 42\nratio = 1.25\nzero = -0.0\n"
		st := OpenProjectAt(t.TempDir())
		if err := st.SaveProject("reviewer", []byte(source)); err != nil {
			t.Fatal(err)
		}
		doc, err := st.LoadProject("reviewer")
		if err != nil {
			t.Fatal(err)
		}
		if doc.Definition.Metadata["count"] != json.Number("42") || doc.Definition.Metadata["ratio"] != json.Number("1.25") || doc.Definition.Metadata["zero"] != json.Number("0") {
			t.Fatalf("native numeric values changed: %v", doc.Definition.Metadata)
		}
		if len(doc.Definition.Tools.Custom) != 1 || doc.Definition.Tools.Custom[0]["count"] != json.Number("42") || doc.Definition.Tools.Custom[0]["ratio"] != json.Number("1.25") {
			t.Fatal("ordinary custom tool numeric data changed")
		}
		if !bytes.Equal(doc.Data, []byte(source)) {
			t.Fatal("negative-zero normalization rewrote source bytes")
		}
	})
}

// F2: format-preserving edit. A project definition may live as TOML, YAML or
// JSON (section 1.1); PatchProject must write back in whatever encoding the
// source already uses, never silently converting it to commandem's TOML
// house format.

const yamlFixture = `# owner comment stays byte-for-byte
schema: commandem.agent
version: 1
name: Reviewer
slug: reviewer
description: Before # inline note
model:
  id: claude-opus-5-5 # pinned on purpose
  effort: low
`

func TestSaveProjectFormatRoundTrip(t *testing.T) {
	dir := t.TempDir()
	st := OpenProjectAt(dir)
	if err := st.SaveProjectFormat("reviewer", []byte(yamlFixture), FormatYAML); err != nil {
		t.Fatal(err)
	}
	doc, err := st.LoadProject("reviewer")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(doc.Data, []byte(yamlFixture)) || doc.Definition.Model.ID != "claude-opus-5-5" {
		t.Fatalf("YAML round-trip lost source or typed fields: %+v", doc.Definition)
	}
	if filepath.Ext(doc.Path) != ".yaml" {
		t.Fatalf("YAML save used path %q", doc.Path)
	}
	jsonFixture := `{"schema":"commandem.agent","version":1,"name":"Auditor","slug":"auditor","description":"Before"}`
	if err := st.SaveProjectFormat("auditor", []byte(jsonFixture), FormatJSON); err != nil {
		t.Fatal(err)
	}
	jdoc, err := st.LoadProject("auditor")
	if err != nil {
		t.Fatal(err)
	}
	if jdoc.Definition.Name != "Auditor" || filepath.Ext(jdoc.Path) != ".json" {
		t.Fatalf("JSON round-trip: %+v path=%s", jdoc.Definition, jdoc.Path)
	}
	// A new save in a DIFFERENT format for an already-claimed slug is refused
	// rather than creating an ambiguous second source file.
	if err := st.SaveProjectFormat("reviewer", []byte(`{"schema":"commandem.agent","version":1,"name":"Reviewer","slug":"reviewer"}`), FormatJSON); err == nil {
		t.Fatal("foreign-format save over an existing YAML source was accepted")
	}
	if _, err := os.Stat(filepath.Join(dir, "reviewer.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("foreign-format save created a second source file")
	}
}

func TestEditNeverConverts(t *testing.T) {
	dir := t.TempDir()
	st := OpenProjectAt(dir)
	if err := st.SaveProjectFormat("reviewer", []byte(yamlFixture), FormatYAML); err != nil {
		t.Fatal(err)
	}
	if err := st.PatchProject("reviewer", ScalarPatch{"description": "After"}); err != nil {
		t.Fatal(err)
	}
	doc, err := st.LoadProject("reviewer")
	if err != nil {
		t.Fatal(err)
	}
	if doc.Definition.Description != "After" {
		t.Fatalf("edit did not apply: %+v", doc.Definition)
	}
	if filepath.Ext(doc.Path) != ".yaml" {
		t.Fatalf("edit converted the source file: now %s", doc.Path)
	}
	format, err := DetectFormat(doc.Path)
	if err != nil || format != FormatYAML {
		t.Fatalf("source encoding changed: format=%v err=%v", format, err)
	}
	for _, foreign := range []string{"reviewer.toml", "reviewer.json"} {
		if _, err := os.Stat(filepath.Join(dir, foreign)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("edit created a converted %s sibling", foreign)
		}
	}
}

func TestYAMLEditKeepsComments(t *testing.T) {
	dir := t.TempDir()
	st := OpenProjectAt(dir)
	if err := st.SaveProjectFormat("reviewer", []byte(yamlFixture), FormatYAML); err != nil {
		t.Fatal(err)
	}
	if err := st.PatchProject("reviewer", ScalarPatch{"description": "After", "model.id": "claude-haiku-5-5"}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "reviewer.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# owner comment stays byte-for-byte", "# inline note", "# pinned on purpose"} {
		if !strings.Contains(string(got), want) {
			t.Fatalf("comment lost from edited YAML: %q\n--- got ---\n%s", want, got)
		}
	}
	doc, err := st.LoadProject("reviewer")
	if err != nil {
		t.Fatal(err)
	}
	if doc.Definition.Description != "After" || doc.Definition.Model.ID != "claude-haiku-5-5" {
		t.Fatalf("edit did not apply through the comment-preserving path: %+v", doc.Definition)
	}
	if doc.Definition.Model.Effort != "low" {
		t.Fatal("unrelated sibling field was lost")
	}
}

func TestJSONEditStaysJSON(t *testing.T) {
	dir := t.TempDir()
	st := OpenProjectAt(dir)
	fixture := `{
  "schema": "commandem.agent",
  "version": 1,
  "name": "Auditor",
  "slug": "auditor",
  "description": "Before",
  "routing": {"role": "review"}
}`
	if err := st.SaveProjectFormat("auditor", []byte(fixture), FormatJSON); err != nil {
		t.Fatal(err)
	}
	if err := st.PatchProject("auditor", ScalarPatch{"description": "After"}); err != nil {
		t.Fatal(err)
	}
	doc, err := st.LoadProject("auditor")
	if err != nil {
		t.Fatal(err)
	}
	if doc.Definition.Description != "After" || doc.Definition.Routing.Role != "review" {
		t.Fatalf("JSON edit lost data: %+v", doc.Definition)
	}
	if filepath.Ext(doc.Path) != ".json" {
		t.Fatalf("JSON edit converted the source: %s", doc.Path)
	}
}

func TestProjectAmbiguousSlugRefused(t *testing.T) {
	dir := t.TempDir()
	st := OpenProjectAt(dir)
	if err := st.SaveProject("reviewer", []byte(coreFixture)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "reviewer.yaml"), []byte(yamlFixture), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := st.LoadProject("reviewer"); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("ambiguous two-format slug was not refused: %v", err)
	}
	if err := st.PatchProject("reviewer", ScalarPatch{"description": "After"}); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("patch over an ambiguous slug was not refused: %v", err)
	}
}

// A hand-authored or imported YAML source may use the ".yml" spelling
// (DetectFormat accepts both); PatchProject must target that exact file,
// not recompute a ".yaml" path that doesn't exist.
func TestPatchProjectAcceptsYMLExtension(t *testing.T) {
	dir := t.TempDir()
	st := OpenProjectAt(dir)
	path := filepath.Join(dir, "reviewer.yml")
	if err := os.WriteFile(path, []byte(yamlFixture), 0600); err != nil {
		t.Fatal(err)
	}
	if err := st.PatchProject("reviewer", ScalarPatch{"description": "After"}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "description: After") {
		t.Fatalf("edit did not land in the .yml source: %s", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "reviewer.yaml")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("patch created a .yaml sibling instead of editing the .yml source")
	}
}

// SaveProjectFormat re-saving an existing ".yml" source in the SAME format
// must overwrite that real file too, not create an ambiguous ".yaml" sibling.
func TestSaveProjectFormatAcceptsYMLExtension(t *testing.T) {
	dir := t.TempDir()
	st := OpenProjectAt(dir)
	path := filepath.Join(dir, "reviewer.yml")
	if err := os.WriteFile(path, []byte(yamlFixture), 0600); err != nil {
		t.Fatal(err)
	}
	changed := []byte(strings.Replace(yamlFixture, "Before", "After", 1))
	if err := st.SaveProjectFormat("reviewer", changed, FormatYAML); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, changed) {
		t.Fatalf("save did not land in the existing .yml source: err=%v data=%s", err, got)
	}
	if _, err := os.Stat(filepath.Join(dir, "reviewer.yaml")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("save created a .yaml sibling instead of overwriting the .yml source")
	}
}
