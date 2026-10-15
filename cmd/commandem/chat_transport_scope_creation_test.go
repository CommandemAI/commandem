package main

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// This control uses real owned filesystem transitions and the production scope
// resolver. Creating the already-selected provider state directory changes its
// existence, not the selected account-home namespace.
func TestChatTransportScopeRemainsStableWhenSelectedProfileHomeIsCreated(t *testing.T) {
	for _, treatment := range []string{"direct-parent", "symlink-parent"} {
		t.Run(treatment, func(t *testing.T) {
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			home := filepath.Join(root, "inherited-home")
			supportDir := filepath.Join(root, "support", "commandem")
			realParent := filepath.Join(root, "real-parent")
			for _, directory := range []string{home, supportDir, realParent} {
				if err := os.MkdirAll(directory, 0700); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("HOME", home)
			t.Setenv("COMMANDEM_HOME", supportDir)
			t.Setenv("COMMANDEM_SUPPORT_DIR", supportDir)

			selectedParent := realParent
			if treatment == "symlink-parent" {
				selectedParent = filepath.Join(root, "alias-parent")
				if err := os.Symlink(realParent, selectedParent); err != nil {
					t.Fatal(err)
				}
				resolved, err := filepath.EvalSymlinks(selectedParent)
				if err != nil || resolved != realParent {
					t.Fatalf("owned alias treatment not established: resolved=%q err=%v", resolved, err)
				}
			}
			profileHome := filepath.Join(selectedParent, "vendor-state")
			if _, err := os.Lstat(profileHome); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("selected provider home was not witnessed missing: %v", err)
			}
			identity := chatTransportIdentity{
				Provider: "claude", Account: "fixture-account", WorkingDir: root,
				ProfileHome: profileHome, RuntimeHome: "", Privacy: "standard",
			}
			before, err := resolveChatTransportScope(identity, "fixture-tab")
			if err != nil {
				t.Fatal(err)
			}

			if err := os.Mkdir(profileHome, 0700); err != nil {
				t.Fatal(err)
			}
			resolved, err := filepath.EvalSymlinks(profileHome)
			expectedPhysicalHome := filepath.Join(realParent, "vendor-state")
			if err != nil || resolved != expectedPhysicalHome {
				t.Fatalf("selected directory creation treatment not established: resolved=%q want=%q err=%v", resolved, expectedPhysicalHome, err)
			}
			after, err := resolveChatTransportScope(identity, "fixture-tab")
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(before, after) {
				t.Fatalf("unchanged selected account scope changed only after vendor-home creation: before=%+v after=%+v", before, after)
			}
		})
	}
}
