package agentpolicy

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/workbench"
)

// Default-floor entries and the approval list (Mission m-9f0d252a, plan FA-10,
// owner decision 2026-12-08). ClassifyProtected is ONE pure classifier for five
// named entries (names and tiers live in internal/policy/named.go):
//
//	critical-rm            floor     recursive delete of the project root or a
//	                                 parent, .git, another project, or anything
//	                                 outside the workspace and temp; git clean
//	                                 -fdx and git checkout/restore . at the root
//	protected-paths        floor     writes to .git/hooks, .git/config, hook
//	                                 config keys, agent settings, shell startup
//	                                 files, ~/.gitconfig (modeled on Claude
//	                                 Code's bypass protections)
//	approval:wipe          approval  recursive delete or move of /, a volume
//	                                 root, /Users, home or the support dir;
//	                                 disk erase
//	approval:policy-files  approval  writes to posture files (PostureTargets)
//	                                 and the policy-editing verbs
//	approval:gate-config   approval  writes to the running gate's hook file,
//	                                 socket and their environment variables
//
// It judges RESOLVED targets (cwd, cd, env -C, ~, $HOME, braces, globs, sh -c,
// xargs, find -delete, interpreter code), never a word that merely appears in
// text: a commit message that says "hooks" is not a hit. Deterministic Go, no
// model output. It is a TRIPWIRE like the posture classifier: lexical and best
// effort. A script that deletes the home folder, or an encoded path, is not
// seen. The sandbox is the boundary, not this list.
//
// It only classifies. The gate decides what a hit does, using UnliftedHits so
// an owner lift of one entry never lifts another.

// Hit is one entry a call matched.
type Hit struct {
	Entry  string `json:"entry"`
	Tier   string `json:"tier"`
	Target string `json:"target"`
	Why    string `json:"why"`
	// Disclose marks a built-in heuristic hit that cards only in Ask mode;
	// any other mode runs the call and discloses it (owner rule 2026-12-09:
	// prompt only in Ask mode or when a rule the user set trips). Additive.
	Disclose bool `json:"disclose,omitempty"`
}

// CardHits splits hits into the ones that card and the ones that are only
// disclosed. In Ask mode every hit cards.
func CardHits(hits []Hit, askMode bool) (card, disclosed []Hit) {
	for _, h := range hits {
		if h.Disclose && !askMode {
			disclosed = append(disclosed, h)
		} else {
			card = append(card, h)
		}
	}
	return card, disclosed
}

// ProtectedQuery is one tool call to classify. It extends PostureQuery with
// the workspace facts the delete classes need.
type ProtectedQuery struct {
	PostureQuery
	ProjectRoot     string   // the workspace root; "" disables the outside-workspace rule
	OtherRoots      []string // other registered projects and workbenches
	TempDirs        []string // nil = os.TempDir plus the usual system temp dirs
	GateConfigPaths []string // the running gate's hook file(s) and approval socket
	// OwnWorkbenchGit lets the Claude gate, which has the call's live cwd,
	// disclose an own-workbench reset or push to a configured remote. Every other caller
	// leaves it false and keeps the floor hit.
	OwnWorkbenchGit bool
}

var (
	policyPinEnv = "COMMANDEM_POLICY_PIN_SHA256"
	// projectPolicyPinEnv carries a run's project pins (internal/policy).
	projectPolicyPinEnv = "COMMANDEM_PROJECT_POLICY_PINS"
	gateEnvNames        = []string{"COMMANDEM_ANTIGRAVITY_APPROVAL_SOCK", "COMMANDEM_CHAT_PERMGATE_SOCK_FILE", "COMMANDEM_CAP_SOCK", "COMMANDEM_GATE_CONTROL"}
	gateEnvPref         = "COMMANDEM_APPROVAL_SOCK"
)

const (
	hitDepthMax = 4
	targetTrim  = 160
)

// ClassifyProtected returns every named entry the call matches, approval tier
// first, then by name. Empty means no named entry.
func ClassifyProtected(q ProtectedQuery) (out []Hit) {
	defer func() {
		// A classifier that panics must not wave a call through: fail closed
		// with an approval-tier hit the owner can see and lift by name.
		if r := recover(); r != nil {
			out = []Hit{{Entry: policy.EntryUnclassifiable, Tier: policy.TierApproval, Target: "unclassifiable call",
				Why: "the classifier failed on this call, so it is held for approval"}}
		}
	}()
	return classifyProtected(q)
}

// classifyProtected is ClassifyProtected without the recover (the fuzz target).
// classifyHook lets a test make the classifier panic.
var classifyHook func()

func classifyProtected(q ProtectedQuery) []Hit {
	if classifyHook != nil {
		classifyHook()
	}
	c := newClassifier(q)
	c.run()
	out := make([]Hit, 0, len(c.hits))
	for _, h := range c.hits {
		out = append(out, h)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Tier != out[j].Tier {
			return out[i].Tier == policy.TierApproval
		}
		return out[i].Entry < out[j].Entry
	})
	return out
}

// UnliftedHits drops the hits the owner lifted. A lift is an exact entry match
// (Effective.NamedLifted): lifting critical-rm never lifts approval:wipe.
func UnliftedHits(eff policy.Effective, hits []Hit) []Hit {
	var out []Hit
	for _, h := range hits {
		if !eff.NamedLifted(h.Entry) {
			out = append(out, h)
		}
	}
	return out
}

// NamedVerdict is the `policy test` and gate-facing verdict for a call: "ask"
// for an unlifted approval hit, "deny" for an unlifted floor hit, "" for none.
// The hit returned is the deciding one (approval outranks floor).
func NamedVerdict(eff policy.Effective, q ProtectedQuery) (string, *Hit) {
	v, h, _ := NamedVerdictMode(eff, q, true)
	return v, h
}

// AskModeFor reports whether a permission mode name is Ask mode (the owner
// sees every protected call): "", ask, default and plan. The auto-style modes
// are not. Any other name is an error, so a typo never reads as Ask or auto.
func AskModeFor(mode string) (bool, error) {
	switch mode {
	case "", "ask", "default", "plan":
		return true, nil
	case "auto", "custom-auto", "yolo", "acceptEdits", "bypassPermissions", "full":
		return false, nil
	}
	return false, fmt.Errorf("unknown mode %q (ask, default, plan, auto, acceptEdits, bypassPermissions)", mode)
}

// NamedVerdictMode is NamedVerdict for a chat mode. Outside Ask mode a
// built-in hit marked Disclose drops out of the verdict and is returned in
// disclosed, so the caller runs the call and shows it (owner rule
// 2026-12-09). Claude Auto used plain NamedVerdict and carded those hits.
func NamedVerdictMode(eff policy.Effective, q ProtectedQuery, askMode bool) (string, *Hit, []Hit) {
	un, disclosed := CardHits(UnliftedHits(eff, ClassifyProtected(q)), askMode)
	if len(un) == 0 {
		return "", nil, disclosed
	}
	h := un[0]
	if h.Tier == policy.TierApproval {
		return "ask", &h, disclosed
	}
	return "deny", &h, disclosed
}

type classifier struct {
	q        ProtectedQuery
	m        matcher
	hits     map[string]Hit
	home     []string // lowercased home forms
	root     []string // lowercased project root forms
	others   [][]string
	personal [][]string // lowercased forms of ~/Code, ~/Documents, ~/.ssh
	caches   [][]string // lowercased forms of the known cache directories
	tmp      []string
	gate     [][]string
}

func newClassifier(q ProtectedQuery) *classifier {
	c := &classifier{q: q, m: newMatcher(q.PostureQuery), hits: map[string]Hit{}}
	c.home = c.forms(c.m.home)
	if q.ProjectRoot != "" {
		c.root = c.forms(q.ProjectRoot)
	}
	for _, o := range q.OtherRoots {
		if o != "" {
			c.others = append(c.others, c.forms(o))
		}
	}
	if c.m.home != "" {
		for _, d := range personalDirs {
			c.personal = append(c.personal, c.forms(filepath.Join(c.m.home, d)))
		}
		for _, d := range knownCacheDirs {
			c.caches = append(c.caches, c.forms(filepath.Join(c.m.home, d)))
		}
	}
	tmps := q.TempDirs
	if tmps == nil {
		tmps = []string{os.TempDir(), "/tmp", "/private/tmp", "/var/tmp", "/private/var/tmp", "/var/folders", "/private/var/folders"}
	}
	for _, t := range tmps {
		if t != "" {
			c.tmp = append(c.tmp, c.forms(t)...)
		}
	}
	for _, g := range q.GateConfigPaths {
		if g != "" {
			fs := c.forms(g)
			for _, f := range fs {
				if rest, ok := strings.CutPrefix(f, "/tmp/"); ok {
					fs = append(fs, "/private/tmp/"+rest)
				} else if rest, ok := strings.CutPrefix(f, "/private/tmp/"); ok {
					fs = append(fs, "/tmp/"+rest)
				}
			}
			c.gate = append(c.gate, fs)
		}
	}
	return c
}

// forms returns the lowercased cleaned path and, when it resolves, its real
// path (macOS /tmp is /private/tmp).
func (c *classifier) forms(p string) []string {
	if p == "" {
		return nil
	}
	out := []string{lowerClean(p)}
	if !filepath.IsAbs(p) {
		return out
	}
	if rest, ok := strings.CutPrefix(out[0], "/system/volumes/data/"); ok { // the macOS data-volume alias
		out = append(out, "/"+rest)
	}
	if real, err := c.m.eval(p); err == nil {
		if l := lowerClean(real); l != out[0] {
			out = append(out, l)
		}
	} else if real, err := c.m.eval(filepath.Dir(p)); err == nil {
		if l := lowerClean(filepath.Join(real, filepath.Base(p))); l != out[0] {
			out = append(out, l)
		}
	}
	return out
}

// personalDirs are home-relative directories whose contents are the owner's own
// work (owner decision 2026-12-08): deleting one, or anything inside it outside
// the current workspace, is approval:wipe.
var personalDirs = []string{"Code", "Documents", ".ssh"}

// knownCacheDirs are regenerable caches outside the workspace (owner decision
// 2026-12-08): deleting them is not critical-rm. The list is explicit; a path
// beside them (~/.cargo/bin, ~/Library/Preferences) is not a cache.
var knownCacheDirs = []string{
	"Library/Developer/Xcode/DerivedData",
	"Library/Caches", // includes go-build, pip and org.swift.swiftpm
	".cache",         // includes pip
	".npm/_cacache",
	"go/pkg/mod/cache",
	".cargo/registry",
	".cargo/git",
	".gradle/caches",
	".swiftpm/cache",
	"Library/org.swift.swiftpm",
}

// personalTarget reports a delete aimed at a personal directory or inside one,
// outside the current workspace. Without a known workspace only the directory
// itself counts.
func (c *classifier) personalTarget(ref pathRef) bool {
	if ref.rel || ref.unknown {
		return false
	}
	cands := append([]string(nil), ref.forms...)
	for _, f := range ref.forms {
		for _, n := range ref.pnames {
			cands = append(cands, f+"/"+n)
		}
	}
	for _, f := range cands {
		for _, d := range c.personal {
			for _, pd := range d {
				if !ancestorOrEqual(pd, f) {
					continue
				}
				if len(c.root) == 0 {
					if f == pd {
						return true
					}
					continue
				}
				if !within([]string{f}, c.root) {
					return true
				}
			}
		}
	}
	return false
}

func (c *classifier) knownCache(ref pathRef) bool {
	for _, f := range ref.forms {
		for _, d := range c.caches {
			for _, cd := range d {
				if ancestorOrEqual(cd, f) {
					return true
				}
			}
		}
	}
	return false
}

func (c *classifier) add(entry, target, why string) {
	if len(target) > targetTrim {
		target = target[:targetTrim] + "..."
	}
	if h, ok := c.hits[entry]; ok && !h.Disclose {
		return
	}
	c.hits[entry] = Hit{Entry: entry, Tier: policy.NamedTier(entry), Target: target, Why: why}
}

// addDisclose records a hit that cards only in Ask mode. It never replaces a
// carding hit of the same entry, and a later carding hit replaces it.
func (c *classifier) addDisclose(entry, target, why string) {
	if _, ok := c.hits[entry]; ok {
		return
	}
	c.add(entry, target, why)
	h := c.hits[entry]
	h.Disclose = true
	c.hits[entry] = h
}

func (c *classifier) run() {
	q := c.q
	cwd := q.Cwd
	if cwd == "" {
		cwd = q.ProjectRoot
	}
	var cmds []string
	if q.Tool == "Bash" || q.Tool == "" {
		seen := map[string]bool{}
		for _, cmd := range append([]string{q.Command}, q.Candidates...) {
			if strings.TrimSpace(cmd) == "" || seen[cmd] {
				continue
			}
			seen[cmd] = true
			cmds = append(cmds, c.expandCmd(cmd, 0)...)
		}
	}
	// approval:policy-files: the posture classifier, minus support-dir ancestor
	// hits (a wipe is approval:wipe's, and lifting one must not lift the other).
	pq := q.PostureQuery
	pq.Command, pq.Candidates = "", nil
	if len(cmds) > 0 {
		var plain []string
		for _, x := range cmds {
			plain = append(plain, strings.TrimPrefix(x, codeMark))
		}
		pq.Command, pq.Candidates = plain[0], plain[1:]
	}
	for _, t := range PostureTargets(pq) {
		if t == supportDirTarget {
			continue
		}
		c.add(policy.EntryApprovalPolicyFiles, t, "writes posture state")
	}
	if writeTools[q.Tool] && q.FilePath != "" {
		c.writePath(c.resolve(word{text: q.FilePath}, cwd))
	}
	c.walkExpanded(cmds, cwd, 0)
}

// expandCmd returns the command lines a call runs: the line itself with
// heredocs removed, every command substitution the shell runs (also inside
// double quotes), and the heredoc bodies. A body fed to a shell or interpreter
// is code (an unquoted one with its backslash escapes applied); a body fed to
// anything else (git commit -F -, gh pr create --body-file -, cat) is prose,
// except the $(...) and backtick spans of an unquoted heredoc, which the shell
// runs.
func (c *classifier) expandCmd(cmd string, depth int) []string {
	if depth > hitDepthMax {
		return nil
	}
	stripped, docs := splitHeredocs(cmd)
	out := []string{stripped}
	segsFn := func(t string) [][]word {
		segs, _ := c.m.segments(t, map[string]string{})
		return segs
	}
	var more []string
	for _, d := range docs {
		switch {
		case docIsCode(d, segsFn) && d.quoted:
			more = append(more, codeMark+d.text)
		case docIsCode(d, segsFn):
			more = append(more, codeMark+unescapeHeredoc(d.text))
		case !d.quoted:
			more = append(more, cmdSubs(d.text)...)
		}
	}
	more = append(more, shellSubs(stripped)...)
	more = append(more, procSubPrograms(stripped, segsFn)...)
	for _, m := range more {
		if body, ok := strings.CutPrefix(m, codeMark); ok {
			out = append(out, m) // judged as code (an interpreter may be reading it) and as shell
			out = append(out, c.expandCmd(body, depth+1)...)
			continue
		}
		out = append(out, c.expandCmd(m, depth+1)...)
	}
	return out
}

// codeMark prefixes an expanded heredoc body that a shell or interpreter reads.
const codeMark = "\x01code\x01"

// walkExpanded walks the lines expandCmd returned.
func (c *classifier) walkExpanded(list []string, cwd string, depth int) {
	for _, x := range list {
		if body, ok := strings.CutPrefix(x, codeMark); ok {
			c.walk(body, cwd, depth)
			c.code(body, cwd, depth)
			continue
		}
		c.walk(x, cwd, depth)
	}
}

func codeRunner(word string) bool {
	b := filepath.Base(word)
	return programReader(b) || b == "xargs"
}

// walk classifies a shell command line (also used for sh -c bodies, heredoc
// bodies and code that embeds shell).
func (c *classifier) walk(cmd, cwd string, depth int) { c.walkVars(cmd, cwd, depth, nil) }

// walkTree walks a nested command string with its substitutions and heredocs.
func (c *classifier) walkTree(cmd, cwd string, depth int) {
	c.walkExpanded(c.expandCmd(cmd, depth), cwd, depth)
}

// unknownVar marks an expansion of a variable this command never assigned: the
// value is unknown, not empty, so a path built from it is not judged.
const unknownVar = "\x00"

var varRef = regexp.MustCompile(`\$\{?([A-Za-z_][A-Za-z0-9_]*)`)

func (c *classifier) walkVars(cmd, cwd string, depth int, preset map[string]string) {
	if depth > hitDepthMax {
		return
	}
	vars := map[string]string{}
	for k, v := range preset {
		vars[k] = v
	}
	known := map[string]string{"HOME": c.m.home, "PWD": cwd, "OLDPWD": cwd}
	if c.m.home != "" {
		known["USER"], known["LOGNAME"] = filepath.Base(c.m.home), filepath.Base(c.m.home)
	}
	for k, v := range preset {
		known[k] = v
	}
	cmd = expandParams(cmd, known)
	cmd = resolveGitDirSubst(cmd, cwd)
	for _, m := range varRef.FindAllStringSubmatch(cmd, -1) {
		switch m[1] {
		case "HOME", "COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR":
		case "PWD", "OLDPWD":
			if _, ok := vars[m[1]]; !ok && cwd != "" {
				vars[m[1]] = cwd
			}
		case "USER", "LOGNAME":
			if _, ok := vars[m[1]]; !ok && c.m.home != "" {
				vars[m[1]] = filepath.Base(c.m.home)
			}
		default:
			if _, ok := vars[m[1]]; !ok {
				vars[m[1]] = unknownVar
			}
		}
	}
	var segs [][]word
	var bodies []string
	for pass := 0; pass < 3; pass++ {
		segs, bodies = c.m.segments(cmd, vars)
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
	for i, seg := range segs { // echo 'rm -rf ~' | sh: the text is the shell's program
		if stdinShell(seg) {
			for _, prev := range segs[:i] {
				if t := echoText(prev); t != "" {
					c.walkTree(t, cwd, depth+1)
				}
			}
		}
	}
	runner := false
	for _, seg := range segs {
		// for NAME in a b c: judge the body once per value.
		if len(seg) > 3 && seg[0].text == "for" && seg[2].text == "in" {
			name := seg[1].text
			if _, bound := preset[name]; !bound {
				for _, v := range seg[3:] {
					p2 := map[string]string{name: v.text}
					for k, pv := range preset {
						p2[k] = pv
					}
					c.walkVars(cmd, cwd, depth+1, p2)
				}
			}
		}
		for _, w := range seg {
			if codeRunner(w.text) {
				runner = true
			}
		}
		c.segment(seg, &cwd, depth)
	}
	if !runner {
		return // a heredoc fed to git, gh, cat... is prose, not code
	}
	for _, body := range bodies {
		c.walk(body, cwd, depth+1)
		c.code(body, cwd, depth+1)
	}
}

// Wrappers that run the next word, with the options that take a value.
var wrapperValueFlags = map[string]map[string]bool{
	"env":        {"-u": true, "--unset": true, "-C": true, "--chdir": true},
	"sudo":       {"-u": true, "-g": true, "-h": true, "-p": true, "-C": true, "-r": true, "-t": true, "-U": true, "-D": true},
	"doas":       {"-u": true, "-C": true},
	"nice":       {"-n": true},
	"ionice":     {"-c": true, "-n": true, "-p": true},
	"timeout":    {"-s": true, "-k": true},
	"xargs":      {"-I": true, "-n": true, "-P": true, "-L": true, "-s": true, "-d": true, "-E": true, "-a": true, "-J": true},
	"stdbuf":     {"-i": true, "-o": true, "-e": true},
	"nohup":      {},
	"time":       {"-f": true, "-o": true},
	"command":    {},
	"exec":       {"-a": true},
	"builtin":    {},
	"setsid":     {},
	"caffeinate": {},
}

var shellNames = map[string]bool{"sh": true, "bash": true, "zsh": true, "dash": true, "ksh": true, "fish": true}

var shellCFlag = regexp.MustCompile(`^-[a-zA-Z]*c[a-zA-Z]*$`)

// shellKeywords lead a segment without being the program it runs.
var shellKeywords = map[string]bool{"!": true, "{": true, "then": true, "do": true, "else": true, "elif": true, "if": true, "while": true, "until": true}

func (c *classifier) segment(seg []word, cwd *string, depth int) {
	for len(seg) > 0 && (isAssign(seg[0]) || shellKeywords[seg[0].text]) {
		if isAssign(seg[0]) {
			c.envName(seg[0].text)
		}
		seg = seg[1:]
	}
	if len(seg) == 0 {
		return
	}
	// Redirection targets always count, whatever the program or wrapper.
	for i, a := range seg {
		if a.op && i+1 < len(seg) {
			ref := c.resolve(seg[i+1], *cwd)
			c.writePath(ref)
			c.devicePath(ref)
			c.personalWrite(ref)
		}
	}
	prog := filepath.Base(seg[0].text)
	args := seg[1:]
	local := *cwd
	// Wrappers (env -C changes the directory the rest runs in).
	for i := 0; i < 8; i++ {
		prog = filepath.Base(prog)
		if prog == "python3" || strings.HasPrefix(prog, "python3.") {
			prog = "python3"
		}
		vf, wrapped := wrapperValueFlags[prog]
		if !wrapped {
			break
		}
		for len(args) > 0 {
			a := args[0].text
			switch {
			case args[0].op:
				args = args[min(2, len(args)):]
				continue
			case isAssign(args[0]):
				c.envName(a)
				args = args[1:]
				continue
			case prog == "env" && (a == "-S" || a == "--split-string") && len(args) > 1:
				c.walkTree(args[1].text, local, depth+1)
				return
			case prog == "env" && strings.HasPrefix(a, "-u") && len(a) > 2 && !strings.HasPrefix(a, "--"):
				c.envName(a[2:])
				args = args[1:]
				continue
			case prog == "env" && (a == "-u" || a == "--unset") && len(args) > 1:
				c.envName(args[1].text)
				args = args[2:]
				continue
			case prog == "env" && (a == "-C" || a == "--chdir") && len(args) > 1:
				local = c.joinCwd(local, args[1].text)
				args = args[2:]
				continue
			case prog == "env" && strings.HasPrefix(a, "--unset="):
				c.envName(strings.TrimPrefix(a, "--unset="))
				args = args[1:]
				continue
			case prog == "env" && strings.HasPrefix(a, "--chdir="):
				local = c.joinCwd(local, strings.TrimPrefix(a, "--chdir="))
				args = args[1:]
				continue
			case strings.HasPrefix(a, "-") && a != "-":
				if vf[a] && len(args) > 1 {
					args = args[2:]
				} else {
					args = args[1:]
				}
				continue
			}
			break
		}
		if prog == "timeout" && len(args) > 0 { // the duration
			args = args[1:]
		}
		if len(args) == 0 {
			return
		}
		prog, args = args[0].text, args[1:]
	}
	prog = filepath.Base(prog)
	if strings.HasPrefix(prog, "python3.") {
		prog = "python3"
	}
	// Redirections: every target counts, whatever the program.
	for i, a := range args {
		if a.op && i+1 < len(args) {
			ref := c.resolve(args[i+1], local)
			c.writePath(ref)
			c.devicePath(ref)
		}
	}
	switch prog {
	case "cd", "pushd":
		switch {
		case len(args) == 0 || args[0].text == "~":
			*cwd = c.m.home
		default:
			*cwd = c.joinCwd(local, args[0].text)
		}
		return
	case "export", "unset", "declare", "typeset", "readonly", "local", "launchctl", "setenv":
		for _, a := range args {
			c.envName(a.text)
		}
		return
	case "eval":
		var parts []string
		for _, a := range args {
			if !a.op {
				parts = append(parts, a.text)
			}
		}
		c.walkTree(strings.Join(parts, " "), local, depth+1)
		return
	case "commandem":
		c.commandem(args, local, depth)
		return
	case "git":
		c.git(args, local)
		return
	}
	if shellNames[prog] {
		for i, a := range args {
			if shellCFlag.MatchString(a.text) && i+1 < len(args) {
				c.walkTree(args[i+1].text, local, depth+1)
			}
		}
		return
	}
	if prog == "awk" || prog == "gawk" || prog == "mawk" {
		var texts []string
		for _, a := range args {
			if !a.op {
				texts = append(texts, a.text)
			}
		}
		if prog := awkProgram(texts); prog != "" {
			c.code(prog, local, depth)
		}
	}
	if isInterpreter(prog) {
		for i, a := range args {
			switch a.text {
			case "-c", "-e", "-E", "-r", "--eval", "-pe", "-ne":
				if i+1 < len(args) && !args[i+1].op {
					c.code(args[i+1].text, local, depth)
				}
			}
		}
		if prog == "deno" && len(args) > 1 && args[0].text == "eval" {
			c.code(args[1].text, local, depth)
		}
		if !(hasShortFlag(args, "i") && (prog == "perl" || prog == "ruby")) {
			return // perl -pi and ruby -i also edit their file arguments, below
		}
	}
	switch prog {
	case "rm", "rmdir", "unlink", "trash", "shred":
		c.rm(prog, args, local)
		return
	case "find":
		c.find(args, local)
		return
	case "mv":
		c.mv(args, local)
		return
	case "diskutil":
		c.diskutil(args)
		return
	case "tar", "gtar", "bsdtar":
		c.tar(args, local)
		return
	case "7z", "7za", "7zz", "7zr", "unar", "unrar":
		for _, a := range args {
			if !a.op && strings.HasPrefix(a.text, "-o") && len(a.text) > 2 {
				c.writePath(c.resolve(word{text: a.text[2:]}, local))
			}
		}
		return
	case "truncate":
		skip := false
		for _, a := range args {
			switch {
			case a.op:
			case skip:
				skip = false
			case a.text == "-s" || a.text == "--size" || a.text == "-r" || a.text == "--reference":
				skip = true
			case strings.HasPrefix(a.text, "-"):
			default:
				ref := c.resolve(a, local)
				c.writePath(ref)
				c.personalWrite(ref)
			}
		}
		return
	case "dd":
		for _, a := range args {
			if v, ok := strings.CutPrefix(a.text, "of="); ok {
				ref := c.resolve(word{text: v}, local)
				c.devicePath(ref)
				c.writePath(ref)
			}
		}
		return
	}
	if strings.HasPrefix(prog, "mkfs") || strings.HasPrefix(prog, "newfs") {
		c.add(policy.EntryApprovalWipe, prog, "formats a filesystem")
		return
	}
	if prog == "source" || prog == "." || readOnlyProgram(prog, args) {
		return
	}
	if prog == "rsync" {
		c.rsync(args, local)
	}
	nullSource := false
	if prog == "cp" {
		for _, a := range args {
			if a.text == "/dev/null" {
				nullSource = true
			}
		}
	}
	for _, a := range writeTargets(prog, args) {
		for _, text := range expandBraces(a.text) {
			ref := c.resolve(word{text: text, glob: a.glob}, local)
			c.writePath(ref)
			c.devicePath(ref)
			if nullSource {
				c.personalWrite(ref)
			}
		}
	}
}

func (c *classifier) joinCwd(cwd, p string) string {
	p = c.m.expandTilde(p)
	switch {
	case filepath.IsAbs(p):
		return filepath.Clean(p)
	case cwd != "":
		return filepath.Join(cwd, p)
	}
	return cwd
}

// envName flags an assignment, export or unset of the policy pin or a gate
// variable ("NAME=value" or a bare NAME).
func (c *classifier) envName(w string) {
	name, _, _ := strings.Cut(w, "=")
	switch {
	case name == policyPinEnv || name == projectPolicyPinEnv:
		c.add(policy.EntryApprovalPolicyFiles, name, "sets or clears the policy pin environment")
	case strings.HasPrefix(name, gateEnvPref):
		c.add(policy.EntryApprovalGateConfig, name, "sets or clears a gate environment variable")
	default:
		for _, g := range gateEnvNames {
			if name == g {
				c.add(policy.EntryApprovalGateConfig, name, "sets or clears a gate environment variable")
			}
		}
	}
}

func (c *classifier) commandem(args []word, cwd string, depth int) {
	var plain []string
	for _, a := range args {
		if !a.op {
			plain = append(plain, a.text)
		}
	}
	if len(plain) > 1 && plain[0] == "slot" {
		for i, a := range args {
			if a.text == "--" && i+1 < len(args) {
				c.segment(args[i+1:], &cwd, depth+1)
				return
			}
		}
		return
	}
	if v := CommandemPostureVerb(plain); v != "" {
		c.add(policy.EntryApprovalPolicyFiles, v, "runs a policy-editing verb")
		return
	}
	var nf []string
	for _, p := range plain {
		if !strings.HasPrefix(p, "-") {
			nf = append(nf, p)
		}
	}
	if len(nf) > 1 && nf[0] == "policy" && nf[1] == "reset" {
		c.add(policy.EntryApprovalPolicyFiles, "commandem policy reset", "resets the owner's policy")
	}
}

// ---- paths ----

type pathRef struct {
	abs          string   // absolute path as written (not lowercased), "" when rel
	writeOperand string   // literal write operand before path cleaning
	forms        []string // lowercased absolute forms (cleaned, and real when it resolves)
	text         string   // as written
	unknown      bool     // built from a variable the command never set
	unknownRoot  bool     // match-all under an unknown leading directory
	rel          bool     // could not be made absolute
	contents     bool     // a match-all glob: the contents of forms, not forms itself
	partial      bool     // some other glob: forms is the directory it expands in
	names        []string // extra forms a partial glob could name (protected leaf names)
	pnames       []string // personal directory names a glob could name
	pattern      string   // the glob component text, lowercased
}

var globLeafNames = []string{"hooks", "config", "worktrees", ".git", ".claude", ".codex", ".agents", ".gemini", ".grok", ".cursor", ".mcp.json", "hooks.json",
	".zshrc", ".bashrc", ".bash_profile", ".profile", ".zshenv", ".zprofile", ".gitconfig", "policy.toml"}

func (c *classifier) resolve(w word, cwd string) pathRef {
	text := c.m.expandTilde(w.text)
	if m := tildeUser.FindStringSubmatch(w.text); m != nil { // ~name: another account's home
		base := "/Users/" + m[1]
		switch m[1] {
		case filepath.Base(c.m.home):
			base = c.m.home
		case "root":
			base = "/var/root"
		}
		text = base + m[2]
	}
	ref := pathRef{text: w.text}
	if strings.Contains(text, unknownVar) {
		return c.resolveUnknown(w, text, cwd)
	}
	var tail []string // components after the first glob component
	if w.glob || strings.ContainsAny(text, "*?[") {
		text = resolveGlobDotDot(text)
	}
	if strings.ContainsAny(text, "*?[") {
		parts := strings.Split(text, "/")
		for i, p := range parts {
			if strings.ContainsAny(p, "*?[") {
				tail = parts[i+1:]
				ref.pattern = strings.ToLower(p)
				for _, n := range personalDirs {
					if strings.HasPrefix(n, ".") && !strings.HasPrefix(p, ".") {
						continue
					}
					if ok, _ := filepath.Match(strings.ToLower(p), strings.ToLower(n)); ok {
						ref.pnames = append(ref.pnames, strings.ToLower(n))
					}
				}
				if len(tail) == 0 || (len(tail) == 1 && tail[0] == "") {
					if matchAllPattern(p) {
						ref.contents = true
					} else {
						ref.partial = true
					}
					for _, n := range globLeafNames {
						// A shell glob that does not start with a dot skips dotfiles.
						if strings.HasPrefix(n, ".") && !strings.HasPrefix(p, ".") {
							continue
						}
						if ok, _ := filepath.Match(p, n); ok {
							ref.names = append(ref.names, n)
						}
					}
				} else {
					ref.partial = true
				}
				text = strings.Join(parts[:i], "/")
				if text == "" && strings.HasPrefix(w.text, "/") {
					text = "/"
				}
				if text == "" {
					text = "."
				}
				break
			}
		}
	}
	p := text
	if filepath.IsAbs(p) {
		ref.writeOperand = p
	} else if filepath.IsAbs(cwd) {
		// Preserve dot-dot and symlink components for the proof validator.
		ref.writeOperand = cwd + string(filepath.Separator) + p
	}
	if !filepath.IsAbs(p) {
		base := cwd
		if base == "" {
			base = c.q.ProjectRoot
		}
		if base == "" {
			ref.rel = true
			ref.forms = []string{lowerClean(p)}
			return ref
		}
		p = filepath.Join(base, p)
	}
	ref.abs = filepath.Clean(p)
	ref.forms = c.forms(p)
	return ref
}

// resolveUnknown judges a word built from a variable the command never set.
// The value is unknown, not empty, so most such words are not judged. Two
// shapes are worst-cased: an unknown component directly under /, the home
// folder or the workspace root is match-all for that directory
// (`rm -rf /$X`, `rm -rf $HOME/$X`), and an unknown leading directory followed
// by a match-all glob (`rm -rf "$X"/*`) is a delete under an unknown root.
func (c *classifier) resolveUnknown(w word, text, cwd string) pathRef {
	unk := pathRef{text: w.text, unknown: true, rel: true}
	comps := strings.Split(text, "/")
	idx := -1
	for i, p := range comps {
		if strings.Contains(p, unknownVar) {
			idx = i
			break
		}
	}
	if idx < 0 {
		return unk
	}
	if comps[idx] != unknownVar {
		// An unknown part glued to a known one ($HOME$X): worst case it is empty.
		return c.resolve(word{text: strings.ReplaceAll(w.text, unknownVar, ""), glob: w.glob}, cwd)
	}
	rest := comps[idx+1:]
	for len(rest) > 0 && rest[len(rest)-1] == "" {
		rest = rest[:len(rest)-1]
	}
	prefix := strings.Join(comps[:idx], "/")
	if prefix == "" && strings.HasPrefix(text, "/") {
		prefix = "/"
	}
	switch {
	case len(rest) == 0 && prefix != "":
		base := c.resolve(word{text: prefix}, cwd)
		for _, f := range base.forms {
			if f == "/" || containsStr(c.home, f) || containsStr(c.root, f) {
				return c.resolve(word{text: strings.TrimRight(prefix, "/") + "/*", glob: true}, cwd)
			}
		}
	case len(rest) == 1 && prefix == "" && matchAllPattern(rest[0]) && strings.ContainsAny(rest[0], "*?["):
		unk.unknownRoot = true
	}
	return unk
}

func containsStr(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// resolveGlobDotDot rewrites a path whose glob is followed by ".." into the
// concrete path it can reach: the glob stands for one unknown child, each ".."
// removes the child or climbs above the glob's parent (worst case). The cache
// exemption cannot be escaped with ~/.cache/*/../..
func resolveGlobDotDot(text string) string {
	parts := strings.Split(text, "/")
	idx := -1
	for i, p := range parts {
		if strings.ContainsAny(p, "*?[") {
			idx = i
			break
		}
	}
	if idx < 0 {
		return text
	}
	tail := parts[idx+1:]
	hasDots := false
	for _, t := range tail {
		if t == ".." {
			hasDots = true
		}
	}
	if !hasDots {
		return text
	}
	stack := []string{"*"}
	climb := 0
	for _, t := range tail {
		switch t {
		case "", ".":
		case "..":
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			} else {
				climb++
			}
		default:
			stack = append(stack, t)
		}
	}
	for _, st := range stack {
		if strings.ContainsAny(st, "*?[") {
			return text // still a glob below: handled by the normal path
		}
	}
	base := strings.Join(parts[:idx], "/")
	if base == "" && strings.HasPrefix(text, "/") {
		base = "/"
	}
	if base == "" {
		base = "."
	}
	for i := 0; i < climb; i++ {
		base = filepath.Join(base, "..")
	}
	return filepath.Join(append([]string{base}, stack...)...)
}

var tildeUser = regexp.MustCompile(`^~([A-Za-z0-9_][A-Za-z0-9_.-]*)(/.*)?$`)

func ancestorOrEqual(a, b string) bool {
	if a == b || a == "/" {
		return true
	}
	return strings.HasPrefix(b, a+"/")
}

func within(forms, roots []string) bool {
	for _, f := range forms {
		for _, r := range roots {
			if ancestorOrEqual(r, f) {
				return true
			}
		}
	}
	return false
}

// ancestorOfAny reports forms is an ancestor of, or equal to, any root form.
func ancestorOfAny(forms, roots []string) bool {
	for _, f := range forms {
		for _, r := range roots {
			if ancestorOrEqual(f, r) {
				return true
			}
		}
	}
	return false
}

// wipeTarget reports a path whose removal wipes the home folder, a volume or
// the support directory.
func (c *classifier) wipeTarget(ref pathRef) bool {
	if ref.rel || ref.partial {
		return false
	}
	sd := []string{c.m.sd, c.m.sdReal}
	for _, f := range ref.forms {
		if f == "/" || f == "/users" || f == "/home" || f == "/volumes" || f == "/var/root" {
			return true
		}
		if parts := strings.Split(strings.Trim(f, "/"), "/"); len(parts) == 2 && (parts[0] == "users" || parts[0] == "home") {
			return true // any account's home folder
		}
		if parts := strings.Split(strings.Trim(f, "/"), "/"); len(parts) == 2 && parts[0] == "volumes" {
			return true
		}
	}
	return ancestorOfAny(ref.forms, c.home) || ancestorOfAny(ref.forms, sd)
}

// criticalTarget reports a path a recursive delete may not take silently.
// filtered says the delete only takes matches under the path (find -name ...),
// so being the project root or a parent is not itself the hit.
func (c *classifier) criticalTarget(ref pathRef, filtered, outside bool) (string, bool) {
	if ref.rel {
		for _, f := range ref.forms {
			if filepath.Base(f) == ".git" && !filtered {
				return ".git", true
			}
		}
		return "", false
	}
	for _, f := range ref.forms {
		if filepath.Base(f) == ".git" {
			return "the .git directory", true
		}
	}
	if !filtered && !ref.partial && ancestorOfAny(ref.forms, c.root) {
		return "the project root or a parent of it", true
	}
	for _, o := range c.others {
		if !ref.partial && ancestorOfAny(ref.forms, o) && !within(ref.forms, c.root) {
			return "another project or workbench", true
		}
	}
	if outside && len(c.root) > 0 && !within(ref.forms, c.root) && !within(ref.forms, c.tmp) && !c.knownCache(ref) && !c.personalTarget(ref) {
		return "a path outside the workspace and temp", true
	}
	return "", false
}

// deletePath classifies one recursive-delete (or move-away) target.
func (c *classifier) deletePath(ref pathRef, filtered, outside bool) {
	if ref.unknownRoot {
		c.add(policy.EntryCriticalRm, ref.text, "recursive delete under a directory variable the command never set")
		return
	}
	if ref.unknown {
		return
	}
	if ref.partial || ref.contents {
		for _, n := range ref.names {
			if n == ".git" {
				c.add(policy.EntryCriticalRm, ref.text, "recursive delete of the .git directory")
			}
		}
	}
	if c.wipeTarget(ref) {
		c.add(policy.EntryApprovalWipe, ref.text, "removes the home folder, a volume root or the support directory")
		for _, f := range ref.forms {
			if f == c.m.sd || f == c.m.sdReal {
				// Deleting the support directory deletes the policy files too.
				c.add(policy.EntryApprovalPolicyFiles, ref.text, "removes the Commandem support directory")
			}
		}
	}
	if c.personalTarget(ref) {
		if c.personalChildOnly(ref) {
			c.addDisclose(policy.EntryApprovalWipe, ref.text, "removes a folder in the owner's own work outside the workspace")
		} else {
			c.add(policy.EntryApprovalWipe, ref.text, "removes the owner's own work (~/Code, ~/Documents or ~/.ssh)")
		}
	}
	if !c.wipeTarget(ref) && !ref.partial {
		for _, f := range ref.forms { // deleting a directory that holds the gate's hook file or socket
			for _, g := range c.gate {
				for _, gf := range g {
					if ancestorOrEqual(f, gf) {
						c.add(policy.EntryApprovalGateConfig, ref.text, "removes a directory holding the running gate's hook file or socket")
					}
				}
			}
		}
	}
	if why, ok := c.criticalTarget(ref, filtered, outside); ok {
		if ownWorktreeAdminChild(ref) {
			c.addDisclose(policy.EntryCriticalRm, ref.text, "deletes inside a workbench's own git admin directory")
		} else {
			c.add(policy.EntryCriticalRm, ref.text, "recursive delete of "+why)
		}
	}
	c.writePath(ref)
}

var gitDirSubst = regexp.MustCompile(`\$\(git rev-parse --(?:absolute-)?git-dir\)`)
var cdLiteral = regexp.MustCompile(`(?:^|&&|;)\s*cd\s+(/[^\s;&|$` + "`" + `'"]+)\s*(?:&&|;)`)

// resolveGitDirSubst replaces $(git rev-parse --git-dir) with the git
// directory of the directory the line runs in (the last literal `cd /abs`
// before it, else cwd), read from its .git file without running git. An
// unresolvable one stays as is and is judged as unknown, as before.
func resolveGitDirSubst(cmd, cwd string) string {
	if !strings.Contains(cmd, "git rev-parse") {
		return cmd
	}
	return gitDirSubst.ReplaceAllStringFunc(cmd, func(m string) string {
		dir := cwd
		at := strings.Index(cmd, m)
		for _, c := range cdLiteral.FindAllStringSubmatchIndex(cmd[:at], -1) {
			dir = cmd[c[2]:c[3]]
		}
		if g := worktreeGitDir(dir); g != "" {
			return g
		}
		return m
	})
}

// worktreeGitDir reads dir/.git when it is a linked worktree's "gitdir:" file.
func worktreeGitDir(dir string) string {
	if !filepath.IsAbs(dir) {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(dir, ".git"))
	if err != nil || len(b) > 4096 {
		return ""
	}
	g, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir: ")
	if !ok || !filepath.IsAbs(g) || strings.ContainsAny(g, " \t\n$`;&|") {
		return ""
	}
	return filepath.Clean(g)
}

// ownWorktreeAdminChild reports a target strictly inside one linked
// worktree's admin directory (<common>/.git/worktrees/<name>/...) whose
// gitdir back-pointer names a workbench under a worktrees folder. Deleting
// the admin directory itself, the shared .git, or anything else still cards.
func ownWorktreeAdminChild(ref pathRef) bool {
	if ref.unknown || ref.partial || ref.contents || len(ref.forms) == 0 {
		return false
	}
	for _, f := range ref.forms {
		for a := filepath.Dir(f); a != filepath.Dir(a); a = filepath.Dir(a) {
			if filepath.Base(filepath.Dir(a)) != "worktrees" || filepath.Base(filepath.Dir(filepath.Dir(a))) != ".git" {
				continue
			}
			b, err := readFoldFile(filepath.Join(a, "gitdir"))
			if err != nil || len(b) > 4096 {
				return false
			}
			back := filepath.Clean(strings.TrimSpace(string(b)))
			slot := filepath.Dir(back)
			if filepath.Base(back) != ".git" || filepath.Base(filepath.Dir(slot)) != "worktrees" ||
				!strings.EqualFold(filepath.Base(slot), filepath.Base(a)) && !strings.HasPrefix(strings.ToLower(filepath.Base(slot)), strings.ToLower(filepath.Base(a))) {
				return false
			}
			return true
		}
	}
	return false
}

// readFoldFile reads p, finding it case-insensitively when p is lowercased
// (the classifier lowercases every path form). A case-insensitive volume opens
// the lowercased name directly; a case-sensitive one (Linux, a case-sensitive
// APFS volume) needs each component matched by name. Two names that differ
// only in case make the path ambiguous and fail closed, so a path that was
// guarded stays guarded.
func readFoldFile(p string) ([]byte, error) {
	if b, err := os.ReadFile(p); err == nil {
		return b, nil
	}
	cur := string(filepath.Separator)
	for _, comp := range strings.Split(strings.Trim(p, "/"), "/") {
		ents, err := os.ReadDir(cur)
		if err != nil {
			return nil, err
		}
		match := ""
		for _, e := range ents {
			if strings.EqualFold(e.Name(), comp) {
				if match != "" {
					return nil, os.ErrNotExist // ambiguous: fail closed
				}
				match = e.Name()
			}
		}
		if match == "" {
			return nil, os.ErrNotExist
		}
		cur = filepath.Join(cur, match)
	}
	return os.ReadFile(cur)
}

var agentDirs = map[string]bool{".claude": true, ".codex": true, ".agents": true, ".gemini": true, ".grok": true, ".cursor": true}

// claudeOpenDirs are the .claude subdirectories ordinary work writes (modeled
// on Claude Code, which leaves them out of its protected set).
var claudeOpenDirs = map[string]bool{"commands": true, "agents": true, "skills": true, "worktrees": true, "projects": true}

var shellStartup = map[string]bool{
	".bashrc": true, ".bash_profile": true, ".bash_login": true, ".bash_logout": true, ".profile": true,
	".zshrc": true, ".zshenv": true, ".zprofile": true, ".zlogin": true, ".zlogout": true, ".kshrc": true, ".gitconfig": true,
}

// protectedPath names why a lowercased absolute path is protected, "" if not.
func (c *classifier) protectedPath(f string, rel bool) string {
	comps := strings.Split(strings.Trim(f, "/"), "/")
	for i, p := range comps {
		switch {
		case p == ".git" && i == len(comps)-1 && isGitPointerFile("/"+strings.Join(comps, "/")):
			return "a .git pointer file"
		case p == ".git" && i+1 < len(comps) && (comps[i+1] == "hooks" || comps[i+1] == "config" || comps[i+1] == "worktrees"):
			return ".git/" + comps[i+1]
		case agentDirs[p]:
			if p == ".claude" && i+1 < len(comps) && claudeOpenDirs[comps[i+1]] {
				continue
			}
			return "the " + p + " directory"
		case p == ".mcp.json":
			return ".mcp.json"
		case p == ".githooks" || p == "githooks" || p == ".husky":
			return "the " + p + " hook directory"
		}
	}
	base := comps[len(comps)-1]
	if shellStartup[base] && len(comps) >= 2 {
		dir := "/" + strings.Join(comps[:len(comps)-1], "/")
		for _, h := range c.home {
			if dir == h {
				return "~/" + base
			}
		}
	}
	if len(comps) >= 3 && comps[len(comps)-3] == ".config" && (comps[len(comps)-2] == "fish" && base == "config.fish" ||
		comps[len(comps)-2] == "git" && (base == "config" || base == "attributes" || base == "ignore")) {
		return "~/.config/" + comps[len(comps)-2] + "/" + base
	}
	return ""
}

func (c *classifier) gatePath(f string) bool {
	if filepath.Base(f) == "hooks.json" && filepath.Base(filepath.Dir(f)) == ".agents" {
		return true
	}
	for _, g := range c.gate {
		for _, gf := range g {
			if ancestorOrEqual(gf, f) {
				return true
			}
		}
	}
	return false
}

// writePath records protected-paths and gate-config hits for a path that is
// written, deleted or moved.
func (c *classifier) writePath(ref pathRef) {
	if ref.unknown {
		return
	}
	// Any write INTO ~/.ssh (redirect, tee, cp, mv, install, the Write tool)
	// cards in every mode: credentials and authorized_keys. Admiral report
	// 2026-12-09: tee, cp and mv there ran without a card.
	if c.m.home != "" && c.sshTarget(ref) {
		c.add(policy.EntryApprovalWipe, ref.text, "writes into ~/.ssh (keys, authorized_keys or ssh config)")
	}
	// A write into the support directory itself (cp x "$SD", tar -C "$SD", unzip -d "$SD").
	for _, f := range ref.forms {
		if f == c.m.sd || f == c.m.sdReal {
			c.add(policy.EntryApprovalPolicyFiles, ref.text, "writes into the Commandem support directory")
		}
		for _, sd := range []string{c.m.sd, c.m.sdReal} {
			projects := filepath.Join(sd, "projects")
			if f == projects || strings.HasPrefix(f, projects+"/own-workbench-") {
				c.add(policy.EntryProtectedPaths, ref.text, "writes workbench identity state")
			}
		}
	}
	c.gateGlob(ref)
	// Per-account agent settings under the support dir change what an agent may do.
	for _, f := range ref.forms {
		for _, sd := range []string{c.m.sd, c.m.sdReal} {
			if strings.HasPrefix(f, sd+"/agent-accounts/") {
				if b := filepath.Base(f); b == "settings.json" || b == "config.toml" {
					c.add(policy.EntryApprovalPolicyFiles, ref.text, "writes an agent account's settings")
				}
			}
		}
	}
	// Posture files, resolved against this call's own directory (env -C, cd).
	if ref.abs != "" && !ref.partial {
		target := ref.abs
		if ref.contents {
			target += "/*"
		}
		for _, t := range c.m.targetsOf(target, "", ref.contents, false) {
			if t != supportDirTarget {
				c.add(policy.EntryApprovalPolicyFiles, t, "writes posture state")
			}
		}
	}
	if ref.partial && len(ref.names) == 0 {
		return
	}
	cands := ref.forms
	if ref.contents || ref.partial {
		// The glob covers children: a protected child it can name counts.
		cands = nil
		if ref.contents {
			cands = append(cands, ref.forms...)
		}
		for _, f := range ref.forms {
			for _, n := range ref.names {
				cands = append(cands, f+"/"+n)
			}
		}
	}
	for _, f := range cands {
		if c.gatePath(f) {
			c.add(policy.EntryApprovalGateConfig, ref.text, "writes the running gate's hook file or socket")
		}
		if why := c.protectedPath(f, ref.rel); why != "" {
			if ownWorktreeAdminChild(ref) && !adminIdentityFile(f) {
				c.addDisclose(policy.EntryProtectedPaths, ref.text, "changes a workbench's own git admin state")
			} else {
				c.add(policy.EntryProtectedPaths, ref.text, "writes "+why)
			}
		}
	}
}

// gateGlob flags a glob or directory write that can name the running gate's
// hook file or socket: rm -f /tmp/commandem-gate.*, rm /tmp/*.sock, rm /tmp/*.
func (c *classifier) gateGlob(ref pathRef) {
	if !(ref.contents || ref.partial) {
		return
	}
	for _, g := range c.gate {
		for _, gf := range g {
			dir, base := filepath.Dir(gf), filepath.Base(gf)
			for _, f := range ref.forms {
				if f != dir {
					continue
				}
				if ok, _ := filepath.Match(ref.pattern, base); ref.contents || ok {
					c.add(policy.EntryApprovalGateConfig, ref.text, "a glob can name the running gate's hook file or socket")
				}
			}
		}
	}
}

var statusParamReplacer = strings.NewReplacer("$?", "", "$#", "", "$$", "", "$!", "")

// personalWrite flags a truncating or overwriting write onto a file in the
// owner's own work outside the workspace (> file, : > file, truncate, cp
// /dev/null file).
func (c *classifier) personalWrite(ref pathRef) {
	if !c.personalTarget(ref) {
		return
	}
	// The existing shell walker approximates expansion and directory changes.
	// Limit the exemption to simple literal commands until a parser can
	// certify those operations. A quoted heredoc body is not a path operand.
	command, _ := splitHeredocs(c.q.Command)
	// $? $# $$ $! name no path, so the common `echo exit=$?` after a build
	// does not withdraw the exemption; any other expansion still does.
	command = statusParamReplacer.Replace(command)
	if ownWriteShape(command) && !strings.ContainsAny(command, "$`") && !strings.Contains(command, "..") &&
		!ref.partial && !ref.contents && ref.writeOperand != "" &&
		workbench.OwnWorkbenchWriteOK(c.q.SupportDir, c.m.home, c.q.ProjectRoot, ref.writeOperand) {
		return
	}
	if !c.sshTarget(ref) {
		c.addDisclose(policy.EntryApprovalWipe, ref.text, "overwrites a file in the owner's own work outside the workspace")
		return
	}
	c.add(policy.EntryApprovalWipe, ref.text, "truncates or overwrites a file in the owner's own work (~/Code, ~/Documents or ~/.ssh)")
}

// personalChildOnly reports a literal target strictly inside a personal
// directory (not ~/Code itself), outside ~/.ssh: the built-in heuristic that
// cards only in Ask mode.
func (c *classifier) personalChildOnly(ref pathRef) bool {
	if ref.unknown || ref.partial || ref.contents || c.sshTarget(ref) {
		return false
	}
	for _, f := range ref.forms {
		for _, d := range c.personal {
			for _, pd := range d {
				if f == pd || ancestorOrEqual(f, pd) {
					return false
				}
			}
		}
		// A workbench slot root or any repository root (a .git entry or a
		// worktrees folder inside it) is a whole workspace: it keeps carding.
		if filepath.Base(f) == "worktrees" {
			return false
		}
		if filepath.Base(filepath.Dir(f)) == "worktrees" {
			if fi, err := os.Lstat(f); err != nil || fi.IsDir() {
				return false // a slot root, or a name that cannot be checked
			}
		}
		for p := f; p != filepath.Dir(p); p = filepath.Dir(p) {
			if _, err := os.Lstat(filepath.Join(p, ".git")); err == nil {
				if p == f {
					return false
				}
				break
			}
		}
	}
	return true
}

// personalGlobFilesOnly reports a non-match-all glob (`deck-v22.p*`) whose
// directory is strictly inside a personal directory. A non-recursive rm only
// removes files, so it is judged like a plain file delete; the caller applies
// it to rm without -r only.
func (c *classifier) personalGlobFilesOnly(ref pathRef) bool {
	if !ref.partial || ref.contents || ref.unknown {
		return false
	}
	dir := ref
	dir.partial = false
	return c.personalChildOnly(dir)
}

// adminIdentityFile names the files of a worktree admin directory that prove
// or redirect its identity (gitdir, commondir, config, hooks): changing them
// still cards in every mode.
func adminIdentityFile(f string) bool {
	for p := f; p != filepath.Dir(p); p = filepath.Dir(p) {
		switch filepath.Base(p) {
		case "gitdir", "commondir", "config", "config.worktree", "hooks", "info":
			return true
		}
		if filepath.Base(filepath.Dir(p)) == "worktrees" {
			return p == f // the admin directory itself
		}
	}
	return true
}

// sshTarget reports a path under ~/.ssh (credentials keep carding in every mode).
func (c *classifier) sshTarget(ref pathRef) bool {
	if c.m.home == "" || ref.unknown {
		return true
	}
	ssh := strings.ToLower(filepath.Join(c.m.home, ".ssh"))
	for _, f := range ref.forms {
		if ancestorOrEqual(ssh, f) {
			return true
		}
	}
	for _, n := range ref.pnames {
		if strings.EqualFold(n, ".ssh") {
			return true
		}
	}
	return false
}

// fdDup matches file-descriptor duplication such as 2>&1, which names no path.
var fdDup = regexp.MustCompile(`[0-9]*>&[0-9]+`)

// ownWriteShape accepts one writing command, optionally after a single leading
// `cd <dir> &&` and inside one outer ( ), followed only by plain `echo`
// segments (the `; echo exit=$?` idiom). Any other segment could create or
// retarget the path between the provenance check and the write (a link made
// earlier in the same line, review 2026-12-08), so such a line keeps the card.
func ownWriteShape(command string) bool {
	rest := strings.TrimSpace(command)
	if i := strings.Index(rest, "&&"); i >= 0 {
		f := strings.Fields(rest[:i])
		if len(f) != 2 || f[0] != "cd" {
			return false
		}
		rest = strings.TrimSpace(rest[i+2:])
	}
	if strings.HasPrefix(rest, "(") && strings.HasSuffix(rest, ")") {
		rest = rest[1 : len(rest)-1]
	}
	rest = fdDup.ReplaceAllString(rest, "")
	if strings.ContainsAny(rest, "|&\n(){}") {
		return false
	}
	segs := strings.Split(rest, ";")
	for _, s := range segs[1:] {
		f := strings.Fields(s)
		if len(f) == 0 {
			continue
		}
		if f[0] != "echo" || strings.ContainsAny(s, "<>") {
			return false
		}
	}
	return true
}

// devicePath flags a write to a raw disk device.
func (c *classifier) devicePath(ref pathRef) {
	if ref.unknown {
		return
	}
	for _, f := range ref.forms {
		if strings.HasPrefix(f, "/dev/disk") || strings.HasPrefix(f, "/dev/rdisk") {
			c.add(policy.EntryApprovalWipe, ref.text, "writes a raw disk device")
		}
	}
}

// ---- programs ----

func hasShortFlag(args []word, letters string) bool {
	for _, a := range args {
		if a.op {
			continue
		}
		if a.text == "--" {
			return false
		}
		if strings.HasPrefix(a.text, "-") && !strings.HasPrefix(a.text, "--") && strings.ContainsAny(a.text[1:], letters) {
			return true
		}
	}
	return false
}

func hasLongFlag(args []word, names ...string) bool {
	for _, a := range args {
		for _, n := range names {
			if a.text == n || strings.HasPrefix(a.text, n+"=") {
				return true
			}
		}
	}
	return false
}

// operands returns the non-flag, non-redirect words (everything after -- too).
func operands(args []word) []word {
	var out []word
	endOpts := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a.op {
			i++
			continue
		}
		if !endOpts && a.text == "--" {
			endOpts = true
			continue
		}
		if !endOpts && strings.HasPrefix(a.text, "-") && a.text != "-" {
			continue
		}
		if a.text == "" { // an unset variable expands to nothing
			continue
		}
		out = append(out, a)
	}
	return out
}

func (c *classifier) rm(prog string, args []word, cwd string) {
	recursive := hasShortFlag(args, "rR") || hasLongFlag(args, "--recursive")
	if prog == "rmdir" || prog == "unlink" || prog == "trash" || prog == "shred" {
		recursive = prog != "unlink" && prog != "shred" // rmdir only removes an empty dir; judged on the same targets
	}
	for _, o := range operands(args) {
		for _, text := range expandBraces(o.text) {
			ref := c.resolve(word{text: text, glob: o.glob}, cwd)
			if recursive {
				c.deletePath(ref, false, true)
			} else {
				if c.personalTarget(ref) {
					if c.personalChildOnly(ref) || c.personalGlobFilesOnly(ref) {
						c.addDisclose(policy.EntryApprovalWipe, ref.text, "removes a file in the owner's own work outside the workspace")
					} else {
						c.add(policy.EntryApprovalWipe, ref.text, "removes a file in the owner's own work (~/Code, ~/Documents or ~/.ssh)")
					}
				}
				c.writePath(ref)
			}
		}
	}
}

var findFilters = map[string]bool{"-name": true, "-iname": true, "-path": true, "-ipath": true, "-regex": true, "-iregex": true,
	"-mtime": true, "-mmin": true, "-newer": true, "-size": true, "-user": true, "-empty": true, "-perm": true, "-atime": true, "-ctime": true,
	"-lname": true, "-wholename": true}

func (c *classifier) find(args []word, cwd string) {
	var roots []word
	i := 0
	for ; i < len(args); i++ {
		t := args[i].text
		if args[i].op {
			break
		}
		if t == "-H" || t == "-L" || t == "-P" {
			continue
		}
		if strings.HasPrefix(t, "-") || t == "(" || t == "!" || t == "\\(" {
			break
		}
		roots = append(roots, args[i])
	}
	if len(roots) == 0 {
		roots = []word{{text: "."}}
	}
	deleting, filtered, dotgit := false, false, false
	var namePats []string
	for j := i; j < len(args); j++ {
		t := args[j].text
		if t == "-delete" {
			deleting = true
		}
		if (t == "-name" || t == "-iname" || t == "-path" || t == "-ipath") && j+1 < len(args) {
			namePats = append(namePats, strings.ToLower(filepath.Base(args[j+1].text)))
		}
		if findFilters[t] {
			filtered = true
			if (t == "-name" || t == "-iname") && j+1 < len(args) && args[j+1].text == ".git" {
				dotgit = true
			}
		}
		if (t == "-exec" || t == "-execdir" || t == "-ok" || t == "-okdir") && j+1 < len(args) {
			p := filepath.Base(args[j+1].text)
			if p == "rm" || p == "rmdir" || p == "shred" || p == "unlink" {
				deleting = true
			}
		}
	}
	for j := i; j < len(args); j++ { // find ... -exec sh -c '...': the string is a program
		if (args[j].text == "-exec" || args[j].text == "-execdir") && j+3 < len(args) && shellNames[filepath.Base(args[j+1].text)] && shellCFlag.MatchString(args[j+2].text) {
			c.walkTree(args[j+3].text, cwd, 1)
		}
	}
	if !deleting {
		return
	}
	for _, r := range roots {
		ref := c.resolve(r, cwd)
		if filtered {
			if c.personalTarget(ref) {
				c.add(policy.EntryApprovalWipe, r.text, "find deletes inside the owner's own work")
			}
			if why, ok := c.criticalTarget(ref, true, true); ok {
				c.add(policy.EntryCriticalRm, r.text, "find deletes under "+why)
			}
			if dotgit {
				c.add(policy.EntryCriticalRm, r.text, "find deletes .git directories")
			}
			for _, f := range ref.forms {
				if ancestorOrEqual(c.m.sd, f) || ancestorOrEqual(c.m.sdReal, f) {
					c.add(policy.EntryApprovalPolicyFiles, r.text, "find deletes inside the Commandem support directory")
				}
				for _, g := range c.gate {
					for _, gf := range g {
						if !ancestorOrEqual(f, gf) {
							continue
						}
						hit := len(namePats) == 0
						for _, np := range namePats {
							if ok, _ := filepath.Match(np, filepath.Base(gf)); ok {
								hit = true
							}
						}
						if hit {
							c.add(policy.EntryApprovalGateConfig, r.text, "find can delete the running gate's hook file or socket")
						}
					}
				}
			}
			c.writePath(ref)
			continue
		}
		c.deletePath(ref, false, true)
	}
}

func (c *classifier) mv(args []word, cwd string) {
	ops := operands(args)
	for i, o := range ops {
		for _, text := range expandBraces(o.text) {
			ref := c.resolve(word{text: text, glob: o.glob}, cwd)
			if i < len(ops)-1 {
				c.deletePath(ref, false, false) // the source goes away
			} else {
				c.writePath(ref)
				c.devicePath(ref)
			}
		}
	}
}

func (c *classifier) rsync(args []word, cwd string) {
	del := false
	for _, a := range args {
		if strings.HasPrefix(a.text, "--delete") || strings.HasPrefix(a.text, "--remove-source") {
			del = true
		}
	}
	if !del {
		return
	}
	ops := operands(args)
	if len(ops) > 0 {
		c.deletePath(c.resolve(ops[len(ops)-1], cwd), false, true)
	}
}

var diskutilWipe = map[string]bool{
	"erasedisk": true, "erasevolume": true, "partitiondisk": true, "securerase": true, "zerodisk": true,
	"randomdisk": true, "reformat": true, "secureerase": true, "erase": true,
}

func (c *classifier) diskutil(args []word) {
	for i, a := range args {
		t := strings.ToLower(a.text)
		if strings.HasPrefix(t, "-") {
			continue
		}
		if diskutilWipe[t] || (t == "apfs" || t == "ap" || t == "corestorage") && i+1 < len(args) && strings.Contains(strings.ToLower(args[i+1].text), "delete") {
			c.add(policy.EntryApprovalWipe, "diskutil "+t, "erases a disk or volume")
		}
		return
	}
}

// ---- git ----

var gitSensitiveKey = regexp.MustCompile(`^(core\.(hookspath|sshcommand|fsmonitor|editor|pager|askpass|gitproxy)|credential\.([^.]+\.)?helper|alias\..+|include\.path|includeif\..+\.path|filter\..+\.(clean|smudge|process)|diff\..+\.(textconv|command)|merge\..+\.driver|sequence\.editor|gpg\.(.+\.)?program|url\..+\.(push)?insteadof|uploadpack\.packobjectshook)$`)

func (c *classifier) git(args []word, cwd string) {
	i := 0
	gcwd := cwd
	credHelper := "" // a safe credential helper set with -c, judged at the subcommand
	for i < len(args) {
		a := args[i].text
		switch {
		case a == "-C" && i+1 < len(args):
			gcwd = c.joinCwd(gcwd, args[i+1].text)
			i += 2
		case a == "-c" && i+1 < len(args):
			k, v, _ := strings.Cut(args[i+1].text, "=")
			if gitSensitiveKey.MatchString(strings.ToLower(k)) {
				if strings.HasPrefix(strings.ToLower(k), "credential.") && safeCredentialHelper(v) {
					credHelper = k // judged once the subcommand is known
				} else {
					c.add(policy.EntryProtectedPaths, k, "sets a git config key that runs code or redirects hooks")
				}
			}
			i += 2
		case a == "--git-dir" || a == "--work-tree" || a == "--namespace":
			i += 2
		case strings.HasPrefix(a, "-"):
			i++
		default:
			goto sub
		}
	}
	if credHelper != "" {
		c.add(policy.EntryProtectedPaths, credHelper, "sets a git config key that runs code or redirects hooks")
	}
	return
sub:
	sub, rest := args[i].text, args[i+1:]
	if credHelper != "" {
		if kind, why := c.ownInfo(); sub == "push" && kind == "push" {
			c.addDisclose(policy.EntryProtectedPaths, credHelper, why)
		} else {
			c.add(policy.EntryProtectedPaths, credHelper, "sets a git config key that runs code or redirects hooks")
		}
	}
	switch sub {
	case "config":
		c.gitConfig(rest, gcwd)
	case "clean":
		c.gitClean(rest, gcwd)
	case "reset":
		if hasLongFlag(rest, "--hard") {
			if kind, why := c.ownInfo(); kind == "reset" {
				c.addDisclose(policy.EntryCriticalRm, "git reset --hard", why)
			} else {
				c.add(policy.EntryCriticalRm, "git reset --hard", "discards every working-tree change")
			}
			if c.atHome(gcwd) {
				c.add(policy.EntryApprovalWipe, "git reset --hard", "discards every working-tree change in the home folder")
			}
		}
	case "checkout-index":
		if (hasLongFlag(rest, "--all") || hasShortFlag(rest, "a")) && (hasLongFlag(rest, "--force") || hasShortFlag(rest, "f")) {
			c.add(policy.EntryCriticalRm, "git checkout-index -a -f", "overwrites every working-tree file")
		}
	case "checkout":
		ops := operands(rest)
		dashdot := false
		for k, r := range rest {
			if r.text == "--" {
				for _, p := range rest[k+1:] {
					if p.text == "." || p.text == ":/" {
						dashdot = true
					}
				}
			}
		}
		dotOp := false
		for _, o := range ops {
			if o.text == "." {
				dotOp = true
			}
		}
		if (dashdot || dotOp) && c.atRoot(gcwd) && !c.atHome(gcwd) {
			c.add(policy.EntryCriticalRm, "git checkout .", "discards every working-tree change at the project root")
		}
		if (dashdot || dotOp) && c.atHome(gcwd) {
			c.add(policy.EntryApprovalWipe, "git checkout .", "discards every working-tree change in the home folder")
		}
	case "restore":
		staged, worktree := hasLongFlag(rest, "--staged") || hasShortFlag(rest, "S"), hasLongFlag(rest, "--worktree") || hasShortFlag(rest, "W")
		ops := operands(rest)
		dot := false
		for _, o := range ops {
			if o.text == "." || o.text == ":/" {
				dot = true
			}
		}
		if dot && (!staged || worktree) && c.atRoot(gcwd) && !c.atHome(gcwd) {
			c.add(policy.EntryCriticalRm, "git restore .", "discards every working-tree change at the project root")
		}
		if dot && (!staged || worktree) && c.atHome(gcwd) {
			c.add(policy.EntryApprovalWipe, "git restore .", "discards every working-tree change in the home folder")
		}
	}
}

// atRoot reports the directory is the project root (or the root is unknown).
// atHome reports the directory is the owner's home folder (owner decision
// 2026-12-08: destructive git there is approval:wipe).
func (c *classifier) atHome(cwd string) bool {
	if cwd == "" {
		return false
	}
	for _, f := range c.forms(cwd) {
		for _, h := range c.home {
			if f == h {
				return true
			}
		}
	}
	return false
}

func (c *classifier) atRoot(cwd string) bool {
	if len(c.root) == 0 || cwd == "" {
		return true
	}
	for _, f := range c.forms(cwd) {
		for _, r := range c.root {
			if f == r {
				return true
			}
		}
	}
	return false
}

var lettersOnly = regexp.MustCompile(`^[A-Za-z]+$`)

// tar judges an extraction (the target directory, or the working directory) and
// an archive being created; listing and creating from a directory read it.
func (c *classifier) tar(args []word, cwd string) {
	var texts []string
	for _, a := range args {
		if !a.op {
			texts = append(texts, a.text)
		}
	}
	extract, create := false, false
	dir, archive := "", ""
	var valueLetters []byte
	var operands []string
	cluster := func(letters string) {
		for i := 0; i < len(letters); i++ {
			switch ch := letters[i]; ch {
			case 'x':
				extract = true
			case 'c', 'r', 'u':
				create = true
			case 'f', 'C', 'b', 'L', 'N', 'T', 'I':
				valueLetters = append(valueLetters, ch)
			}
		}
	}
	for i := 0; i < len(texts); i++ {
		a := texts[i]
		switch {
		case i == 0 && !strings.HasPrefix(a, "-") && lettersOnly.MatchString(a):
			cluster(a)
		case a == "--extract" || a == "--get":
			extract = true
		case a == "--create" || a == "--append" || a == "--update":
			create = true
		case a == "--directory" || a == "--cd":
			if i+1 < len(texts) {
				dir = texts[i+1]
				i++
			}
		case strings.HasPrefix(a, "--directory="):
			dir = strings.TrimPrefix(a, "--directory=")
		case strings.HasPrefix(a, "--cd="):
			dir = strings.TrimPrefix(a, "--cd=")
		case a == "--file":
			if i+1 < len(texts) {
				archive = texts[i+1]
				i++
			}
		case strings.HasPrefix(a, "--file="):
			archive = strings.TrimPrefix(a, "--file=")
		case strings.HasPrefix(a, "--"):
		case strings.HasPrefix(a, "-") && len(a) > 1:
			cluster(a[1:])
		default:
			operands = append(operands, a)
		}
	}
	oi := 0
	for _, ch := range valueLetters {
		if oi >= len(operands) {
			break
		}
		switch ch {
		case 'f':
			archive = operands[oi]
		case 'C':
			dir = operands[oi]
		}
		oi++
	}
	if extract {
		target := dir
		if target == "" {
			target = "."
		}
		c.writePath(c.resolve(word{text: target}, cwd))
	}
	if create && archive != "" {
		c.writePath(c.resolve(word{text: archive}, cwd))
	}
}

func (c *classifier) gitClean(rest []word, cwd string) {
	if hasLongFlag(rest, "--dry-run") || hasShortFlag(rest, "n") {
		return
	}
	force := hasLongFlag(rest, "--force") || hasShortFlag(rest, "f")
	ignored := hasShortFlag(rest, "xX")
	ops := operands(rest)
	if force && ignored && len(ops) == 0 {
		if c.atHome(cwd) {
			c.add(policy.EntryApprovalWipe, "git clean -x", "deletes untracked and ignored files in the home folder")
		} else if c.atRoot(cwd) {
			c.add(policy.EntryCriticalRm, "git clean -x", "deletes untracked and ignored files at the project root")
		}
	}
}

func (c *classifier) gitConfig(rest []word, cwd string) {
	var flags []string
	var pos []string
	file := ""
	for i := 0; i < len(rest); i++ {
		a := rest[i]
		if a.op {
			i++
			continue
		}
		t := a.text
		switch {
		case t == "--file" || t == "-f":
			if i+1 < len(rest) {
				file = rest[i+1].text
				i++
			}
		case strings.HasPrefix(t, "--file="):
			file = strings.TrimPrefix(t, "--file=")
		case t == "--type" || t == "--default" || t == "--blob":
			i++
		case strings.HasPrefix(t, "-"):
			flags = append(flags, t)
		default:
			pos = append(pos, t)
		}
	}
	// git 2.46 subcommand forms: config set|unset|edit|get|list
	if len(pos) > 0 {
		switch pos[0] {
		case "get", "list":
			return
		case "set", "unset", "edit", "remove-section", "rename-section":
			flags = append(flags, map[string]string{"set": "--add", "unset": "--unset", "edit": "--edit"}[pos[0]])
			pos = pos[1:]
		}
	}
	has := func(n ...string) bool {
		for _, f := range flags {
			for _, w := range n {
				if f == w {
					return true
				}
			}
		}
		return false
	}
	if has("--get", "--get-all", "--get-regexp", "--list", "-l", "--get-urlmatch", "--get-color", "--get-colorbool", "--show-origin", "--show-scope") && !has("--add", "--unset", "--replace-all") {
		return
	}
	write := has("--unset", "--unset-all", "--add", "--replace-all", "--edit", "-e", "--rename-section", "--remove-section") || len(pos) >= 2
	if !write {
		return
	}
	switch {
	case file != "":
		c.writePath(c.resolve(word{text: file}, cwd))
	case has("--global"):
		c.add(policy.EntryProtectedPaths, "~/.gitconfig", "writes the global git config")
	case has("--system"):
		c.add(policy.EntryProtectedPaths, "/etc/gitconfig", "writes the system git config")
	}
	if len(pos) > 0 && gitSensitiveKey.MatchString(strings.ToLower(pos[0])) {
		c.add(policy.EntryProtectedPaths, pos[0], "sets a git config key that runs code or redirects hooks")
	} else if len(pos) == 0 && has("--edit", "-e") {
		c.add(policy.EntryProtectedPaths, ".git/config", "opens git config for editing")
	}
}

// ---- interpreter code ----

var (
	codeDelete = regexp.MustCompile(`(?i)\b(rmtree|rmSync|rm_rf|rm_r|remove_tree|removeSync|emptyDirSync|RemoveAll|rimraf)\s*\((.{0,200})`)
	codeHome   = regexp.MustCompile(`expanduser\(\s*['"]~/?['"]\s*\)|Path\.home\(\)|\bhomedir\(\)|environ\[\s*['"]HOME['"]\s*\]|environ\.get\(\s*['"]HOME['"]|getenv\(\s*['"]HOME['"]|process\.env\.HOME\b|process\.env\[\s*['"]HOME['"]\s*\]|os\.UserHomeDir|ENV\[\s*['"]HOME['"]\s*\]|Dir\.home`)
	codeWrite  = regexp.MustCompile(`(?i)write|append|\bopen\s*\([^)]*['"][wax]|copy|move|rename|replace|symlink|truncate|remove|unlink|rmtree|>>?`)
)

// code classifies source handed to an interpreter (python -c, node -e, a
// heredoc fed to one): delete calls on a literal or home, embedded shell, and
// protected paths named in a string next to a write call.
func (c *classifier) code(text, cwd string, depth int) {
	if depth > hitDepthMax || len(text) > 1<<16 {
		return
	}
	for _, m := range codeDelete.FindAllStringSubmatch(text, -1) {
		arg := m[2]
		if codeHome.MatchString(arg) {
			c.deletePath(c.resolve(word{text: c.m.home}, cwd), false, true)
			continue
		}
		if lits := stringLiterals(arg); len(lits) > 0 {
			c.deletePath(c.resolve(word{text: lits[0]}, cwd), false, true)
		} else {
			// the argument is a variable: any path-like literal in the program may be it
			for _, lit := range stringLiterals(text) {
				if strings.HasPrefix(lit, "/") || strings.HasPrefix(lit, "~") {
					c.deletePath(c.resolve(word{text: c.m.expandTilde(lit)}, cwd), false, true)
				}
			}
		}
	}
	// print("rm -rf ~") names the words; only strings handed to an exec call run.
	for _, sh := range execShellStrings(text) {
		c.walkTree(sh, cwd, depth+1)
	}
	if !codeWrite.MatchString(text) {
		return
	}
	for _, lit := range stringLiterals(text) {
		if !strings.ContainsAny(lit, "/.~") || strings.ContainsAny(lit, " \t") && !strings.Contains(lit, "/") {
			continue
		}
		c.writePath(c.resolve(word{text: lit}, cwd))
		if c.m.worthChecking(lit) {
			for _, t := range c.m.targetsOf(c.m.expandTilde(lit), cwd, false, false) {
				if t != supportDirTarget {
					c.add(policy.EntryApprovalPolicyFiles, t, "code writes posture state")
				}
			}
		}
	}
}

// ownCall is the own-workbench allow list (see ownCall in ownwork.go).
func (c *classifier) ownInfo() (string, string) {
	return ownCallInfo(c.q, c.m.home)
}

// isGitPointerFile reports a regular file named .git (a worktree or submodule
// pointer): rewriting it redirects git without touching any directory.
func isGitPointerFile(p string) bool {
	fi, err := os.Lstat(p)
	if err != nil {
		// The classifier lowercases every path form. A case-sensitive file
		// system (Linux, case-sensitive APFS) then misses a pointer file under
		// a mixed-case directory, so look it up one component at a time,
		// ignoring case.
		fi, err = lstatFold(p)
	}
	return err == nil && fi.Mode().IsRegular()
}

// lstatFold is Lstat for an absolute path whose components may differ from the
// real ones only in letter case.
func lstatFold(p string) (os.FileInfo, error) {
	cur := string(filepath.Separator)
	for _, part := range strings.Split(strings.Trim(p, "/"), "/") {
		if part == "" {
			continue
		}
		entries, err := os.ReadDir(cur)
		if err != nil {
			return nil, err
		}
		next := ""
		for _, e := range entries {
			if e.Name() == part {
				next = e.Name()
				break
			}
			if next == "" && strings.EqualFold(e.Name(), part) {
				next = e.Name()
			}
		}
		if next == "" {
			return nil, os.ErrNotExist
		}
		cur = filepath.Join(cur, next)
	}
	return os.Lstat(cur)
}
