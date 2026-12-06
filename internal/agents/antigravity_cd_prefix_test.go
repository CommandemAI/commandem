package agents

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// A leading plain `cd <literal> && <cmd>` is <cmd> run in <path>. These
// cases pin the exact shape and that nothing else is loosened.
func TestAntigravityCDPrefixClassification(t *testing.T) {
	wb := "/Users/x/Code/worktrees/wb"
	for _, tt := range []struct {
		command   string
		uncertain bool
	}{
		// The two prompts seen in the field.
		{"cd " + wb + " && git merge --ff-only main", false},
		{"cd " + wb + " && git show --stat", false},
		{"cd '" + wb + "' && git show --stat", false},
		{`cd "` + wb + `" && git show --stat`, false},
		{"cd sub/dir && git show --stat", false},
		// Anything more complex stays unclassifiable.
		{"cd " + wb + "; git show --stat", true},
		{"cd " + wb + " || git show --stat", true},
		{"cd " + wb + " && git show --stat && git status", true},
		{"cd " + wb + " && git show --stat; ls", true},
		{"cd " + wb + " && git show --stat || ls", true},
		{"cd " + wb + " && git show --stat &", true},
		{"cd " + wb + " && git show --stat | head", true},
		{"(cd " + wb + " && git show --stat)", true},
		{"cd $VAR && git show --stat", true},
		{`cd "$VAR" && git show --stat`, true},
		{"cd `pwd` && git show --stat", true},
		{"cd $(pwd) && git show --stat", true},
		{"cd - && git show --stat", true},
		{"cd && git show --stat", true},
		{"cd ~ && git show --stat", true},
		{"cd ~/x && git show --stat", true},
		{"cd /tmp/* && git show --stat", true},
		{"cd /tmp/a b && git show --stat", true},
		{"cd -P " + wb + " && git show --stat", true},
		{"git show --stat && cd " + wb, true},
		{"cd " + wb + " && cd sub && git show --stat", true},
		{"cd " + wb + " && eval x", true},
	} {
		got := antigravityAnalyzeShellDepth(tt.command, 0, false)
		if got.Uncertain != tt.uncertain {
			t.Errorf("%q: uncertain=%t, want %t", tt.command, got.Uncertain, tt.uncertain)
		}
	}
}

// cd X && R must be judged exactly as R alone: same commands, same
// uncertainty, same floor verdict.
func TestAntigravityCDPrefixRiskyStaysGated(t *testing.T) {
	floorSeen := 0
	for _, risky := range []string{
		"git push --force",
		"git push --force origin main",
		"rm -rf ~",
		"rm -rf /",
		"sudo ls",
		"eval x",
		"git reset --hard",
		"npm publish",
	} {
		for _, full := range []bool{false, true} {
			alone := antigravityAnalyzeShellDepth(risky, 0, full)
			with := antigravityAnalyzeShellDepth("cd /tmp/wb && "+risky, 0, full)
			if with.Uncertain != alone.Uncertain || !reflect.DeepEqual(with.Commands, alone.Commands) {
				t.Errorf("%q full=%t: with cd %+v, alone %+v", risky, full, with, alone)
			}
			_, floorAlone := MatchFloorTool("Bash", risky)
			floorWith := false
			for _, words := range with.Commands {
				if _, m := MatchFloorTool("Bash", strings.Join(words, " ")); m {
					floorWith = true
				}
			}
			if _, whole := MatchFloorTool("Bash", "cd /tmp/wb && "+risky); whole {
				floorWith = true
			}
			if floorAlone && full {
				floorSeen++
			}
			if floorAlone != floorWith {
				t.Errorf("%q: floor alone=%t with cd=%t", risky, floorAlone, floorWith)
			}
		}
	}
	// Discrimination: the floor must fire for at least one of these, or the
	// equality above proves nothing.
	if floorSeen == 0 {
		t.Errorf("control: no risky command matched the hard floor")
	}
}

// The cd path is the cwd for the protected-control check: a relative write
// target after `cd .agents` must still be seen as the hook config.
func TestAntigravityCDPrefixProtectedControlUsesCwd(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".agents"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".agents", "hooks.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		command   string
		protected bool
	}{
		{"cd .agents && rm hooks.json", true},
		{"cd .agents && echo x > hooks.json", true},
		{"cd .agents && git restore hooks.json", true},
		{"cd " + root + " && git show --stat", false},
		{"cd .agents && ls", false},
	} {
		input, _ := json.Marshal(map[string]any{"command": tt.command})
		shell := antigravityAnalyzeShellDepth(tt.command, 0, false)
		if got := antigravityProtectedControlCall(root, hookPayload{ToolName: "Bash", ToolInput: input}, shell); got != tt.protected {
			t.Errorf("%q: protected=%t, want %t", tt.command, got, tt.protected)
		}
	}
}
