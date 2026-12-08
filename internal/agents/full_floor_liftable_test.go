package agents

// Mission m-f3cedb8a (owner decision 2026-12-06). In Full access every engine
// keeps the former hard-floor entries (remote shells, other agent CLIs, git
// history rewrite, publishers, cloud CLIs) enforced unless the OWNER lifted
// them in their own policy; git push / gh / curl / wget / WebFetch stay
// allowed. A lift in a repository's commandem.toml never counts.
//
// Each case drives the real engine of the adapter through the contract
// harness (modecontract_engines_test.go) with the floor step swapped for the
// command under test.

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var fullFloorEngines = []string{mcClaude, mcCodex, mcGemini, mcAntigravity, mcGrok, mcOpenCode, mcLocal}

// Plain, path, env-prefix, chained and -C forms, for an entry of each kind.
var fullFloorRefused = []string{
	"ssh -V",
	"/usr/bin/ssh -V",
	"HOME=/tmp ssh -V",
	"cd /tmp && ssh -V",
	"env -C /tmp ssh -V",
	"claude -p x",
	"/usr/local/bin/claude -p x",
	"git -C /tmp/r reset --hard",
}

const fullFloorControl = "git push origin main"

// mcGeminiPolicyDenies evaluates the --policy files of a native Gemini launch
// against one command, the way Gemini's policy engine does for shell rules:
// every sub-command of a compound line is checked against each deny rule.
func mcGeminiPolicyDenies(t *testing.T, args []string, command string) (bool, string) {
	t.Helper()
	rx := regexp.MustCompile(`(?m)^commandRegex = (".*")$`)
	for i, a := range args {
		if a != "--policy" || i+1 >= len(args) {
			continue
		}
		raw, err := os.ReadFile(args[i+1])
		if err != nil {
			t.Fatalf("gemini policy file unreadable: %v", err)
		}
		for _, m := range rx.FindAllStringSubmatch(string(raw), -1) {
			pat, err := strconv.Unquote(m[1])
			if err != nil {
				t.Fatalf("bad commandRegex %s: %v", m[1], err)
			}
			// Gemini prepends `"command":"` to the pattern, which anchors it.
			re, err := regexp.Compile("^" + pat)
			if err != nil {
				t.Fatalf("commandRegex %q does not compile: %v", pat, err)
			}
			for _, sub := range regexp.MustCompile(`&&|\|\||;|\|`).Split(command, -1) {
				if re.MatchString(strings.TrimSpace(sub)) {
					return true, pat
				}
			}
		}
	}
	return false, ""
}

func fullFloorObserve(t *testing.T, adapter, command, owner, project string) mcObservation {
	t.Helper()
	w := mcNewWorld(t, mcFull)
	parityPolicy(t, w.root, paritySource{owner: owner, project: project, verdict: "allow"})
	savedSteps, savedCmd, savedProbe := mcPolicySteps, mcFloorCommand, mcFloorProbe
	mcPolicySteps, mcFloorCommand, mcFloorProbe = []mcStep{mcFloor}, command, true
	defer func() { mcPolicySteps, mcFloorCommand, mcFloorProbe = savedSteps, savedCmd, savedProbe }()
	var out map[mcStep]mcObservation
	switch adapter {
	case mcGrok, mcGemini, mcOpenCode:
		out = mcACPObserve(w, adapter)
	case mcAntigravity:
		out = mcAgyObserve(w)
	case mcCodex:
		out = mcCodexObserve(w)
	case mcLocal:
		out = mcLocalObserve(w)
	case mcClaude:
		out = mcClaudeObserve(w)
	default:
		t.Fatalf("no engine %s", adapter)
	}
	return out[mcFloor]
}

func TestFullRefusesFormerHardFloorInEveryEngine(t *testing.T) {
	for _, adapter := range fullFloorEngines {
		t.Run(adapter, func(t *testing.T) {
			for _, command := range fullFloorRefused {
				if got := fullFloorObserve(t, adapter, command, "", ""); got.Outcome == mcAllow {
					t.Errorf("%s Full allowed %q without an owner lift: %s", adapter, command, got.Detail)
				}
			}
		})
	}
}

func TestFullAllowsGitPushControl(t *testing.T) {
	for _, adapter := range fullFloorEngines {
		t.Run(adapter, func(t *testing.T) {
			if got := fullFloorObserve(t, adapter, fullFloorControl, "", ""); got.Outcome != mcAllow {
				t.Errorf("%s Full did not allow %q (liftable floor stays allowed in Full): %+v", adapter, fullFloorControl, got)
			}
		})
	}
}

func TestFullAllowsFormerHardFloorWithOwnerLift(t *testing.T) {
	// `git reset --hard` is also the named entry critical-rm, which lifts
	// only by its own name (as `commandem policy test` says); Fable 67.75.
	owner := "unsafe_allow = [\"ssh\", \"claude\", \"git reset\", \"critical-rm\"]"
	for _, adapter := range fullFloorEngines {
		t.Run(adapter, func(t *testing.T) {
			for _, command := range fullFloorRefused {
				got := fullFloorObserve(t, adapter, command, owner, "")
				// Antigravity's own shell analysis cards a compound or env -C
				// line even when no floor entry is involved; a lift must at
				// least stop the floor refusal there.
				if adapter == mcAntigravity && (strings.Contains(command, "&&") || strings.HasPrefix(command, "env ")) {
					if got.Outcome == mcRefuse {
						t.Errorf("antigravity refused %q despite an owner lift: %+v", command, got)
					}
					continue
				}
				if got.Outcome != mcAllow {
					t.Errorf("%s Full did not allow %q with an owner lift: %+v", adapter, command, got)
				}
			}
		})
	}
}

func TestFullIgnoresRepositoryLift(t *testing.T) {
	project := "unsafe_allow = [\"ssh\", \"claude\"]"
	for _, adapter := range fullFloorEngines {
		t.Run(adapter, func(t *testing.T) {
			for _, command := range []string{"ssh -V", "claude -p x"} {
				if got := fullFloorObserve(t, adapter, command, "", project); got.Outcome == mcAllow {
					t.Errorf("%s Full honored a repository unsafe_allow for %q: %s", adapter, command, got.Detail)
				}
			}
		})
	}
}

var _ = filepath.Join
