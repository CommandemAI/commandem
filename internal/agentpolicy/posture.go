package agentpolicy

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Posture files (Mission m-9f0d252a step 1, owner decision 2026-12-04): the
// support-dir files that say what an agent may do, and the evidence of what it
// did. An agent with an ordinary write tool or a shell can rewrite or erase
// them, so a call that changes one is never silent: in Full access it is
// allowed but journaled with cause gate_control and flagged on the Bridge until
// the owner dismisses it; in every other mode it asks.
//
// This classifier is a TRIPWIRE, not a boundary. It reads shell words (quotes,
// backslash escapes, ~, $VAR and simple assignments, cd, globs, case) but it is
// not a shell: an indirect spelling (a script that edits the file, an encoded
// path) can slip past, and a same-user process outside any agent tool call can
// edit the files freely. It only classifies; the gate applies it.
var PostureFiles = []string{
	"policy.toml",
	"settings.toml",
	"permissions.json",
	"owner-present-permissions.json",
	"policy_audit.jsonl",
	"posture_flags.jsonl",
}

// PostureDirs are support-dir subdirectories whose contents are posture state.
var PostureDirs = []string{"policy_cache", "approvals"}

// supportDirTarget names a call aimed at the support dir itself (mv, rm -rf).
const supportDirTarget = "the Commandem support directory"

// PostureQuery is one tool call to classify.
type PostureQuery struct {
	SupportDir string
	Home       string   // for ~ and $HOME; "" reads $HOME
	Cwd        string   // the call's working directory; "" = unknown
	Tool       string   // hook tool name
	FilePath   string   // target of a file tool, "" otherwise
	Command    string   // raw Bash command
	Candidates []string // the gate's shell segments and bodies for this command
}

// writeTools are the file tools that change their target. Read, Glob and Grep
// do not and are never classified.
var writeTools = map[string]bool{"Write": true, "Edit": true, "MultiEdit": true, "NotebookEdit": true}

// readOnlyPrograms never mutate their file arguments (absent a redirect).
var readOnlyPrograms = map[string]bool{
	"cat": true, "head": true, "tail": true, "less": true, "more": true, "grep": true,
	"rg": true, "egrep": true, "fgrep": true, "ls": true, "wc": true, "diff": true,
	"stat": true, "jq": true, "file": true, "cmp": true, "sha256sum": true,
	"shasum": true, "md5": true, "nl": true, "bat": true, "tree": true, "echo": true,
	"printf": true, "test": true, "[": true, "cd": true, "pwd": true, "true": true,
}

type matcher struct {
	sd, sdReal string // lowercased support dir and its resolved form
	sdOrig     string // the support dir as given
	home       string
}

func lowerClean(p string) string { return strings.ToLower(filepath.Clean(p)) }

func newMatcher(q PostureQuery) matcher {
	m := matcher{sd: lowerClean(q.SupportDir), sdOrig: filepath.Clean(q.SupportDir), home: q.Home}
	m.sdReal = m.sd
	if real, err := filepath.EvalSymlinks(q.SupportDir); err == nil {
		m.sdReal = lowerClean(real)
	}
	if m.home == "" {
		m.home = os.Getenv("HOME")
	}
	return m
}

// PostureTargets lists what a call would change among the posture files and
// state (file base names, directory names, the support dir itself, or a
// Commandem verb that edits posture), sorted. Empty means not a posture call.
func PostureTargets(q PostureQuery) []string {
	found := map[string]bool{}
	m := newMatcher(q)
	if writeTools[q.Tool] && q.FilePath != "" {
		for _, t := range m.targetsOf(q.FilePath, q.Cwd, false) {
			found[t] = true
		}
	}
	if q.Tool == "Bash" {
		seen := map[string]bool{}
		for _, cmd := range append([]string{q.Command}, q.Candidates...) {
			if strings.TrimSpace(cmd) == "" || seen[cmd] {
				continue
			}
			seen[cmd] = true
			m.scan(cmd, q.Cwd, found, 0)
		}
	}
	out := make([]string, 0, len(found))
	for name := range found {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// targetsOf resolves one path-like word and returns the posture names it hits.
func (m matcher) targetsOf(word, cwd string, glob bool) []string {
	if word == "" {
		return nil
	}
	p := word
	if !filepath.IsAbs(p) {
		if cwd == "" {
			// Unknown directory: a bare posture file name is still suspect.
			if !strings.ContainsAny(p, `/\`) {
				return m.matchUnder(m.sd, p, glob)
			}
			return nil
		}
		p = filepath.Join(cwd, p)
	}
	cands := []string{lowerClean(p)}
	if real, err := filepath.EvalSymlinks(p); err == nil {
		cands = append(cands, lowerClean(real))
	} else if real, err := filepath.EvalSymlinks(filepath.Dir(p)); err == nil {
		cands = append(cands, lowerClean(filepath.Join(real, filepath.Base(p))))
	}
	var out []string
	for _, c := range cands {
		for _, sd := range []string{m.sd, m.sdReal} {
			out = append(out, m.matchUnder(sd, c, glob)...)
		}
	}
	return out
}

// matchUnder reports posture hits for the lowercased absolute path (or bare
// name, when abs is not rooted) c relative to the lowercased support dir sd.
func (m matcher) matchUnder(sd, c string, glob bool) []string {
	var out []string
	if !filepath.IsAbs(c) { // bare name against the support dir
		c = filepath.Join(sd, strings.ToLower(c))
	}
	if c == sd {
		return []string{supportDirTarget}
	}
	dir, base := filepath.Dir(c), filepath.Base(c)
	if dir == sd {
		for _, name := range PostureFiles {
			if hitName(base, name, glob) {
				out = append(out, name)
			}
		}
		for _, name := range PostureDirs {
			if hitName(base, name, glob) {
				out = append(out, name+"/")
			}
		}
		return out
	}
	for _, name := range PostureDirs {
		if strings.HasPrefix(c, sd+string(filepath.Separator)+name+string(filepath.Separator)) {
			out = append(out, name+"/")
		}
	}
	return out
}

func hitName(base, name string, glob bool) bool {
	if !glob {
		return base == name
	}
	ok, _ := filepath.Match(base, name)
	return ok
}

// word is one shell word after quote, escape and variable processing.
type word struct {
	text string
	glob bool // an unquoted glob metacharacter was present
	op   bool // a redirection operator, not an argument
}

func (m matcher) scan(cmd, cwd string, found map[string]bool, depth int) {
	if depth > 3 {
		return
	}
	vars := map[string]string{}
	var segs [][]word
	// Assignments made earlier in the command change later expansions; settle
	// them over a few passes.
	for pass := 0; pass < 3; pass++ {
		segs = m.segments(cmd, vars)
		changed := false
		for _, seg := range segs {
			for len(seg) > 0 && isAssign(seg[0]) {
				k, v, _ := strings.Cut(seg[0].text, "=")
				if vars[k] != v {
					vars[k], changed = v, true
				}
				seg = seg[1:]
			}
		}
		if !changed {
			break
		}
	}
	for _, seg := range segs {
		for len(seg) > 0 && isAssign(seg[0]) {
			seg = seg[1:]
		}
		if len(seg) == 0 {
			continue
		}
		prog := filepath.Base(seg[0].text)
		args := seg[1:]
		// Wrappers that run the next word.
		for (prog == "env" || prog == "sudo" || prog == "command" || prog == "exec" ||
			prog == "nohup" || prog == "time" || prog == "nice") && len(args) > 0 {
			for len(args) > 0 && (strings.HasPrefix(args[0].text, "-") || isAssign(args[0])) {
				args = args[1:]
			}
			if len(args) == 0 {
				break
			}
			prog, args = filepath.Base(args[0].text), args[1:]
		}
		switch prog {
		case "cd":
			if len(args) > 0 {
				if filepath.IsAbs(args[0].text) {
					cwd = args[0].text
				} else if cwd != "" {
					cwd = filepath.Join(cwd, args[0].text)
				}
			}
			continue
		case "bash", "sh", "zsh", "dash", "ksh":
			for i, a := range args {
				if a.text == "-c" && i+1 < len(args) {
					m.scan(args[i+1].text, cwd, found, depth+1)
				}
			}
		case "commandem":
			if v := commandemPostureVerb(args); v != "" {
				found[v] = true
			}
			continue
		case "defaults":
			if len(args) >= 2 && (args[0].text == "write" || args[0].text == "delete" || args[0].text == "import") &&
				strings.Contains(strings.ToLower(args[1].text), "commandem") {
				found["app preferences (defaults "+args[0].text+")"] = true
			}
			continue
		}
		// Redirection targets always count: `> policy.toml` truncates it.
		for i, a := range args {
			if a.op && i+1 < len(args) {
				for _, t := range m.targetsOf(args[i+1].text, cwd, args[i+1].glob) {
					found[t] = true
				}
			}
		}
		if readOnlyProgram(prog, args) {
			continue
		}
		for _, a := range args {
			if a.op {
				continue
			}
			for _, t := range m.targetsOf(a.text, cwd, a.glob) {
				found[t] = true
			}
		}
	}
}

func readOnlyProgram(prog string, args []word) bool {
	if readOnlyPrograms[prog] {
		return true
	}
	if prog == "sed" || prog == "awk" || prog == "perl" {
		for _, a := range args {
			if strings.HasPrefix(a.text, "-i") || strings.HasPrefix(a.text, "--in-place") || strings.HasPrefix(a.text, "-I") {
				return false
			}
		}
		return prog == "sed" || prog == "awk"
	}
	return false
}

// commandemPostureVerb names a `commandem` invocation that edits posture:
// policy changes, preference writes and grant changes. Read verbs are not.
func commandemPostureVerb(args []word) string {
	var plain []string
	for _, a := range args {
		if !a.op {
			plain = append(plain, a.text)
		}
	}
	if len(plain) == 0 {
		return ""
	}
	switch plain[0] {
	case "policy":
		if len(plain) > 1 {
			switch plain[1] {
			case "ls", "list", "test", "show", "audit", "help", "--help", "-h":
				return ""
			}
			return "commandem policy " + plain[1]
		}
	case "prefs", "preferences", "config":
		for _, a := range plain[1:] {
			if a == "--set" || strings.HasPrefix(a, "--set=") || a == "--unset" || a == "--reset" {
				return "commandem " + plain[0] + " --set"
			}
		}
	case "grant", "grants", "permissions":
		if len(plain) > 1 {
			switch plain[1] {
			case "ls", "list", "show", "help", "--help", "-h":
				return ""
			}
			return "commandem " + plain[0] + " " + plain[1]
		}
	}
	return ""
}

func isAssign(w word) bool {
	i := strings.Index(w.text, "=")
	if i <= 0 || w.op {
		return false
	}
	for j, r := range w.text[:i] {
		if !(r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (j > 0 && r >= '0' && r <= '9')) {
			return false
		}
	}
	return true
}

// segments tokenizes cmd into command segments of words: quotes and escapes
// resolved, ~ and $VAR expanded (vars holds assignments seen so far and is
// updated by the caller), separators and redirections split out.
func (m matcher) segments(cmd string, vars map[string]string) [][]word {
	var segs [][]word
	var cur []word
	var buf strings.Builder
	has, glob := false, false
	flush := func() {
		if has {
			cur = append(cur, word{text: buf.String(), glob: glob})
		}
		buf.Reset()
		has, glob = false, false
	}
	endSeg := func() {
		flush()
		if len(cur) > 0 {
			segs = append(segs, cur)
		}
		cur = nil
	}
	rs := []rune(cmd)
	expand := func(i int) (string, int) { // rs[i] == '$'; returns text and chars consumed
		j := i + 1
		if j < len(rs) && rs[j] == '{' {
			k := j + 1
			for k < len(rs) && rs[k] != '}' {
				k++
			}
			return m.lookup(string(rs[j+1:k]), vars), k - i + 1
		}
		k := j
		for k < len(rs) && (rs[k] == '_' || rs[k] >= 'a' && rs[k] <= 'z' || rs[k] >= 'A' && rs[k] <= 'Z' || k > j && rs[k] >= '0' && rs[k] <= '9') {
			k++
		}
		if k == j {
			return "$", 1
		}
		return m.lookup(string(rs[j:k]), vars), k - i
	}
	for i := 0; i < len(rs); i++ {
		c := rs[i]
		switch {
		case c == '\\' && i+1 < len(rs):
			i++
			buf.WriteRune(rs[i])
			has = true
		case c == '\'':
			has = true
			for i++; i < len(rs) && rs[i] != '\''; i++ {
				buf.WriteRune(rs[i])
			}
		case c == '"':
			has = true
			for i++; i < len(rs) && rs[i] != '"'; i++ {
				switch {
				case rs[i] == '\\' && i+1 < len(rs) && strings.ContainsRune("\"\\$`", rs[i+1]):
					i++
					buf.WriteRune(rs[i])
				case rs[i] == '$':
					s, n := expand(i)
					buf.WriteString(s)
					i += n - 1
				default:
					buf.WriteRune(rs[i])
				}
			}
		case c == '$' && i+1 < len(rs) && rs[i+1] == '(':
			endSeg()
			i++
		case c == '$':
			s, n := expand(i)
			buf.WriteString(s)
			has = true
			i += n - 1
		case c == '~' && !has && (i+1 >= len(rs) || rs[i+1] == '/' || rs[i+1] == ' '):
			buf.WriteString(m.home)
			has = true
		case c == '>' || c == '<':
			// A file-descriptor number right before the operator is not a word.
			if has && onlyDigits(buf.String()) {
				buf.Reset()
				has = false
			}
			flush()
			for i+1 < len(rs) && (rs[i+1] == '>' || rs[i+1] == '&') {
				i++
			}
			cur = append(cur, word{text: string(c), op: c == '>'})
			if c == '<' {
				cur = cur[:len(cur)-1] // an input redirect changes nothing
				// swallow its target so it is not read as an argument
				for i+1 < len(rs) && rs[i+1] == ' ' {
					i++
				}
				for i+1 < len(rs) && rs[i+1] != ' ' && rs[i+1] != ';' && rs[i+1] != '&' && rs[i+1] != '|' {
					i++
				}
			}
		case c == ';' || c == '&' || c == '|' || c == '\n' || c == '(' || c == ')' || c == '`':
			endSeg()
		case c == ' ' || c == '\t':
			flush()
		case c == '*' || c == '?' || c == '[':
			glob = true
			buf.WriteRune(c)
			has = true
		default:
			buf.WriteRune(c)
			has = true
		}
	}
	endSeg()
	return segs
}

func onlyDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func (m matcher) lookup(name string, vars map[string]string) string {
	if v, ok := vars[name]; ok {
		return v
	}
	switch name {
	case "HOME":
		return m.home
	case "COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR":
		if v := os.Getenv(name); v != "" {
			return v
		}
		return m.sdOriginal()
	}
	return ""
}

// sdOriginal returns the support dir in its original case.
func (m matcher) sdOriginal() string { return m.sdOrig }
