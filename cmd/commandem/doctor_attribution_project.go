package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/CommandemAI/commandem/internal/support"
)

var errDoctorAttributionProject = errors.New("attribution_project_unavailable")

const (
	doctorAttributionRegistryEntries = 4096
	doctorAttributionRegistryFile    = 1 << 20
	doctorAttributionRegistryTotal   = 16 << 20
)

// doctorAttributionProjectRoot inspects the existing selected support root.
// The trusted root is support.InspectionPath (including an explicit override),
// not a caller-provided project path. No registry migration/cache is invoked.
func doctorAttributionProjectRoot(selector string) (string, error) {
	if selector == "" || strings.TrimSpace(selector) != selector || strings.ContainsAny(selector, "/\\\x00") || selector == "." || selector == ".." {
		return "", errDoctorAttributionProject
	}
	flags, supported := doctorAttributionProjectOpenFlags(true)
	if !supported {
		return "", errDoctorAttributionProject
	}
	base := support.InspectionPath()
	if base == "" || !filepath.IsAbs(base) {
		return "", errDoctorAttributionProject
	}
	baseInfo, err := os.Lstat(base)
	if err != nil || !baseInfo.IsDir() || baseInfo.Mode()&os.ModeSymlink != 0 {
		return "", errDoctorAttributionProject
	}
	anchor, err := os.OpenRoot(base)
	if err != nil {
		return "", errDoctorAttributionProject
	}
	defer anchor.Close()
	openedBase, err := anchor.Stat(".")
	if err != nil || !doctorAttributionProjectSame(baseInfo, openedBase) {
		return "", errDoctorAttributionProject
	}
	before, err := anchor.Lstat("projects")
	if err != nil || !before.IsDir() || before.Mode()&os.ModeSymlink != 0 {
		return "", errDoctorAttributionProject
	}
	dirFile, err := anchor.OpenFile("projects", flags, 0)
	if err != nil {
		return "", errDoctorAttributionProject
	}
	defer dirFile.Close()
	opened, err := dirFile.Stat()
	if err != nil || !doctorAttributionProjectSame(before, opened) {
		return "", errDoctorAttributionProject
	}
	// Pin a descriptor-relative root and compare it before reading children.
	projects, err := anchor.OpenRoot("projects")
	if err != nil {
		return "", errDoctorAttributionProject
	}
	defer projects.Close()
	pinned, err := projects.Stat(".")
	if err != nil || !doctorAttributionProjectSame(before, pinned) {
		return "", errDoctorAttributionProject
	}
	current, err := anchor.Lstat("projects")
	if err != nil || current.Mode()&os.ModeSymlink != 0 || !doctorAttributionProjectSame(before, current) {
		return "", errDoctorAttributionProject
	}
	entries, err := dirFile.ReadDir(doctorAttributionRegistryEntries + 1)
	if err != nil && !errors.Is(err, io.EOF) || len(entries) > doctorAttributionRegistryEntries {
		return "", errDoctorAttributionProject
	}
	initialNames := make([]string, 0, len(entries))
	var total int64
	matches := 0
	selectedRoot := ""
	for _, entry := range entries {
		initialNames = append(initialNames, entry.Name())
		if filepath.Ext(entry.Name()) != ".toml" {
			continue
		}
		raw, readErr := doctorAttributionProjectRead(projects, entry.Name(), doctorAttributionRegistryTotal-total)
		if readErr != nil {
			return "", errDoctorAttributionProject
		}
		total += int64(len(raw))
		if total > doctorAttributionRegistryTotal {
			return "", errDoctorAttributionProject
		}
		var document struct {
			Name       string `toml:"name"`
			WorkingDir string `toml:"working_dir"`
		}
		if _, decodeErr := toml.Decode(string(raw), &document); decodeErr != nil {
			return "", errDoctorAttributionProject
		}
		if document.Name == "" || strings.TrimSpace(document.Name) != document.Name || document.WorkingDir == "" ||
			strings.ContainsRune(document.WorkingDir, 0) || !filepath.IsAbs(document.WorkingDir) || filepath.Clean(document.WorkingDir) != document.WorkingDir {
			return "", errDoctorAttributionProject
		}
		if document.Name == selector {
			matches++
			selectedRoot = document.WorkingDir
		}
	}
	// Enumerate the pinned directory again to refuse incomplete/changing scans.
	second, err := projects.OpenFile(".", flags, 0)
	if err != nil {
		return "", errDoctorAttributionProject
	}
	defer second.Close()
	again, err := second.ReadDir(doctorAttributionRegistryEntries + 1)
	if err != nil && !errors.Is(err, io.EOF) || len(again) != len(entries) {
		return "", errDoctorAttributionProject
	}
	finalNames := make([]string, len(again))
	for i := range again {
		finalNames[i] = again[i].Name()
	}
	sort.Strings(initialNames)
	sort.Strings(finalNames)
	for i := range initialNames {
		if initialNames[i] != finalNames[i] {
			return "", errDoctorAttributionProject
		}
	}
	after, err := anchor.Lstat("projects")
	if err != nil || after.Mode()&os.ModeSymlink != 0 || !doctorAttributionProjectSame(before, after) {
		return "", errDoctorAttributionProject
	}
	baseAfter, err := os.Lstat(base)
	if err != nil || baseAfter.Mode()&os.ModeSymlink != 0 || !doctorAttributionProjectSame(baseInfo, baseAfter) || matches != 1 {
		return "", errDoctorAttributionProject
	}
	return selectedRoot, nil
}

func doctorAttributionProjectSame(a, b os.FileInfo) bool {
	return a != nil && b != nil && os.SameFile(a, b) && a.Mode() == b.Mode() && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

func doctorAttributionProjectRead(root *os.Root, name string, remaining int64) ([]byte, error) {
	before, err := root.Lstat(name)
	if err != nil || !before.Mode().IsRegular() || before.Mode()&os.ModeSymlink != 0 ||
		before.Size() > doctorAttributionRegistryFile || before.Size() > remaining || !doctorAttributionProjectSingleLink(before) {
		return nil, errDoctorAttributionProject
	}
	flags, ok := doctorAttributionProjectOpenFlags(false)
	if !ok {
		return nil, errDoctorAttributionProject
	}
	f, err := root.OpenFile(name, flags, 0)
	if err != nil {
		return nil, errDoctorAttributionProject
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !doctorAttributionProjectSame(before, opened) || !opened.Mode().IsRegular() ||
		!doctorAttributionProjectSingleLink(opened) {
		return nil, errDoctorAttributionProject
	}
	raw, err := io.ReadAll(io.LimitReader(f, doctorAttributionRegistryFile+1))
	if err != nil || len(raw) > doctorAttributionRegistryFile || int64(len(raw)) != before.Size() {
		return nil, errDoctorAttributionProject
	}
	afterFD, err := f.Stat()
	if err != nil || !doctorAttributionProjectSame(before, afterFD) || !doctorAttributionProjectSingleLink(afterFD) {
		return nil, errDoctorAttributionProject
	}
	after, err := root.Lstat(name)
	if err != nil || after.Mode()&os.ModeSymlink != 0 || !doctorAttributionProjectSame(before, after) || !doctorAttributionProjectSingleLink(after) {
		return nil, errDoctorAttributionProject
	}
	return raw, nil
}
