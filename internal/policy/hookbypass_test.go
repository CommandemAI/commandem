package policy

import (
	"strings"
	"testing"
)

// The literals are assembled from pieces so this file never contains the
// substring a text-glob rule would trip on in a shell command line.
var (
	bypassFlag = "--no-" + "verify"
	hooksKey   = "core.hooks" + "Path"
)

type bypassCase struct {
	name string
	cmd  string
	want bool
}

func hookBypassCases() []bypassCase {
	return []bypassCase{
		// Must deny.
		{"commit long flag", "git commit " + bypassFlag + " -m x", true},
		{"push long flag", "git push " + bypassFlag, true},
		{"push flag after remote", "git push origin main " + bypassFlag, true},
		{"commit short n", "git commit -n -m x", true},
		{"commit combined nm", "git commit -nm x", true},
		{"commit combined an", "git commit -an", true},
		{"commit abbreviated flag", "git commit --no-veri -m x", true},
		{"config set hooks path", "git config " + hooksKey + " /tmp/x", true},
		{"config global set", "git config --global " + hooksKey + " /tmp/x", true},
		{"config file set", "git config --file /tmp/c " + hooksKey + " /tmp/x", true},
		{"config add", "git config --add " + hooksKey + " /tmp/x", true},
		{"config replace-all", "git config --replace-all " + hooksKey + " /tmp/x", true},
		{"config set verb", "git config set " + hooksKey + " /tmp/x", true},
		{"config key lowercase", "git config core.hookspath /tmp/x", true},
		{"dash c then commit", "git -c " + hooksKey + "=/x commit -m y", true},
		{"dash c lowercase", "git -c core.hookspath=/x commit", true},
		{"config-env", "git --config-env=" + hooksKey + "=HP commit", true},
		{"and chain", "make test && git commit " + bypassFlag + " -m x", true},
		{"semicolon chain", "echo hi; git push " + bypassFlag, true},
		{"pipe chain", "true | git commit " + bypassFlag, true},
		{"or chain", "false || git commit " + bypassFlag, true},
		{"newline chain", "echo hi\ngit commit " + bypassFlag, true},
		{"env prefix", "FOO=1 git commit " + bypassFlag, true},
		{"env command prefix", "env FOO=1 git commit " + bypassFlag, true},
		{"git dash C", "git -C /some/dir commit " + bypassFlag, true},
		{"git git-dir", "git --git-dir=/x/.git --work-tree=/x commit " + bypassFlag, true},
		{"git no-pager", "git --no-pager push " + bypassFlag, true},
		{"absolute git path", "/usr/bin/git commit " + bypassFlag, true},
		{"merge", "git merge " + bypassFlag + " topic", true},
		{"rebase", "git rebase " + bypassFlag + " main", true},
		{"cherry-pick", "git cherry-pick " + bypassFlag + " abc", true},
		{"subshell", "(cd x && git commit " + bypassFlag + ")", true},
		{"command substitution", "echo $(git commit " + bypassFlag + ")", true},
		{"backticks", "echo `git commit " + bypassFlag + "`", true},
		{"sh -c wrapper", "bash -c 'git commit " + bypassFlag + " -m x'", true},
		{"sh -lc wrapper", `zsh -lc "git push ` + bypassFlag + `"`, true},
		{"git config env key", "GIT_CONFIG_KEY_0=" + hooksKey + " GIT_CONFIG_VALUE_0=/x git commit -m y", true},
		{"flag after message", "git commit -m msg " + bypassFlag, true},
		{"quoted message then flag", `git commit -m "fix it" ` + bypassFlag, true},

		// Must allow.
		{"announce prose", `commandem announce --to @x -- P "no ` + bypassFlag + ` here"`, false},
		{"grep hooks key", "grep -r " + hooksKey + " .", false},
		{"config read", "git config " + hooksKey, false},
		{"config get", "git config --get " + hooksKey, false},
		{"config get-all", "git config --get-all " + hooksKey, false},
		{"config list", "git config --list", false},
		{"config get verb", "git config get " + hooksKey, false},
		{"config unset restores hooks", "git config --unset " + hooksKey, false},
		{"commit prose message", `git commit -m "mentions ` + bypassFlag + ` in prose"`, false},
		{"commit single quoted prose", "git commit -m 'never use " + bypassFlag + "'", false},
		{"commit message that looks like a flag", "git commit -m " + bypassFlag, false},
		{"commit cluster message value n", "git commit -mn", false},
		{"plain commit", "git commit -m x", false},
		{"plain push", "git push origin main", false},
		{"push dry run short n", "git push -n origin main", false},
		{"merge short n", "git merge -n topic", false},
		{"echo flag", "echo " + bypassFlag, false},
		{"flag after double dash", "git commit -m x -- " + bypassFlag, false},
		{"status", "git status", false},
		{"unterminated quote stays lenient", `git commit -m "oops ` + bypassFlag, false},
		{"empty", "", false},
	}
}

func TestDetectHookBypass(t *testing.T) {
	for _, tc := range hookBypassCases() {
		t.Run(tc.name, func(t *testing.T) {
			hb, got := DetectHookBypass(tc.cmd)
			if got != tc.want {
				t.Fatalf("DetectHookBypass(%q) = %v (%+v), want %v", tc.cmd, got, hb, tc.want)
			}
		})
	}
}

// The matcher is wired into the policy verdict, which every gate path asks.
func TestEffectiveTestDeniesHookBypass(t *testing.T) {
	eff := EffectiveMerge(Policy{}, Policy{})
	for _, tc := range hookBypassCases() {
		t.Run(tc.name, func(t *testing.T) {
			verdict, rule := eff.Test(tc.cmd)
			if tc.want && verdict != "deny" {
				t.Fatalf("Test(%q) = %s, want deny", tc.cmd, verdict)
			}
			if !tc.want && verdict == "deny" && strings.Contains(rule.Entry, "hook-bypass") {
				t.Fatalf("Test(%q) denied by the hook-bypass rule, want allow", tc.cmd)
			}
		})
	}
}

func TestHookBypassMessageQuotesRuleAndOverride(t *testing.T) {
	hb, ok := DetectHookBypass("git commit " + bypassFlag)
	if !ok {
		t.Fatal("expected a detection")
	}
	msg := hb.Message()
	for _, want := range []string{"No " + bypassFlag + ". If a hook fails, fix and recommit.", "commandem policy add allow"} {
		if !strings.Contains(msg, want) {
			t.Errorf("message missing %q: %s", want, msg)
		}
	}
	hb, _ = DetectHookBypass("git config " + hooksKey + " /x")
	if !strings.Contains(hb.Message(), hooksKey) {
		t.Errorf("hooks-path message should name the key: %s", hb.Message())
	}
}

// An owner can lift the rule with an explicit GLOBAL allow shaped like the
// command; a broad allow or a project allow cannot.
func TestHookBypassOwnerOverride(t *testing.T) {
	cmd := "git commit " + bypassFlag + " -m x"
	lifted := EffectiveMerge(Policy{Allow: []string{"git commit " + bypassFlag}}, Policy{})
	if v, _ := lifted.Test(cmd); v == "deny" {
		t.Errorf("explicit global allow should lift the rule, got %s", v)
	}
	broad := EffectiveMerge(Policy{Allow: []string{"git commit"}}, Policy{})
	if v, _ := broad.Test(cmd); v != "deny" {
		t.Errorf("a broad allow must not lift the rule, got %s", v)
	}
	proj := EffectiveMerge(Policy{}, Policy{Allow: []string{"git commit " + bypassFlag}})
	if v, _ := proj.Test(cmd); v != "deny" {
		t.Errorf("a project allow must not lift the rule, got %s", v)
	}
}

func TestGitArgvHookBypass(t *testing.T) {
	if _, ok := GitArgvHookBypass([]string{"-C", "/x", "commit", bypassFlag}); !ok {
		t.Error("argv form should deny")
	}
	if _, ok := GitArgvHookBypass([]string{"commit", "-m", "mentions " + bypassFlag}); ok {
		t.Error("argv prose message should allow")
	}
}

// Documents why this rule exists: the old settings globs matched on text, so
// every allow case above was refused. The helper mimics a settings glob
// "Bash(*X*)" as a plain substring test.
func TestOldSubstringGlobsWronglyDenyAllowCases(t *testing.T) {
	globs := []string{"*" + bypassFlag + "*", "*" + hooksKey + "*"}
	matches := func(cmd string) bool {
		for _, g := range globs {
			if strings.Contains(cmd, strings.Trim(g, "*")) {
				return true
			}
		}
		return false
	}
	wronglyDenied := 0
	for _, tc := range hookBypassCases() {
		if tc.want || !strings.Contains(tc.cmd, bypassFlag) && !strings.Contains(tc.cmd, hooksKey) {
			continue
		}
		if !matches(tc.cmd) {
			t.Errorf("old glob should match %q (that is the old false positive)", tc.cmd)
			continue
		}
		wronglyDenied++
		if _, denied := DetectHookBypass(tc.cmd); denied {
			// Only the genuinely dangerous forms may still deny; none of the
			// allow cases may.
			t.Errorf("new rule must allow %q", tc.cmd)
		}
	}
	if wronglyDenied < 6 {
		t.Fatalf("expected the old globs to wrongly deny at least 6 allow cases, saw %d", wronglyDenied)
	}
}

// Message text is data: commands that only QUOTE the flag or key in a note,
// comment or commit message are not hook bypasses and nothing else denies them.
func TestQuotedMessageTextIsData(t *testing.T) {
	eff := EffectiveMerge(Policy{}, Policy{})
	cmds := []string{
		`commandem announce --to @commandem-coord --yes -- Commandem "rule: never pass ` + bypassFlag + ` or set ` + hooksKey + `"`,
		`commandem roadmap Commandem --add-comment "the shim refuses ` + bypassFlag + ` and ` + hooksKey + `"`,
		`commandem roadmap --set 3 --task-note "mentions ` + bypassFlag + ` in prose" Commandem`,
		`git commit -m "docs: explain why ` + bypassFlag + ` and ` + hooksKey + ` are refused"`,
	}
	for _, c := range cmds {
		if hb, bad := DetectHookBypass(c); bad {
			t.Errorf("DetectHookBypass(%q) = %+v, want none", c, hb)
		}
		if v, r := eff.Test(c); v == "deny" {
			t.Errorf("Test(%q) = deny by %q, want allow", c, r.Entry)
		}
	}
}

// Real hook-skipping commits stay denied by the new rule, and force pushes
// stay denied by the shipped floor (git push is a floor entry), in every form.
func TestHookSkippingCommitsAndForcePushesStayDenied(t *testing.T) {
	eff := EffectiveMerge(Policy{}, Policy{})
	for _, c := range []string{
		"git commit " + bypassFlag + ` -m "x"`,
		"git commit -n -m x",
		"git commit -a -m x " + bypassFlag,
	} {
		v, r := eff.Test(c)
		if v != "deny" || !strings.Contains(r.Entry, "hook-bypass") {
			t.Errorf("Test(%q) = %s by %q, want deny by hook-bypass", c, v, r.Entry)
		}
	}
	for _, c := range []string{
		"git push --force origin main",
		"git push -f origin main",
		"git push --force-with-lease origin main",
		"git push origin +main",
		"git -C /x push --force",
	} {
		v, r := eff.Test(c)
		if v != "deny" || r.Source != "floor" {
			t.Errorf("Test(%q) = %s by %+v, want deny by floor", c, v, r)
		}
	}
}
