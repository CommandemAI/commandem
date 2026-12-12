// Package codescan scans source CONTENT an agent (or a human) is about to
// write or has already committed for a small, FROZEN set of well-known,
// dangerous patterns -- eval/exec injection, unsafe deserialization,
// shell-injection via shell=True / exec.Command("sh", "-c", ...), XSS sinks,
// disabled TLS verification, weak crypto (AES-ECB), GitHub Actions script
// injection, and hardcoded credentials.
//
// This closes a real gap Commandem had: `internal/vulnscan` scans DECLARED
// DEPENDENCIES for known CVEs, and the RiskyToolDenylist floor
// (internal/agents/policy) governs TOOL EXECUTION (what commands an agent may
// RUN) -- neither looks at CODE CONTENT an agent just WROTE into a file.
// Nothing in Commandem would have noticed an agent writing `pickle.loads(x)`
// or `InsecureSkipVerify: true` across 40+ registered projects.
//
// PROVENANCE: the category list this package covers (not the rule text, not
// the regex implementations, not any Python source) was identified while
// reading the Claude Code marketplace plugin `security-guidance` (Apache-2.0,
// David Dworken/Anthropic, anthropics/claude-plugins-official,
// `plugins/security-guidance/hooks/patterns.py`) -- see
// the 2026 10 14 plugin deepdive claude code note (internal) for the deep-dive that
// named the gap. Per the owner's explicit instruction, this package is an
// independent, from-scratch Go implementation: it does not copy, translate,
// or adapt patterns.py's text, regexes, rule IDs, or prose. It reuses only
// the GENERAL, well-known vulnerability-class vocabulary (eval injection,
// unsafe deserialization, XSS sinks, SSRF/TLS misconfiguration, weak crypto)
// that is common knowledge across the security-scanning field (the same
// categories CWE, Semgrep's default ruleset, and Bandit/ESLint-security
// cover), not anything specific to that plugin's implementation.
//
// DESIGN, mirroring internal/vulnscan's documented honesty: this is PATTERN
// MATCHING over source text, line-by-line, NOT an AST-aware static analyzer.
// It will miss a pattern split across lines inside one call, obfuscated or
// string-built code, and any pattern this frozen list doesn't name. It will
// also false-positive on a look-alike (e.g. `.eval()` called on a
// non-Python/JS object that happens to share the method name). Both are
// accepted, DISCLOSED tradeoffs -- the measured per-rule precision/recall in
// codescan_test.go (and the code content security precision note (internal), generated
// from it) is the honest receipt for that tradeoff, not an airtight claim.
// Rule set is FROZEN and append-only: existing Rule IDs are a stable
// wire-ish contract (state file + --json), never renamed or repurposed once
// shipped (same additive-only doctrine as every other commandem state file).
package codescan

import (
	"path/filepath"
	"regexp"
	"strings"

	"github.com/CommandemAI/commandem/internal/secrets"
)

// Severity classifies a finding's risk. Only Critical/High ever raise
// attention (mirrors vulnscan.Severity / rules.vulnCritical); Medium/Low stay
// visible-but-quiet, matching the project's "burst vs storm" discipline.
type Severity string

const (
	SeverityCritical Severity = "critical"
	SeverityHigh     Severity = "high"
	SeverityMedium   Severity = "medium"
	SeverityLow      Severity = "low"
)

// HighSeverity reports whether s should ever be allowed to raise attention.
func HighSeverity(s Severity) bool { return s == SeverityCritical || s == SeverityHigh }

// PathFilter decides whether a rule even APPLIES to a file, by path alone
// (extension or a specific filename shape, e.g. a GitHub Actions workflow).
// Mirrors patterns.py's per-rule path_filter: `eval_injection` never fires on
// a .md file; `react_dangerously_set_html` only fires on JS/TS files.
type PathFilter func(path string) bool

// extFilter matches any of the given lower-cased extensions (with the dot,
// e.g. ".py").
func extFilter(exts ...string) PathFilter {
	set := make(map[string]bool, len(exts))
	for _, e := range exts {
		set[strings.ToLower(e)] = true
	}
	return func(path string) bool {
		return set[strings.ToLower(filepath.Ext(path))]
	}
}

// workflowFilter matches a GitHub Actions workflow file specifically
// (.github/workflows/*.yml or *.yaml), not any arbitrary YAML in the repo.
func workflowFilter(path string) bool {
	p := filepath.ToSlash(path)
	if !strings.Contains(p, ".github/workflows/") {
		return false
	}
	ext := strings.ToLower(filepath.Ext(p))
	return ext == ".yml" || ext == ".yaml"
}

var (
	pyExts = extFilter(".py", ".pyw")
	jsExts = extFilter(".js", ".jsx", ".ts", ".tsx", ".mjs", ".cjs")
	goExts = extFilter(".go")
	// cryptoExts covers the languages this frozen set actually inspects for
	// the AES-ECB rule; a wider net is a port-on-demand, not silently assumed.
	cryptoExts = extFilter(".py", ".js", ".jsx", ".ts", ".tsx", ".mjs", ".cjs", ".go", ".java")
)

// lineMatcher is the default matching engine: a compiled regex applied
// line-by-line (never across lines -- see the package doc's honesty note).
type lineMatcher struct {
	re *regexp.Regexp
}

func (m lineMatcher) matchLines(lines []string) []int {
	var out []int
	for i, line := range lines {
		if m.re.MatchString(line) {
			out = append(out, i+1)
		}
	}
	return out
}

// Rule is one frozen detector. ID is a stable, append-only identifier
// (persisted in codescan.json and shown in --json); never rename or reuse an
// ID once shipped. Match runs the rule against a file's lines (1-based line
// numbers back), already gated by PathFilter -- most rules use
// lineMatcher.matchLines via newRegexRule; a few (yaml-unsafe-load,
// secrets-hardcoded-credential) need custom logic and set Match directly.
type Rule struct {
	ID          string
	Language    string // "python" | "javascript" | "go" | "github-actions" | "cross-language"
	Category    string // "injection" | "deserialization" | "xss" | "tls" | "crypto" | "credentials"
	Severity    Severity
	Description string
	Remediation string
	PathFilter  PathFilter
	Match       func(lines []string) []int
}

func newRegexRule(id, language, category string, sev Severity, desc, remediation string, pf PathFilter, pattern string) Rule {
	m := lineMatcher{re: regexp.MustCompile(pattern)}
	return Rule{
		ID: id, Language: language, Category: category, Severity: sev,
		Description: desc, Remediation: remediation, PathFilter: pf,
		Match: m.matchLines,
	}
}

// Rules is the frozen, path-filtered rule set. Append-only: add a new Rule at
// the end with a new ID; never remove, rename, or repurpose an existing one.
// codescan_test.go's TestRuleCorpusCoverage asserts every rule here has at
// least one labelled true-positive AND one labelled look-alike-safe case in
// Corpus, so a rule can never ship unmeasured.
var Rules = []Rule{
	newRegexRule(
		"py-eval-exec", "python", "injection", SeverityHigh,
		"Python eval()/exec() of a value that may not be fully trusted -- arbitrary code execution if the input is attacker-influenced.",
		"Avoid eval/exec entirely; use ast.literal_eval for data, or an explicit parser/dispatch table for commands.",
		pyExts,
		`\b(?:eval|exec)\s*\(`,
	),
	newRegexRule(
		"py-unsafe-deserialize", "python", "deserialization", SeverityCritical,
		"Deserializing with pickle/cPickle/dill/torch.load/pandas.read_pickle/joblib.load executes arbitrary code for a crafted payload.",
		"Use a safe, data-only format (json, or a schema-validated serializer) for anything that can cross a trust boundary.",
		pyExts,
		`\b(?:pickle|cPickle|dill)\.loads?\(|\btorch\.load\(|\bpandas\.read_pickle\(|\bjoblib\.load\(`,
	),
	{
		ID: "py-yaml-unsafe-load", Language: "python", Category: "deserialization", Severity: SeverityHigh,
		Description: "yaml.load() without an explicit safe Loader can construct arbitrary Python objects from the document.",
		Remediation: "Use yaml.safe_load(...) or yaml.load(doc, Loader=yaml.SafeLoader).",
		PathFilter:  pyExts,
		Match:       matchYAMLUnsafeLoad,
	},
	newRegexRule(
		"py-shell-true", "python", "injection", SeverityCritical,
		"subprocess invoked with shell=True runs the command through a shell, so unsanitized input enables command injection.",
		"Pass argv as a list with shell=False (the default), or validate/escape rigorously if a shell is unavoidable.",
		pyExts,
		`\bshell\s*=\s*True\b`,
	),
	newRegexRule(
		"py-os-system", "python", "injection", SeverityHigh,
		"os.system() runs a string through the shell -- the same command-injection surface as shell=True.",
		"Use subprocess.run([...], shell=False) with an argv list instead.",
		pyExts,
		`\bos\.system\s*\(`,
	),
	newRegexRule(
		"py-tls-verify-disabled", "python", "tls", SeverityHigh,
		"requests called with verify=False disables TLS certificate verification, enabling a trivial MITM.",
		"Keep verify=True (the default); pin a CA bundle with verify=\"/path/to/ca.pem\" if a private CA is needed.",
		pyExts,
		`\brequests\.(?:get|post|put|delete|patch|head|request)\s*\([^)]*\bverify\s*=\s*False`,
	),
	newRegexRule(
		"js-eval-injection", "javascript", "injection", SeverityHigh,
		"eval() / new Function(...) executes a string as code -- arbitrary code execution if the string is attacker-influenced.",
		"Avoid eval/Function constructors; use JSON.parse for data or an explicit dispatch table for behavior.",
		jsExts,
		`\beval\s*\(|\bnew\s+Function\s*\(`,
	),
	newRegexRule(
		"js-xss-innerhtml", "javascript", "xss", SeverityHigh,
		"Assigning to .innerHTML/.outerHTML with unsanitized content is a classic DOM-based XSS sink.",
		"Use .textContent for plain text, or sanitize with a library like DOMPurify before assigning HTML.",
		jsExts,
		`\.(?:innerHTML|outerHTML)\s*=[^=]`,
	),
	newRegexRule(
		"js-xss-insertadjacenthtml", "javascript", "xss", SeverityHigh,
		"insertAdjacentHTML() with unsanitized content is a DOM-based XSS sink.",
		"Build DOM nodes directly, or sanitize the HTML string first (e.g. DOMPurify).",
		jsExts,
		`\.insertAdjacentHTML\s*\(`,
	),
	newRegexRule(
		"react-dangerously-set-html", "javascript", "xss", SeverityHigh,
		"dangerouslySetInnerHTML renders raw HTML -- an XSS sink if the content isn't sanitized, and React says so in the prop's own name.",
		"Render React children/text normally, or sanitize the HTML first (e.g. DOMPurify) before passing it.",
		jsExts,
		`\bdangerouslySetInnerHTML\b`,
	),
	newRegexRule(
		"js-document-write", "javascript", "xss", SeverityMedium,
		"document.write() with dynamic content is an XSS sink and also blocks streaming parsing.",
		"Use DOM APIs (createElement/textContent) instead of document.write.",
		jsExts,
		`\bdocument\.write\s*\(`,
	),
	newRegexRule(
		"js-tls-reject-unauthorized-false", "javascript", "tls", SeverityHigh,
		"rejectUnauthorized: false disables TLS certificate verification for a Node HTTPS/TLS client, enabling a trivial MITM.",
		"Remove the override (the secure default is true); pin a CA via the ca option if a private CA is needed.",
		jsExts,
		`\brejectUnauthorized\s*:\s*false\b`,
	),
	newRegexRule(
		"go-exec-shell-injection", "go", "injection", SeverityCritical,
		`exec.Command invoking a shell ("sh"/"bash"/"zsh", "-c", ...) runs a string through the shell -- command injection if any part is attacker-influenced.`,
		"Call the target binary directly with an explicit argv slice; avoid routing through a shell.",
		goExts,
		`exec\.Command\(\s*"(?:/bin/|/usr/bin/)?(?:sh|bash|zsh|dash)"\s*,\s*"-c"`,
	),
	newRegexRule(
		"go-tls-insecure-skip-verify", "go", "tls", SeverityCritical,
		"InsecureSkipVerify: true disables TLS certificate verification, enabling a trivial MITM.",
		"Remove the override; configure a RootCAs pool in tls.Config if a private CA is needed.",
		goExts,
		`\bInsecureSkipVerify\s*:\s*true\b`,
	),
	newRegexRule(
		"crypto-aes-ecb", "cross-language", "crypto", SeverityMedium,
		"AES in ECB mode encrypts identical plaintext blocks to identical ciphertext blocks, leaking structure (the classic \"ECB penguin\").",
		"Use an authenticated mode (AES-GCM) or at minimum CBC with a random IV, never ECB.",
		cryptoExts,
		`(?i)\bAES[/._-]ECB\b|\bMODE_ECB\b|\baes-\d{3}-ecb\b`,
	),
	{
		ID: "gh-actions-script-injection", Language: "github-actions", Category: "injection", Severity: SeverityHigh,
		Description: "An untrusted github.event.* / inputs.* expression interpolated directly into a run: step is attacker-controlled shell text -- classic GitHub Actions script injection (a PR/issue title or body can contain shell metacharacters).",
		Remediation: "Pass the value through an env: var and reference it as $VAR in the script, never interpolate ${{ ... }} directly into run:.",
		PathFilter:  workflowFilter,
		Match:       matchGHActionsScriptInjection,
	},
	{
		ID: "secrets-hardcoded-credential", Language: "cross-language", Category: "credentials", Severity: SeverityHigh,
		Description: "A likely hardcoded credential (a vendor-prefixed API key/token, or a secret-shaped key=value assignment) was written directly into source.",
		Remediation: "Move the value to an environment variable or a gitignored secrets file; rotate it if it was ever committed.",
		PathFilter:  nil, // broad by design; secrets.Scan's own curated high-precision subset is the gate
		Match:       matchHardcodedCredential,
	},
}

// matchYAMLUnsafeLoad flags yaml.load(...) calls that don't name a safe
// Loader on the SAME line (a line-based, not AST, check -- see the package
// doc's disclosed multi-line limitation). yaml.safe_load(...) is a distinct,
// already-safe call and never matches.
func matchYAMLUnsafeLoad(lines []string) []int {
	var out []int
	for i, line := range lines {
		if !strings.Contains(line, "yaml.load(") {
			continue
		}
		lower := strings.ToLower(line)
		if strings.Contains(lower, "safeloader") {
			continue
		}
		out = append(out, i+1)
	}
	return out
}

// ghActionsUntrustedExpr matches the well-known untrusted github.event.*
// context paths (the ones whose VALUE an external user controls: an issue or
// PR title/body, a comment, a branch name, a commit message) plus workflow
// inputs, inside a ${{ ... }} expression.
var ghActionsUntrustedExpr = regexp.MustCompile(
	`\$\{\{\s*(?:github\.event\.(?:issue\.title|issue\.body|pull_request\.title|pull_request\.body|pull_request\.head\.ref|comment\.body|review\.body|review_comment\.body|discussion\.title|discussion\.body|head_commit\.message|commits\.[^}]*\.message)|inputs\.[A-Za-z0-9_]+)\s*\}\}`)

// ghYAMLKeyAssignLine matches a bare `key: ${{ ... }}` YAML scalar
// assignment with nothing else on the line -- GitHub's OWN documented safe
// fix for this class (`env: { VAR: ${{ untrusted }} }`, referenced as $VAR
// inside run:, never interpolated into the shell text directly). This
// package is line-based regex, not a YAML/context parser, so it cannot tell
// an `env:` block from a `run:` block by structure; this heuristic is the
// disclosed approximation -- a line that is ONLY "key: ${{ expr }}" is
// treated as the safe assignment form, while the SAME expression embedded
// inside other text (e.g. `run: echo "...${{ expr }}..."`) still fires.
var ghYAMLKeyAssignLine = regexp.MustCompile(`^\s*[A-Za-z0-9_.-]+\s*:\s*\$\{\{`)

func matchGHActionsScriptInjection(lines []string) []int {
	var out []int
	for i, line := range lines {
		if !ghActionsUntrustedExpr.MatchString(line) {
			continue
		}
		if ghYAMLKeyAssignLine.MatchString(line) {
			continue // a bare `KEY: ${{ untrusted }}` env-style assignment
		}
		out = append(out, i+1)
	}
	return out
}

// matchHardcodedCredential reuses internal/secrets' curated high-precision
// "scan" rule subset (the same one `commandem redact --check`'s pre-commit
// gate uses) rather than inventing a second credential-pattern list. See
// internal/secrets' rule.scan doc comment for why only that subset is used.
func matchHardcodedCredential(lines []string) []int {
	var out []int
	content := strings.Join(lines, "\n")
	for _, f := range secrets.Scan(content) {
		out = append(out, f.Line)
	}
	return out
}

// RuleByID looks up a rule by its stable ID, or returns false.
func RuleByID(id string) (Rule, bool) {
	for _, r := range Rules {
		if r.ID == id {
			return r, true
		}
	}
	return Rule{}, false
}
