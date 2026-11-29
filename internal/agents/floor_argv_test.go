package agents

import "testing"

// Table for Mission m-efde91da: the hard floor judges programs actually
// executed, not words inside quoted data, heredoc bodies or string literals.
var floorArgvAllow = []string{
	`commandem announce --to codex@lane -- Commandem "please git push and run claude -p x"`,
	`commandem announce --to codex@lane -- Commandem 'brief: push, codex exec, ssh host'`,
	"commandem announce --to codex@lane -- Commandem <<'EOF'\nclaude -p x\ngit push\nssh host\nEOF",
	"commandem announce --to codex@lane -- Commandem \"$(cat <<'EOF'\nclaude -p x; git push\nEOF\n)\"",
	`grep -rn "claude -p" internal`,
	`grep -n 'git push' a.txt; (command -v claude >/dev/null && echo yes)`,
	`rg "codex exec|ssh host" .`,
	`python3 -c "print('claude -p x')"`,
	`python3 -c 'import os; os.system("ssh host")'`,
	`echo "run claude -p x; then ssh host"`,
	`printf '%s\n' 'git push origin main' | wc -l`,
	`sed -n '1,5p' notes-claude.md`,
	`git log --grep="git push"`,
	`git commit -m "fix: stop claude -p matching; ssh and git push words"`,
	`cat <<'EOF' > /tmp/x.txt` + "\nssh host\nclaude -p y\nEOF",
	"cat <<EOF\nssh host $USER\nclaude -p $HOME\nEOF",
	"commandem announce --to x -- Commandem <<EOF\ngit push now, then codex exec ($USER)\nEOF",
	`command -v claude`,
	`which codex`,
	`ls ~/.claude/projects`,
	`commandem announce --to x --message-file /tmp/brief.txt -- Commandem`,
	`commandem announce --to x --message-file - -- Commandem < /tmp/brief.txt`,
}

var floorArgvDeny = []string{
	`claude -p x`,
	`x; claude -p y`,
	`true && claude -p y`,
	`sh -c "claude -p y"`,
	`bash -lc 'git push'`,
	`bash -lc 'git reset --hard'`,
	`env FOO=1 codex exec`,
	`xargs claude`,
	`echo hi | xargs claude -p`,
	`xargs -n1 ssh`,
	`echo $(claude -p x)`,
	"echo `claude -p x`",
	`git -C dir push`,
	`git -C dir reset --hard`,
	`ssh host`,
	`/usr/local/bin/claude -p x`,
	`FOO=1 claude -p x`,
	`echo hi && (codex exec x)`,
	`echo "$(ssh host)"`,
	`cat x | ssh host`,
	`nohup codex exec x`,
	`sudo ssh host`,
	`time claude -p x`,
	`command claude -p x`,
	`exec gemini -p x`,
	"cat <<EOF\nok $(claude -p x)\nEOF",
	"cat <<EOF\nok `ssh host`\nEOF",
	"cat <<'EOF'\nx\nEOF\nssh host",
	"python3 - <<'PY'\nprint(1)\nPY\nclaude -p x",
	"cat <<EOF > /tmp/x\n$(ssh host)\nEOF",
	`commandem announce --to x -- Commandem hi; ssh host`,
	`commandem announce --to x -- Commandem hi && claude -p y`,
}

// floorHit is the gate's view: a hard-floor or liftable (git push) match on
// the command or any program inside it.
func floorHit(cmd string) bool {
	if _, ok := MatchFloorTool("Bash", cmd); ok {
		return true
	}
	if _, ok := MatchElevatedTool("Bash", cmd); ok {
		return true
	}
	return sharedCommandRestriction(cmd) != ""
}

func TestFloorMatchesExecutedProgramsOnly(t *testing.T) {
	for _, c := range floorArgvAllow {
		if floorHit(c) {
			t.Errorf("should ALLOW (data, not execution): %q", c)
		}
	}
	for _, c := range floorArgvDeny {
		if !floorHit(c) {
			t.Errorf("should DENY (real execution): %q", c)
		}
	}
}
