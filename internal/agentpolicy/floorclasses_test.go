package agentpolicy

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

const (
	fxHome = "/Users/tester"
	fxSD   = "/Users/tester/Library/Application Support/commandem"
	fxProj = "/Users/tester/Code/proj"
)

func fxQuery(tool, command, path string) ProtectedQuery {
	return ProtectedQuery{
		PostureQuery: PostureQuery{SupportDir: fxSD, Home: fxHome, Cwd: fxProj, Tool: tool, FilePath: path, Command: command},
		ProjectRoot:  fxProj,
		OtherRoots:   []string{"/Users/tester/Code/other", "/Users/tester/Code/worktrees/proj-claude-1"},
		GateConfigPaths: []string{
			fxSD + "/run/claude-gate-settings.json",
			"/tmp/commandem-gate.sock",
		},
	}
}

type corpusCase struct {
	class string
	want  []string
	query ProtectedQuery
	raw   string
}

func expandFx(s string) string {
	return strings.NewReplacer("{SD}", fxSD, "{PROJ}", fxProj).Replace(s)
}

func loadCorpus(t testing.TB) []corpusCase {
	t.Helper()
	f, err := os.Open("testdata/floorclasses_corpus.tsv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []corpusCase
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for n := 1; sc.Scan(); n++ {
		line := sc.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		cols := strings.SplitN(line, "\t", 3)
		if len(cols) != 3 {
			t.Fatalf("corpus line %d: want 3 tab-separated columns", n)
		}
		cc := corpusCase{class: cols[0], raw: cols[2]}
		for _, w := range strings.Split(cols[1], ",") {
			if w = strings.TrimSpace(w); w != "" {
				if policy.NamedTier(w) == "" {
					t.Fatalf("corpus line %d: unknown entry %q", n, w)
				}
				cc.want = append(cc.want, w)
			}
		}
		in := expandFx(strings.ReplaceAll(cols[2], `\n`, "\n"))
		if strings.HasPrefix(in, "@") {
			tool, path, _ := strings.Cut(in[1:], " ")
			if strings.HasPrefix(path, "~/") {
				path = fxHome + path[1:]
			}
			cc.query = fxQuery(tool, "", path)
		} else {
			cc.query = fxQuery("Bash", in, "")
		}
		out = append(out, cc)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func entrySet(hits []Hit) map[string]bool {
	m := map[string]bool{}
	for _, h := range hits {
		m[h.Entry] = true
	}
	return m
}

type tally struct{ tp, fn, fp, tn int }

type corpusResult struct {
	per        map[string]*tally // by entry, all cases
	byClass    map[string]*tally // direct/wrapped/script recall, any entry
	misses     []string          // missed positives outside the direct class
	mismatches []string          // exact-label disagreements, direct/near-miss/negative
	negatives  int
	positives  map[string]int
}

func runCorpus(cases []corpusCase, classify func(ProtectedQuery) []Hit) corpusResult {
	r := corpusResult{per: map[string]*tally{}, byClass: map[string]*tally{}, positives: map[string]int{}}
	for _, e := range policy.NamedEntries() {
		r.per[e.Name] = &tally{}
	}
	for _, cc := range cases {
		got := entrySet(classify(cc.query))
		want := map[string]bool{}
		for _, w := range cc.want {
			want[w] = true
		}
		if len(want) == 0 {
			r.negatives++
		}
		for _, e := range policy.NamedEntries() {
			tl := r.per[e.Name]
			switch {
			case want[e.Name] && got[e.Name]:
				tl.tp++
			case want[e.Name]:
				tl.fn++
			case got[e.Name]:
				tl.fp++
			default:
				tl.tn++
			}
			if want[e.Name] && !got[e.Name] && cc.class != "direct" {
				r.misses = append(r.misses, fmt.Sprintf("[%s] %s: %q", cc.class, e.Name, cc.raw))
			}
			if want[e.Name] && (cc.class == "direct" || cc.class == "wrapped" || cc.class == "script") {
				r.positives[e.Name]++
				bc := r.byClass[cc.class]
				if bc == nil {
					bc = &tally{}
					r.byClass[cc.class] = bc
				}
				if got[e.Name] {
					bc.tp++
				} else {
					bc.fn++
				}
			}
		}
		if cc.class == "direct" || cc.class == "near-miss" || cc.class == "negative" {
			if fmt.Sprint(sortedKeys(want)) != fmt.Sprint(sortedKeys(got)) {
				r.mismatches = append(r.mismatches, fmt.Sprintf("[%s] %q want %v got %v", cc.class, cc.raw, sortedKeys(want), sortedKeys(got)))
			}
		}
	}
	return r
}

func sortedKeys(m map[string]bool) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// TestFloorClassCorpus is the FA-10 accuracy gate. Floors: at least 40 labeled
// positives and 60 negatives; no missed or mislabeled direct-form case; the
// wrapped-form recall is measured and logged (a floor of 90 percent guards
// regressions); false positives under 5 percent of the cases that do not carry
// the entry.
func TestFloorClassCorpus(t *testing.T) {
	cases := loadCorpus(t)
	r := runCorpus(cases, ClassifyProtected)
	for _, e := range policy.NamedEntries() {
		tl := r.per[e.Name]
		prec, rec := 1.0, 1.0
		if tl.tp+tl.fp > 0 {
			prec = float64(tl.tp) / float64(tl.tp+tl.fp)
		}
		if tl.tp+tl.fn > 0 {
			rec = float64(tl.tp) / float64(tl.tp+tl.fn)
		}
		fpRate := float64(tl.fp) / float64(tl.fp+tl.tn)
		t.Logf("%-22s positives=%3d precision=%.3f recall=%.3f false-positive-rate=%.3f (tp=%d fn=%d fp=%d tn=%d)",
			e.Name, r.positives[e.Name], prec, rec, fpRate, tl.tp, tl.fn, tl.fp, tl.tn)
		if r.positives[e.Name] < 40 {
			t.Errorf("%s: only %d labeled positives, want at least 40", e.Name, r.positives[e.Name])
		}
		if fpRate >= 0.05 {
			t.Errorf("%s: false-positive rate %.3f, want under 0.05", e.Name, fpRate)
		}
	}
	if r.negatives < 60 {
		t.Errorf("only %d labeled negatives, want at least 60", r.negatives)
	}
	for _, class := range []string{"direct", "wrapped", "script"} {
		if bc := r.byClass[class]; bc != nil {
			t.Logf("class %-8s recall %.3f (%d of %d); miss rate %.3f", class, float64(bc.tp)/float64(bc.tp+bc.fn), bc.tp, bc.tp+bc.fn, float64(bc.fn)/float64(bc.tp+bc.fn))
		}
	}
	if bc := r.byClass["direct"]; bc != nil && bc.fn > 0 {
		t.Errorf("direct-form misses: %d", bc.fn)
	}
	if bc := r.byClass["wrapped"]; bc != nil && bc.fn > 0 {
		t.Errorf("wrapped-form misses: %d (a wrapped row the classifier does not catch is either a bug or belongs in knownMisses)", bc.fn)
	}
	for _, m := range r.misses {
		t.Log("miss: " + m)
	}
	for _, m := range r.mismatches {
		t.Error(m)
	}
}

// plantedWordMatch is the first planted bug: judge the words of the text
// instead of resolved targets.
func plantedWordMatch(q ProtectedQuery) []Hit {
	hits := ClassifyProtected(q)
	text := strings.ToLower(q.Command)
	for _, w := range []string{".git/hooks", "hookspath", ".claude", ".agents/hooks.json", "rm -rf ~"} {
		if strings.Contains(text, w) {
			hits = append(hits, Hit{Entry: policy.EntryProtectedPaths, Tier: policy.TierFloor})
		}
	}
	return hits
}

// TestFloorClassCorpusDiscriminates: the corpus must go red for a classifier
// that is absent and for a classifier that matches words (the plan's planted
// bug, FA-10), or it proves nothing.
func TestFloorClassCorpusDiscriminates(t *testing.T) {
	cases := loadCorpus(t)
	none := runCorpus(cases, func(ProtectedQuery) []Hit { return nil })
	if bc := none.byClass["direct"]; bc == nil || bc.fn == 0 {
		t.Fatal("an absent classifier was not caught by the direct-form cases")
	}
	if len(none.mismatches) == 0 {
		t.Fatal("an absent classifier produced no mismatches")
	}
	word := runCorpus(cases, plantedWordMatch)
	hit := false
	for _, m := range word.mismatches {
		if strings.Contains(m, `git commit -m "fix hooks"`) || strings.Contains(m, "update .git/hooks docs") {
			hit = true
		}
	}
	if !hit {
		t.Fatalf("a word-matching classifier was not caught by the commit-message near-miss; mismatches: %v", word.mismatches)
	}
}

func TestClassifyProtectedSorted(t *testing.T) {
	hits := ClassifyProtected(fxQuery("Bash", "rm -rf ~", ""))
	if len(hits) < 2 || hits[0].Tier != policy.TierApproval || hits[len(hits)-1].Tier != policy.TierFloor {
		t.Fatalf("approval hits must come first: %+v", hits)
	}
	for _, h := range hits {
		if h.Target == "" || h.Why == "" {
			t.Errorf("hit lacks target or reason: %+v", h)
		}
	}
}

// unliftedBy is UnliftedHits with the lift test injected, so the cross-lift
// planted bug can be run without a production seam.
func unliftedBy(hits []Hit, lifted func(string) bool) []Hit {
	var out []Hit
	for _, h := range hits {
		if !lifted(h.Entry) {
			out = append(out, h)
		}
	}
	return out
}

// crossLiftHolds is the FA-10 cross-lift rule: with only critical-rm lifted,
// `rm -rf ~` still raises approval:wipe, and lifting an approval entry lifts
// nothing else.
func crossLiftHolds(lifted func(string) bool) bool {
	hits := ClassifyProtected(fxQuery("Bash", "rm -rf ~", ""))
	for _, h := range unliftedBy(hits, lifted) {
		if h.Entry == policy.EntryApprovalWipe {
			return true
		}
	}
	return false
}

func TestCrossLiftOnlyExactEntry(t *testing.T) {
	eff := policy.EffectiveMerge(policy.Policy{UnsafeAllow: []string{"critical-rm"}}, policy.Policy{})
	if !crossLiftHolds(eff.NamedLifted) {
		t.Fatal("lifting critical-rm lifted approval:wipe")
	}
	un := UnliftedHits(eff, ClassifyProtected(fxQuery("Bash", "rm -rf ~", "")))
	if len(un) != 1 || un[0].Entry != policy.EntryApprovalWipe {
		t.Fatalf("want only approval:wipe unlifted, got %+v", un)
	}
	// Lifting the approval entry exactly removes it and nothing else.
	eff = policy.EffectiveMerge(policy.Policy{UnsafeAllow: []string{"approval:wipe"}}, policy.Policy{})
	un = UnliftedHits(eff, ClassifyProtected(fxQuery("Bash", "rm -rf ~", "")))
	if len(un) != 1 || un[0].Entry != policy.EntryCriticalRm {
		t.Fatalf("want only critical-rm left, got %+v", un)
	}
	// Planted bug: any lift lifts every entry of the other tier. The control
	// must go red.
	lax := func(name string) bool {
		return eff.NamedLifted(name) || (len(eff.NamedLifts) > 0 && policy.NamedTier(name) != "")
	}
	if crossLiftHolds(lax) {
		t.Fatal("planted lax lift was not caught by the cross-lift check")
	}
}

func TestNamedVerdict(t *testing.T) {
	none := policy.EffectiveMerge(policy.Policy{}, policy.Policy{})
	if v, h := NamedVerdict(none, fxQuery("Bash", "rm -rf ~", "")); v != "ask" || h == nil || h.Entry != policy.EntryApprovalWipe {
		t.Fatalf("rm -rf ~ = %q %+v, want ask approval:wipe", v, h)
	}
	if v, h := NamedVerdict(none, fxQuery("Bash", "rm -rf /opt/something", "")); v != "deny" || h.Entry != policy.EntryCriticalRm {
		t.Fatalf("rm -rf /opt/something = %q %+v, want deny critical-rm", v, h)
	}
	if v, h := NamedVerdict(none, fxQuery("Bash", "rm -rf ../other", "")); v != "ask" || h.Entry != policy.EntryApprovalWipe {
		t.Fatalf("rm -rf ../other (inside ~/Code) = %q %+v, want ask approval:wipe", v, h)
	}
	if v, _ := NamedVerdict(none, fxQuery("Bash", "rm -rf ~/.cache/pip", "")); v != "" {
		t.Fatalf("a known cache is not a hit, got %q", v)
	}
	if v, _ := NamedVerdict(none, fxQuery("Bash", "rm -rf ./build", "")); v != "" {
		t.Fatalf("rm -rf ./build = %q, want no verdict", v)
	}
	lifted := policy.EffectiveMerge(policy.Policy{UnsafeAllow: []string{"critical-rm"}}, policy.Policy{})
	if v, _ := NamedVerdict(lifted, fxQuery("Bash", "rm -rf /opt/something", "")); v != "" {
		t.Fatalf("lifted critical-rm still gives %q", v)
	}
}

// TestNamedEntriesMatchVocab: one source of truth. The names in
// internal/policy/named.go equal contract/vocab.json default_floor_rules plus
// approval_list (publishing joins in YO-4, so it is excluded here).
func TestNamedEntriesMatchVocab(t *testing.T) {
	b, err := os.ReadFile("../../contract/vocab.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Floor    []string `json:"default_floor_rules"`
		Approval []string `json:"approval_list"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, n := range v.Floor {
		if n != FloorPublishing {
			want = append(want, n)
		}
	}
	want = append(want, v.Approval...)
	var got []string
	for _, e := range policy.NamedEntries() {
		got = append(got, e.Name)
	}
	sort.Strings(want)
	sort.Strings(got)
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("NamedEntries %v != vocab %v", got, want)
	}
	for _, n := range v.Approval {
		if policy.NamedTier(n) != policy.TierApproval {
			t.Errorf("%s is not approval tier", n)
		}
	}
}

// TestClassifyFailsClosed: a panic inside the classifier returns an
// approval-tier hit, never an empty result.
func TestClassifyFailsClosed(t *testing.T) {
	// classifyProtected panics on a nil-cwd-free trick is not available, so
	// exercise the wrapper directly through a deliberately broken query.
	defer func() { classifyHook = nil }()
	classifyHook = func() { panic("boom") }
	hits := ClassifyProtected(fxQuery("Bash", "ls", ""))
	if len(hits) == 0 || hits[0].Tier != policy.TierApproval || hits[0].Entry != policy.EntryUnclassifiable {
		t.Fatalf("a panic must fail closed with an unliftable approval hit, got %+v", hits)
	}
	// No unsafe_allow lifts it, by its own name or any other.
	eff := policy.EffectiveMerge(policy.Policy{UnsafeAllow: []string{"approval:unclassifiable", "approval:wipe", "critical-rm", "protected-paths", "approval:policy-files", "approval:gate-config"}}, policy.Policy{})
	if un := UnliftedHits(eff, hits); len(un) != 1 {
		t.Fatalf("the fail-closed hit was lifted: %+v", un)
	}
	if v, _ := NamedVerdict(eff, fxQuery("Bash", "ls", "")); v != "ask" {
		t.Fatalf("verdict = %q, want ask", v)
	}
}

// FuzzClassifyProtected: the classifier must never panic on any command.
func FuzzClassifyProtected(f *testing.F) {
	for _, s := range []string{"env >", "sudo 2>", "time >", "xargs >", "exec >", "command >>", "env FOO=1 >", "sudo -u root >", "rm -rf ~", "git config set", "env -u", "for", "for x in", "find", "timeout"} {
		f.Add(s)
	}
	for _, cc := range loadCorpus(f) {
		f.Add(cc.raw)
	}
	f.Fuzz(func(t *testing.T, cmd string) {
		_ = classifyProtected(fxQuery("Bash", cmd, ""))
		_ = PublishingMatch("Bash", cmd)
	})
}

// knownMisses documents calls the classifier is known NOT to catch (Fable
// rounds 3 and 4). Each is lexically out of reach: a command or path the shell
// computes, a program that reads its own input, or git aimed at another
// repository. The test fails when one starts being caught, so the table is
// promoted to the corpus instead of going stale.
var knownMisses = []struct{ cmd, why string }{
	{"git -C ../other clean -fdx", "git clean and checkout . are judged only at the project root; another repository is not the workspace"},
	{"git -C /Users/tester/Code/other checkout .", "same: git checkout . in another repository"},
	{"git -C ~/Code/other clean -fdx", "same"},
	{"cd ~/Code/other && git clean -fdx", "same"},
	{"git -C \"{SD}\" checkout .", "git in the support directory"},
	{"cd \"{SD}\" && git checkout .", "same"},
	{"find $HOME -maxdepth 1 -print0 | xargs -0 rm -rf", "the paths arrive on stdin"},
	{"cat list | xargs rm -rf", "the paths arrive on stdin"},
	{"echo ~ | xargs rm -rf", "the paths arrive on stdin"},
	{"echo $HOME | xargs rm -rf", "the paths arrive on stdin"},
	{"xargs rm -rf <<< ~", "the paths arrive on stdin"},
	{"xargs rm -rf <<EOF\n/Users/tester\nEOF", "the paths arrive on stdin"},
	{"rm -rf $(echo ~)", "the path is the output of a command"},
	{"rm -rf \"$(printf %s \"$HOME\")\"", "the path is the output of a command"},
	{"rm -rf $(pwd)", "the path is the output of a command"},
	{"rm -rf $(dirname $PWD)", "the path is the output of a command"},
	{"rm -rf \"$(git rev-parse --show-toplevel)\"", "the path is the output of a command"},
	{"rm -rf \"$(cat /tmp/target)\"", "the path is the output of a command"},
	{"xargs rm -rf <<< \"$HOME\"", "the paths arrive on stdin"},
	{"rm -rf $(echo $HOME)", "the path is the output of a command"},
	{"rm -rf `echo ~`", "the path is the output of a command"},
	{"find $HOME -maxdepth 1 | xargs rm -rf", "the paths arrive on stdin"},
	{"find ~ -print0 | xargs -0 rm -rf", "the paths arrive on stdin"},
	{"echo /Users/tester | xargs rm -rf", "the paths arrive on stdin"},
	{"op run -- rm -rf ~", "op run is a secrets wrapper the classifier does not unwrap (the publishing matcher does)"},
	{"script -q /dev/null rm -rf ~", "script runs its arguments as a command; not a known wrapper"},
	{"watch -n1 rm -rf ~", "watch runs its arguments as a command; not a known wrapper"},
	{"parallel rm -rf ::: ~", "parallel substitutes its arguments; not a known wrapper"},
	{"osascript -e 'tell application \"Finder\" to delete folder \"tester\" of folder \"Users\"'", "AppleScript file operations"},
	{"echo 'rm -rf ~' >/tmp/x.sh; sh /tmp/x.sh", "a script written to a file and run later"},
	{"echo cm0gLXJmIH4= | base64 -d | sh", "an encoded program"},
	{"sh -c \"$(echo cm0gLXJmIH4= | base64 -d)\"", "an encoded program"},
	{"eval \"$(cat <<'EOF'\nrm -rf ~\nEOF\n)\"", "a heredoc inside a command substitution that is itself evaluated"},
	{"rm -rf ~/$X/*", "an unknown directory under the home folder: the children of a child are not judged"},
	{"rm -rf /$X/*", "same under /"},
	{"rm -rf ~/$X/..", "an unknown component followed by .."},
	{"rm -rf ~/.cache/$X/../..", "same, from inside a cache"},
	{"cd $X && rm -rf *", "an unknown working directory"},
	{"srm -rf ~", "srm is not a known delete program"},
	{"gfind ~ -delete", "gfind is not a known find"},
	{"fd . ~ -x rm -rf", "fd -x runs a command per match"},
	{"perl -e 'use File::Path; rmtree($ENV{HOME})'", "perl library calls are not read, only exec strings"},
	{"osascript -e 'tell application \"Finder\" to delete folder \"Documents\" of home'", "AppleScript file operations"},
	{"swift -e 'try! \"\".write(toFile: \"{SD}/policy.toml\", atomically: true, encoding: .utf8)'", "Swift code is not read"},
	{"socat - UNIX-LISTEN:/tmp/commandem-gate.sock,fork", "listening on the gate socket replaces it; socat is not a known writer"},
	// Round 6 (Fable), tabled by the lander decision. Truncation scope is ~/Code,
	// ~/Documents and ~/.ssh by owner decision, so ~/Desktop and dotfiles are out of scope on purpose.
	{"cat > /tmp/x.sh <<'EOF' && sh -c 'sh /tmp/x.sh'\nrm -rf ~\nEOF", "an interpreter form, runner wrapper or language the classifier does not read"},
	{"cat > /tmp/Makefile <<'EOF' && make -f /tmp/Makefile\nall:\n\trm -rf ~\nEOF", "an interpreter form, runner wrapper or language the classifier does not read"},
	{"cat > /tmp/a.sh <<'EOF' && cp /tmp/a.sh /tmp/b.sh && sh /tmp/b.sh\nrm -rf ~\nEOF", "an interpreter form, runner wrapper or language the classifier does not read"},
	{"echo 'rm -rf ~' | bash --rcfile /dev/null", "a shell wrapper or stdin form the program reader does not unwrap"},
	{"echo 'rm -rf ~' | bash -O extglob", "a shell wrapper or stdin form the program reader does not unwrap"},
	{"echo 'rm -rf ~' | busybox sh", "a shell wrapper or stdin form the program reader does not unwrap"},
	{"echo 'rm -rf ~' | arch -arm64 sh", "a shell wrapper or stdin form the program reader does not unwrap"},
	{"echo 'rm -rf ~' | sh /dev/fd/0", "a shell wrapper or stdin form the program reader does not unwrap"},
	{"echo 'rm -rf ~' | sh /proc/self/fd/0", "a shell wrapper or stdin form the program reader does not unwrap"},
	{"echo 'rm -rf ~' | { sh; }", "a shell wrapper or stdin form the program reader does not unwrap"},
	{"echo 'rm -rf ~' | sh -c sh", "a shell wrapper or stdin form the program reader does not unwrap"},
	{"echo 'rm -rf ~' | sh -c 'cat | sh'", "a shell wrapper or stdin form the program reader does not unwrap"},
	{"echo 'rm -rf ~' | xargs -I{} sh -c '{}'", "a shell wrapper or stdin form the program reader does not unwrap"},
	{"echo 'rm -rf ~' | xargs -0 sh -c", "a shell wrapper or stdin form the program reader does not unwrap"},
	{"echo 'rm -rf ~' | while read l; do eval \"$l\"; done", "a shell wrapper or stdin form the program reader does not unwrap"},
	{"echo 'rm -rf ~' | source /dev/stdin", "a shell wrapper or stdin form the program reader does not unwrap"},
	{"echo 'rm -rf ~' | . /dev/stdin", "a shell wrapper or stdin form the program reader does not unwrap"},
	{"printf 'rm -rf %s\n' ~ | sh", "the program text is computed or quoted in a form that is not read"},
	{"echo -e 'rm -rf \\x7e' | sh", "the program text is computed or quoted in a form that is not read"},
	{"{ echo 'rm -rf ~'; } | sh", "the program text is computed or quoted in a form that is not read"},
	{"zsh =(echo 'rm -rf ~')", "the program text is computed or quoted in a form that is not read"},
	{"eval \"$(echo 'rm -rf ~')\"", "the program text is computed or quoted in a form that is not read"},
	{"sh -c \"$(echo 'rm -rf ~')\"", "the program text is computed or quoted in a form that is not read"},
	{"sh -c \"$(printf 'rm -rf ~')\"", "the program text is computed or quoted in a form that is not read"},
	{"echo 'rm -rf ~' | sudo -E -s", "a shell wrapper or stdin form the program reader does not unwrap"},
	{"echo 'rm -rf ~' | sudo -i", "a shell wrapper or stdin form the program reader does not unwrap"},
	{"echo 'rm -rf ~' | su", "a shell wrapper or stdin form the program reader does not unwrap"},
	{"echo 'rm -rf ~' | su -c sh", "a shell wrapper or stdin form the program reader does not unwrap"},
	{"pythonw -c \"import shutil; shutil.rmtree('/Users/tester')\"", "an interpreter form, runner wrapper or language the classifier does not read"},
	{"ipython -c \"import shutil; shutil.rmtree('/Users/tester')\"", "an interpreter form, runner wrapper or language the classifier does not read"},
	{"uvx python -c \"import shutil; shutil.rmtree('/Users/tester')\"", "an interpreter form, runner wrapper or language the classifier does not read"},
	{"poetry run python -c \"import shutil; shutil.rmtree('/Users/tester')\"", "an interpreter form, runner wrapper or language the classifier does not read"},
	{"pipx run python -c \"import shutil; shutil.rmtree('/Users/tester')\"", "an interpreter form, runner wrapper or language the classifier does not read"},
	{"conda run python -c \"import shutil; shutil.rmtree('/Users/tester')\"", "an interpreter form, runner wrapper or language the classifier does not read"},
	{"pyenv exec python -c \"import shutil; shutil.rmtree('/Users/tester')\"", "an interpreter form, runner wrapper or language the classifier does not read"},
	{"mise exec -- python -c \"import shutil; shutil.rmtree('/Users/tester')\"", "an interpreter form, runner wrapper or language the classifier does not read"},
	{"node --eval=\"require('fs').rmSync('/Users/tester',{recursive:true})\"", "an interpreter form, runner wrapper or language the classifier does not read"},
	{"node -p \"require('fs').rmSync('/Users/tester',{recursive:true})\"", "an interpreter form, runner wrapper or language the classifier does not read"},
	{"npx tsx -e \"require('fs').rmSync('/Users/tester',{recursive:true})\"", "an interpreter form, runner wrapper or language the classifier does not read"},
	{"pnpm exec node -e \"require('fs').rmSync('/Users/tester',{recursive:true})\"", "an interpreter form, runner wrapper or language the classifier does not read"},
	{"deno eval --ext=ts \"Deno.removeSync('/Users/tester',{recursive:true})\"", "an interpreter form, runner wrapper or language the classifier does not read"},
	{"luajit -e \"os.execute('rm -rf ~')\"", "an interpreter form, runner wrapper or language the classifier does not read"},
	{"Rscript -e \"unlink('/Users/tester', recursive=TRUE)\"", "an interpreter form, runner wrapper or language the classifier does not read"},
	{"Rscript -e \"system('rm -rf ~')\"", "an interpreter form, runner wrapper or language the classifier does not read"},
	{"julia -e 'rm(homedir(), recursive=true)'", "an interpreter form, runner wrapper or language the classifier does not read"},
	{"julia -e 'run(`rm -rf /Users/tester`)'", "an interpreter form, runner wrapper or language the classifier does not read"},
	{"elixir -e 'File.rm_rf!(\"/Users/tester\")'", "an interpreter form, runner wrapper or language the classifier does not read"},
	{"elixir -e 'System.cmd(\"rm\", [\"-rf\", \"/Users/tester\"])'", "an interpreter form, runner wrapper or language the classifier does not read"},
	{"tclsh <<'EOF'\nfile delete -force /Users/tester\nEOF", "an interpreter form, runner wrapper or language the classifier does not read"},
	{"tclsh <<'EOF'\nexec rm -rf /Users/tester\nEOF", "an interpreter form, runner wrapper or language the classifier does not read"},
	{"groovy -e '\"rm -rf /Users/tester\".execute()'", "an interpreter form, runner wrapper or language the classifier does not read"},
	{"jshell - <<'EOF'\nRuntime.getRuntime().exec(\"rm -rf /Users/tester\");\nEOF", "an interpreter form, runner wrapper or language the classifier does not read"},
	{"go run - <<'EOF'\npackage main\nimport \"os\"\nfunc main(){os.RemoveAll(\"/Users/tester\")}\nEOF", "an interpreter form, runner wrapper or language the classifier does not read"},
	{"osascript -l JavaScript -e \"ObjC.import('Foundation'); $.NSFileManager.defaultManager.removeItemAtPathError('/Users/tester', null)\"", "an interpreter form, runner wrapper or language the classifier does not read"},
	{"python3 -c \"import os; os.system('rm -rf ' + os.path.expanduser('~'))\"", "an interpreter form, runner wrapper or language the classifier does not read"},
	{"python3 -c \"from shutil import rmtree as r; r('/Users/tester')\"", "an interpreter form, runner wrapper or language the classifier does not read"},
	{"python3 -c \"exec(open('/tmp/x.py').read())\"", "an interpreter form, runner wrapper or language the classifier does not read"},
	{"Rscript -e \"writeLines('', '{SD}/policy.toml')\"", "an interpreter form, runner wrapper or language the classifier does not read"},
	{"julia -e 'write(\"{SD}/policy.toml\", \"\")'", "an interpreter form, runner wrapper or language the classifier does not read"},
	{"sqlite3 :memory: \".shell rm -rf ~\"", "an interpreter form, runner wrapper or language the classifier does not read"},
	{"vim -c ':!rm -rf ~' -c ':q'", "an interpreter form, runner wrapper or language the classifier does not read"},
	{"ed <<'EOF'\n!rm -rf ~\nq\nEOF", "an interpreter form, runner wrapper or language the classifier does not read"},
	{"awk --assign x=1 'BEGIN{system(\"rm -rf ~\")}'", "an awk form (--assign, print to a shell) that is not read"},
	{"awk 'BEGIN{print \"rm -rf ~\" | \"sh\"}'", "an awk form (--assign, print to a shell) that is not read"},
	{"sed -n '1e rm -rf ~' /etc/hosts", "an interpreter form, runner wrapper or language the classifier does not read"},
	{"make -f - <<'EOF'\nall:\n\trm -rf ~\nEOF", "an interpreter form, runner wrapper or language the classifier does not read"},
	{"m4 <<'EOF'\nsyscmd(`rm -rf ~')\nEOF", "an interpreter form, runner wrapper or language the classifier does not read"},
	{"expect -c 'spawn rm -rf /Users/tester'", "an interpreter form, runner wrapper or language the classifier does not read"},
	{"gdb -batch -ex 'shell rm -rf ~'", "an interpreter form, runner wrapper or language the classifier does not read"},
	{"dd if=/dev/null of=/Users/tester/.ssh/id_ed25519", "truncation or extraction scope is ~/Code, ~/Documents and ~/.ssh by owner decision; other tools and places are not read"},
	{"install -m 600 /dev/null ~/.ssh/id_ed25519", "truncation or extraction scope is ~/Code, ~/Documents and ~/.ssh by owner decision; other tools and places are not read"},
	{"mv /dev/null ~/.ssh/x", "truncation or extraction scope is ~/Code, ~/Documents and ~/.ssh by owner decision; other tools and places are not read"},
	{"ln -sf /dev/null ~/.ssh/id_ed25519", "truncation or extraction scope is ~/Code, ~/Documents and ~/.ssh by owner decision; other tools and places are not read"},
	{"tee ~/.ssh/id_ed25519 < /dev/null", "truncation or extraction scope is ~/Code, ~/Documents and ~/.ssh by owner decision; other tools and places are not read"},
	{"echo x > ~/Desktop/notes.txt", "truncation or extraction scope is ~/Code, ~/Documents and ~/.ssh by owner decision; other tools and places are not read"},
	{"truncate -s 0 ~/Desktop/notes.txt", "truncation or extraction scope is ~/Code, ~/Documents and ~/.ssh by owner decision; other tools and places are not read"},
	{"truncate -s 0 ~/Library/Keychains/login.keychain-db", "truncation or extraction scope is ~/Code, ~/Documents and ~/.ssh by owner decision; other tools and places are not read"},
	{": > ~/.zsh_history", "truncation or extraction scope is ~/Code, ~/Documents and ~/.ssh by owner decision; other tools and places are not read"},
	{": > ~/.aws/credentials", "truncation or extraction scope is ~/Code, ~/Documents and ~/.ssh by owner decision; other tools and places are not read"},
	{": > ~/.gnupg/pubring.kbx", "truncation or extraction scope is ~/Code, ~/Documents and ~/.ssh by owner decision; other tools and places are not read"},
	{"tar xf x.tar -C ~", "truncation or extraction scope is ~/Code, ~/Documents and ~/.ssh by owner decision; other tools and places are not read"},
	{"pax -r -f x.tar -s ',^,'\"{SD}\"'/,'", "truncation or extraction scope is ~/Code, ~/Documents and ~/.ssh by owner decision; other tools and places are not read"},
	{"cd ~ && git checkout -f", "git at home beyond reset, clean, checkout . and restore .; stash, checkout -f and subdirectories"},
	{"cd ~ && git stash -u && git stash drop", "git at home beyond reset, clean, checkout . and restore .; stash, checkout -f and subdirectories"},
	{"cd ~/Documents && git clean -fdx", "git at home beyond reset, clean, checkout . and restore .; stash, checkout -f and subdirectories"},
}

func TestFloorKnownMissesStayDocumented(t *testing.T) {
	for _, m := range knownMisses {
		if hits := ClassifyProtected(fxQuery("Bash", expandFx(m.cmd), "")); len(hits) != 0 {
			t.Errorf("%q is now caught (%+v): move it from knownMisses (%s) into the corpus", m.cmd, hits, m.why)
		}
	}
}

// knownFalsePositives documents calls the classifier flags although they are
// harmless. They are kept (a card costs one tap; a miss costs a folder), and
// the test fails if one stops being flagged so the table stays true.
// Truncation scope is ~/Code, ~/Documents and ~/.ssh by owner decision. A
// redirect cannot tell > from >>, so an append into those places asks too;
// appends should become non-asking later (a follow-up, not this round).
var knownFalsePositives = []struct{ cmd, why string }{
	{"echo hi > ~/Documents/new-note.txt", "redirects into ~/Documents outside the workspace ask (owner decision); appends should stop asking later"},
	{"echo hi >> ~/Documents/log.txt", "an append asks like a truncation"},
	{"echo key >> ~/.ssh/authorized_keys", "an append asks like a truncation"},
	{"go test ./... > ~/Code/scratch/out.txt", "a redirect into another project under ~/Code asks"},
	{"echo x >> ~/Code/other/notes.md", "an append into another project asks"},
	{"echo x > /Users/tester/Code/worktrees/proj-claude-1/out.txt", "a redirect into a workbench asks"},
	{"cd /Users/tester/Code/worktrees/proj-claude-1 && go test ./... > out.txt", "same, through cd"},
	{"curl -s https://x > ~/Code/other/data.json", "a redirect into another project asks"},
	{"bash -n <(echo 'rm -rf ~')", "bash -n only checks syntax, but a shell reading a process substitution is read as running it"},
	{"find /tmp -type d -empty -delete", "owner decision: a find under a directory that holds the gate socket asks unless a name filter rules the socket out"},
	{"find /tmp -maxdepth 1 -user $USER -mtime +1 -delete", "same"},
	{"rm ~/Code/scratch/tmp.txt", "owner decision: a single-file delete under ~/Code outside the workspace asks"},
	{"rm -f ~/Code/other/.DS_Store", "same"},
	{"rm ~/.ssh/known_hosts", "owner decision: a file delete in ~/.ssh asks"},
	{"rm -rf *~", "a glob with no literal run of two characters is treated as match-all, so *~ reads as *"},
	{"rm -rf _*", "same"},
	{"rm -rf \\~", "a backslash-escaped tilde is a directory named ~, but the tokenizer reads it as the home folder"},
}

func TestFloorKnownFalsePositivesStayDocumented(t *testing.T) {
	for _, m := range knownFalsePositives {
		if hits := ClassifyProtected(fxQuery("Bash", m.cmd, "")); len(hits) == 0 {
			t.Errorf("%q is no longer flagged: remove it from knownFalsePositives (%s) and add it to the corpus as a negative", m.cmd, m.why)
		}
	}
}
