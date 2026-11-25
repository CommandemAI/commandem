package main

import (
	"reflect"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// capture records what a leafCobra-wrapped handler receives: the
// *cobra.Command (so a test can read any flag, from any position on the
// command line) and the positional args slice. Lets the tests below assert
// the leafCobra contract without spawning real verbs.
type capture struct {
	cmd *cobra.Command
	pos []string
}

func runVerb(t *testing.T, register func(*pflag.FlagSet), argv ...string) *capture {
	t.Helper()
	cap := &capture{}
	fn := func(cmd *cobra.Command, args []string) int {
		cap.cmd = cmd
		cap.pos = append([]string{}, args...)
		return 0
	}
	cmd := leafCobra("verb", "test verb", register, fn)
	cmd.SetArgs(argv)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	return cap
}

func TestLeafCobra_FlagBeforePositional(t *testing.T) {
	register := func(fs *pflag.FlagSet) {
		fs.String("for", "24h", "")
		fs.Bool("clear", false, "")
	}
	cap := runVerb(t, register, "--for=1h", "myproj")
	if got, _ := cap.cmd.Flags().GetString("for"); got != "1h" {
		t.Errorf("--for = %q, want 1h", got)
	}
	if !reflect.DeepEqual(cap.pos, []string{"myproj"}) {
		t.Errorf("positionals = %v, want [myproj]", cap.pos)
	}
}

// TestLeafCobra_FlagAfterPositional is the contract the whole migration
// exists to enforce: the stdlib `flag` quirk that broke
// `commandem snooze foo --for 1h` must be gone. cobra+pflag accept flags
// anywhere on the command line.
func TestLeafCobra_FlagAfterPositional(t *testing.T) {
	register := func(fs *pflag.FlagSet) {
		fs.String("for", "24h", "")
		fs.Bool("clear", false, "")
	}
	cap := runVerb(t, register, "myproj", "--for=1h")
	if got, _ := cap.cmd.Flags().GetString("for"); got != "1h" {
		t.Errorf("--for = %q, want 1h (flag after positional)", got)
	}
	if !reflect.DeepEqual(cap.pos, []string{"myproj"}) {
		t.Errorf("positionals = %v, want [myproj]", cap.pos)
	}
}

// TestLeafCobra_BoolFlagNoValue verifies bool flags work with `--clear`
// (no value) and don't consume the next positional as their value.
func TestLeafCobra_BoolFlagNoValue(t *testing.T) {
	register := func(fs *pflag.FlagSet) {
		fs.Bool("clear", false, "")
	}
	cap := runVerb(t, register, "myproj", "--clear")
	if got, _ := cap.cmd.Flags().GetBool("clear"); !got {
		t.Error("--clear = false, want true")
	}
	if !reflect.DeepEqual(cap.pos, []string{"myproj"}) {
		t.Errorf("positionals = %v, want [myproj]", cap.pos)
	}
}

func TestLeafCobra_DefaultWhenUnset(t *testing.T) {
	// A flag the user didn't set reads back its registered default.
	register := func(fs *pflag.FlagSet) {
		fs.String("for", "24h", "")
		fs.Bool("clear", false, "")
	}
	cap := runVerb(t, register, "myproj")
	if got, _ := cap.cmd.Flags().GetString("for"); got != "24h" {
		t.Errorf("--for = %q, want the 24h default", got)
	}
	if cap.cmd.Flags().Changed("for") {
		t.Error("Changed(for) = true, want false (user did not set it)")
	}
}

func TestLeafCobra_MultiPositional(t *testing.T) {
	// `commandem ask <project> <task...>` passes a multi-token task as
	// distinct positionals; their order must be preserved.
	register := func(fs *pflag.FlagSet) {
		fs.String("mode", "plan", "")
	}
	cap := runVerb(t, register, "--mode=acceptEdits", "climber", "fix", "the", "bug")
	if !reflect.DeepEqual(cap.pos, []string{"climber", "fix", "the", "bug"}) {
		t.Errorf("positionals = %v, want [climber fix the bug]", cap.pos)
	}
}

func TestLeafCobra_FlagInTheMiddle(t *testing.T) {
	// Interspersed: `commandem ask foo --mode plan bar`. pflag's default
	// interspersed parsing makes this work.
	register := func(fs *pflag.FlagSet) {
		fs.String("mode", "plan", "")
	}
	cap := runVerb(t, register, "foo", "--mode=acceptEdits", "bar")
	if got, _ := cap.cmd.Flags().GetString("mode"); got != "acceptEdits" {
		t.Errorf("--mode = %q, want acceptEdits", got)
	}
	if !reflect.DeepEqual(cap.pos, []string{"foo", "bar"}) {
		t.Errorf("positionals = %v, want [foo bar]", cap.pos)
	}
}

func TestLeafCobra_ExitCodePropagates(t *testing.T) {
	// A non-zero return from the handler must surface as the binary's
	// exit code (via *exitErr). This is what keeps `commandem check`
	// exiting 1 on a failing check.
	cmd := leafCobra("verb", "", func(*pflag.FlagSet) {}, func(*cobra.Command, []string) int { return 7 })
	cmd.SetArgs([]string{"foo"})
	err := cmd.Execute()
	ec, ok := err.(*exitErr)
	if !ok {
		t.Fatalf("expected *exitErr, got %T: %v", err, err)
	}
	if ec.code != 7 {
		t.Errorf("exit code = %d, want 7", ec.code)
	}
}

// TestLeafCobra_ValueWithEquals covers a flag value containing characters
// (here a hyphenated model id) that must round-trip intact.
func TestLeafCobra_ValueWithEquals(t *testing.T) {
	register := func(fs *pflag.FlagSet) {
		fs.String("model", "", "")
	}
	cap := runVerb(t, register, "climber", "--model=claude-opus-4-6")
	if got, _ := cap.cmd.Flags().GetString("model"); got != "claude-opus-4-6" {
		t.Errorf("--model = %q, want claude-opus-4-6", got)
	}
}
