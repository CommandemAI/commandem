//go:build linux

package actions

import (
	"reflect"
	"testing"
)

func TestTerminalArgv(t *testing.T) {
	cmd := "cd '/x' && exec claude"
	tests := []struct {
		bin  string
		want []string
	}{
		// gnome-terminal separates its flags from the command with `--`.
		{"gnome-terminal", []string{"--", "sh", "-c", cmd}},
		// Everything else takes `-e <cmd...>`.
		{"x-terminal-emulator", []string{"-e", "sh", "-c", cmd}},
		{"konsole", []string{"-e", "sh", "-c", cmd}},
		{"xterm", []string{"-e", "sh", "-c", cmd}},
		{"alacritty", []string{"-e", "sh", "-c", cmd}},
	}
	for _, tc := range tests {
		if got := terminalArgv(tc.bin, cmd); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("terminalArgv(%q) = %v, want %v", tc.bin, got, tc.want)
		}
	}
}

func TestOpenPathemUnsupported(t *testing.T) {
	// Pathem is macOS-only; on Linux OpenPathem must fail cleanly (exit 1),
	// never panic.
	if code := OpenPathem("/my/dir", "proj"); code != 1 {
		t.Errorf("OpenPathem (linux) = %d, want 1 (unsupported)", code)
	}
}

func TestOpenInTerminalTabNoEmulator(t *testing.T) {
	// With no terminal emulator resolvable, the launcher returns a helpful
	// error naming the command rather than spawning anything.
	orig := terminalLauncher
	defer func() { terminalLauncher = orig }()
	terminalLauncher = func(string) (string, []string, bool) { return "", nil, false }

	out, err := openInTerminalTab("tag", "cd '/x' && exec claude")
	if err == nil {
		t.Fatal("expected an error when no terminal emulator is found")
	}
	if out != nil {
		t.Errorf("expected nil output, got %q", out)
	}
}
