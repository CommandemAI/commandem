// Package pushaudit detects when a repo's remote-tracking ref (by default
// refs/remotes/origin/main) ADVANCED via a fetch, with no record that this
// machine pushed the commits that landed there.
//
// TRIGGER (CLAUDE.md, 2026-10-20): Commandem's GitHub main moved to a newer
// local commit on 2026-10-15 (8ac3fffc) and twice on 2026-10-20 (97a95506,
// 7da4fd81), seconds after one of this repo's own pushes -- but the shared
// reflog (refs/remotes/origin/main) showed a plain "fetch -q origin:
// fast-forward" for each, not "update by push". The pusher is unknown
// (likely an API write using the owner's token). scripts/git-hooks/pre-push
// now appends one audit line per LOCAL push -- time, remote, url, cwd,
// process chain, and (as of this package) the exact refs being pushed
// (local_sha:remote_ref pairs) -- to <git-common-dir>/commandem-hook/
// push-audit.log. This package is the other half: it walks the reflog of
// the ref being watched and, for every advance NOT tagged "update by push"
// (i.e. one this repo's own `git push` did not make directly), checks
// whether some audit line's refs cover that commit. An advance with no
// covering audit line is flagged.
//
// MECHANISM, kept deliberately local-only: both inputs -- the reflog and
// the audit log -- are state git/the hook already produced. This package
// NEVER runs `git fetch` or any other network command; it only reads
// history that is already on disk.
//
// HONEST SCOPE: the audit log only exists from the moment the hook started
// writing it (and, within that, only carries `refs=` data from the moment
// THIS package's stdin-capture shipped -- an older line has no refs to
// match against). Reflog advances older than the audit log's first
// recorded line predate the instrument and cannot be evaluated; they are
// counted and disclosed as ignored, never silently treated as "clean". A
// repo with no audit log at all (the hook never ran, or was never
// installed) reports Installed=false -- also never silently "clean".
package pushaudit

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// DefaultRemote and DefaultBranch are the ref this package watches absent
// an explicit override: origin/main, the shape named in the trigger.
const (
	DefaultRemote = "origin"
	DefaultBranch = "main"
)

const (
	auditSubdir = "commandem-hook"
	auditFile   = "push-audit.log"
)

// RefUpdate is one <local_sha>:<remote_ref> pair recorded by the pre-push
// hook for a single outgoing ref in one push invocation.
type RefUpdate struct {
	LocalSHA  string
	RemoteRef string
}

// PushRecord is one parsed line of push-audit.log.
type PushRecord struct {
	Time   time.Time
	Remote string
	URL    string
	Cwd    string
	Chain  string
	Refs   []RefUpdate // empty for a line written before refs= shipped
	Raw    string
}

// Advance is one reflog entry that moved the watched remote-tracking ref.
type Advance struct {
	Time    time.Time
	SHA     string
	Subject string // the raw reflog subject, e.g. "fetch -q origin: fast-forward"
	ByPush  bool   // subject says THIS repo's own `git push` made the move
}

// Flagged is an Advance this package could not attribute to a push
// recorded by this machine.
type Flagged struct {
	Advance
	Reason string
}

// Report is the full, disclosed result of one Check/CheckRef call. Every
// field that could make a caller believe "nothing to worry about" when
// the instrument simply never looked is spelled out explicitly, per the
// "never a false clean" requirement.
type Report struct {
	RepoDir string
	Remote  string
	Branch  string
	Ref     string // refs/remotes/<remote>/<branch>

	// Installed is true iff push-audit.log exists for this repo -- i.e.
	// the pre-push hook has recorded at least one local push here. When
	// false, nothing below is evaluated and the instrument is simply not
	// watching this repo yet.
	Installed    bool
	AuditLogPath string
	FirstAudit   time.Time // oldest recorded push line; zero when !Installed

	// ReflogAvailable is true iff the watched ref has reflog history to
	// read at all (a repo that has never fetched the ref has none).
	ReflogAvailable bool

	Considered int // advances at/after FirstAudit that were evaluated
	IgnoredOld int // advances before FirstAudit: predate the instrument
	Flagged    []Flagged
}

// Clean reports whether the check ran to completion and found nothing to
// flag. It is DELIBERATELY not the same as "nothing to worry about" when
// the instrument isn't installed or has no reflog to read -- callers must
// check Installed/ReflogAvailable themselves before treating Clean as
// meaningful (Report's doc comment, and the tests, both say so).
func (r Report) Clean() bool { return len(r.Flagged) == 0 }

// Check runs the default origin/main watch against repoDir.
func Check(repoDir string) (Report, error) {
	return CheckRef(repoDir, DefaultRemote, DefaultBranch)
}

// CheckRef runs the watch for an explicit <remote>/<branch> against
// repoDir. Never touches the network: every git call below is local
// history (reflog, merge-base) or a plumbing lookup (git-common-dir).
func CheckRef(repoDir, remote, branch string) (Report, error) {
	report := Report{
		RepoDir: repoDir,
		Remote:  remote,
		Branch:  branch,
		Ref:     "refs/remotes/" + remote + "/" + branch,
	}

	commonDir, err := GitCommonDir(repoDir)
	if err != nil {
		return report, fmt.Errorf("pushaudit: resolve git-common-dir for %s: %w", repoDir, err)
	}
	report.AuditLogPath = filepath.Join(commonDir, auditSubdir, auditFile)

	records, firstAudit, installed, err := loadAuditLog(report.AuditLogPath)
	if err != nil {
		return report, fmt.Errorf("pushaudit: read %s: %w", report.AuditLogPath, err)
	}
	report.Installed = installed
	report.FirstAudit = firstAudit

	advances, available, err := reflogAdvances(repoDir, remote, branch)
	if err != nil {
		return report, fmt.Errorf("pushaudit: read reflog for %s: %w", report.Ref, err)
	}
	report.ReflogAvailable = available

	if !installed || !available {
		// Nothing more to evaluate: either the hook has never recorded a
		// push here, or the ref has no reflog to compare against. Both
		// are disclosed states, not a clean bill of health.
		return report, nil
	}

	for _, adv := range advances {
		if adv.Time.Before(firstAudit) {
			report.IgnoredOld++
			continue
		}
		report.Considered++
		if adv.ByPush {
			// This repo's own `git push` made the move directly -- by
			// definition from this machine; no audit cross-check needed.
			continue
		}
		if coveredByAudit(repoDir, adv.SHA, branch, records) {
			continue
		}
		report.Flagged = append(report.Flagged, Flagged{
			Advance: adv,
			Reason:  "not pushed from this machine (no push-audit record)",
		})
	}
	return report, nil
}

// coveredByAudit reports whether some recorded push's local sha either IS
// sha, or is a descendant of it (an "ancestor-covering" push: a later
// local push whose tip has sha as an ancestor necessarily carried sha's
// content out too, even without an exact per-commit audit line). Only
// RefUpdates targeting the SAME branch (refs/heads/<branch>) count --
// a push to an unrelated branch proves nothing about main.
func coveredByAudit(repoDir, sha, branch string, records []PushRecord) bool {
	wantRef := "refs/heads/" + branch
	for _, rec := range records {
		for _, ref := range rec.Refs {
			if ref.RemoteRef != wantRef || ref.LocalSHA == "" {
				continue
			}
			if isAncestor(repoDir, sha, ref.LocalSHA) {
				return true
			}
		}
	}
	return false
}

// isAncestor reports whether `a` is `b` or an ancestor of `b` in repoDir,
// via `git merge-base --is-ancestor` (local history only; no network).
func isAncestor(repoDir, a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	cmd := exec.Command("git", "-C", repoDir, "merge-base", "--is-ancestor", a, b)
	return cmd.Run() == nil
}

// GitCommonDir resolves <repoDir>'s git-common-dir, absolute and
// CANONICAL. `git rev-parse --git-common-dir` returns a path relative to
// its cwd for an ordinary checkout and an absolute path for a linked
// worktree (its private gitdir lives elsewhere) -- joining a relative
// result onto repoDir handles both, matching the pre-push hook's own
// resolution.
//
// Exported so a caller auditing many REGISTERED projects (`commandem
// doctor`) can group by common dir before calling Check: every
// `commandem workbench` lane of one base repo is a separate linked
// worktree sharing this SAME common dir (and therefore the identical
// push-audit.log and reflog), so checking each lane independently would
// repeat the identical result once per lane under a different project
// name (see cmd/commandem/doctor_pushaudit.go's dedup).
//
// The EvalSymlinks pass below is load-bearing for that grouping, not
// decorative (found by the dedup's own unit test going RED first): git
// reports the PRIMARY checkout's common dir relative to cwd (joined onto
// repoDir here), but reports a linked WORKTREE's common dir already
// absolute, resolved through git's own realpath. On a system where a
// temp/working dir is reached through a symlink (macOS: $TMPDIR's
// /var/... is a symlink to /private/var/...), the primary's joined path
// keeps the symlinked form while a worktree's git-reported path is
// already the resolved form -- two different strings naming the exact
// same directory, which defeated string-equality grouping until this was
// added. EvalSymlinks canonicalizes both to the same resolved form; a
// failure (the dir does not exist, or an unsupported platform edge)
// falls back to the un-resolved join rather than erroring -- Check's own
// single-project callers are unaffected either way, since they never
// compare this value across projects.
func GitCommonDir(repoDir string) (string, error) {
	cmd := exec.Command("git", "-C", repoDir, "rev-parse", "--git-common-dir")
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	dir := strings.TrimSpace(string(out))
	if dir == "" {
		return "", fmt.Errorf("empty git-common-dir")
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(repoDir, dir)
	}
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	return dir, nil
}

// reflogAdvances reads the full reflog of refs/remotes/<remote>/<branch>,
// oldest-to-newest ordering not guaranteed (git lists newest-first; callers
// don't depend on order). available is false when the ref has no reflog at
// all (never fetched here) -- a disclosed state, not an error.
func reflogAdvances(repoDir, remote, branch string) ([]Advance, bool, error) {
	ref := "refs/remotes/" + remote + "/" + branch
	// %x1f (unit separator) delimits fields; a reflog subject (%gs) will
	// not contain it, unlike a plain space or colon.
	cmd := exec.Command("git", "-C", repoDir, "log", "-g",
		"--date=iso-strict", "--format=%H%x1f%gD%x1f%gs", ref)
	var out, errOut bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	if err := cmd.Run(); err != nil {
		// "unknown revision" / "bad revision" -> no reflog for this ref
		// yet (never fetched here, or the ref doesn't exist). Disclosed,
		// not an error: a freshly cloned repo legitimately has none.
		msg := errOut.String()
		if strings.Contains(msg, "unknown revision") ||
			strings.Contains(msg, "bad revision") ||
			strings.Contains(msg, "ambiguous argument") {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("%w: %s", err, strings.TrimSpace(msg))
	}

	var advances []Advance
	for _, line := range strings.Split(out.String(), "\n") {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\x1f", 3)
		if len(parts) != 3 {
			continue
		}
		sha, selector, subject := parts[0], parts[1], parts[2]
		rawTime, hasRef := strings.CutPrefix(selector, ref+"@{")
		rawTime, hasEnd := strings.CutSuffix(rawTime, "}")
		if !hasRef || !hasEnd {
			continue
		}
		t, err := time.Parse(time.RFC3339, rawTime)
		if err != nil {
			continue
		}
		advances = append(advances, Advance{
			Time:    t,
			SHA:     sha,
			Subject: subject,
			ByPush:  strings.HasPrefix(subject, "update by push"),
		})
	}
	return advances, true, nil
}

// loadAuditLog parses push-audit.log into records, plus the timestamp of
// its FIRST (oldest -- the file is append-only) line. A missing file
// returns installed=false and no error: the hook has simply never run
// here.
func loadAuditLog(path string) (records []PushRecord, firstAudit time.Time, installed bool, err error) {
	data, readErr := readFileIfExists(path)
	if readErr != nil {
		return nil, time.Time{}, false, readErr
	}
	if data == nil {
		return nil, time.Time{}, false, nil
	}
	lines := strings.Split(string(data), "\n")
	for _, line := range lines {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		rec, ok := parsePushLine(line)
		if !ok {
			continue // malformed/torn line: skip, never abort the whole file
		}
		records = append(records, rec)
		if firstAudit.IsZero() || rec.Time.Before(firstAudit) {
			firstAudit = rec.Time
		}
	}
	return records, firstAudit, true, nil
}

// parsePushLine parses one push-audit.log line:
//
//	<RFC3339 UTC> remote=<name> url=<url> cwd=<dir> chain=<chain> [refs=<pairs>]
//
// The chain field itself contains spaces (" | <pid>:<comm>" entries), so
// fields are located by their literal " key=" markers rather than plain
// whitespace splitting; refs= is optional (absent on a line written
// before this package's stdin-capture change shipped).
func parsePushLine(line string) (PushRecord, bool) {
	markers := []string{" remote=", " url=", " cwd=", " chain=", " refs="}
	idx := make([]int, len(markers))
	for i, m := range markers {
		idx[i] = strings.Index(line, m)
	}
	// remote=/url=/cwd=/chain= are mandatory; refs= (idx[4]) may be -1.
	if idx[0] < 0 || idx[1] < 0 || idx[2] < 0 || idx[3] < 0 {
		return PushRecord{}, false
	}
	rawTime := strings.TrimSpace(line[:idx[0]])
	t, err := time.Parse(time.RFC3339, rawTime)
	if err != nil {
		return PushRecord{}, false
	}
	remote := line[idx[0]+len(markers[0]) : idx[1]]
	url := line[idx[1]+len(markers[1]) : idx[2]]
	cwd := line[idx[2]+len(markers[2]) : idx[3]]
	var chain, rawRefs string
	if idx[4] >= 0 {
		chain = line[idx[3]+len(markers[3]) : idx[4]]
		rawRefs = line[idx[4]+len(markers[4]):]
	} else {
		chain = line[idx[3]+len(markers[3]):]
	}

	rec := PushRecord{
		Time:   t,
		Remote: remote,
		URL:    url,
		Cwd:    cwd,
		Chain:  chain,
		Raw:    line,
	}
	for _, pair := range strings.Split(rawRefs, ",") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		kv := strings.SplitN(pair, ":", 2)
		if len(kv) != 2 || kv[0] == "" {
			continue
		}
		rec.Refs = append(rec.Refs, RefUpdate{LocalSHA: kv[0], RemoteRef: kv[1]})
	}
	return rec, true
}

// readFileIfExists returns (nil, nil) for a missing file, distinct from a
// real read error -- callers need that distinction to report "instrument
// not installed" rather than a failure.
func readFileIfExists(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	return data, nil
}
