package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const harnessSchedulingLine = "Commandem runs the configured verifier after you signal completion; do not run that verifier yourself."

func TestAutopilotHarnessVerifierScheduling(t *testing.T) {
	for _, tc := range []struct {
		agent  string
		verify bool
		want   int
	}{
		{"antigravity", true, 2}, {"antigravity", false, 0}, {"claude", true, 0},
	} {
		t.Run(tc.agent+map[bool]string{true: "-verify", false: "-no-verify"}[tc.verify], func(t *testing.T) {
			if tc.agent == "antigravity" {
				skipUnlessDarwin(t, "Antigravity workers require macOS seatbelt (sandbox-exec)")
			}
			dir := roleFixture(t, "")
			binDir := t.TempDir()
			t.Setenv("COMMANDEM_EGRESS_SANDBOX", "")
			t.Setenv("COMMANDEM_SANDBOX_WRITABLE", "")
			t.Setenv("COMMANDEM_AGENT_MEM_MB", "0")
			argsFile := filepath.Join(dir, "calls")
			seen := filepath.Join(dir, "seen")
			marker := filepath.Join(dir, "verified")
			script := "#!/bin/sh\nprintf '%s\\n' \"$@\" >> '" + argsFile + "'\nif test -f '" + seen + "'; then text=AUTOPILOT_DONE; else touch '" + seen + "'; text=working; fi\n"
			if tc.agent == "antigravity" {
				script += `printf '%s\n' '{"event":"init","conversation_id":"fixture"}' "{\"event\":\"result\",\"result\":{\"conversation_id\":\"fixture\",\"status\":\"SUCCESS\",\"response\":\"$text\"}}"` + "\n"
			} else {
				script += `printf '%s\n' "{\"type\":\"result\",\"subtype\":\"success\",\"result\":\"$text\",\"session_id\":\"fixture\",\"total_cost_usd\":0.01}"` + "\n"
			}
			bin := filepath.Join(binDir, "provider")
			if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("COMMANDEM_"+strings.ToUpper(tc.agent)+"_BIN", bin)
			args := []string{"autopilot", "role-fixture", "implement the task", "--agent", tc.agent, "--yes", "--force", "--seed=false", "--max-turns", "2"}
			if tc.verify {
				args = append(args, "--verify", "printf verified >> '"+marker+"'")
			}
			code, out, diag := roleVerb(t, args...)
			if code != 0 {
				t.Fatalf("exit=%d %s %s", code, out, diag)
			}
			raw, err := os.ReadFile(argsFile)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Count(string(raw), harnessSchedulingLine); got != tc.want {
				t.Errorf("scheduling instruction count=%d want=%d", got, tc.want)
			}
			if tc.agent == "antigravity" && (strings.Contains(string(raw), "dangerously-skip-permissions") || !strings.Contains(string(raw), "accept-edits")) {
				t.Error("permission mode changed")
			}
			if tc.verify {
				b, err := os.ReadFile(marker)
				if err != nil || string(b) != "verified" {
					t.Errorf("harness verifier execution: %q %v", b, err)
				}
			}
		})
	}
}
