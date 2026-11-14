package privacy

import (
	"bufio"
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/CommandemAI/commandem/internal/secrets"
)

const (
	DefaultMaxFiles = 2000
	DefaultMaxBytes = int64(20 << 20)
)

type Finding struct {
	Category string `json:"category"`
	Kind     string `json:"kind"`
	Severity string `json:"severity"`
	Path     string `json:"path,omitempty"`
	Line     int    `json:"line,omitempty"`
	// MatchDigest identifies the matched VALUE (not its place) for the
	// acknowledgement memory: a salted, process-local digest, never serialized,
	// never persisted, never emitted. Empty for kinds that must never be
	// coverable (credentials, configured patterns).
	MatchDigest string `json:"-"`
}

// matchSalt is random per process, so a MatchDigest is meaningless outside the
// process that computed it and cannot be joined across machines or restarts.
var matchSalt = func() []byte {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic("privacy: no entropy for match digest salt")
	}
	return b
}()

func matchDigest(kind, normalized string) string {
	mac := hmac.New(sha256.New, matchSalt)
	_, _ = mac.Write([]byte(kind + "\x00" + normalized))
	return hex.EncodeToString(mac.Sum(nil)[:16])
}

// matchDigests keeps one finding per kind and line (the existing contract) while
// remembering every distinct value on that line: a sorted, comma-joined list.
func matchDigests(kind string, values []string) string {
	seen := map[string]bool{}
	var out []string
	for _, v := range values {
		d := matchDigest(kind, v)
		if !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	sort.Strings(out)
	return strings.Join(out, ",")
}

type ScanResult struct {
	SchemaVersion     int               `json:"schema_version"`
	FilesScanned      int               `json:"files_scanned"`
	BytesScanned      int64             `json:"bytes_scanned"`
	Findings          []Finding         `json:"findings"`
	Counts            map[string]int    `json:"counts"`
	RestrictedContext bool              `json:"restricted_context"`
	RestrictedSources RestrictedSources `json:"restricted_sources,omitempty"`
	Truncated         bool              `json:"truncated"`
}

type ScanOptions struct {
	Paths    []string
	MaxFiles int
	MaxBytes int64
}

var (
	emailPattern = regexp.MustCompile(`(?i)\b[a-z0-9._%+\-]+@[a-z0-9.\-]+\.[a-z]{2,}\b`)
	ssnPattern   = regexp.MustCompile(`\b\d{3}-\d{2}-\d{4}\b`)
	cardPattern  = regexp.MustCompile(`\b(?:\d[ -]*?){13,19}\b`)
)

// nonPersonalEmail reports whether addr is structurally NOT an individual's
// personal data: an automated no-reply sender, or one of the domains RFC
// 2606 reserves for documentation and testing. Without this exemption, the
// scanner flagged Commandem's own commit trailers (this repo's own directive
// is "commit with a GitHub noreply email, never a personal address") and its
// own test fixtures (t@t, a@a, @example.com throughout _test.go files) as
// personal data -- which meant every unattended launch whose plan quoted a
// commit trailer, or every scan of this repo itself, tripped the privacy
// gate on synthetic addresses that were never anyone's real data (mission
// 559, 2026-09-25: a plan text's own "noreply@anthropic.com" trailer
// blocked the launch it was written into).
func nonPersonalEmail(addr string) bool {
	local, domain, ok := strings.Cut(strings.ToLower(addr), "@")
	if !ok {
		return false
	}
	switch {
	case strings.HasPrefix(local, "noreply"),
		strings.HasPrefix(local, "no-reply"),
		strings.HasPrefix(local, "donotreply"),
		strings.HasPrefix(local, "do-not-reply"):
		// Local part names the sender as automated (noreply@anthropic.com,
		// Conventional Commits trailers, most transactional mail).
		return true
	case strings.Contains(domain, "noreply."):
		// GitHub's <id>+user@users.noreply.github.com: "noreply" names the
		// DOMAIN here, not the local part, so the check above misses it.
		return true
	}
	for _, reserved := range []string{
		"example.com", "example.org", "example.net", "example.edu",
		"invalid", "test", "localhost",
	} {
		if domain == reserved || strings.HasSuffix(domain, "."+reserved) {
			return true
		}
	}
	return false
}

// ScanProject reads only local files, within explicit caps, and never returns
// matched text. Symlinks, VCS metadata, build products, and binary files are
// skipped so the dry run is predictable and cannot escape the workspace.
func ScanProject(root string, policy ProjectPolicy, opts ScanOptions) (ScanResult, error) {
	result := ScanResult{SchemaVersion: 1, Counts: map[string]int{}, Findings: []Finding{}}
	if err := policy.Validate(); err != nil {
		return result, err
	}
	if opts.MaxFiles <= 0 {
		opts.MaxFiles = DefaultMaxFiles
	}
	if opts.MaxBytes <= 0 {
		opts.MaxBytes = DefaultMaxBytes
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return result, err
	}
	var files []string
	if len(opts.Paths) > 0 {
		for _, rel := range opts.Paths {
			clean, err := safeRelative(rel)
			if err != nil {
				return result, err
			}
			path := filepath.Join(root, filepath.FromSlash(clean))
			info, err := os.Lstat(path)
			if err != nil {
				return result, err
			}
			if info.Mode().IsRegular() {
				files = append(files, clean)
				continue
			}
			if info.IsDir() {
				if err := collectFiles(root, path, &files); err != nil {
					return result, err
				}
			}
		}
	} else {
		collected, err := collectProjectFiles(root)
		if err != nil {
			return result, err
		}
		files = collected
	}
	sort.Strings(files)
	files = compactStrings(files)
	if len(files) == 0 {
		return result, nil
	}
	// Constrain actual content reads, independently of path discovery above.
	// A lexical path or a final-component Lstat cannot constrain ancestor links.
	confined, err := os.OpenRoot(root)
	if err != nil {
		return result, err
	}
	defer confined.Close()
	patterns := make([]*regexp.Regexp, 0, len(policy.SensitivePatterns))
	for _, raw := range policy.SensitivePatterns {
		patterns = append(patterns, regexp.MustCompile(raw)) // policy validation precedes scanning
	}
	// Public counters describe text admitted to detection. Physical reads also
	// consume the budget when binary content or an I/O error excludes that text.
	filesRead := 0
	var bytesRead int64
	for _, rel := range files {
		if filesRead >= opts.MaxFiles || bytesRead >= opts.MaxBytes {
			result.Truncated = true
			break
		}
		remaining := opts.MaxBytes - bytesRead
		file, err := openScanFile(confined, rel)
		if err != nil {
			continue
		}
		filesRead++
		data, readErr := io.ReadAll(io.LimitReader(file, remaining+1))
		bytesRead += int64(len(data))
		_ = file.Close()
		if readErr != nil {
			continue
		}
		if bytes.IndexByte(data, 0) >= 0 {
			continue
		}
		if int64(len(data)) > remaining {
			data = data[:remaining]
			result.Truncated = true
		}
		result.FilesScanned++
		result.BytesScanned += int64(len(data))
		restricted := matchesRestrictedPath(rel, policy.RestrictedPaths)
		if restricted {
			result.AddRestrictedSource(RestrictedObservedPath)
			addFinding(&result, Finding{Category: "restricted_path", Kind: "configured_path", Severity: "high", Path: rel})
		}
		scanText(&result, string(data), rel, patterns)
	}
	return result, nil
}

// openScanFile keeps the scanner's no-symlink policy at the actual read
// boundary. Root confines Open even if an earlier path check becomes stale;
// component checks additionally skip aliases that remain inside the root.
// This does not claim that file discovery performs no outside metadata access,
// nor protect against every concurrent content mutation or special-file race.
func openScanFile(root *os.Root, rel string) (*os.File, error) {
	clean, err := safeRelative(rel)
	if err != nil {
		return nil, err
	}
	parts := strings.Split(clean, "/")
	var before os.FileInfo
	for i := range parts {
		name := filepath.FromSlash(strings.Join(parts[:i+1], "/"))
		info, err := root.Lstat(name)
		if err != nil {
			return nil, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, fs.ErrPermission
		}
		if i < len(parts)-1 {
			if !info.IsDir() {
				return nil, fs.ErrPermission
			}
		} else if !info.Mode().IsRegular() {
			return nil, fs.ErrPermission
		}
		before = info
	}
	file, err := root.Open(filepath.FromSlash(clean))
	if err != nil {
		return nil, err
	}
	opened, err := file.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(before, opened) {
		_ = file.Close()
		return nil, fs.ErrPermission
	}
	return file, nil
}

// ScanText applies the same local, content-free detection contract to one
// in-memory payload. Launch gates use it for prompts before any bytes are sent
// to a provider. The returned findings identify only category/kind/line; the
// input and matched values are never retained.
func ScanText(text string, policy ProjectPolicy) (ScanResult, error) {
	result := ScanResult{SchemaVersion: 1, Counts: map[string]int{}, Findings: []Finding{}}
	if err := policy.Validate(); err != nil {
		return result, err
	}
	patterns := make([]*regexp.Regexp, 0, len(policy.SensitivePatterns))
	for _, raw := range policy.SensitivePatterns {
		patterns = append(patterns, regexp.MustCompile(raw))
	}
	result.BytesScanned = int64(len(text))
	scanText(&result, text, "prompt", patterns)
	return result, nil
}

// collectProjectFiles enumerates the files a scan may read. In a git
// repository the source of truth is `git ls-files`, so the scan sees exactly
// the tracked working set: .gitignore is honored by construction, and
// untracked scratch trees (.claude/worktrees, .build, node_modules, DerivedData)
// can never consume the budget. A non-git directory falls back to a bounded
// walk with the same directory exclusions.
func collectProjectFiles(root string) ([]string, error) {
	if tracked, ok := gitTrackedFiles(root); ok {
		return tracked, nil
	}
	var files []string
	if err := collectFiles(root, root, &files); err != nil {
		return nil, err
	}
	return files, nil
}

// skippedScanDirs are never scanned even when a walk is used. They hold build
// products and agent worktrees, not project source; a worktree in particular
// contains a full second copy of the repository and silently exhausted the
// scan budget before this exclusion existed.
var skippedScanDirs = map[string]bool{
	".git": true, ".claude": true, ".build": true, "build": true,
	"DerivedData": true, "node_modules": true, "vendor": true,
}

func gitTrackedFiles(root string) ([]string, bool) {
	if _, err := exec.LookPath("git"); err != nil {
		return nil, false
	}
	cmd := exec.Command("git", "-C", root, "ls-files", "-z", "--cached", "--exclude-standard")
	out, err := cmd.Output()
	if err != nil {
		return nil, false
	}
	files := make([]string, 0, 256)
	for _, raw := range strings.Split(string(out), "\x00") {
		rel := filepath.ToSlash(raw)
		if rel == "" || rel == "." {
			continue
		}
		if excludedScanPath(rel) {
			continue
		}
		files = append(files, rel)
	}
	return files, true
}

func excludedScanPath(rel string) bool {
	for _, segment := range strings.Split(rel, "/") {
		if skippedScanDirs[segment] {
			return true
		}
	}
	return false
}

func collectFiles(root, start string, files *[]string) error {
	return filepath.WalkDir(start, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			if path != start && skippedScanDirs[entry.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr == nil && rel != "." && !excludedScanPath(filepath.ToSlash(rel)) {
			*files = append(*files, filepath.ToSlash(rel))
		}
		return nil
	})
}

func scanText(result *ScanResult, text, path string, patterns []*regexp.Regexp) {
	for _, found := range secrets.Scan(text) {
		addFinding(result, Finding{Category: "credential", Kind: found.Kind, Severity: "critical", Path: path, Line: found.Line})
	}
	scanner := bufio.NewScanner(strings.NewReader(text))
	scanner.Buffer(make([]byte, 64*1024), len(text)+1)
	line := 0
	for scanner.Scan() {
		line++
		value := scanner.Text()
		// An exempt first candidate must not hide a later finding. Keep the
		// existing one-finding-per-kind/line contract when several match.
		var emails []string
		for _, loc := range emailPattern.FindAllStringIndex(value, -1) {
			candidate := value[loc[0]:loc[1]]
			if !nonPersonalEmail(candidate) && !transportOrAssetIdentity(value, loc[0], loc[1]) {
				emails = append(emails, strings.ToLower(candidate))
			}
		}
		if len(emails) > 0 {
			addFinding(result, Finding{Category: "personal_data", Kind: "email_address", Severity: "medium", Path: path, Line: line,
				MatchDigest: matchDigests("email_address", emails)})
		}
		if ms := ssnPattern.FindAllString(value, -1); len(ms) > 0 {
			addFinding(result, Finding{Category: "personal_data", Kind: "us_ssn", Severity: "high", Path: path, Line: line,
				MatchDigest: matchDigests("us_ssn", ms)})
		}
		cardCandidates := cardPattern.FindAllStringIndex(value, -1)
		var urlIdentifiers []urlIdentifierRange
		if len(cardCandidates) > 0 {
			urlIdentifiers = opaqueURLIdentifierRanges(value)
		}
		var cards []string
		for _, candidate := range cardCandidates {
			if inOpaqueURLIdentifier(candidate[0], candidate[1], urlIdentifiers) {
				continue
			}
			if validLuhn(value[candidate[0]:candidate[1]]) && !identifierNotCard(value, candidate[0], candidate[1]) {
				cards = append(cards, digitsOnly(value[candidate[0]:candidate[1]]))
			}
		}
		if len(cards) > 0 {
			addFinding(result, Finding{Category: "financial", Kind: "payment_card", Severity: "high", Path: path, Line: line,
				MatchDigest: matchDigests("payment_card", cards)})
		}
		for _, pattern := range patterns {
			if pattern.MatchString(value) {
				addFinding(result, Finding{Category: "operator_pattern", Kind: "configured_pattern", Severity: "high", Path: path, Line: line})
			}
		}
	}
}

func addFinding(result *ScanResult, finding Finding) {
	result.Findings = append(result.Findings, finding)
	result.Counts[finding.Category]++
}

func safeRelative(raw string) (string, error) {
	clean := filepath.ToSlash(filepath.Clean(raw))
	if clean == "." {
		return clean, nil
	}
	if clean == "" || filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", &os.PathError{Op: "scan", Path: raw, Err: fs.ErrPermission}
	}
	return clean, nil
}

func matchesRestrictedPath(rel string, patterns []string) bool {
	rel = filepath.ToSlash(rel)
	for _, raw := range patterns {
		pattern := strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(raw)), "./")
		if pattern == "" {
			continue
		}
		if ok, _ := filepath.Match(filepath.FromSlash(pattern), filepath.FromSlash(rel)); ok {
			return true
		}
		prefix := strings.TrimSuffix(pattern, "/**")
		if prefix != pattern && (rel == prefix || strings.HasPrefix(rel, prefix+"/")) {
			return true
		}
		if !strings.ContainsAny(pattern, "*?[") && (rel == pattern || strings.HasPrefix(rel, strings.TrimSuffix(pattern, "/")+"/")) {
			return true
		}
	}
	return false
}

func validLuhn(candidate string) bool {
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, candidate)
	if len(digits) < 13 || len(digits) > 19 {
		return false
	}
	sum, parity := 0, len(digits)%2
	for i, r := range digits {
		d := int(r - '0')
		if i%2 == parity {
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
	}
	return sum%10 == 0
}

func compactStrings(values []string) []string {
	if len(values) < 2 {
		return values
	}
	out := values[:1]
	for _, value := range values[1:] {
		if value != out[len(out)-1] {
			out = append(out, value)
		}
	}
	return out
}

func digitsOnly(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// The email and card exemptions below each name ONE convicted false-positive
// class and nothing wider. They run for every caller of scanText (owner chat,
// unattended runs and workspace scans alike), so an exemption that is broader
// than its class is a missed finding everywhere. Recall is claimed only on
// testdata/owner_context_corpus.json, which carries positive rows at each
// exemption boundary.

// nonPublicSuffixes are host suffixes that are not delegated public TLDs.
// They are NOT evidence on their own: mail domains under .corp, .local,
// .internal, .home and .lan are common (Exchange, Active Directory), so a
// mailbox there is detected. The suffix exempts only an ssh-style target, that
// is a token that follows a transport command on the same line.
var nonPublicSuffixes = map[string]bool{
	"local": true, "internal": true, "lan": true, "home": true, "corp": true,
	"localdomain": true, "intranet": true, "private": true, "arpa": true,
}

// scaledAssetSuffixes are the extensions a scale- or version-suffixed asset
// name ends in (icon@2x.png, data@1.json). They exempt nothing by themselves:
// jane.doe@gmail.com.json is a file named after a real address and is detected.
var scaledAssetSuffixes = map[string]bool{
	"png": true, "jpg": true, "jpeg": true, "gif": true, "svg": true, "webp": true,
	"ico": true, "bmp": true, "tiff": true, "heic": true, "avif": true, "css": true,
	"scss": true, "json": true, "pdf": true,
}

var (
	scaleLabel  = regexp.MustCompile(`^\d+x?$`)
	digestLabel = regexp.MustCompile(`^sha\d+$`)
	hexLabel    = regexp.MustCompile(`^[0-9a-f]+$`)
	// transportCommand is a remote-shell or transfer command used as a command
	// word; the email-shaped token after it is a login@host target.
	transportCommand = regexp.MustCompile("(?i)(?:^|[\\s;&|(`$])(?:ssh|scp|sftp|rsync|mosh|git)\\s")
	// remotePath is what follows the colon of user@host:path. A date
	// (2026/11/13), a port with text (8080/health) and a URL are not paths.
	remotePath = regexp.MustCompile(`^(?:[/~]|\.{1,2}/|[A-Za-z_][\w.\-]*/)`)
)

// transportOrAssetIdentity reports whether the email-shaped match at
// value[start:end] is one of three named non-mailbox forms. It is applied only
// to the email detector; secret detection is untouched.
//
//  1. A remote target user@host:path, where path is filesystem-shaped and
//     either the login is "git" (git@host:org/repo.git) or a transport command
//     (ssh, scp, sftp, rsync, mosh, git) precedes it on the line.
//  2. A login@host on a non-public suffix that follows a transport command
//     (ssh deploy@db01.internal). Without the command it is a mailbox.
//  3. An asset or image-digest name whose "domain" is exactly a scale or
//     version label plus an asset extension (icon@2x.png, data@1.json) or a
//     digest algorithm plus hex (image@sha256.abc).
func transportOrAssetIdentity(value string, start, end int) bool {
	local, domain, ok := strings.Cut(strings.ToLower(value[start:end]), "@")
	if !ok {
		return false
	}
	labels := strings.Split(domain, ".")
	if len(labels) == 2 {
		if scaleLabel.MatchString(labels[0]) && scaledAssetSuffixes[labels[1]] {
			return true
		}
		if digestLabel.MatchString(labels[0]) && hexLabel.MatchString(labels[1]) {
			return true
		}
	}
	afterCommand := transportCommand.MatchString(value[:start])
	if nonPublicSuffixes[labels[len(labels)-1]] && afterCommand {
		return true
	}
	if end < len(value) && value[end] == ':' {
		rest := value[end+1:]
		if sp := strings.IndexAny(rest, " \t"); sp >= 0 {
			rest = rest[:sp]
		}
		if !strings.Contains(rest, "://") && remotePath.MatchString(rest) && (local == "git" || afterCommand) {
			return true
		}
	}
	return false
}

var (
	// identifierKey is a key whose value is an identifier or a timestamp:
	// id, user_id, request-id, ts, event_ts, timestamp, created_at, started_at_ns.
	identifierKey = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])((?:[a-z0-9]+[_\-])*(?:id|ids|ts|timestamp|time|at|ns|ms|us|epoch|nanos|millis|micros))["']?\s*[:=]\s*["']?$`)
	// paymentKey names a key that holds a card even though it ends in "id".
	paymentKey = regexp.MustCompile(`(?i)card|pan|pay|credit|debit|acct|account`)
	hexToken   = regexp.MustCompile(`^[0-9a-fA-F\-]+$`)
)

// identifierNotCard reports whether the Luhn-valid digit run value[start:end]
// belongs to the one convicted false-positive class for the card detector:
// timestamps and identifiers. About one in ten random 13 to 19 digit numbers
// passes Luhn, so a checksum alone convicted epoch milliseconds and ids. No
// issuer prefix or context word is required for a finding: issuer lists go
// stale (Elo, Hipercard, RuPay, Troy, UATP, Uzcard and Humo were all missed).
// Payment vocabulary on the line disables every exemption here.
func identifierNotCard(value string, start, end int) bool {
	if hasPaymentContext(value) {
		return false
	}
	candidate := value[start:end]
	contiguous := !strings.ContainsAny(candidate, " -")
	// Inside a URL the URL rules decide (opaqueURLIdentifierRanges); a URL
	// they declined, such as a malformed one, keeps ordinary scanning.
	if ws := strings.LastIndexAny(value[:start], " \t"); strings.Contains(value[ws+1:start], "://") {
		return false
	}
	// 13 contiguous digits in the epoch-millisecond range 2001 to 2039. No
	// card range is lost: 13-digit cards are Visa and start with 4.
	if contiguous && len(candidate) == 13 && candidate >= "1000000000000" && candidate < "2200000000000" {
		return true
	}
	// The value of an id or timestamp key.
	if contiguous {
		if m := identifierKey.FindStringSubmatch(value[:start]); m != nil && !paymentKey.MatchString(m[1]) {
			return true
		}
	}
	// A digit group inside a dash-joined hex token (digest, trace or blob id).
	lo, hi := start, end
	for lo > 0 && !strings.ContainsRune(" \t\"'=:,()<>[]{}", rune(value[lo-1])) {
		lo--
	}
	for hi < len(value) && !strings.ContainsRune(" \t\"'=:,()<>[]{}", rune(value[hi])) {
		hi++
	}
	token := value[lo:hi]
	return len(token) > len(candidate) && hexToken.MatchString(token) && strings.ContainsAny(token, "abcdefABCDEF")
}

var paymentWords = []string{"card", "visa", "mastercard", "amex", "payment", "cvv", "cvc", "credit", "debit", " pan "}

// hasPaymentContext reports payment vocabulary on the same line. It is never
// required for a finding; it only switches off the identifier exemptions.
func hasPaymentContext(line string) bool {
	l := " " + strings.ToLower(line) + " "
	for _, w := range paymentWords {
		if strings.Contains(l, w) {
			return true
		}
	}
	return false
}
