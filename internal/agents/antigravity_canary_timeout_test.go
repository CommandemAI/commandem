package agents

import (
	"os"
	"os/exec"
	"slices"
	"testing"
)

// Command construction is enough to verify the native budget. No provider runs.
func TestAntigravityCanaryPrintTimeout(t *testing.T) {
	dir := t.TempDir()
	testBin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_ANTIGRAVITY_BIN", testBin)
	for _, tc := range []struct {
		name  string
		build func() *exec.Cmd
		want  []string
	}{
		{
			name: "sandbox",
			build: func() *exec.Cmd {
				return (&antigravityAgent{}).Command(t.Context(), dir, "", "prompt", "model", "acceptEdits", "")
			},
			want: []string{"--output-format", "stream-json", "--disable-slash-commands", "--sandbox", "--mode", "accept-edits", "--new-project", "--model", "model"},
		},
		{
			name: "watched",
			build: func() *exec.Cmd {
				return antigravityApprovalCommand(t.Context(), ChatOpts{WorkingDir: dir, Model: "model"}, "session", "prompt", "unused-socket")
			},
			want: []string{"--output-format", "stream-json", "--disable-slash-commands", "--dangerously-skip-permissions", "--conversation", "session", "--model", "model"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, enable := range []string{"", "1", "0"} {
				t.Setenv("COMMANDEM_ANTIGRAVITY_CANARY_TIMEOUT", enable)
				want := slices.Clone(tc.want)
				if enable == "1" {
					want = append(want, "--print-timeout", "180s")
				}
				want = append(want, "-p", "prompt")
				cmd := tc.build()
				if cmd.Err != nil {
					t.Fatal(cmd.Err)
				}
				if got := cmd.Args[1:]; !slices.Equal(got, want) {
					t.Errorf("canary setting %q: got argv %q, want %q", enable, got, want)
				}
			}
		})
	}
}
