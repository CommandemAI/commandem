//go:build darwin || linux

package announce

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

type namedSyntheticInfo struct {
	os.FileInfo
	attributes syscall.Stat_t
}

func (info namedSyntheticInfo) Sys() any { return &info.attributes }

func TestNamedPrivateMetadataRejectsForeignOwnerAndMultipleLinks(t *testing.T) {
	dir := namedFixture(t)
	path := filepath.Join(dir, "private")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	attributes := *info.Sys().(*syscall.Stat_t)
	if !namedDataFileSafe(info) {
		t.Fatal("private healthy opposite refused")
	}
	foreign := attributes
	foreign.Uid++
	if namedDataFileSafe(namedSyntheticInfo{info, foreign}) {
		t.Error("foreign owner admitted")
	}
	linked := attributes
	linked.Nlink = 2
	if namedDataFileSafe(namedSyntheticInfo{info, linked}) {
		t.Error("multiple links admitted")
	}
	directory, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !namedDirectorySafe(directory) {
		t.Fatal("private directory refused")
	}
	foreignDirectory := *directory.Sys().(*syscall.Stat_t)
	foreignDirectory.Uid++
	if namedDirectorySafe(namedSyntheticInfo{directory, foreignDirectory}) {
		t.Error("foreign directory owner admitted")
	}
}

func TestNamedPrivateMailboxPayloadRefusesPublicAndMultipleLinks(t *testing.T) {
	dir := namedFixture(t)
	bindFixture(t, "planner")
	n := stageFixture(t, "private")
	path := filepath.Join(NamedDir(), n.ID+".json")
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ListNamed(); err == nil {
		t.Error("public payload admitted")
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(path, filepath.Join(dir, "linked")); err != nil {
		t.Fatal(err)
	}
	if _, err := ListNamed(); err == nil {
		t.Error("hard-linked payload admitted")
	}
}
