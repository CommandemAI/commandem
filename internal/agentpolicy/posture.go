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
// allowed but journaled with cause gate_control and recorded in
// posture_flags.jsonl (a Bridge reader for those records is not built yet); in
// every other mode it asks.
//
// This classifier is a TRIPWIRE, not a boundary. It reads shell words (quotes,
// backslash escapes, ~, $VAR and simple assignments including export/local/
// declare, cd/pushd, brace expansion, globs, heredoc bodies, case) but it is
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
	"posture_owner_edits.jsonl",
	// The YOLO grant record (package YO-1). A record, never authority, but a
	// write to it from an agent's tool call is still a posture call.
	"yolo_grants.json",
}

// PostureDirs are support-dir subdirectories whose contents are posture state.
var PostureDirs = []string{"policy_cache", "approvals", "policy_backups", "projects"}

const (
	// supportDirTarget names a call aimed at the support dir itself or one of
	// its ancestors (mv, rm -rf).
	supportDirTarget = "the Commandem support directory"
	// prefsPlistTarget names the app's preferences plist.
	prefsPlistTarget = "the Commandem preferences plist"
)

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
	"printf": true, "test": true, "[": true, "[[": true, "cd": true, "pwd": true, "true": true,
	"du": true, "cut": true, "uniq": true, "open": true, "od": true, "hexdump": true,
	"strings": true, "realpath": true, "readlink": true, "basename": true, "dirname": true,
	"which": true, "type": true, "tac": true, "rev": true, "column": true, "fold": true,
	"expand": true, "paste": true, "join": true, "comm": true, "fmt": true, "pr": true,
	"ps": true, "date": true, "id": true, "whoami": true, "wc -l": true, "md5sum": true,
	"sha1sum": true, "sha512sum": true, "cksum": true, "ls -l": true, "fd": true, "ag": true, "ack": true,
}

// destructivePrograms may remove or replace a directory they are pointed at; an
// ANCESTOR of the support dir is only a posture target for these.
var destructivePrograms = map[string]bool{
	"rm": true, "mv": true, "rmdir": true, "rsync": true, "shred": true, "unlink": true,
	"trash": true, "find": true, "ln": true,
}

type matcher struct {
	sd, sdReal string   // lowercased support dir and its resolved form
	sdOrig     string   // the support dir as given
	ancestors  []string // lowercased proper ancestors of both forms (not "/")
	home       string
	evalCache  map[string]evalResult // EvalSymlinks results for this call
}

type evalResult struct {
	real string
	err  error
}

// eval is filepath.EvalSymlinks, memoized for the life of one classification: a
// large heredoc repeats the same few paths thousands of times.
func (m matcher) eval(p string) (string, error) {
	if r, ok := m.evalCache[p]; ok {
		return r.real, r.err
	}
	real, err := filepath.EvalSymlinks(p)
	m.evalCache[p] = evalResult{real, err}
	return real, err
}

func lowerClean(p string) string { return strings.ToLower(filepath.Clean(p)) }

func newMatcher(q PostureQuery) matcher {
	m := matcher{sd: lowerClean(q.SupportDir), sdOrig: filepath.Clean(q.SupportDir), home: q.Home, evalCache: map[string]evalResult{}}
	m.sdReal = m.sd
	if real, err := filepath.EvalSymlinks(q.SupportDir); err == nil {
		m.sdReal = lowerClean(real)
	}
	if m.home == "" {
		m.home = os.Getenv("HOME")
	}
	seen := map[string]bool{}
	for _, base := range []string{m.sd, m.sdReal} {
		for d := filepath.Dir(base); d != "/" && d != "." && d != filepath.Dir(d); d = filepath.Dir(d) {
			if !seen[d] {
				seen[d] = true
				m.ancestors = append(m.ancestors, d)
			}
		}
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
		for _, t := range m.targetsOf(q.FilePath, q.Cwd, false, true) {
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
// destructive says the program may remove or replace what it is pointed at
// (an ancestor of the support dir only counts then).
func (m matcher) targetsOf(word, cwd string, glob, destructive bool) []string {
	if word == "" {
		return nil
	}
	p := word
	if !filepath.IsAbs(p) {
		if cwd == "" {
			// Unknown directory: a bare posture file name is still suspect.
			if !strings.ContainsAny(p, `/\`) && !glob {
				return m.matchUnder(m.sd, p, false)
			}
			return nil
		}
		p = filepath.Join(cwd, p)
	}
	if glob || strings.ContainsAny(p, "*?[") {
		return m.globTargets(lowerClean(p), destructive)
	}
	cands := []string{lowerClean(p)}
	if real, err := m.eval(p); err == nil {
		cands = append(cands, lowerClean(real))
	} else if real, err := m.eval(filepath.Dir(p)); err == nil {
		cands = append(cands, lowerClean(filepath.Join(real, filepath.Base(p))))
	}
	var out []string
	for _, c := range cands {
		for _, sd := range []string{m.sd, m.sdReal} {
			out = append(out, m.matchUnder(sd, c, false)...)
		}
		if strings.Contains(c, "/library/preferences/") && strings.Contains(filepath.Base(c), "commandem") &&
			strings.HasSuffix(c, ".plist") {
			out = append(out, prefsPlistTarget)
		}
		if destructive {
			for _, a := range m.ancestors {
				if c == a {
					out = append(out, supportDirTarget)
				}
			}
		}
	}
	return out
}

// globTargets matches a lowercased absolute glob pattern against every posture
// path, segment by segment, so a glob in a directory name
// (~/Library/App*/commandem/policy.toml) is seen even when nothing exists.
func (m matcher) globTargets(pattern string, destructive bool) []string {
	var out []string
	for _, sd := range []string{m.sd, m.sdReal} {
		if globPathMatch(pattern, sd) {
			out = append(out, supportDirTarget)
		}
		for _, name := range PostureFiles {
			if globPathMatch(pattern, filepath.Join(sd, name)) {
				out = append(out, name)
			}
		}
		for _, name := range PostureDirs {
			if globPathMatch(pattern, filepath.Join(sd, name)) {
				out = append(out, name+"/")
			}
		}
	}
	if destructive {
		for _, a := range m.ancestors {
			if globPathMatch(pattern, a) {
				out = append(out, supportDirTarget)
			}
		}
	}
	return out
}

func globPathMatch(pattern, target string) bool {
	ps, ts := strings.Split(pattern, "/"), strings.Split(target, "/")
	if len(ps) != len(ts) {
		return false
	}
	for i := range ps {
		if ok, _ := filepath.Match(ps[i], ts[i]); !ok {
			return false
		}
	}
	return true
}

// matchUnder reports posture hits for the lowercased path (or bare name, when
// not rooted) c relative to the lowercased support dir sd.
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
			if base == name {
				out = append(out, name)
			}
		}
		for _, name := range PostureDirs {
			if base == name {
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

// word is one shell word after quote, escape and variable processing.
type word struct {
	text string
	glob bool // an unquoted glob metacharacter was present
	op   bool // a redirection operator, not an argument
}

// assignBuiltins declare shell variables from NAME=value arguments.
var assignBuiltins = map[string]bool{"export": true, "local": true, "declare": true, "typeset": true, "readonly": true}

func (m matcher) scan(cmd, cwd string, found map[string]bool, depth int) {
	if depth > 3 {
		return
	}
	vars := map[string]string{}
	var segs [][]word
	var bodies []string
	// Assignments made earlier in the command change later expansions; settle
	// them over a few passes.
	for pass := 0; pass < 3; pass++ {
		segs, bodies = m.segments(cmd, vars)
		changed := false
		for _, seg := range segs {
			for len(seg) > 0 && isAssign(seg[0]) {
				k, v, _ := strings.Cut(seg[0].text, "=")
				if vars[k] != v {
					vars[k], changed = v, true
				}
				seg = seg[1:]
			}
			if len(seg) > 0 && assignBuiltins[filepath.Base(seg[0].text)] {
				for _, a := range seg[1:] {
					if isAssign(a) {
						k, v, _ := strings.Cut(a.text, "=")
						if vars[k] != v {
							vars[k], changed = v, true
						}
					}
				}
			}
		}
		if !changed {
			break
		}
	}
	for _, seg := range segs {
		m.scanSegment(seg, cwd, found, depth, &cwd)
	}
	// A heredoc fed to something that runs it (python, perl, a shell it was
	// piped into...) is code: any posture path it names counts.
	for _, body := range bodies {
		m.scan(body, cwd, found, depth+1) // as shell lines
		for _, tok := range bodyTokens(body) {
			tok = strings.ReplaceAll(strings.ReplaceAll(tok, "${HOME}", m.home), "$HOME", m.home)
			tok = m.expandTilde(tok)
			if !m.worthChecking(tok) {
				continue
			}
			for _, t := range m.targetsOf(tok, cwd, false, false) {
				found[t] = true
			}
		}
	}
}

// scanSegment classifies one command segment; cwd is updated through cwdOut
// when the segment is a cd/pushd.
func (m matcher) scanSegment(seg []word, cwd string, found map[string]bool, depth int, cwdOut *string) {
	for len(seg) > 0 && isAssign(seg[0]) {
		seg = seg[1:]
	}
	if len(seg) == 0 {
		return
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
			return
		}
		prog, args = filepath.Base(args[0].text), args[1:]
	}
	// Redirection targets always count, whatever the program: `> policy.toml`
	// truncates it, and `commandem x > policy.toml` too.
	for i, a := range args {
		if a.op && i+1 < len(args) {
			for _, t := range m.targetsOf(args[i+1].text, cwd, args[i+1].glob, false) {
				found[t] = true
			}
		}
	}
	switch prog {
	case "cd", "pushd":
		switch {
		case len(args) == 0 || args[0].text == "~":
			*cwdOut = m.home
		case filepath.IsAbs(args[0].text):
			*cwdOut = args[0].text
		case cwd != "":
			*cwdOut = filepath.Join(cwd, args[0].text)
		}
		return
	case "bash", "sh", "zsh", "dash", "ksh":
		for i, a := range args {
			if a.text == "-c" && i+1 < len(args) {
				m.scan(args[i+1].text, cwd, found, depth+1)
			}
		}
		return
	case "commandem":
		// A slot run payload is always scanned: the fixture exemption belongs to
		// the verb that was named, never to a command it runs.
		if len(args) > 1 && args[0].text == "slot" {
			for i, a := range args {
				if a.text == "--" && i+1 < len(args) {
					m.scanSegment(args[i+1:], cwd, found, depth+1, new(string))
					break
				}
			}
			return
		}
		if v := commandemPostureVerb(args); v != "" {
			found[v] = true
		}
		return
	case "defaults":
		if v := defaultsPostureWrite(args); v != "" {
			found[v] = true
		}
		return
	case "plutil", "PlistBuddy":
		if plistWrite(prog, args) {
			for _, a := range args {
				for _, t := range m.targetsOf(a.text, cwd, a.glob, false) {
					found[t] = true
				}
			}
		}
		return
	}
	if readOnlyProgram(prog, args) {
		return
	}
	for _, a := range writeTargets(prog, args) {
		for _, text := range expandBraces(a.text) {
			for _, t := range m.targetsOf(text, cwd, a.glob, destructivePrograms[prog]) {
				found[t] = true
			}
			// key=path arguments (dd of=..., --output=...).
			if i := strings.Index(text, "="); i > 0 && i+1 < len(text) {
				for _, t := range m.targetsOf(text[i+1:], cwd, a.glob, destructivePrograms[prog]) {
					found[t] = true
				}
			}
		}
	}
}

func (m matcher) expandTilde(v string) string {
	if v == "~" {
		return m.home
	}
	if strings.HasPrefix(v, "~/") {
		return filepath.Join(m.home, v[2:])
	}
	return v
}

// readOnlyProgram reports a program that does not change its file arguments.
func readOnlyProgram(prog string, args []word) bool {
	if readOnlyPrograms[prog] {
		return true
	}
	flag := func(f func(string) bool) bool {
		for _, a := range args {
			if !a.op && f(a.text) {
				return true
			}
		}
		return false
	}
	switch prog {
	case "sed", "perl", "ruby", "awk", "gawk":
		// In place: any short-flag cluster holding i (-i, -Ei, -ni, -pi, -i.bak,
		// -I) or --in-place; awk -i inplace.
		inPlace := flag(func(s string) bool {
			if strings.HasPrefix(s, "--") {
				return strings.HasPrefix(s, "--in-place")
			}
			if len(s) < 2 || s[0] != '-' {
				return false
			}
			cluster := s[1:]
			if i := strings.IndexAny(cluster, ".="); i >= 0 {
				cluster = cluster[:i]
			}
			return strings.ContainsAny(cluster, "iI")
		})
		return !inPlace
	case "find":
		return !flag(func(s string) bool {
			return s == "-delete" || s == "-exec" || s == "-execdir" || s == "-ok" || strings.HasPrefix(s, "-fprint") || s == "-okdir"
		})
	case "sort":
		return !flag(func(s string) bool {
			return s == "-o" || strings.HasPrefix(s, "-o") || strings.HasPrefix(s, "--output")
		})
	case "xxd":
		return !flag(func(s string) bool { return s == "-r" })
	case "tar":
		for _, a := range args {
			s := strings.TrimLeft(a.text, "-")
			if strings.ContainsAny(strings.SplitN(s, " ", 2)[0], "cxru") && len(a.text) > 0 && (a.text[0] == '-' || a == args[0]) {
				return false
			}
		}
		return true // list-only (-t)
	}
	return false
}

// writeTargets selects which arguments a write-capable program changes. cp,
// install and rsync change their destination; mv changes its sources too; tar
// changes -C and the created archive; everything else is assumed to change
// every path it is given.
func writeTargets(prog string, args []word) []word {
	var plain []word
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a.op {
			i++ // the redirect target was handled by the caller
			continue
		}
		plain = append(plain, a)
	}
	nonFlag := func() []word {
		var out []word
		for _, a := range plain {
			if !strings.HasPrefix(a.text, "-") || a.text == "-" {
				out = append(out, a)
			}
		}
		return out
	}
	switch prog {
	case "cp", "install", "rsync", "scp", "ln":
		// -t DIR / --target-directory=DIR name the destination explicitly.
		for i, a := range plain {
			if a.text == "-t" || a.text == "--target-directory" {
				if i+1 < len(plain) {
					return []word{plain[i+1]}
				}
			}
			if strings.HasPrefix(a.text, "--target-directory=") {
				return []word{{text: strings.TrimPrefix(a.text, "--target-directory="), glob: a.glob}}
			}
		}
		nf := nonFlag()
		if len(nf) == 0 {
			return nil
		}
		dest := []word{nf[len(nf)-1]}
		if prog == "rsync" {
			for _, a := range plain { // --remove-source-files deletes the sources
				if strings.HasPrefix(a.text, "--remove-source") {
					return nf
				}
			}
		}
		return dest
	case "tar":
		var out []word
		for i, a := range plain {
			switch {
			case (a.text == "-C" || a.text == "--directory") && i+1 < len(plain):
				out = append(out, plain[i+1])
			case strings.HasPrefix(a.text, "--directory="):
				out = append(out, word{text: strings.TrimPrefix(a.text, "--directory="), glob: a.glob})
			case (a.text == "-f" || a.text == "--file") && i+1 < len(plain):
				out = append(out, plain[i+1])
			case strings.HasPrefix(a.text, "--file="):
				out = append(out, word{text: strings.TrimPrefix(a.text, "--file="), glob: a.glob})
			}
		}
		return out
	}
	return plain
}

// expandBraces expands one level of {a,b} alternatives (nesting by recursion).
func expandBraces(s string) []string {
	open := strings.Index(s, "{")
	if open < 0 {
		return []string{s}
	}
	depth, close := 0, -1
	for i := open; i < len(s); i++ {
		switch s[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				close = i
			}
		}
		if close >= 0 {
			break
		}
	}
	if close < 0 || !strings.Contains(s[open:close], ",") {
		return []string{s}
	}
	var alts []string
	depth, start := 0, open+1
	for i := open + 1; i < close; i++ {
		switch s[i] {
		case '{':
			depth++
		case '}':
			depth--
		case ',':
			if depth == 0 {
				alts = append(alts, s[start:i])
				start = i + 1
			}
		}
	}
	alts = append(alts, s[start:close])
	var out []string
	for _, a := range alts {
		out = append(out, expandBraces(s[:open]+a+s[close+1:])...)
	}
	return out
}

// commandemPostureVerbs names the `commandem` invocations that change posture,
// by verb path. A verb that is not listed is a read. The cmd/commandem test
// TestPostureVerbTableCoversWriteFlags fails when the real verb table gains a
// mutating verb or flag that is not classified here.
//
// Each entry is the verb path; write is true for every sub-verb in subWrite, or
// when any flag in writeFlags is present.
var commandemPostureVerbs = []postureVerb{
	{path: "policy", subWrite: []string{"add", "rm", "remove", "set", "floor", "floor-mode", "disable-floor", "restore-floor", "unsafe-allow", "lift"},
		writeFlags: []string{"--revoke", "--disable", "--enable", "--restore", "--floor-mode"}},
	{path: "prefs", writeFlags: []string{"--set", "--unset", "--clear", "--reset", "--apply"}},
	{path: "config", writeFlags: []string{"--set", "--unset", "--clear", "--reset"}},
	{path: "roles", subWrite: []string{"set", "add", "rm", "remove", "clear"}},
	{path: "limits", subWrite: []string{"set", "add", "rm", "remove", "clear"}},
	{path: "link", subWrite: []string{"allow", "deny", "revoke", "approve", "reject", "trust"},
		writeFlags: []string{"--enable", "--disable"}},
	{path: "instructions", subWrite: []string{"trust", "untrust", "ack", "accept", "dismiss"}},
	{path: "grant", subWrite: []string{"add", "revoke", "rm", "remove"}},
	{path: "grants", subWrite: []string{"add", "revoke", "rm", "remove"}, writeFlags: []string{"--revoke"}},
	{path: "permissions", subWrite: []string{"add", "revoke", "rm", "remove"}},
	// YOLO (package YO-1). `yolo on` only opens the app's confirmation sheet and
	// the chat flags are refused for a resolved lane, but both are the switch an
	// agent must never reach, so a call naming them cards in every mode. `yolo
	// off` and `yolo status` only tighten or read and are not listed.
	{path: "yolo", subWrite: []string{"on", "publish"}, anySub: true},
	{path: "chat", writeFlags: []string{"--yolo-grant", "--yolo-expires", "--yolo-presence", "--yolo-publish-expires"}},
}

type postureVerb struct {
	path       string
	subWrite   []string
	writeFlags []string
	// anySub matches a write sub-verb at any plain position after the path,
	// not only the first, so `yolo --scope fleet on` (flag values are plain
	// words) is seen. Used where the verb takes flags before its sub-verb.
	anySub bool
}

// PostureVerbPaths lists the verb families the table covers (for the lockstep
// test against the real verb table).
func PostureVerbPaths() []string {
	out := make([]string, 0, len(commandemPostureVerbs))
	for _, v := range commandemPostureVerbs {
		out = append(out, v.path)
	}
	return out
}

// CommandemPostureVerb classifies a `commandem <args...>` invocation (args
// after the binary name); "" means a read.
func CommandemPostureVerb(args []string) string {
	var plain, flags []string
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			flags = append(flags, a)
		} else {
			plain = append(plain, a)
		}
	}
	if len(plain) == 0 {
		return ""
	}
	for _, v := range commandemPostureVerbs {
		if plain[0] != v.path {
			continue
		}
		if len(plain) > 1 {
			rest := plain[1:2]
			if v.anySub {
				rest = plain[1:]
			}
			for _, w := range rest {
				for _, s := range v.subWrite {
					if w == s {
						return "commandem " + v.path + " " + s
					}
				}
			}
		}
		for _, f := range flags {
			name, _, _ := strings.Cut(f, "=")
			for _, wf := range v.writeFlags {
				if name == wf {
					return "commandem " + v.path + " " + wf
				}
			}
		}
	}
	return ""
}

func commandemPostureVerb(args []word) string {
	var plain []string
	for _, a := range args {
		if !a.op {
			plain = append(plain, a.text)
		}
	}
	return CommandemPostureVerb(plain)
}

// defaultsPostureWrite classifies `defaults [-currentHost|-host H] [-app NAME]
// write|delete|import DOMAIN ...` aimed at the app's preference domain.
func defaultsPostureWrite(args []word) string {
	var verb, domain string
	for i := 0; i < len(args); i++ {
		t := args[i].text
		switch {
		case t == "-currentHost" || t == "-g" || t == "-globalDomain":
			continue
		case t == "-host" && i+1 < len(args):
			i++
		case t == "-app" && i+1 < len(args):
			i++
			domain = args[i].text
		case verb == "" && (t == "write" || t == "delete" || t == "import" || t == "rename"):
			verb = t
		case verb != "" && domain == "" && !strings.HasPrefix(t, "-"):
			domain = t
		}
	}
	if verb != "" && strings.Contains(strings.ToLower(domain), "commandem") {
		return "app preferences (defaults " + verb + ")"
	}
	return ""
}

// plistWrite reports a plutil or PlistBuddy invocation that changes a file.
func plistWrite(prog string, args []word) bool {
	for _, a := range args {
		t := a.text
		if prog == "plutil" && (t == "-p" || t == "-lint" || t == "-type" || t == "-extract" || t == "-help") {
			return false
		}
		if prog == "PlistBuddy" && strings.HasPrefix(t, "Print") {
			return false
		}
	}
	return true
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
// updated by the caller), separators and redirections split out, heredoc
// bodies skipped.
func (m matcher) segments(cmd string, vars map[string]string) ([][]word, []string) {
	var segs [][]word
	var bodies []string
	var cur []word
	var buf strings.Builder
	has, glob := false, false
	heredoc, heredocKeep := "", false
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
	lastIs := func(chars string) bool {
		s := buf.String()
		return len(s) > 0 && strings.ContainsRune(chars, rune(s[len(s)-1]))
	}
	for i := 0; i < len(rs); i++ {
		c := rs[i]
		switch {
		case c == '\n' && heredoc != "":
			endSeg()
			// The body runs up to a line equal to the delimiter.
			j := i + 1
			start := j
			for j <= len(rs) {
				k := j
				for k < len(rs) && rs[k] != '\n' {
					k++
				}
				line := strings.TrimLeft(string(rs[j:k]), "\t")
				if strings.TrimRight(line, " ") == heredoc {
					bodyEnd := j
					if heredocKeep && bodyEnd > start {
						bodies = append(bodies, string(rs[start:bodyEnd]))
					}
					j = k
					break
				}
				if k >= len(rs) {
					if heredocKeep && len(rs) > start {
						bodies = append(bodies, string(rs[start:]))
					}
					j = len(rs)
					break
				}
				j = k + 1
			}
			heredoc, heredocKeep = "", false
			i = j - 1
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
		case c == '~' && (!has || lastIs("=:")) && (i+1 >= len(rs) || rs[i+1] == '/' || rs[i+1] == ' ' || rs[i+1] == ';'):
			buf.WriteString(m.home)
			has = true
		case c == '<' && i+2 < len(rs) && rs[i+1] == '<' && rs[i+2] == '<':
			// A here-string is an input, and for a shell or interpreter it is
			// code: keep its word as a body to scan.
			flush()
			j := i + 3
			for j < len(rs) && (rs[j] == ' ' || rs[j] == '\t') {
				j++
			}
			var word strings.Builder
			for j < len(rs) && rs[j] != ' ' && rs[j] != '\t' && rs[j] != '\n' && rs[j] != ';' && rs[j] != '&' && rs[j] != '|' && rs[j] != ')' {
				if rs[j] == '\'' || rs[j] == '"' {
					q := rs[j]
					for j++; j < len(rs) && rs[j] != q; j++ {
						word.WriteRune(rs[j])
					}
					if j < len(rs) {
						j++
					}
					continue
				}
				if rs[j] == '\\' && j+1 < len(rs) {
					j++
				}
				word.WriteRune(rs[j])
				j++
			}
			if word.Len() > 0 {
				bodies = append(bodies, word.String())
			}
			i = j - 1
		case c == '<' && i+1 < len(rs) && rs[i+1] == '<' && !(i+2 < len(rs) && rs[i+2] == '<'):
			// A heredoc: remember its delimiter; the body is skipped at the
			// next newline. (<<< is a here-string, an input.)
			flush()
			j := i + 2
			for j < len(rs) && (rs[j] == '-' || rs[j] == ' ') {
				j++
			}
			k := j
			for k < len(rs) && rs[k] != ' ' && rs[k] != '\n' && rs[k] != ';' && rs[k] != '&' && rs[k] != '|' {
				k++
			}
			heredoc = strings.Trim(string(rs[j:k]), `"'\`)
			// The body is plain text only for a pure-data reader (cat, tee) whose
			// output is not piped on; for anything else (sh, bash, python, a pipe
			// to a shell...) it is code and is scanned.
			consumer := ""
			if len(cur) > 0 {
				consumer = filepath.Base(cur[0].text)
			}
			// The body is plain text only when cat or tee is the sole consumer
			// AND the whole command has no pipe, subshell, command substitution
			// or line continuation that could hand it to something that runs it.
			simple := !strings.ContainsAny(cmd, "|(`") && !strings.Contains(cmd, "$(") && !strings.Contains(cmd, "\\\n")
			heredocKeep = !((consumer == "cat" || consumer == "tee") && simple)
			i = k - 1
		case c == '>' || c == '<':
			// A file-descriptor number right before the operator is not a word.
			if has && onlyDigits(buf.String()) {
				buf.Reset()
				has = false
			}
			flush()
			if c == '>' {
				// A file-descriptor duplication (2>&1, >&2, 1>&-) writes no
				// file: swallow it whole. Without this the fd number read as
				// a file named "1" in the working directory, so every
				// `cmd 2>&1` run in a workbench under ~/Code asked as a wipe
				// (2026-12-08).
				if j := i + 1; j < len(rs) && rs[j] == '&' {
					k := j + 1
					for k < len(rs) && (rs[k] >= '0' && rs[k] <= '9' || rs[k] == '-') {
						k++
					}
					if k > j+1 && (k == len(rs) || strings.ContainsRune(" \t\n;&|)`", rs[k])) {
						i = k - 1
						continue
					}
				}
				for i+1 < len(rs) && (rs[i+1] == '>' || rs[i+1] == '&' || rs[i+1] == '|') {
					i++
				}
				cur = append(cur, word{text: ">", op: true})
			} else {
				// An input redirect changes nothing; swallow its target.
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
	return segs, bodies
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
		return m.sdOrig
	}
	return ""
}

// bodyTokens lists the path-like strings in a heredoc body: every quoted
// string whole (a path with a space stays one token) and every whitespace
// separated field.
func bodyTokens(body string) []string {
	var out []string
	rs := []rune(body)
	for i := 0; i < len(rs); i++ {
		if rs[i] == '"' || rs[i] == '\'' {
			q := rs[i]
			j := i + 1
			for j < len(rs) && rs[j] != q {
				j++
			}
			if j <= len(rs) {
				out = append(out, string(rs[i+1:min(j, len(rs))]))
			}
			i = j
		}
	}
	out = append(out, strings.Fields(body)...)
	return out
}

// worthChecking is a cheap prefilter for heredoc body tokens: only a token that
// could name the support dir or a posture file is resolved (EvalSymlinks is the
// expensive step), so a large body of ordinary code costs a string scan.
func (m matcher) worthChecking(tok string) bool {
	if len(tok) > 4096 {
		return false
	}
	low := strings.ToLower(tok)
	if strings.Contains(low, "commandem") || strings.Contains(low, strings.ToLower(filepath.Base(m.sdOrig))) {
		return true
	}
	for _, n := range PostureFiles {
		if strings.Contains(low, n) {
			return true
		}
	}
	for _, n := range PostureDirs {
		if strings.Contains(low, n) {
			return true
		}
	}
	return false
}
