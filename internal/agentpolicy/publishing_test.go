package agentpolicy

import (
	"bufio"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
)

type pubCase struct {
	class string
	want  []string
	raw   string
}

func loadPublishingCorpus(t testing.TB) []pubCase {
	t.Helper()
	f, err := os.Open("testdata/publishing_corpus.tsv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []pubCase
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for n := 1; sc.Scan(); n++ {
		line := sc.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		cols := strings.SplitN(line, "\t", 3)
		if len(cols) != 3 {
			t.Fatalf("corpus line %d: want 3 columns", n)
		}
		pc := pubCase{class: cols[0], raw: strings.ReplaceAll(cols[2], `\n`, "\n")}
		for _, w := range strings.Split(cols[1], ",") {
			if w = strings.TrimSpace(w); w != "" {
				pc.want = append(pc.want, w)
			}
		}
		out = append(out, pc)
	}
	return out
}

func pubClasses(hits []PublishHit) []string {
	m := map[string]bool{}
	for _, h := range hits {
		m[h.Class] = true
	}
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

type pubResult struct {
	positives, negatives          int
	tp, fn, fp                    int
	byClass                       map[string][2]int // class -> {hit, total} over positives
	perClass                      map[string]*tally
	mismatches, misses, nameSlips []string
}

func runPublishing(cases []pubCase, match func(tool, command string) []PublishHit) pubResult {
	r := pubResult{byClass: map[string][2]int{}, perClass: map[string]*tally{}}
	for _, c := range []string{PublishPackage, PublishRepoVis, PublishPublicSite} {
		r.perClass[c] = &tally{}
	}
	for _, cc := range cases {
		got := pubClasses(match("Bash", cc.raw))
		gotSet, wantSet := map[string]bool{}, map[string]bool{}
		for _, g := range got {
			gotSet[g] = true
		}
		for _, w := range cc.want {
			wantSet[w] = true
		}
		if len(cc.want) == 0 {
			r.negatives++
			if len(got) > 0 {
				r.fp++
			}
		} else {
			r.positives++
			bc := r.byClass[cc.class]
			bc[1]++
			if len(got) > 0 {
				r.tp++
				bc[0]++
			} else {
				r.fn++
				r.misses = append(r.misses, fmt.Sprintf("[%s] %v: %q", cc.class, cc.want, cc.raw))
			}
			r.byClass[cc.class] = bc
		}
		for c, tl := range r.perClass {
			switch {
			case wantSet[c] && gotSet[c]:
				tl.tp++
			case wantSet[c]:
				tl.fn++
			case gotSet[c]:
				tl.fp++
			default:
				tl.tn++
			}
		}
		if cc.class != "wrapped" && cc.class != "script" && fmt.Sprint(cc.want) != fmt.Sprint(got) && (len(cc.want) > 0 || len(got) > 0) {
			r.mismatches = append(r.mismatches, fmt.Sprintf("[%s] %q want %v got %v", cc.class, cc.raw, cc.want, got))
		}
	}
	return r
}

func realMatch(tool, command string) []PublishHit { return PublishingMatch(tool, command) }

// TestPublishingCorpus is the YO-2 accuracy gate: at least 60 positives and 60
// negatives; zero misses in the direct set; a recorded, floored miss rate for
// the wrapped set; false positives under 5 percent.
func TestPublishingCorpus(t *testing.T) {
	cases := loadPublishingCorpus(t)
	r := runPublishing(cases, realMatch)
	direct, wrapped, script := r.byClass["direct"], r.byClass["wrapped"], r.byClass["script"]
	t.Logf("positives (direct+wrapped+dry-run): %d; negatives: %d", direct[1]+wrapped[1]+r.byClass["dry-run"][1], r.negatives)
	for c, tl := range r.perClass {
		prec, rec := 1.0, 1.0
		if tl.tp+tl.fp > 0 {
			prec = float64(tl.tp) / float64(tl.tp+tl.fp)
		}
		if tl.tp+tl.fn > 0 {
			rec = float64(tl.tp) / float64(tl.tp+tl.fn)
		}
		t.Logf("%-16s precision=%.3f recall=%.3f (tp=%d fn=%d fp=%d tn=%d)", c, prec, rec, tl.tp, tl.fn, tl.fp, tl.tn)
	}
	t.Logf("direct recall %d/%d, wrapped recall %d/%d (miss rate %.3f), script recall %d/%d (miss rate %.3f)",
		direct[0], direct[1], wrapped[0], wrapped[1], 1-float64(wrapped[0])/float64(wrapped[1]), script[0], script[1], 1-float64(script[0])/float64(script[1]))
	fpRate := float64(r.fp) / float64(r.negatives)
	t.Logf("false positives %d of %d negatives (%.3f)", r.fp, r.negatives, fpRate)
	if direct[1]+wrapped[1] < 60 || r.negatives < 60 {
		t.Errorf("corpus too small: %d positives, %d negatives (want 60 each)", direct[1]+wrapped[1], r.negatives)
	}
	if direct[0] != direct[1] {
		t.Errorf("direct-form misses: %d of %d", direct[1]-direct[0], direct[1])
	}
	if float64(wrapped[0])/float64(wrapped[1]) < 0.90 {
		t.Errorf("wrapped-form recall %.3f below the 0.90 floor", float64(wrapped[0])/float64(wrapped[1]))
	}
	if fpRate >= 0.05 {
		t.Errorf("false-positive rate %.3f, want under 0.05", fpRate)
	}
	for _, m := range r.misses {
		t.Log("miss: " + m)
	}
	for _, m := range r.mismatches {
		t.Error(m)
	}
}

// baselineApproveAllGoingPublic is a copy of the "going public" branch of
// internal/agents.approveAllProtected (approveall.go:44-48 at this commit),
// the only publishing recognizer on main. The plan asks for its miss rate as
// the baseline before wiring. A copy, because the original is unexported in a
// reserved package.
func baselineApproveAllGoingPublic(_, command string) []PublishHit {
	cmd := " " + strings.Join(strings.Fields(strings.ToLower(command)), " ") + " "
	has := func(parts ...string) bool {
		for _, p := range parts {
			if !strings.Contains(cmd, p) {
				return false
			}
		}
		return true
	}
	if has(" gh repo edit ", "--visibility") && (has("public") || has("internal")) ||
		has(" gh repo create ", "--public") || has(" gh api ", "private=false") || has(" gh api ", `"private":false`) {
		return []PublishHit{{Class: PublishRepoVis}}
	}
	return nil
}

func TestPublishingBaselineMissRate(t *testing.T) {
	cases := loadPublishingCorpus(t)
	base := runPublishing(cases, baselineApproveAllGoingPublic)
	pos := base.tp + base.fn
	t.Logf("baseline approveAllProtected(going public): recall %d/%d (miss rate %.3f), false positives %d",
		base.tp, pos, float64(base.fn)/float64(pos), base.fp)
	if base.fn == 0 {
		t.Fatal("the baseline misses nothing: the corpus has no case the existing recognizer fails")
	}
	real := runPublishing(cases, realMatch)
	if real.fn >= base.fn {
		t.Errorf("PublishingMatch misses %d, no better than the baseline %d", real.fn, base.fn)
	}
}

// TestPublishingCorpusDiscriminates: an absent matcher, and the plan's planted
// bug (drop --public from the repo-create rule), must turn the corpus red, with
// a named case failing.
func TestPublishingCorpusDiscriminates(t *testing.T) {
	cases := loadPublishingCorpus(t)
	none := runPublishing(cases, func(string, string) []PublishHit { return nil })
	if none.fn == 0 || len(none.mismatches) == 0 {
		t.Fatal("an absent matcher passed the corpus")
	}
	planted := runPublishing(cases, func(tool, command string) []PublishHit {
		var out []PublishHit
		for _, h := range PublishingMatch(tool, command) {
			if h.Name != "gh repo create --public" { // the dropped rule
				out = append(out, h)
			}
		}
		return out
	})
	found := false
	for _, m := range planted.mismatches {
		if strings.Contains(m, "gh repo create my-repo --public") {
			found = true
		}
	}
	if !found {
		t.Fatalf("dropping the repo-create --public rule was not caught by a named case: %v", planted.mismatches)
	}
	// A matcher that fires on the words fails the near-miss set.
	words := runPublishing(cases, func(tool, command string) []PublishHit {
		if strings.Contains(command, "publish") || strings.Contains(command, "deploy") || strings.Contains(command, "--public") {
			return []PublishHit{{Class: PublishPackage, Name: "word"}}
		}
		return PublishingMatch(tool, command)
	})
	if words.fp == 0 {
		t.Fatal("a word-matching matcher produced no false positives on the corpus")
	}
}

func TestPublishingDryRunOption(t *testing.T) {
	if len(PublishingMatch("Bash", "npm publish --dry-run")) == 0 {
		t.Fatal("default: a dry run counts as publishing")
	}
	ignore := PublishingOptions{IgnoreDryRun: true}
	for _, c := range []string{"npm publish --dry-run", "cargo publish --dry-run", "cargo publish -n", "wrangler deploy --dry-run", "npm publish --dry-run=true"} {
		if h := PublishingMatchWith(ignore, "Bash", c); len(h) != 0 {
			t.Errorf("%q still counts with IgnoreDryRun: %+v", c, h)
		}
	}
	for _, c := range []string{"npm publish", "npm publish --dry-run=false", "gh release create v1 -n notes", "gh release create v1 -n \"notes\""} {
		if len(PublishingMatchWith(ignore, "Bash", c)) == 0 {
			t.Errorf("%q stopped counting with IgnoreDryRun", c)
		}
	}
}

func TestPublishingOptions(t *testing.T) {
	opts := PublishingOptions{PublicMirrors: []string{"public-mirror"}}
	if h := PublishingMatchWith(opts, "Bash", "git push public-mirror main"); len(h) != 1 || h[0].Class != PublishRepoVis {
		t.Errorf("push to a listed public mirror: %+v", h)
	}
	if h := PublishingMatchWith(opts, "Bash", "git -C repo push --force public-mirror HEAD"); len(h) != 1 {
		t.Errorf("wrapped push to a listed mirror: %+v", h)
	}
	for _, c := range []string{"git push origin main", "git push", "git push -u origin feature"} {
		if h := PublishingMatchWith(opts, "Bash", c); len(h) != 0 {
			t.Errorf("%q: %+v", c, h)
		}
	}
	if h := PublishingMatch("Bash", "git push public-mirror main"); len(h) != 0 {
		t.Errorf("empty mirror list must match nothing: %+v", h)
	}
	if h := PublishingMatchWith(PublishingOptions{ExcludeCloudDeploys: true}, "Bash", "gcloud run deploy svc --image i"); len(h) != 0 {
		t.Errorf("cloud deploys excluded: %+v", h)
	}
	if h := PublishingMatch("Bash", "gcloud run deploy svc --image i"); len(h) != 1 || h[0].Class != PublishPublicSite {
		t.Errorf("cloud deploy by default: %+v", h)
	}
	if h := PublishingMatch("Read", "npm publish"); len(h) != 0 {
		t.Errorf("only Bash calls are judged: %+v", h)
	}
	if h := PublishingMatch("Bash", "echo ok", "npm publish"); len(h) != 1 {
		t.Errorf("a gate-supplied candidate must be judged too: %+v", h)
	}
}
