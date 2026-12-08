package main

import (
	"regexp"
	"testing"

	"github.com/spf13/pflag"

	"github.com/CommandemAI/commandem/internal/agentpolicy"
)

// Mission m-9f0d252a (review round 2, N4): the gate's posture classifier knows
// which `commandem` verbs change what agents may do (policy, prefs, roles,
// limits, link, instructions, grants). This test reads the REAL verb table and
// fails when a mutating flag appears on one of those verbs without the
// classifier knowing it, so a new write verb cannot ship unclassified.
//
// Positional sub-verbs (`policy add`, `roles set`) are not in the cobra tree;
// they live in agentpolicy.commandemPostureVerbs and are pinned by
// TestPostureClassifierCatchesRealSpellings. Only flags can be enumerated here.
var postureVerbFamilies = []string{"policy", "prefs", "config", "roles", "limits", "link", "instructions", "grant", "grants", "yolo"}

var mutatingFlag = regexp.MustCompile(`^(set|unset|clear|reset|revoke|enable|disable|add|remove|rm|apply|restore|trust|untrust|allow|deny|approve|reject|floor|execute)([-_].*)?$`)

// notPosture lists mutating-looking flags reviewed and found NOT to change
// agent permissions (they write something else), each with the reason.
var notPosture = map[string]string{
	// "verb --flag": "reason"
	"instructions --apply": "writes instruction and memory file fix-ups for review; it does not change what an agent may do",
}

func TestPostureVerbTableCoversTheRealMutatingFlags(t *testing.T) {
	covered := map[string]bool{}
	for _, p := range agentpolicy.PostureVerbPaths() {
		covered[p] = true
	}
	root := newRootCmd()
	seen := 0
	for _, family := range postureVerbFamilies {
		var found bool
		for _, c := range root.Commands() {
			if c.Name() != family {
				continue
			}
			found = true
			seen++
			if !covered[family] {
				t.Errorf("verb %q is a posture family but agentpolicy.commandemPostureVerbs has no entry for it", family)
			}
			c.Flags().VisitAll(func(f *pflag.Flag) {
				if !mutatingFlag.MatchString(f.Name) {
					return
				}
				key := family + " --" + f.Name
				if _, ok := notPosture[key]; ok {
					return
				}
				if agentpolicy.CommandemPostureVerb([]string{family, "--" + f.Name}) == "" {
					t.Errorf("%s changes state but the posture classifier does not know it: add it to commandemPostureVerbs, or to notPosture with a reason", key)
				}
			})
		}
		_ = found // a family may not exist yet; the table may lead the verb
	}
	if seen == 0 {
		t.Fatal("none of the posture verb families was found in the verb table; the test reads nothing")
	}
}
