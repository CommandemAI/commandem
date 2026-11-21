// Package spellguard holds one test: user-facing text uses American spelling.
//
// Owner decision 2026-11-16: visible text and docs say color, behavior,
// center, license, organize, favorite and gray. Code identifiers, enum cases,
// JSON keys, file names and stored preference keys are frozen and are NOT
// checked: the scan only looks at prose, meaning string literals that contain
// a space or start with a capital (labels), multi-line string blocks, and
// markdown outside code spans and fences. Tokens that look like identifiers
// or keys (they contain _ . / or an inner capital) are skipped.
package spellguard

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// verbSuffix limits the -ise stems to real inflections, so "organism" and
// "optimistic" are not flagged.
const verbSuffix = `(?:e[sd]?|ing|ation|ations|er|ers)`

var british = regexp.MustCompile(`(?i)\b(colou?rs?\w*|behaviours?|centres?|centred|licen[cs]es?\b|organis` + verbSuffix + `|favourites?|greys?\b|greyed|initialis` + verbSuffix + `|customis` + verbSuffix + `|recognis` + verbSuffix + `|summaris` + verbSuffix + `|normal[i]s` + verbSuffix + `|synchronis` + verbSuffix + `|authoris` + verbSuffix + `|serialis` + verbSuffix + `|minimis` + verbSuffix + `|optimis` + verbSuffix + `|prioritis` + verbSuffix + `|visualis` + verbSuffix + `|standardis` + verbSuffix + `|analyse[sd]?|neighbour\w*|defence|programmes?|whilst|artefacts?|judgement)\b`)

// brit reports the British-only forms found in text (colour, not color).
func brit(s string) []string {
	var out []string
	for _, loc := range british.FindAllStringIndex(s, -1) {
		w := s[loc[0]:loc[1]]
		lw := strings.ToLower(w)
		switch {
		case strings.HasPrefix(lw, "color"), lw == "license", lw == "licenses":
			continue // American already
		case strings.HasPrefix(lw, "colour") || strings.HasPrefix(lw, "colr"):
		}
		// Identifier-like token around the match: skip.
		a, b := loc[0], loc[1]
		for a > 0 && isTok(s[a-1]) {
			a--
		}
		for b < len(s) && isTok(s[b]) {
			b++
		}
		tok := s[a:b]
		if strings.ContainsAny(tok, "_./") || camel.MatchString(tok) {
			continue
		}
		out = append(out, w)
	}
	return out
}

var camel = regexp.MustCompile(`[a-z][A-Z]`)

func isTok(c byte) bool {
	return c == '_' || c == '.' || c == '/' || c == '-' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// interp matches a Swift string interpolation, whose contents are code (an
// identifier such as colour), not prose.
var interp = regexp.MustCompile(`\\\([^)]*\)`)

var lit = regexp.MustCompile(`"(?:[^"\\]|\\.)*"`)

// allow lists exact exceptions as "path-suffix|word" with the reason.
var allow = map[string]string{
	"menubar/Tests/CommandemMenuBarTests/InferredOptionChipsTests.swift|analysed":    "labeled eval corpus: synthetic replies keep their wording so recorded precision floors still match",
	"menubar/Tests/CommandemMenuBarTests/InferredOptionChipsTests.swift|colours":     "labeled eval corpus: synthetic replies keep their wording so recorded precision floors still match",
	"menubar/Tests/CommandemMenuBarTests/InferredSectionTitlesTests.swift|behaviour": "labeled eval corpus: synthetic replies keep their wording so recorded precision floors still match",
}

// allowPrefix exempts whole paths, each with a reason. Experiment and
// instrument records keep their original wording so a recorded run still
// matches its preregistered text; the agents package is reserved and holds
// vendor wire fixtures.
var allowPrefix = map[string]string{
	"internal/harnesstest/":                         "experiment harness prompts are preregistered instrument text",
	"internal/agents/":                              "reserved package with vendor wire fixtures",
	"docs/capstone-results.md":                      "recorded experiment results",
	"docs/meta-analysis-gaming-2026-09.md":          "recorded experiment analysis",
	"docs/experiment-committee-audit-2026-09-15.md": "recorded experiment audit",
	"docs/judge-blindness-design.md":                "preregistered experiment design",
	"docs/loop-framing-2x2-design.md":               "preregistered experiment design",
	"docs/benchmark-roadmap.md":                     "benchmark records",
	"docs/benchmark-v2-design.md":                   "benchmark records",
	"docs/benchmark-v2-stage1.md":                   "benchmark records",
	"docs/opus-5-5-assessment-2026-09-23.md":        "recorded model assessment",
}

func skipDir(p string) bool {
	for _, s := range []string{"/.build/", "/node_modules/", "/vendor/", "/testdata/", "/dist/", "/.git/", "/gallery/", "/.snapshots/", "/dist-test/"} {
		if strings.Contains(p+"/", s) {
			return true
		}
	}
	return false
}

// ignoredDirs lists the gitignored directories (top-level ignored trees such
// as ios/build-duo/ or ios/SourcePackages/) as slash-separated paths relative
// to root, each with a trailing slash. Without git it returns nothing and the
// name-based skipDir list still applies.
func ignoredDirs(root string) map[string]bool {
	out, err := exec.Command("git", "-C", root, "ls-files", "--others", "--ignored",
		"--exclude-standard", "--directory").Output()
	set := map[string]bool{}
	if err != nil {
		return set
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasSuffix(line, "/") {
			set[line] = true
		}
	}
	return set
}

func Findings(t testing.TB, root string) []string {
	ignored := ignoredDirs(root)
	var found []string
	roots := []string{"menubar/Sources", "menubar/Tests", "ios", "web/src", "cmd", "internal", "contract", "docs", "README.md", "CLAUDE.md"}
	for _, r := range roots {
		_ = filepath.WalkDir(filepath.Join(root, r), func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				if skipDir(p) {
					return fs.SkipDir
				}
				if rel, err := filepath.Rel(root, p); err == nil && ignored[filepath.ToSlash(rel)+"/"] {
					return fs.SkipDir
				}
				return nil
			}
			rel, _ := filepath.Rel(root, p)
			if rel == "internal/spellguard/spellguard_test.go" {
				return nil
			}
			for pre := range allowPrefix {
				if strings.HasPrefix(rel, pre) {
					return nil
				}
			}
			if strings.Contains(rel, "PREREGISTRATION") {
				return nil // preregistered text is frozen by definition
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return nil
			}
			var hits []string
			switch filepath.Ext(p) {
			case ".md":
				hits = scanMarkdown(string(b))
			case ".go":
				hits = scanCode(string(b), "`")
			case ".swift", ".ts", ".tsx", ".js":
				hits = scanCode(string(b), `"""`)
			case ".json":
				hits = scanJSON(string(b))
			}
			for _, h := range hits {
				if _, ok := allow[rel+"|"+strings.ToLower(h)]; ok {
					continue
				}
				found = append(found, rel+": "+h)
			}
			return nil
		})
	}
	return found
}

func scanMarkdown(s string) []string {
	var out []string
	fence := false
	code := regexp.MustCompile("`[^`]*`")
	link := regexp.MustCompile(`\]\([^)]*\)|https?://\S+`)
	for _, line := range strings.Split(s, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			fence = !fence
			continue
		}
		if fence || strings.Contains(line, "commandem:managed") {
			continue
		}
		line = code.ReplaceAllString(line, "")
		line = link.ReplaceAllString(line, "")
		out = append(out, brit(line)...)
	}
	return out
}

func scanCode(s, block string) []string {
	var out []string
	in := false
	for _, line := range strings.Split(s, "\n") {
		tl := strings.TrimSpace(line)
		if n := strings.Count(line, block); n > 0 {
			if in {
				out = append(out, brit(line)...)
			}
			if n%2 == 1 {
				in = !in
			}
			continue
		}
		if in {
			out = append(out, brit(line)...)
			continue
		}
		if strings.HasPrefix(tl, "//") || strings.HasPrefix(tl, "*") || strings.HasPrefix(tl, "/*") {
			continue
		}
		for _, l := range lit.FindAllString(line, -1) {
			body := l[1 : len(l)-1]
			body = interp.ReplaceAllString(body, "")
			if strings.Contains(body, " ") || (body != "" && body[0] >= 'A' && body[0] <= 'Z') {
				out = append(out, brit(body)...)
			}
		}
	}
	return out
}

func scanJSON(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		// Only values: text after the first colon.
		if i := strings.Index(line, `":`); i >= 0 {
			line = line[i+2:]
		}
		for _, l := range lit.FindAllString(line, -1) {
			body := l[1 : len(l)-1]
			if strings.Contains(body, " ") {
				out = append(out, brit(body)...)
			}
		}
	}
	return out
}

func TestUserFacingTextUsesAmericanSpelling(t *testing.T) {
	root, _ := filepath.Abs("../..")
	found := Findings(t, root)
	if len(found) > 0 {
		show := found
		if len(show) > 60 {
			show = show[:60]
		}
		t.Errorf("%d British spellings in user-facing text (first %d):\n%s", len(found), len(show), strings.Join(show, "\n"))
	}
}

// The scanner must be able to fail: a synthetic British sample is caught and
// American text, identifiers and keys pass.
func TestScannerDiscriminates(t *testing.T) {
	if len(scanCode(`Text("Calm colours who is speaking")`, `"""`)) != 1 {
		t.Error("British prose literal not caught")
	}
	if len(scanCode(`Text("Calm colors who is speaking")`, `"""`)) != 0 {
		t.Error("American prose flagged")
	}
	if len(scanCode(`let n = "\(preset)/\(colour)/row \(i)"`, `"""`)) != 0 {
		t.Error("string interpolation (code) flagged as prose")
	}
	if len(scanCode(`let k = "commandem.colourLevel"`, `"""`)) != 0 {
		t.Error("identifier-like key flagged")
	}
	if len(scanMarkdown("The `colourKey` field. Behaviour here.\n```\ncolour\n```\n")) != 1 {
		t.Error("markdown scan wrong")
	}
}

// Gitignored build trees (ios/build*, SourcePackages, derived data) hold
// vendored and generated text the repo does not own; the scan must not walk
// them. RED first: a British sentence in an ignored directory was reported.
func TestIgnoredBuildDirectoriesAreNotScanned(t *testing.T) {
	root := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", root, "-c", "core.hooksPath=" + os.DevNull}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Skipf("git unavailable for the fixture: %v %s", err, out)
		}
	}
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run("init", "-q")
	write(".gitignore", "ios/build-fixture/\nios/SourcePackages/\n")
	write("ios/build-fixture/Vendor.swift", "let s = \"Calm colours who is speaking\"\n")
	write("ios/SourcePackages/Dep.swift", "let s = \"Calm colours who is speaking\"\n")
	write("ios/Sources/App.swift", "let s = \"Calm colors who is speaking\"\n")
	if got := Findings(t, root); len(got) != 0 {
		t.Fatalf("scan walked ignored build directories: %v", got)
	}
	// Discrimination: the same sentence in a tracked-path directory IS reported.
	write("ios/Sources/Bad.swift", "let s = \"Calm colours who is speaking\"\n")
	if got := Findings(t, root); len(got) != 1 {
		t.Fatalf("tracked British text must be reported once, got %v", got)
	}
}
