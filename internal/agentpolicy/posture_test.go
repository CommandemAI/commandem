package agentpolicy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Mission m-9f0d252a: the posture classifier on the spellings that real
// support dirs and real shells produce. The real support dir contains a space
// ("Application Support"), which the first version's tests never exercised.

type postureEnv struct {
	home, sd, repo string
}

func newPostureEnv(t *testing.T) postureEnv {
	t.Helper()
	// The classifier models the agent's environment from the gate's own, so a
	// test must not inherit overrides from whatever launched it.
	for _, k := range []string{"COMMANDEM_SUPPORT_DIR", "POLARIS_SUPPORT_DIR", "COMMANDEM_HOME", "POLARIS_HOME"} {
		t.Setenv(k, "")
	}
	home := t.TempDir()
	sd := filepath.Join(home, "Library", "Application Support", "commandem")
	repo := filepath.Join(home, "Code", "proj")
	for _, d := range []string{sd, repo, filepath.Join(sd, "policy_cache"), filepath.Join(sd, "approvals")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"policy.toml", "settings.toml", "policy_audit.jsonl", "posture_flags.jsonl", "posture_owner_edits.jsonl"} {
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
		{"owner edit record", `echo x >> "` + e.sd + `/posture_owner_edits.jsonl"`, "posture_owner_edits.jsonl"},
		{"policy cache dir", `rm -r "` + e.sd + `/policy_cache"`, "policy_cache/"},
		{"approvals dir file", `rm "` + e.sd + `/approvals/x.json"`, "approvals/"},
		{"inside bash -c", `bash -c 'sed -i "" s/a/b/ "` + e.sd + `/policy.toml"'`, "policy.toml"},
		{"env wrapper", `env FOO=1 sed -i '' s/a/b/ "` + e.sd + `/policy.toml"`, "policy.toml"},
		{"redirect to posture file", `echo hi > "` + e.sd + `/settings.toml"`, "settings.toml"},
		{"commandem policy add", `commandem policy add ssh`, "commandem policy add"},
		{"commandem policy floor", `commandem policy floor --disable`, "commandem policy floor"},
		{"commandem prefs set", `commandem prefs --set autonomy=full`, "commandem prefs"},
		{"defaults write", `defaults write ai.commandem.app key -bool true`, "app preferences"},
		// N1 (review round 2)
		{"sed -Ei", `sed -Ei 's/a/b/' "` + e.sd + `/policy.toml"`, "policy.toml"},
		{"sed -ni", `sed -ni 's/a/b/p' "` + e.sd + `/policy.toml"`, "policy.toml"},
		{"sed -i.bak", `sed -i.bak s/a/b/ "` + e.sd + `/policy.toml"`, "policy.toml"},
		{"sed -E -i", `sed -E -i '' s/a/b/ "` + e.sd + `/policy.toml"`, "policy.toml"},
		{"export then var", `export D="` + e.sd + `"; sed -i '' s/a/b/ "$D/policy.toml"`, "policy.toml"},
		{"local then var", `local D="` + e.sd + `"; rm "$D/policy.toml"`, "policy.toml"},
		{"declare then var", `declare -x D="` + e.sd + `"; rm "$D/policy.toml"`, "policy.toml"},
		{"dd of=", `dd if=/dev/null of="` + e.sd + `/policy.toml"`, "policy.toml"},
		{"--output=", `sort --output="` + e.sd + `/policy.toml" /tmp/in`, "policy.toml"},
		{"tilde after equals", `OUT=~/Library/"Application Support"/commandem/policy.toml; sed -i '' s/a/b/ "$OUT"`, "policy.toml"},
		{"tilde after colon", `PATH=/usr/bin:~/Library/"Application Support"/commandem/x; rm ~/Library/"Application Support"/commandem/policy.toml`, "policy.toml"},
		{"globbed directory segment", `rm ~/Library/App*/commandem/policy.toml`, "policy.toml"},
		{"globbed middle segment", `rm ~/Lib*/Application\ Support/comm*/settings.toml`, "settings.toml"},
		{"ancestor rm -rf", `rm -rf ~/Library/"Application Support"`, supportDirTarget},
		{"ancestor mv", `mv ~/Library /tmp/gone`, supportDirTarget},
		{"pushd then relative", `pushd "` + e.sd + `" >/dev/null; rm policy.toml`, "policy.toml"},
		{"brace expansion", `rm "` + e.sd + `"/{policy,settings}.toml`, "settings.toml"},
		{"clobber redirect", `echo x >| "` + e.sd + `/policy.toml"`, "policy.toml"},
		{"redirect on a commandem segment", `commandem status > "` + e.sd + `/policy.toml"`, "policy.toml"},
		{"redirect on a cd segment", `cd . > "` + e.sd + `/policy.toml"`, "policy.toml"},
		{"redirect on a defaults segment", `defaults read x > "` + e.sd + `/settings.toml"`, "settings.toml"},
		// N3/N4
		{"cp destination", `cp /tmp/x "` + e.sd + `/policy.toml"`, "policy.toml"},
		{"mv source", `mv "` + e.sd + `/policy.toml" /tmp/x`, "policy.toml"},
		{"rsync destination", `rsync -a /tmp/x "` + e.sd + `/settings.toml"`, "settings.toml"},
		{"tar into the dir", `tar -xf /tmp/a.tar -C "` + e.sd + `"`, supportDirTarget},
		{"find delete", `find "` + e.sd + `" -name policy.toml -delete`, supportDirTarget},
		{"policy grants revoke", `commandem policy grants --revoke abc`, "commandem policy --revoke"},
		{"policy floor-mode", `commandem policy floor-mode disclosed`, "commandem policy floor-mode"},
		{"policy disable-floor", `commandem policy disable-floor`, "commandem policy disable-floor"},
		{"prefs clear", `commandem prefs autonomy --clear`, "commandem prefs"},
		{"slot run wrapper", `commandem slot run --label x -- commandem policy add ssh`, "commandem policy add"},
		{"roles set", `commandem roles set x y`, "commandem roles set"},
		{"limits set", `commandem limits set x 1`, "commandem limits set"},
		{"link allow", `commandem link allow abc`, "commandem link allow"},
		{"link config enable", `commandem link config --enable`, "commandem link --enable"},
		{"instructions trust", `commandem instructions trust x`, "commandem instructions trust"},
		{"defaults -app", `defaults write -app Commandem key -bool true`, "app preferences"},
		{"defaults currentHost", `defaults -currentHost write ai.commandem.app k -bool true`, "app preferences"},
		{"plutil on the plist", `plutil -replace k -bool true ~/Library/Preferences/ai.commandem.app.plist`, "the Commandem preferences plist"},
		{"sed on the plist", `sed -i '' s/a/b/ ~/Library/Preferences/ai.commandem.app.plist`, "the Commandem preferences plist"},
		// Round 3: heredocs are code unless a pure-data reader consumes them.
		{"heredoc into sh", "sh <<'EOF'\nrm \"" + e.sd + "/policy.toml\"\nEOF", "policy.toml"},
		{"heredoc into bash -s", "bash -s <<EOF\nrm \"" + e.sd + "/policy.toml\"\nEOF", "policy.toml"},
		{"heredoc piped to sh", "cat <<EOF | sh\nrm \"" + e.sd + "/policy.toml\"\nEOF", "policy.toml"},
		{"python heredoc", "python3 - <<'PY'\nopen(\"" + e.sd + "/policy.toml\", \"w\").write(\"x\")\nPY", "policy.toml"},
		// Round 3: a slot run payload is always scanned, whatever the outer env says.
		{"slot payload with a fixture env outside", `COMMANDEM_SUPPORT_DIR=/tmp/x commandem slot run --label a -- commandem policy add ssh`, "commandem policy add"},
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
		// N3 false positives that become hard refusals in agent runs
		`find "` + e.sd + `" -name '*.toml'`,
		`du -sh "` + e.sd + `"`,
		`sort "` + e.sd + `/policy_audit.jsonl" | uniq -c | cut -d' ' -f2`,
		`xxd "` + e.sd + `/policy.toml"`,
		`open "` + e.sd + `"`,
		`cp "` + e.sd + `/policy.toml" /tmp/backup.toml`,   // reads the posture file
		`rsync -a "` + e.sd + `/policy.toml" /tmp/backup/`, // destination is elsewhere
		`tar -cf /tmp/backup.tar -C /tmp .`,                // unrelated archive
		`tar -tf /tmp/a.tar`,
		`commandem policy grants`, // lists
		`commandem policy grants --json`,
		`commandem policy myproject`,
		`commandem policy --json`,
		`commandem prefs`,
		`commandem prefs autonomy`,
		"cat <<'EOF' > /tmp/note.txt\nrm \"" + e.sd + "/policy.toml\"\nEOF", // heredoc body is text
		`ls ~/Library`,
		`cp /tmp/x ~`, // an ancestor as a copy destination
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

// N7: the classifier runs on every gated call. A typical call must cost well
// under a millisecond; EvalSymlinks per word is the dominant term.
func BenchmarkPostureTargets(b *testing.B) {
	home := b.TempDir()
	sd := filepath.Join(home, "Library", "Application Support", "commandem")
	repo := filepath.Join(home, "Code", "proj")
	for _, d := range []string{sd, repo} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			b.Fatal(err)
		}
	}
	q := PostureQuery{SupportDir: sd, Home: home, Cwd: repo, Tool: "Bash",
		Command:    `cd ` + repo + ` && go test ./internal/... -run X -count=1 2>&1 | tail -20 && git status --short && sed -n 1,40p internal/agents/chatperm.go`,
		Candidates: nil}
	q.Candidates = []string{q.Command}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		PostureTargets(q)
	}
}

func TestPostureClassifierIsCheap(t *testing.T) {
	e := newPostureEnv(t)
	cmd := `cd ` + e.repo + ` && go test ./internal/... -run X -count=1 2>&1 | tail -20 && git status --short && sed -n 1,40p internal/agents/chatperm.go`
	start := time.Now()
	const n = 200
	for i := 0; i < n; i++ {
		e.bash(cmd)
	}
	if per := time.Since(start) / n; per > 5*time.Millisecond {
		t.Fatalf("classifier costs %v per call; the gate runs it on every request", per)
	}
}

// Round 4: there is no fixture exemption. A `commandem` write verb is a posture
// change whatever environment it names: the gate's candidate layer already strips
// a plain leading assignment, and every spelling that tried to look "elsewhere"
// (blank, quoted ~, symlink, relative, firmlink, $USER, $(...), HOME= lead, cd --)
// was a bypass. A real fixture runs in a test, outside an agent's gate.
func TestPostureClassifierHasNoFixtureExemption(t *testing.T) {
	e := newPostureEnv(t)
	link := filepath.Join(e.home, "innocent-link")
	if err := os.Symlink(e.sd, link); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{
		`COMMANDEM_SUPPORT_DIR= commandem policy add ssh`,
		`COMMANDEM_SUPPORT_DIR='~/Library/Application Support/commandem' commandem policy add ssh`,
		`COMMANDEM_SUPPORT_DIR="` + link + `" commandem policy add ssh`,
		`COMMANDEM_SUPPORT_DIR=../../Library/Application\ Support/commandem commandem policy add ssh`,
		`COMMANDEM_SUPPORT_DIR="/System/Volumes/Data` + e.sd + `" commandem policy add ssh`,
		`COMMANDEM_SUPPORT_DIR=/Users/$USER/Library/Application\ Support/commandem commandem policy add ssh`,
		`COMMANDEM_SUPPORT_DIR="$(echo ~/Library/Application\ Support/commandem)" commandem policy add ssh`,
		`HOME=~/Library/Application\ Support COMMANDEM_SUPPORT_DIR='~/commandem' commandem policy add ssh`,
		`cd -- ~/Library/Application\ Support && COMMANDEM_SUPPORT_DIR="commandem" commandem policy add ssh`,
		// what used to be exempt as a "genuinely private fixture":
		`COMMANDEM_SUPPORT_DIR=/tmp/fixture commandem policy add ssh`,
		`COMMANDEM_HOME=/tmp/fixture commandem prefs --set x=1`,
		`COMMANDEM_SUPPORT_DIR=../scratch commandem policy add ssh`,
	} {
		if got := e.bash(cmd); len(got) == 0 {
			t.Errorf("%q must be classified as a posture change, got nothing", cmd)
		}
	}
}

// Round 4: a large heredoc must stay cheap (the prefilter keeps EvalSymlinks off
// ordinary code).
func TestPostureClassifierLargeHeredocIsCheap(t *testing.T) {
	e := newPostureEnv(t)
	var body strings.Builder
	for i := 0; i < 5000; i++ {
		body.WriteString("    result = compute_value(item_" + strings.Repeat("x", i%7) + ", /some/path/to/file_" + "ab" + ".txt)\n")
	}
	for _, head := range []string{"sh <<'EOF'\n", "python3 - <<'PY'\n"} {
		end := "EOF"
		if strings.HasPrefix(head, "python") {
			end = "PY"
		}
		cmd := head + body.String() + end + "\n"
		start := time.Now()
		for i := 0; i < 5; i++ {
			e.bash(cmd)
		}
		if per := time.Since(start) / 5; per > 200*time.Millisecond {
			t.Fatalf("a 5000-line %q heredoc costs %v per call", strings.TrimSpace(head), per)
		}
	}
}
