//go:build darwin || linux

package platformimport

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

type selectedStamp struct {
	Device, Inode  uint64
	Mode           uint32
	Size, Modified int64
}

func selectedInfo(info os.FileInfo, directory bool) (selectedStamp, bool) {
	if info == nil || info.Mode()&os.ModeSymlink != 0 || directory != info.IsDir() || !directory && !info.Mode().IsRegular() {
		return selectedStamp{}, false
	}
	identity, ok := archiveStatIdentity(info)
	stamp := selectedStamp{Device: identity.Device, Inode: identity.Inode, Mode: uint32(info.Mode())}
	if !directory {
		stamp.Size, stamp.Modified = info.Size(), info.ModTime().UnixNano()
	}
	return stamp, ok
}

type selectedSourceReader struct {
	root                          *os.Root
	path                          string
	ancestors, directories, files map[string]selectedStamp
	hashes                        map[string]string
}

func selectedAncestors(root string) (map[string]selectedStamp, error) {
	if !selectedRootLexical(root) {
		return nil, selectedSourceError("root")
	}
	result := make(map[string]selectedStamp)
	current := string(os.PathSeparator)
	parts := strings.Split(strings.TrimPrefix(root, current), string(os.PathSeparator))
	if root == current {
		parts = nil
	}
	for index := -1; index < len(parts); index++ {
		if index >= 0 {
			current = filepath.Join(current, parts[index])
		}
		info, err := os.Lstat(current)
		stamp, ok := selectedInfo(info, true)
		if err != nil || !ok {
			return nil, selectedSourceError("root")
		}
		result[current] = stamp
	}
	return result, nil
}

func openSelectedSourceReader(root string) (*selectedSourceReader, error) {
	ancestors, err := selectedAncestors(root)
	if err != nil {
		return nil, err
	}
	opened, err := os.OpenRoot(root)
	if err != nil {
		return nil, selectedSourceError("root")
	}
	reader := &selectedSourceReader{root: opened, path: root, ancestors: ancestors,
		directories: make(map[string]selectedStamp), files: make(map[string]selectedStamp), hashes: make(map[string]string)}
	if err := reader.checkRoot(); err != nil {
		reader.close()
		return nil, err
	}
	return reader, nil
}

func (reader *selectedSourceReader) close() { _ = reader.root.Close() }

func (reader *selectedSourceReader) checkRoot() error {
	current, err := selectedAncestors(reader.path)
	if err != nil || len(current) != len(reader.ancestors) {
		return selectedSourceError("changed")
	}
	for name, expected := range reader.ancestors {
		if current[name] != expected {
			return selectedSourceError("changed")
		}
	}
	info, err := reader.root.Stat(".")
	stamp, ok := selectedInfo(info, true)
	if err != nil || !ok || stamp != reader.ancestors[reader.path] {
		return selectedSourceError("changed")
	}
	return nil
}

func selectedNames(values map[string]selectedStamp) []string {
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (reader *selectedSourceReader) recheck() error {
	if err := reader.checkRoot(); err != nil {
		return err
	}
	for _, pair := range []struct {
		values    map[string]selectedStamp
		directory bool
	}{{reader.directories, true}, {reader.files, false}} {
		for _, name := range selectedNames(pair.values) {
			info, err := reader.root.Lstat(name)
			stamp, ok := selectedInfo(info, pair.directory)
			if err != nil || !ok || stamp != pair.values[name] {
				return selectedSourceError("changed")
			}
		}
	}
	return nil
}

func (reader *selectedSourceReader) read(name string, limit int) ([]byte, error) {
	if !relative(name, false) || len(strings.Split(name, "/")) > MaxDepth {
		return nil, selectedSourceError("path")
	}
	if limit <= 0 || limit > MaxTotalBytes {
		return nil, selectedSourceError("bytes")
	}
	if err := reader.checkRoot(); err != nil {
		return nil, err
	}
	parts := strings.Split(name, "/")
	parent := reader.root
	openedParents := make([]*os.Root, 0, len(parts)-1)
	defer func() {
		for _, root := range openedParents {
			_ = root.Close()
		}
	}()
	for index, part := range parts[:len(parts)-1] {
		info, err := parent.Lstat(part)
		stamp, ok := selectedInfo(info, true)
		if err != nil || !ok {
			return nil, selectedSourceError("type")
		}
		child, err := parent.OpenRoot(part)
		if err != nil {
			return nil, selectedSourceError("read")
		}
		openedParents = append(openedParents, child)
		info, err = child.Stat(".")
		openedStamp, ok := selectedInfo(info, true)
		if err != nil || !ok || openedStamp != stamp {
			return nil, selectedSourceError("changed")
		}
		key := strings.Join(parts[:index+1], "/")
		if previous, seen := reader.directories[key]; seen && previous != stamp {
			return nil, selectedSourceError("changed")
		}
		reader.directories[key], parent = stamp, child
	}
	leaf := parts[len(parts)-1]
	info, err := parent.Lstat(leaf)
	before, ok := selectedInfo(info, false)
	if err != nil {
		return nil, selectedSourceError("read")
	}
	if !ok {
		return nil, selectedSourceError("type")
	}
	if before.Size < 0 || before.Size > int64(limit) {
		return nil, selectedSourceError("bytes")
	}
	parentFile, err := parent.Open(".")
	if err != nil {
		return nil, selectedSourceError("read")
	}
	defer parentFile.Close()
	fd, err := unix.Openat(int(parentFile.Fd()), leaf, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, selectedSourceError("read")
	}
	file := os.NewFile(uintptr(fd), name)
	defer file.Close()
	info, err = file.Stat()
	stamp, ok := selectedInfo(info, false)
	if err != nil || !ok || stamp != before {
		return nil, selectedSourceError("changed")
	}
	data, err := io.ReadAll(io.LimitReader(file, int64(limit)+1))
	if err != nil {
		return nil, selectedSourceError("read")
	}
	if len(data) > limit {
		return nil, selectedSourceError("bytes")
	}
	for _, stat := range []func() (os.FileInfo, error){file.Stat, func() (os.FileInfo, error) { return parent.Lstat(leaf) }} {
		info, err = stat()
		stamp, ok := selectedInfo(info, false)
		if err != nil || !ok || stamp != before || before.Size != int64(len(data)) {
			return nil, selectedSourceError("changed")
		}
	}
	if previous, seen := reader.files[name]; seen && previous != before {
		return nil, selectedSourceError("changed")
	}
	reader.files[name], reader.hashes[name] = before, previewHash(data)
	if err := reader.recheck(); err != nil {
		return nil, err
	}
	return data, nil
}

func (reader *selectedSourceReader) digest() string {
	type binding struct {
		Name   string
		Stamp  selectedStamp
		SHA256 string
	}
	var ancestors, directories, files []binding
	for _, group := range []struct {
		values map[string]selectedStamp
		output *[]binding
		files  bool
	}{
		{reader.ancestors, &ancestors, false}, {reader.directories, &directories, false}, {reader.files, &files, true},
	} {
		for _, name := range selectedNames(group.values) {
			entry := binding{Name: name, Stamp: group.values[name]}
			if group.files {
				entry.SHA256 = reader.hashes[name]
			}
			*group.output = append(*group.output, entry)
		}
	}
	encoded, _ := json.Marshal(struct {
		Root                          string
		Ancestors, Directories, Files []binding
	}{reader.path, ancestors, directories, files})
	return previewHash(encoded)
}

func ReadPortablePreviewRequestFile(name string) ([]byte, error) {
	absolute, err := filepath.Abs(name)
	if err != nil || name == "" {
		return nil, portableRequestError("path")
	}
	reader, err := openSelectedSourceReader(filepath.Dir(absolute))
	if err != nil {
		return nil, err
	}
	defer reader.close()
	return reader.read(filepath.Base(absolute), PortablePreviewRequestLimit)
}
