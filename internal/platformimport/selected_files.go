package platformimport

import (
	"strings"
	"unicode"
)

// SelectedFile declares one exact relative file and its inclusive byte cap.
// It neither admits a glob nor implies directory discovery.
type SelectedFile struct {
	Path     string
	MaxBytes int
}

// SelectedFiles contains private selected content in memory. JSON exclusion
// prevents a preview caller from accidentally serializing source paths/bodies.
type SelectedFiles struct {
	Sources       []SourceSnapshot `json:"-"`
	BindingDigest string           `json:"-"`
}

func selectedFilePath(name string) bool {
	if len(name) > 1024 || !relative(name, false) || len(strings.Split(name, "/")) > MaxDepth || checkText(name, "/sources", 1024) != nil {
		return false
	}
	for _, char := range name {
		if unicode.IsControl(char) {
			return false
		}
	}
	return true
}

// ReadSelectedFiles uses one existing no-follow reader for the whole explicit
// batch. It returns the input order and a physical binding, never writes or
// discovers files, and returns zero private content on any refusal.
func ReadSelectedFiles(root string, files []SelectedFile) (SelectedFiles, error) {
	return readSelectedFiles(root, files, nil)
}

// afterRead is a private fixture seam after each reader.read's own recheck.
// The final batch recheck therefore observes retargets after the last read too.
func readSelectedFiles(root string, files []SelectedFile, afterRead func(string)) (SelectedFiles, error) {
	if len(files) == 0 || len(files) > MaxEntries {
		return SelectedFiles{}, selectedSourceError("count")
	}
	seen := make(map[string]bool, len(files))
	for _, file := range files {
		if !selectedFilePath(file.Path) {
			return SelectedFiles{}, selectedSourceError("path")
		}
		if file.MaxBytes <= 0 || file.MaxBytes > MaxChatBytes {
			return SelectedFiles{}, selectedSourceError("bytes")
		}
		if seen[file.Path] {
			return SelectedFiles{}, selectedSourceError("duplicate")
		}
		seen[file.Path] = true
	}
	if !selectedRootLexical(root) || checkText(root, "/sources", 4096) != nil {
		return SelectedFiles{}, selectedSourceError("root")
	}
	reader, err := openSelectedSourceReader(root)
	if err != nil {
		return SelectedFiles{}, err
	}
	defer reader.close()
	result := SelectedFiles{Sources: make([]SourceSnapshot, 0, len(files))}
	remaining := MaxTotalBytes
	for _, file := range files {
		if remaining <= 0 {
			return SelectedFiles{}, selectedSourceError("bytes")
		}
		limit := file.MaxBytes
		if limit > remaining {
			limit = remaining
		}
		data, err := reader.read(file.Path, limit)
		if err != nil {
			return SelectedFiles{}, err
		}
		if afterRead != nil {
			afterRead(file.Path)
		}
		remaining -= len(data)
		result.Sources = append(result.Sources, SourceSnapshot{Path: file.Path, Data: data})
	}
	if err := reader.recheck(); err != nil {
		return SelectedFiles{}, err
	}
	result.BindingDigest = reader.digest()
	return result, nil
}
