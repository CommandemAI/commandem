//go:build darwin || linux

package platformimport

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func selectedFilesFixture(t *testing.T) (string, []SelectedFile, map[string][]byte) {
	t.Helper()
	root := archiveFSRoot(t)
	if err := os.Chmod(root, 0o755); err != nil {
		t.Fatal(err)
	}
	files := []SelectedFile{{Path: "exports/chat.md", MaxBytes: MaxChatBytes}, {Path: ".cursor/rules/project.mdc", MaxBytes: MaxRuleBytes}}
	data := map[string][]byte{
		files[0].Path: []byte("Synthetic opaque Markdown.\r\nhttps://example.invalid/no-fetch\r\n"),
		files[1].Path: []byte("---\r\nalwaysApply: true\r\n---\r\nSynthetic inert rule.\r\n"),
	}
	for _, file := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, file.Path)), 0o755); err != nil {
			t.Fatal(err)
		}
		archiveFSWrite(t, filepath.Join(root, file.Path), data[file.Path], 0o644)
	}
	return root, files, data
}

func TestSelectedFilesActualPreservationAndBinding(t *testing.T) {
	root, files, originals := selectedFilesFixture(t)
	archiveFSWrite(t, filepath.Join(root, "unselected-poison.json"), []byte("synthetic unselected invalid binary\x00"), 0o644)
	before := archiveFSTree(t, root)
	first, err := ReadSelectedFiles(root, files)
	if err != nil || len(first.Sources) != len(files) || !hash.MatchString(first.BindingDigest) {
		t.Fatalf("actual selected two-kind files failed: %v", err)
	}
	for index, source := range first.Sources {
		if source.Path != files[index].Path || !bytes.Equal(source.Data, originals[source.Path]) {
			t.Fatal("explicit input order or exact original CRLF bytes changed")
		}
	}
	if !reflect.DeepEqual(before, archiveFSTree(t, root)) {
		t.Fatal("read-only batch changed original/unselected names, modes or bytes")
	}
	raw, err := json.Marshal(first)
	if err != nil || string(raw) != "{}" {
		t.Fatal("private SelectedFiles can accidentally serialize names/bodies/binding")
	}
	second, err := ReadSelectedFiles(root, files)
	if err != nil || first.BindingDigest != second.BindingDigest {
		t.Fatalf("unchanged physical selected batch is not stable: %v", err)
	}
	archiveFSWrite(t, filepath.Join(root, "unrelated.md"), []byte("unselected activity"), 0o644)
	third, err := ReadSelectedFiles(root, files)
	if err != nil || third.BindingDigest != first.BindingDigest {
		t.Fatalf("unselected activity changed selected binding: %v", err)
	}
	replacement := filepath.Join(root, "replacement.md")
	archiveFSWrite(t, replacement, originals[files[0].Path], 0o644)
	if err := os.Rename(replacement, filepath.Join(root, files[0].Path)); err != nil {
		t.Fatal(err)
	}
	fourth, err := ReadSelectedFiles(root, files)
	if err != nil || fourth.BindingDigest == first.BindingDigest || !bytes.Equal(fourth.Sources[0].Data, first.Sources[0].Data) {
		t.Fatalf("equal-byte inode replacement was not independently bound: %v", err)
	}
	t.Log("delivery: real public-mode selected originals preserved byte-exact/order; unselected poison ignored; binding stable under unselected activity and changed by equal-byte replacement")
}

func TestSelectedFilesAdmissionPrecedesRootIO(t *testing.T) {
	for _, test := range []struct {
		name, category string
		files          []SelectedFile
	}{
		{"empty", "count", nil},
		{"traversal", "path", []SelectedFile{{Path: "../outside.md", MaxBytes: MaxChatBytes}}},
		{"absolute", "path", []SelectedFile{{Path: "/outside.md", MaxBytes: MaxChatBytes}}},
		{"glob", "path", []SelectedFile{{Path: "exports/*.md", MaxBytes: MaxChatBytes}}},
		{"control", "path", []SelectedFile{{Path: "chat\t.md", MaxBytes: MaxChatBytes}}},
		{"long", "path", []SelectedFile{{Path: strings.Repeat("x", 1025), MaxBytes: MaxChatBytes}}},
		{"deep", "path", []SelectedFile{{Path: strings.Repeat("n/", MaxDepth) + "chat.md", MaxBytes: MaxChatBytes}}},
		{"duplicate", "duplicate", []SelectedFile{{Path: "chat.md", MaxBytes: MaxChatBytes}, {Path: "chat.md", MaxBytes: MaxRuleBytes}}},
		{"zero_limit", "bytes", []SelectedFile{{Path: "chat.md", MaxBytes: 0}}},
		{"negative_limit", "bytes", []SelectedFile{{Path: "chat.md", MaxBytes: -1}}},
		{"oversized_limit", "bytes", []SelectedFile{{Path: "chat.md", MaxBytes: MaxChatBytes + 1}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := ReadSelectedFiles("/nonexistent-synthetic-selected-root", test.files)
			expectSelectedSourceError(t, err, test.category)
			if !reflect.DeepEqual(got, SelectedFiles{}) {
				t.Fatal("preflight refusal returned private partial data")
			}
		})
	}
	files := make([]SelectedFile, MaxEntries+1)
	for index := range files {
		files[index] = SelectedFile{Path: "chat-" + strconv.Itoa(index) + ".md", MaxBytes: MaxChatBytes}
	}
	_, err := ReadSelectedFiles("/nonexistent-synthetic-selected-root", files)
	expectSelectedSourceError(t, err, "count")
	t.Log("delivery: invalid count/path/duplicate/byte declarations refused before nonexistent root admission could produce source_root")
}

func TestSelectedFilesNoFollowAndOrdinaryFileControls(t *testing.T) {
	for _, mutation := range []string{"root_symlink", "parent_symlink", "leaf_symlink", "directory", "fifo", "missing", "oversized"} {
		t.Run(mutation, func(t *testing.T) {
			root, files, _ := selectedFilesFixture(t)
			category := "type"
			filename := filepath.Join(root, files[0].Path)
			switch mutation {
			case "root_symlink":
				link := filepath.Join(archiveFSRoot(t), "root-alias")
				if err := os.Symlink(root, link); err != nil {
					t.Fatal(err)
				}
				root, category = link, "root"
			case "parent_symlink":
				parent := filepath.Dir(filename)
				if err := os.Rename(parent, parent+"-original"); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink("exports-original", parent); err != nil {
					t.Fatal(err)
				}
			case "leaf_symlink":
				if err := os.Rename(filename, filename+".original"); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink("chat.md.original", filename); err != nil {
					t.Fatal(err)
				}
			case "directory":
				if err := os.Rename(filename, filename+".original"); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(filename, 0o755); err != nil {
					t.Fatal(err)
				}
			case "fifo":
				if err := os.Rename(filename, filename+".original"); err != nil {
					t.Fatal(err)
				}
				if err := unix.Mkfifo(filename, 0o600); err != nil {
					t.Fatal(err)
				}
			case "missing":
				files[0].Path, category = "private-filename-canary.md", "read"
			case "oversized":
				archiveFSWrite(t, filename, bytes.Repeat([]byte{'x'}, MaxChatBytes+1), 0o644)
				category = "bytes"
			}
			got, err := ReadSelectedFiles(root, files)
			expectSelectedSourceError(t, err, category)
			if !reflect.DeepEqual(got, SelectedFiles{}) || strings.Contains(err.Error(), root) || strings.Contains(err.Error(), "canary") {
				t.Fatal("no-follow/file refusal exposed selected content or names")
			}
		})
	}
	t.Log("delivery: actual root/parent/leaf aliases, directory, FIFO, missing file and oversized ordinary source reached the existing no-follow reader and refused categorically")
}

func TestSelectedFilesBatchRetargetControls(t *testing.T) {
	for _, boundary := range []string{"after_first", "after_last"} {
		t.Run(boundary, func(t *testing.T) {
			root, files, originals := selectedFilesFixture(t)
			target := filepath.Join(root, files[0].Path)
			original, err := os.Stat(target)
			if err != nil {
				t.Fatal(err)
			}
			trigger := files[0].Path
			if boundary == "after_last" {
				trigger = files[len(files)-1].Path
			}
			delivered := 0
			got, err := readSelectedFiles(root, files, func(name string) {
				if name != trigger {
					return
				}
				delivered++
				replacement := filepath.Join(root, "replacement.md")
				archiveFSWrite(t, replacement, originals[files[0].Path], 0o644)
				if err := os.Chtimes(replacement, original.ModTime(), original.ModTime()); err != nil {
					t.Fatal(err)
				}
				if err := os.Rename(replacement, target); err != nil {
					t.Fatal(err)
				}
				current, err := os.Stat(target)
				data, readErr := os.ReadFile(target)
				if err != nil || readErr != nil || os.SameFile(original, current) || current.Size() != original.Size() || !current.ModTime().Equal(original.ModTime()) || !bytes.Equal(data, originals[files[0].Path]) {
					t.Fatal("equal-byte/size/mtime different-inode retarget was not actually delivered")
				}
				t.Logf("delivery: boundary=%s private_after_read_hook=%d bytes_equal=true size_equal=true mtime_equal=true same_file=false", boundary, delivered)
			})
			expectSelectedSourceError(t, err, "changed")
			if delivered != 1 || !reflect.DeepEqual(got, SelectedFiles{}) {
				t.Fatal("retarget callback was absent/repeated or private partial content escaped")
			}
			t.Logf("delivery: %s actual reader boundary replaced first file with equal bytes/size/mtime and different inode; shared batch refused", boundary)
		})
	}
}

func TestSelectedFilesInclusiveFileAndAggregateBounds(t *testing.T) {
	root := archiveFSRoot(t)
	payload := bytes.Repeat([]byte{'x'}, MaxChatBytes)
	files := make([]SelectedFile, 4)
	for index := range files {
		files[index] = SelectedFile{Path: "chat-" + strconv.Itoa(index) + ".md", MaxBytes: MaxChatBytes}
		archiveFSWrite(t, filepath.Join(root, files[index].Path), payload, 0o644)
	}
	got, err := ReadSelectedFiles(root, files)
	if err != nil || len(got.Sources) != 4 {
		t.Fatalf("four actual exact-bound files refused: %v", err)
	}
	total := 0
	for _, source := range got.Sources {
		total += len(source.Data)
	}
	if total != MaxTotalBytes {
		t.Fatal("actual exact 8MiB aggregate was not delivered")
	}
	archiveFSWrite(t, filepath.Join(root, "one-over.md"), []byte{'x'}, 0o644)
	files = append(files, SelectedFile{Path: "one-over.md", MaxBytes: MaxChatBytes})
	partial, err := ReadSelectedFiles(root, files)
	expectSelectedSourceError(t, err, "bytes")
	if !reflect.DeepEqual(partial, SelectedFiles{}) {
		t.Fatal("aggregate overflow returned partial private sources")
	}
	archiveFSWrite(t, filepath.Join(root, "rule.mdc"), bytes.Repeat([]byte{'x'}, MaxRuleBytes), 0o644)
	if _, err := ReadSelectedFiles(root, []SelectedFile{{Path: "rule.mdc", MaxBytes: MaxRuleBytes}}); err != nil {
		t.Fatalf("actual exact 64KiB selected rule cap refused: %v", err)
	}
	archiveFSWrite(t, filepath.Join(root, "rule.mdc"), bytes.Repeat([]byte{'x'}, MaxRuleBytes+1), 0o644)
	_, err = ReadSelectedFiles(root, []SelectedFile{{Path: "rule.mdc", MaxBytes: MaxRuleBytes}})
	expectSelectedSourceError(t, err, "bytes")
	t.Log("delivery: actual inclusive 2MiB chat/64KiB rule and 8MiB batch admitted; actual one-over rule/batch refused without partial output")
}
