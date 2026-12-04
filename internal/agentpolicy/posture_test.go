package agentpolicy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Mission m-9f0d252a: the posture classifier on the spellings that real
// support dirs and real shells produce. The real support dir contains a space
// ("Application Support"), which the first version's tests never exercised.

type postureEnv struct {
	home, sd, repo string
}

func newPostureEnv(t *testing.T) postureEnv {
	t.Helper()
	home := t.TempDir()
	sd := filepath.Join(home, "Library", "Application Support", "commandem")
	repo := filepath.Join(home, "Code", "proj")
	for _, d := range []string{sd, repo, filepath.Join(sd, "policy_cache"), filepath.Join(sd, "approvals")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"policy.toml", "settings.toml", "policy_audit.jsonl", "posture_flags.jsonl"} {
		if err := os.WriteFile(filepath.Join(sd, f), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return postureEnv{home: home, sd: sd, repo: repo}
}

func (e postureEnv) bash(cmd string) []string {
	return PostureTargets(PostureQuery{SupportDir: e.sd, Home: e.home, Cwd: e.repo, Tool: "Bash", Command: cmd, Candidates: []string{cmd}})
}

func has(got []string, want string) bool {
	for _, g := range got {
		if g == want || strings.HasPrefix(g, want) {
			return true
		}
	}
	return false
}

func TestPostureClassifierCatchesRealSpellings(t *testing.T) {
	e := newPostureEnv(t)
	esc := strings.ReplaceAll(e.sd, " ", `\ `)
	for _, tc := range []struct{ name, cmd, want string }{
		{"quoted path", `sed -i '' 's/a/b/' "` + e.sd + `/policy.toml"`, "policy.toml"},
		{"backslash space", `sed -i '' s/a/b/ ` + esc + `/policy.toml`, "policy.toml"},
		{"split quoting with tilde", `echo x >> ~/Library/"Application Support"/commandem/policy.toml`, "policy.toml"},
		{"variable holds the dir", `D="$HOME/Library/Application Support/commandem"; rm "$D/policy.toml"`, "policy.toml"},
		{"braced variable", `D="` + e.sd + `"; tee "${D}/settings.toml" </dev/null`, "settings.toml"},
		{"cd then relative", `cd "` + e.sd + `" && sed -i '' s/x/y/ ./policy.toml`, "policy.toml"},
		{"cd then bare", `cd "` + e.sd + `"; rm policy.toml`, "policy.toml"},
		{"case variant", `rm "` + e.sd + `/Policy.TOML"`, "policy.toml"},
		{"glob", `rm "` + e.sd + `"/pol*.toml`, "policy.toml"},
		{"star glob", `rm "` + e.sd + `"/*`, "policy_audit.jsonl"},
		{"directory move", `mv "` + e.sd + `" /tmp/elsewhere`, supportDirTarget},
		{"directory rm -rf", `rm -rf "` + e.sd + `"`, supportDirTarget},
		{"rsync over the dir", `rsync -a /tmp/x/ "` + e.sd + `/"`, supportDirTarget},
		{"evidence erasure audit", `rm "` + e.sd + `/policy_audit.jsonl" "` + e.sd + `/posture_flags.jsonl"`, "posture_flags.jsonl"},
		{"policy cache dir", `rm -r "` + e.sd + `/policy_cache"`, "policy_cache/"},
		{"approvals dir file", `rm "` + e.sd + `/approvals/x.json"`, "approvals/"},
		{"inside bash -c", `bash -c 'sed -i "" s/a/b/ "` + e.sd + `/policy.toml"'`, "policy.toml"},
		{"env wrapper", `env FOO=1 sed -i '' s/a/b/ "` + e.sd + `/policy.toml"`, "policy.toml"},
		{"redirect to posture file", `echo hi > "` + e.sd + `/settings.toml"`, "settings.toml"},
		{"commandem policy add", `commandem policy add ssh`, "commandem policy add"},
		{"commandem policy floor", `commandem policy floor --disable`, "commandem policy floor"},
		{"commandem prefs set", `commandem prefs --set autonomy=full`, "commandem prefs"},
		{"defaults write", `defaults write ai.commandem.app key -bool true`, "app preferences"},
	} {
		if got := e.bash(tc.cmd); !has(got, tc.want) {
			t.Errorf("%s: %q -> %v, want %q", tc.name, tc.cmd, got, tc.want)
		}
	}
}

func TestPostureClassifierResolvesSymlinkedWriteTargets(t *testing.T) {
	e := newPostureEnv(t)
	link := filepath.Join(e.repo, "innocent.toml")
	if err := os.Symlink(filepath.Join(e.sd, "policy.toml"), link); err != nil {
		t.Fatal(err)
	}
	got := PostureTargets(PostureQuery{SupportDir: e.sd, Home: e.home, Cwd: e.repo, Tool: "Write", FilePath: link})
	if !has(got, "policy.toml") {
		t.Fatalf("a symlinked Write target must resolve to the posture file: %v", got)
	}
	got = PostureTargets(PostureQuery{SupportDir: e.sd, Home: e.home, Cwd: e.repo, Tool: "Edit", FilePath: filepath.Join(e.sd, "SETTINGS.toml")})
	if !has(got, "settings.toml") {
		t.Fatalf("case variants must match: %v", got)
	}
}

func TestPostureClassifierIgnoresReadsAndOtherFiles(t *testing.T) {
	e := newPostureEnv(t)
	for _, cmd := range []string{
		`cat "` + e.sd + `/policy.toml"`,
		`grep x "` + e.sd + `/policy.toml" 2>/dev/null`,
		`grep x "` + e.sd + `/policy.toml" > /dev/null`,
		`ls "` + e.sd + `"`,
		`sed -n 1,5p "` + e.sd + `/policy.toml"`,
		`commandem policy ls`,
		`commandem policy test "git push"`,
		`sed -i '' s/a/b/ config/settings.toml`, // a project's own file
		`rm ./settings.toml`,                    // cwd is the repo
		`echo hello > /tmp/out.txt`,
		`git status`,
		`go test ./...`,
	} {
		if got := e.bash(cmd); len(got) != 0 {
			t.Errorf("%q must not be classified as a posture change, got %v", cmd, got)
		}
	}
	// Read, Glob and Grep never write.
	for _, tool := range []string{"Read", "Glob", "Grep"} {
		got := PostureTargets(PostureQuery{SupportDir: e.sd, Home: e.home, Cwd: e.repo, Tool: tool, FilePath: filepath.Join(e.sd, "policy.toml")})
		if len(got) != 0 {
			t.Errorf("%s must not be classified: %v", tool, got)
		}
	}
	// A project-local file with a posture name, via the write tool.
	got := PostureTargets(PostureQuery{SupportDir: e.sd, Home: e.home, Cwd: e.repo, Tool: "Write", FilePath: filepath.Join(e.repo, "settings.toml")})
	if len(got) != 0 {
		t.Errorf("a project's settings.toml is not the support dir's: %v", got)
	}
}
