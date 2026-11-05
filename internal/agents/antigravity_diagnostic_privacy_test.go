package agents

import (
	"strings"
	"testing"
)

func TestAntigravityUnattendedDiagnosticRedactsAndBounds(t *testing.T) {
	secret := "ghp_" + "1234567890abcdefghijklmnopqrstuvwxyz"
	var got []string
	old := unattendedNoticeSink
	unattendedNoticeSink = func(v string) { got = append(got, v) }
	t.Cleanup(func() { unattendedNoticeSink = old })
	surfaceUnattendedNotice("antigravity", "Antigravity diagnostic (blocked): token="+secret+"\n"+strings.Repeat("x", 10000))
	if len(got) != 1 {
		t.Fatalf("missing delivered diagnostic: %d", len(got))
	}
	if strings.Contains(got[0], secret) {
		t.Error("synthetic credential reached the run log")
	}
	if len([]rune(got[0])) > 2048 {
		t.Errorf("diagnostic not bounded: %d", len([]rune(got[0])))
	}
	if strings.Contains(got[0], "\n") {
		t.Error("provider diagnostic injected a log line")
	}
}
