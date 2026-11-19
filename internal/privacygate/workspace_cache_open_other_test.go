//go:build !darwin && !linux

package privacygate

import (
	"os"
	"reflect"
	"testing"

	"github.com/CommandemAI/commandem/internal/privacy"
)

func TestWorkspaceCacheUnsupportedPlatformMiss(t *testing.T) {
	if _, supported := workspaceCacheOpenFlags(); supported {
		t.Fatal("unsupported platform must not use an insecure disk-cache open fallback")
	}
	workspaceContractIsolate(t)
	if err := os.MkdirAll(os.Getenv("COMMANDEM_HOME"), 0700); err != nil {
		t.Fatal("INVALID isolated support root:", err)
	}
	writeWorkspaceCache("unsupported-platform-fixture", privacy.ScanResult{SchemaVersion: 1, FilesScanned: 7})
	if _, err := os.Stat(workspaceCachePath()); err != nil {
		t.Fatal("INVALID unchanged writer did not create the fixture:", err)
	}
	if _, hit := readWorkspaceCache("unsupported-platform-fixture"); hit {
		t.Error("unsupported platform admitted disk-cache evidence")
	}
}

func TestWorkspaceCacheUnsupportedPlatformAuthoritativeFallback(t *testing.T) {
	root := workspaceContractFixture(t, workspaceContractMarker)
	policy := workspaceContractPolicy()
	key := workspaceCacheKey(root, policy)
	if _, exists := workspaceMemo.Load(key); exists {
		t.Fatal("INVALID fresh project has an existing memo entry")
	}
	// A matching key with an empty derived result must not hide the actual
	// current scanner result when qualified disk opening is unavailable.
	writeWorkspaceCache(key, privacy.ScanResult{SchemaVersion: 1, Counts: map[string]int{}, Findings: []privacy.Finding{}})
	fresh, err := privacy.ScanProject(root, policy, privacy.ScanOptions{})
	if err != nil || len(fresh.Findings) == 0 {
		t.Fatal("INVALID independent scanner did not receive the private marker")
	}
	got, err := WorkspaceScan(root, policy)
	if err != nil {
		t.Fatal("authoritative fallback failed:", err)
	}
	if !reflect.DeepEqual(got, fresh) {
		t.Error("unsupported disk cache changed the independent authoritative scan")
	}
}
