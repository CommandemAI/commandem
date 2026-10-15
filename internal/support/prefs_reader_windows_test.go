package support

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"golang.org/x/sys/windows"
)

// A Windows reader can deny replacement even when writers hold the sentinel
// lock. Even delete sharing does not permit replacing an open destination via
// classic MoveFileEx. Keep both contrasts so a fixture fix cannot be mistaken
// for a production atomic-write fix.
func TestPreferencesRenameReaderSharing(t *testing.T) {
	for _, reader := range []string{"go-reader", "delete-sharing-reader", "no-reader"} {
		t.Run(reader, func(t *testing.T) {
			root := t.TempDir()
			for _, key := range []string{"HOME", "USERPROFILE", "LOCALAPPDATA", "APPDATA", "COMMANDEM_HOME", "POLARIS_HOME"} {
				t.Setenv(key, root)
			}
			if SettingsPath() != filepath.Join(root, "settings.toml") {
				t.Fatal("settings isolation failed")
			}
			if err := SavePreferences(Preferences{DefaultMode: "plan"}); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(SettingsPath())
			if err != nil {
				t.Fatal(err)
			}
			var closeReader func() error
			switch reader {
			case "go-reader":
				f, err := os.Open(SettingsPath())
				if err != nil {
					t.Fatal(err)
				}
				closeReader = f.Close
			case "delete-sharing-reader":
				name, err := windows.UTF16PtrFromString(SettingsPath())
				if err != nil {
					t.Fatal(err)
				}
				h, err := windows.CreateFile(name, windows.GENERIC_READ,
					windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
					nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
				if err != nil {
					t.Fatal(err)
				}
				closeReader = func() error { return windows.CloseHandle(h) }
			}
			if closeReader != nil {
				t.Cleanup(func() {
					if closeReader != nil {
						if err := closeReader(); err != nil {
							t.Error(err)
						}
					}
				})
			}
			want := Preferences{DefaultMode: "default"}
			err = SavePreferences(want)
			if reader != "no-reader" {
				var link *os.LinkError
				var errno syscall.Errno
				if !errors.As(err, &link) || link.Op != "rename" || !errors.As(err, &errno) ||
					(errno != syscall.ERROR_ACCESS_DENIED && errno != syscall.Errno(windows.ERROR_SHARING_VIOLATION)) {
					t.Fatalf("expected held-reader rename refusal, got %v", err)
				}
				t.Logf("owned %s: replacement refused with Windows errno=%d", reader, errno)
				after, readErr := os.ReadFile(SettingsPath())
				if readErr != nil || !bytes.Equal(before, after) {
					t.Fatalf("failed replacement changed destination: %v", readErr)
				}
				candidate, readErr := loadFreshLocked(SettingsPath() + ".tmp")
				if readErr != nil || candidate.DefaultMode != want.DefaultMode {
					t.Fatalf("failed replacement did not retain valid candidate: %v", readErr)
				}
				if err := closeReader(); err != nil {
					t.Fatal(err)
				}
				closeReader = nil
				// This is a matched diagnostic after closing our known blocker,
				// not a retry added to the production writer.
				err = SavePreferences(want)
			}
			if err != nil {
				t.Fatal(err)
			}
			got, err := LoadPreferences()
			if err != nil || got.DefaultMode != want.DefaultMode {
				t.Fatalf("save/readback: mode=%q error=%v", got.DefaultMode, err)
			}
			if _, err := os.Stat(SettingsPath() + ".tmp"); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("successful rename left candidate: %v", err)
			}
		})
	}
}
