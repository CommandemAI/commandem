//go:build darwin || linux

package platformimport

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

type selectedSourceFixture struct {
	root     string
	artifact Artifact
	data     map[string][]byte
}

func selectedSourceFixtureAt(t *testing.T) selectedSourceFixture {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0o755); err != nil {
		t.Fatal(err)
	}
	artifact := healthyArtifact()
	data := map[string][]byte{
		artifact.Conversations[0].Source.Path: []byte("Synthetic selected original chat.\n"),
		artifact.Rules[0].Source.Path:         []byte("Synthetic selected original rule.\n"),
	}
	for name, raw := range data {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		archiveFSWrite(t, filepath.Join(root, name), raw, 0o644)
	}
	artifact.Conversations[0].Source.SHA256 = previewHash(data[artifact.Conversations[0].Source.Path])
	artifact.Conversations[0].Source.Bytes = int64(len(data[artifact.Conversations[0].Source.Path]))
	artifact.Rules[0].Source.SHA256 = previewHash(data[artifact.Rules[0].Source.Path])
	artifact.Rules[0].Source.Bytes = int64(len(data[artifact.Rules[0].Source.Path]))
	fixture := selectedSourceFixture{root: root, artifact: artifact, data: data}
	fixture.writeArtifact(t)
	return fixture
}

func (fixture selectedSourceFixture) writeArtifact(t *testing.T) {
	t.Helper()
	archiveFSWrite(t, filepath.Join(fixture.root, "portable.json"), encoded(t, fixture.artifact), 0o644)
}

func expectSelectedSourceError(t *testing.T, err error, category string) {
	t.Helper()
	var refusal *ValidationError
	if !errors.As(err, &refusal) || refusal.Code != "source_"+category || refusal.Field != "/sources" {
		t.Fatalf("expected source_%s at /sources, got %v", category, err)
	}
}

func TestSelectedImportPublicOriginalsAndGitAreReadOnly(t *testing.T) {
	fixture := selectedSourceFixtureAt(t)
	archiveFSWrite(t, filepath.Join(fixture.root, ".git"), []byte("gitdir: synthetic-only"), 0o644)
	before := archiveFSTree(t, fixture.root)
	selected, err := ReadSelectedImport(fixture.root, "portable.json")
	if err != nil || !reflect.DeepEqual(selected.Artifact, fixture.artifact) || len(selected.Sources) != 2 || !hash.MatchString(selected.BindingDigest) {
		t.Fatalf("healthy ordinary public-mode/Git source read failed: %v", err)
	}
	if selected.Sources[0].Path != "exports/chat.md" || selected.Sources[1].Path != "rules/project.mdc" {
		t.Fatal("distinct selected sources did not return in stable lexical order")
	}
	for _, source := range selected.Sources {
		if !bytes.Equal(source.Data, fixture.data[source.Path]) {
			t.Fatal("selected reader changed exact original bytes")
		}
	}
	if !reflect.DeepEqual(before, archiveFSTree(t, fixture.root)) {
		t.Fatal("reader wrote/chmodded/unlinked a selected original")
	}
	raw, err := json.Marshal(selected)
	if err != nil || string(raw) != "{}" {
		t.Fatal("private SelectedImport can accidentally serialize source bodies or paths")
	}
	t.Log("delivery: actual 0755 source root/parents, 0644 files and worktree Git marker admitted; original names/modes/bytes unchanged and private return excluded from JSON")
}

func TestSelectedImportHashAndLengthControls(t *testing.T) {
	for _, test := range []struct {
		name, category string
		mutate         func(*testing.T, *selectedSourceFixture)
	}{
		{"equal_length_changed_hash", "hash", func(t *testing.T, f *selectedSourceFixture) {
			raw := append([]byte{}, f.data["exports/chat.md"]...)
			raw[0] = 'X'
			archiveFSWrite(t, filepath.Join(f.root, "exports/chat.md"), raw, 0o644)
		}},
		{"short_source", "bytes", func(t *testing.T, f *selectedSourceFixture) {
			archiveFSWrite(t, filepath.Join(f.root, "exports/chat.md"), f.data["exports/chat.md"][:1], 0o644)
		}},
		{"long_source", "bytes", func(t *testing.T, f *selectedSourceFixture) {
			archiveFSWrite(t, filepath.Join(f.root, "exports/chat.md"), append(f.data["exports/chat.md"], 'x'), 0o644)
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := selectedSourceFixtureAt(t)
			test.mutate(t, &fixture)
			before := archiveFSTree(t, fixture.root)
			got, err := ReadSelectedImport(fixture.root, "portable.json")
			expectSelectedSourceError(t, err, test.category)
			if !reflect.DeepEqual(got, SelectedImport{}) || !reflect.DeepEqual(before, archiveFSTree(t, fixture.root)) {
				t.Fatal("source refusal returned private partial data or changed original state")
			}
		})
	}
	t.Log("delivery: actual equal-length changed bytes and shorter/longer exports discriminated hash versus exact-length refusal")
}

func TestSelectedImportSymlinksAndPathsRefuse(t *testing.T) {
	for _, test := range []struct {
		name, category string
		prepare        func(*testing.T, selectedSourceFixture) (string, string)
	}{
		{"root_alias", "root", func(t *testing.T, f selectedSourceFixture) (string, string) {
			link := f.root + "-alias"
			if err := os.Symlink(f.root, link); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Remove(link) })
			return link, "portable.json"
		}},
		{"nested_alias", "type", func(t *testing.T, f selectedSourceFixture) (string, string) {
			if err := os.Rename(filepath.Join(f.root, "exports"), filepath.Join(f.root, "ordinary")); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("ordinary", filepath.Join(f.root, "exports")); err != nil {
				t.Fatal(err)
			}
			return f.root, "portable.json"
		}},
		{"leaf_alias", "type", func(t *testing.T, f selectedSourceFixture) (string, string) {
			original := filepath.Join(f.root, "exports", "chat.md")
			if err := os.Rename(original, original+".original"); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("chat.md.original", original); err != nil {
				t.Fatal(err)
			}
			return f.root, "portable.json"
		}},
		{"artifact_alias", "type", func(t *testing.T, f selectedSourceFixture) (string, string) {
			if err := os.Symlink("portable.json", filepath.Join(f.root, "alias.json")); err != nil {
				t.Fatal(err)
			}
			return f.root, "alias.json"
		}},
		{"leaf_directory", "type", func(t *testing.T, f selectedSourceFixture) (string, string) {
			filename := filepath.Join(f.root, "exports", "chat.md")
			if err := os.Rename(filename, filename+".original"); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(filename, 0o755); err != nil {
				t.Fatal(err)
			}
			return f.root, "portable.json"
		}},
		{"artifact_traversal", "path", func(_ *testing.T, f selectedSourceFixture) (string, string) { return f.root, "../portable.json" }},
		{"artifact_url", "path", func(_ *testing.T, f selectedSourceFixture) (string, string) {
			return f.root, "https://example.invalid/export.json"
		}},
		{"path_depth", "path", func(_ *testing.T, f selectedSourceFixture) (string, string) {
			return f.root, strings.Repeat("nested/", MaxDepth) + "portable.json"
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := selectedSourceFixtureAt(t)
			root, name := test.prepare(t, fixture)
			before := archiveFSTree(t, fixture.root)
			_, err := ReadSelectedImport(root, name)
			expectSelectedSourceError(t, err, test.category)
			if !reflect.DeepEqual(before, archiveFSTree(t, fixture.root)) {
				t.Fatal("path/type refusal changed selected original state")
			}
		})
	}
}

func TestSelectedImportFinalBatchRetargetControls(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*testing.T, selectedSourceFixture)
	}{
		{"earlier_file_replacement", func(t *testing.T, f selectedSourceFixture) {
			replacement := filepath.Join(f.root, "replacement.md")
			archiveFSWrite(t, replacement, f.data["exports/chat.md"], 0o644)
			if err := os.Rename(replacement, filepath.Join(f.root, "exports/chat.md")); err != nil {
				t.Fatal(err)
			}
		}},
		{"earlier_file_mtime", func(t *testing.T, f selectedSourceFixture) {
			filename := filepath.Join(f.root, "exports/chat.md")
			info, err := os.Stat(filename)
			if err != nil {
				t.Fatal(err)
			}
			changed := info.ModTime().Add(time.Second)
			if err := os.Chtimes(filename, changed, changed); err != nil {
				t.Fatal(err)
			}
		}},
		{"artifact_after_read", func(t *testing.T, f selectedSourceFixture) {
			archiveFSWrite(t, filepath.Join(f.root, "portable.json"), append(encoded(t, f.artifact), ' '), 0o644)
		}},
		{"earlier_parent_replacement", func(t *testing.T, f selectedSourceFixture) {
			if err := os.Rename(filepath.Join(f.root, "exports"), filepath.Join(f.root, "old-exports")); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(filepath.Join(f.root, "exports"), 0o755); err != nil {
				t.Fatal(err)
			}
			archiveFSWrite(t, filepath.Join(f.root, "exports/chat.md"), f.data["exports/chat.md"], 0o644)
		}},
		{"root_replacement", func(t *testing.T, f selectedSourceFixture) {
			moved := f.root + "-moved"
			if err := os.Rename(f.root, moved); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(moved) })
			if err := os.Mkdir(f.root, 0o755); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := selectedSourceFixtureAt(t)
			delivered := false
			got, err := readSelectedImport(fixture.root, "portable.json", func(name string) {
				if name == "rules/project.mdc" {
					delivered = true
					test.mutate(t, fixture)
				}
			})
			expectSelectedSourceError(t, err, "changed")
			if !delivered || !reflect.DeepEqual(got, SelectedImport{}) {
				t.Fatal("batch retarget condition was not delivered or partial private data escaped")
			}
			t.Log("delivery: after last actual source read, fixture retargeted prior file/parent/root; final known-path recheck refused")
		})
	}
}

func TestSelectedImportStablePhysicalBinding(t *testing.T) {
	fixture := selectedSourceFixtureAt(t)
	first, err := ReadSelectedImport(fixture.root, "portable.json")
	if err != nil {
		t.Fatal(err)
	}
	archiveFSWrite(t, filepath.Join(fixture.root, "unselected.txt"), []byte("unrelated original"), 0o644)
	second, err := ReadSelectedImport(fixture.root, "portable.json")
	if err != nil || first.BindingDigest != second.BindingDigest {
		t.Fatalf("unselected directory activity changed physical binding: %v", err)
	}
	archiveFSWrite(t, filepath.Join(fixture.root, "portable.json"), append(encoded(t, fixture.artifact), ' '), 0o644)
	third, err := ReadSelectedImport(fixture.root, "portable.json")
	if err != nil || !reflect.DeepEqual(first.Artifact, third.Artifact) || first.BindingDigest == third.BindingDigest {
		t.Fatalf("raw artifact whitespace was not independently bound: %v", err)
	}
	artifact := fixture.artifact
	alias := artifact.Conversations[0]
	alias.ID = "chat-alias"
	fixture.artifact.Conversations = append(artifact.Conversations, alias)
	fixture.writeArtifact(t)
	deduplicated, err := ReadSelectedImport(fixture.root, "portable.json")
	if err != nil || len(deduplicated.Sources) != 2 {
		t.Fatalf("physical source aliases were read/counted as duplicates: %v", err)
	}
	t.Log("delivery: unchanged selected metadata/bytes yielded stable binding despite unrelated child; raw artifact whitespace changed digest; repeated SourceRef selected one physical read")
}

func TestSelectedImportExactSourceAggregateAndArtifactBounds(t *testing.T) {
	fixture := selectedSourceFixtureAt(t)
	fixture.artifact.Rules = []Rule{}
	fixture.artifact.Conversations = nil
	original := healthyArtifact().Conversations[0]
	payload := bytes.Repeat([]byte("x"), MaxChatBytes)
	for index := 0; index < 4; index++ {
		conversation := original
		conversation.ID = "chat-" + strconv.Itoa(index)
		conversation.Source = SourceRef{Path: "export-" + strconv.Itoa(index) + ".md", SHA256: previewHash(payload), Bytes: MaxChatBytes, OriginalID: "original-" + strconv.Itoa(index)}
		fixture.artifact.Conversations = append(fixture.artifact.Conversations, conversation)
		archiveFSWrite(t, filepath.Join(fixture.root, conversation.Source.Path), payload, 0o644)
	}
	fixture.writeArtifact(t)
	exact, err := ReadSelectedImport(fixture.root, "portable.json")
	if err != nil || len(exact.Sources) != 4 {
		t.Fatalf("exact unique aggregate 8MiB sources failed: %v", err)
	}
	var total int
	for _, source := range exact.Sources {
		total += len(source.Data)
	}
	if total != MaxTotalBytes {
		t.Fatal("aggregate-bound treatment was not actually delivered")
	}
	oneOver := fixture.artifact.Conversations[0]
	oneOver.ID, oneOver.Source = "one-over", SourceRef{Path: "one-over.md", SHA256: previewHash([]byte("x")), Bytes: 1, OriginalID: "original-over"}
	fixture.artifact.Conversations = append(fixture.artifact.Conversations, oneOver)
	fixture.writeArtifact(t)
	_, err = ReadSelectedImport(fixture.root, "portable.json")
	expectSelectedSourceError(t, err, "artifact")
	fixture.artifact.Conversations = fixture.artifact.Conversations[:4]
	raw := encoded(t, fixture.artifact)
	exactArtifact := append(append([]byte{}, raw...), bytes.Repeat([]byte(" "), MaxTotalBytes-len(raw))...)
	archiveFSWrite(t, filepath.Join(fixture.root, "portable.json"), exactArtifact, 0o644)
	if _, err := ReadSelectedImport(fixture.root, "portable.json"); err != nil {
		t.Fatalf("exact 8MiB artifact read failed: %v", err)
	}
	archiveFSWrite(t, filepath.Join(fixture.root, "portable.json"), append(exactArtifact, ' '), 0o644)
	_, err = ReadSelectedImport(fixture.root, "portable.json")
	expectSelectedSourceError(t, err, "bytes")
	t.Log("delivery: four actual 2MiB sources totalled exactly 8MiB; one-over declared aggregate refused before source reads; separate exact/one-over raw artifact caps discriminated")
}

func TestPortablePreviewRequestFileReadsAreBoundedNoFollow(t *testing.T) {
	fixture := selectedSourceFixtureAt(t)
	t.Chdir(fixture.root)
	raw := portableRequestJSON(t, portableRequestFixture())
	exact := append(append([]byte{}, raw...), bytes.Repeat([]byte(" "), PortablePreviewRequestLimit-len(raw))...)
	archiveFSWrite(t, filepath.Join(fixture.root, "request.json"), exact, 0o644)
	before := archiveFSTree(t, fixture.root)
	actual, err := ReadPortablePreviewRequestFile("request.json")
	if err != nil || !bytes.Equal(actual, exact) {
		t.Fatalf("relative exact-bound request file failed: %v", err)
	}
	if !reflect.DeepEqual(before, archiveFSTree(t, fixture.root)) {
		t.Fatal("request read changed files or modes")
	}
	archiveFSWrite(t, filepath.Join(fixture.root, "request.json"), append(exact, ' '), 0o644)
	_, err = ReadPortablePreviewRequestFile("request.json")
	expectSelectedSourceError(t, err, "bytes")
	if err := os.Symlink("request.json", filepath.Join(fixture.root, "alias.json")); err != nil {
		t.Fatal(err)
	}
	_, err = ReadPortablePreviewRequestFile("alias.json")
	expectSelectedSourceError(t, err, "type")
	t.Log("delivery: relative ordinary 0644 request file exact 512KiB read unchanged; oversized and leaf-symlink request files refused")
}

func TestSelectedImportDiagnosticsAreContentFree(t *testing.T) {
	fixture := selectedSourceFixtureAt(t)
	fixture.artifact.Conversations[0].Source.Path = "synthetic-filename-canary.md"
	fixture.writeArtifact(t)
	_, err := ReadSelectedImport(fixture.root, "portable.json")
	expectSelectedSourceError(t, err, "read")
	for _, value := range []string{fixture.root, "synthetic-filename-canary", "Synthetic chat", "selected-owner"} {
		if strings.Contains(err.Error(), value) {
			t.Fatal("selected reader diagnostic echoed private input")
		}
	}
}
