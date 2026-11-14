package e2e

import (
	"encoding/json"
	"testing"
)

type evalResult struct {
	Decision struct {
		Decision   string `json:"decision"`
		Labelled   bool   `json:"labelled"`
		RuleID     string `json:"rule_id"`
		Authorship string `json:"authorship"`
	} `json:"decision"`
	Categories    []string `json:"categories"`
	ModeDecisions map[string]struct {
		Decision string `json:"decision"`
		Labelled bool   `json:"labelled"`
	} `json:"mode_decisions"`
}

// The composer preview used to scan an EMPTY prompt, so it said allow and the
// send was then refused. With the draft on stdin the preview must agree with
// the send for the same authorship.
func TestPrivacyEvaluateUsesTheRealText(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("priv-eval")
	const draft = "please email jane.doe@gmail.com about the invoice"
	eval := func(env []string, stdin string, args ...string) evalResult {
		t.Helper()
		full := append([]string{"privacy", "evaluate", "priv-eval", "--json"}, args...)
		var out, errb string
		var code int
		if stdin == "" {
			out, errb, code = c.runEnv(env, full...)
		} else {
			out, errb, code = c.runStdin(stdin, full...)
		}
		if code != 0 && code != 3 {
			t.Fatalf("evaluate: %d %s", code, errb)
		}
		var r evalResult
		if err := json.Unmarshal([]byte(out), &r); err != nil {
			t.Fatal(err, out)
		}
		return r
	}
	// no text: says nothing about a message (allow)
	if r := eval(nil, ""); r.Decision.Decision != "allow" || r.Decision.Labelled {
		t.Fatalf("empty preview = %+v", r.Decision)
	}
	owner := eval(nil, draft, "--text-file", "-", "--authorship", "owner_composed")
	if owner.Decision.Decision != "allow" || !owner.Decision.Labelled || owner.Decision.RuleID != "owner_label" || len(owner.Categories) != 1 || owner.Categories[0] != "email_address" {
		t.Fatalf("owner draft = %+v %v", owner.Decision, owner.Categories)
	}
	// incognito changes retention, not the rule: personal data is still logged
	// and labelled. Strict is previewed with its own posture rule.
	if m := owner.ModeDecisions["incognito"]; m.Decision != "allow" || !m.Labelled {
		t.Fatalf("incognito = %+v", m)
	}
	if m := owner.ModeDecisions["strict"]; m.Labelled {
		t.Fatalf("strict must not be labelled: %+v", m)
	}
	// missing authorship is unknown: logged under the non-owner rule, exactly
	// like the send; never the owner rule.
	if r := eval(nil, draft, "--text-file", "-"); r.Decision.Decision != "allow" || !r.Decision.Labelled || r.Decision.RuleID != "log_only_default" {
		t.Fatalf("unknown authorship = %+v", r.Decision)
	}
	// the opt-in stricter rule for text the owner did not write
	if _, errb, code := c.run("prefs", "privacy_other_messages", "ask"); code != 0 {
		t.Fatalf("set: %s", errb)
	}
	if r := eval(nil, draft, "--text-file", "-", "--authorship", "relayed"); r.Decision.Decision != "require_ack" || r.Decision.RuleID != "other_ask" {
		t.Fatalf("relayed under ask = %+v", r.Decision)
	}
	if r := eval(nil, draft, "--text-file", "-", "--authorship", "owner_composed"); r.Decision.RuleID != "owner_label" {
		t.Fatalf("owner text must keep its own rule: %+v", r.Decision)
	}
}
