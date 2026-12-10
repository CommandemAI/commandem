package workbench

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestKeepWorkSwiftTransportHint(t *testing.T) {
	const fatal = "fatal: transport 'file' not allowed"
	for _, tc := range []struct {
		name, output string
		hint         bool
	}{
		{"Swift checkout refusal", "- hook id: swift-test-menubar\n" + fatal, true},
		{"unrelated transport refusal", "- hook id: other-hook\n" + fatal, false},
		{"other Swift failure", "- hook id: swift-test-menubar\ncompile failed", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, dir, _ := slotWithLeftoverBase(t, false)
			st := taskState(t, dir)
			if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("unsaved fixture\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			head := run(t, dir, "rev-parse", "HEAD")
			hook := "#!/bin/sh\nprintf '%s\\n' \"" + tc.output + "\" >&2\nexit 1\n"
			if err := os.WriteFile(filepath.Join(repo, ".git", "hooks", "pre-commit"), []byte(hook), 0o700); err != nil {
				t.Fatal(err)
			}
			_, err := KeepWork(repo, st, time.Now())
			if err == nil || !strings.Contains(err.Error(), tc.output) {
				t.Fatalf("expected original hook error, got %v", err)
			}
			hint := strings.Contains(err.Error(), "swift package resolve") && strings.Contains(err.Error(), filepath.Join(dir, "menubar"))
			if hint != tc.hint {
				t.Errorf("hint present = %t, want %t, error = %v", hint, tc.hint, err)
			}
			if got := run(t, dir, "rev-parse", "HEAD"); got != head {
				t.Fatalf("failed keep-work moved HEAD: %s -> %s", head, got)
			}
		})
	}
}
