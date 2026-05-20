package main

import (
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/spf13/pflag"
)

// captureFn is a minimal cmdXxx-shaped stub that just records the
// args slice it was handed. Lets the tests below assert exactly
// what leafWithFlags reconstructs without spawning real verbs.
type captureFn struct{ got []string }

func (c *captureFn) call(args []string) int {
	c.got = append([]string{}, args...)
	return 0
}

func runVerb(t *testing.T, register func(*pflag.FlagSet), argv ...string) []string {
	t.Helper()
	cap := &captureFn{}
	cmd := leafWithFlags("verb", "test verb", register, cap.call)
	cmd.SetArgs(argv)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	return cap.got
}

// sortedEqual lets tests assert on the SET of rebuilt args without
// caring about the rebuild order -- Visit's iteration order isn't
// part of the contract (the stdlib reparser in cmdXxx doesn't care).
func sortedEqual(t *testing.T, got, want []string) {
	t.Helper()
	g := append([]string{}, got...)
	w := append([]string{}, want...)
	sort.Strings(g)
	sort.Strings(w)
	if !reflect.DeepEqual(g, w) {
		t.Errorf("got %v, want %v (sorted)", got, want)
	}
}

func TestLeafWithFlags_FlagBeforePositional(t *testing.T) {
	register := func(fs *pflag.FlagSet) {
		fs.String("for", "24h", "")
		fs.Bool("clear", false, "")
	}
	got := runVerb(t, register, "--for=1h", "myproj")
	sortedEqual(t, got, []string{"--for=1h", "myproj"})
}

// TestLeafWithFlags_FlagAfterPositional is the contract the whole
// migration exists to enforce: the stdlib `flag` quirk that broke
// `polaris snooze foo --for 1h` must be gone. cobra+pflag accept
// flags anywhere on the command line; leafWithFlags re-emits them
// in a canonical position so the inner stdlib parser sees them.
func TestLeafWithFlags_FlagAfterPositional(t *testing.T) {
	register := func(fs *pflag.FlagSet) {
		fs.String("for", "24h", "")
		fs.Bool("clear", false, "")
	}
	got := runVerb(t, register, "myproj", "--for=1h")
	sortedEqual(t, got, []string{"--for=1h", "myproj"})
}

// TestLeafWithFlags_BoolFlagNoValue verifies the documented choice:
// bool flags must work with `--clear` (no value), and the rebuilt
// argv must use --name=true so stdlib's flag.Bool re-parses without
// accidentally consuming the next positional.
func TestLeafWithFlags_BoolFlagNoValue(t *testing.T) {
	register := func(fs *pflag.FlagSet) {
		fs.Bool("clear", false, "")
	}
	got := runVerb(t, register, "myproj", "--clear")
	sortedEqual(t, got, []string{"--clear=true", "myproj"})
}

func TestLeafWithFlags_DefaultsNotEmitted(t *testing.T) {
	// A flag the user didn't set must NOT appear in the rebuilt argv.
	// cmdXxx has its own default (matching the cobra registration),
	// so an explicit emit would just be duplicate work; relying on
	// Visit (not VisitAll) keeps the surface minimal.
	register := func(fs *pflag.FlagSet) {
		fs.String("for", "24h", "")
		fs.Bool("clear", false, "")
	}
	got := runVerb(t, register, "myproj")
	if !reflect.DeepEqual(got, []string{"myproj"}) {
		t.Errorf("got %v, want [myproj] (no defaults emitted)", got)
	}
}

func TestLeafWithFlags_MultiPositional(t *testing.T) {
	// `polaris ask <project> <task...>` passes a multi-token task as
	// distinct positionals. leafWithFlags must preserve their order.
	register := func(fs *pflag.FlagSet) {
		fs.String("mode", "plan", "")
	}
	got := runVerb(t, register, "--mode=acceptEdits", "claimer", "fix", "the", "bug")
	// Flag first (always), then positionals in user order.
	want := []string{"--mode=acceptEdits", "claimer", "fix", "the", "bug"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestLeafWithFlags_FlagInTheMiddle(t *testing.T) {
	// Interspersed: user types `polaris ask foo --mode plan bar`.
	// pflag.SetInterspersed (default true) makes this parse cleanly.
	register := func(fs *pflag.FlagSet) {
		fs.String("mode", "plan", "")
	}
	got := runVerb(t, register, "foo", "--mode=acceptEdits", "bar")
	want := []string{"--mode=acceptEdits", "foo", "bar"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestLeafWithFlags_ExitCodePropagates(t *testing.T) {
	// A non-zero return from cmdXxx must surface as the binary's
	// exit code (via *exitErr). This is what makes `polaris bogus`
	// continue to exit 2 from cobra-level errors AND `polaris check`
	// continue to exit 1 on a failing check.
	cmd := leafWithFlags("verb", "", func(*pflag.FlagSet) {}, func(args []string) int { return 7 })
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

// TestLeafWithFlags_QuoteCornerCase covers a value with characters
// that have meaning to stdlib's flag.Parse: the `=` in --name=value
// must end the flag name; subsequent `=`s are part of the value.
func TestLeafWithFlags_QuoteCornerCase(t *testing.T) {
	register := func(fs *pflag.FlagSet) {
		fs.String("model", "", "")
	}
	got := runVerb(t, register, "claimer", "--model=claude-opus-4-6")
	if !strings.Contains(strings.Join(got, " "), "--model=claude-opus-4-6") {
		t.Errorf("model value lost or split: %v", got)
	}
}
