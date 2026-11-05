package agents

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAntigravityInteractiveDiagnosticRedactsBeforeClipping(t *testing.T) {
	dir := t.TempDir()
	secret := "ghp_" + "1234567890abcdefghijklmnopqrstuvwxyz"
	bin := filepath.Join(dir, "agy")
	diagnostic := "token=" + secret + "\n" + strings.Repeat("x", 1990) + " token=" + secret + "\n" + strings.Repeat("y", 10000)
	script := "#!/bin/sh\nprintf '%s\\n' '" + diagnostic + "' >&2\nprintf '%s\\n' '{\"event\":\"result\",\"result\":{\"status\":\"SUCCESS\",\"response\":\"fixture\"}}'\n"
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_ANTIGRAVITY_BIN", bin)
	var notice string
	_, err := runAgentTurn(context.Background(), &antigravityAgent{}, ChatOpts{Project: "fixture", WorkingDir: dir, Mode: "acceptEdits"}, "", "fixture", func(e ChatEvent) {
		if e.Event == "notice" && strings.HasPrefix(e.Text, "Antigravity diagnostic") {
			notice = e.Text
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if notice == "" {
		t.Fatal("diagnostic not delivered")
	}
	if strings.Contains(notice, "ghp_") || strings.Contains(notice, "1234567890abcdefgh") {
		t.Error("partial credential reached interactive notice")
	}
	if len([]rune(notice)) > 2048 || strings.Contains(notice, "\n") {
		t.Errorf("notice is not bounded to one line: %d", len([]rune(notice)))
	}
}
