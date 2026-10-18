package swarmmerge

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/verifyguard"
)

// GuardEvidence is an observation of two exact committed trees. Valid does not
// certify the caller's baseline, ancestry, current refs or a successful gate.
// Findings are complete, not a display-limited sample. A zero value is ineligible.
type GuardEvidence struct {
	BaseOID       string                `json:"base_oid"`
	CandidateOID  string                `json:"candidate_oid"`
	Valid         bool                  `json:"valid"`
	Blocked       bool                  `json:"blocked"`
	Reason        string                `json:"reason"`
	Findings      []verifyguard.Finding `json:"findings"`
	MetadataBytes int64                 `json:"metadata_bytes"`
	BlobBytes     int64                 `json:"blob_bytes"`
	GoFiles       int                   `json:"go_files"`
}

// Eligible requires a complete observation and no canonical severe findings.
func (e GuardEvidence) Eligible() bool { return e.Valid && !e.Blocked }

type guardLimits struct {
	metadata, blob, aggregate int64
	records                   int
	command, total, drain     time.Duration
}

var committedGuardLimits = guardLimits{1 << 20, 1 << 20, 16 << 20, 4096, 30 * time.Second, 120 * time.Second, time.Second}

type guardReply struct {
	startedPID int // private process evidence, never a caller-supplied admission signal
	waited     bool
	data       []byte
	read       int64
	reason     string
}
type guardTransport interface {
	run(context.Context, int64, ...string) guardReply
}

// InspectCommitted reads local immutable Git blobs only; it never checks out,
// executes source, runs a verifier, writes refs/index or invokes a network.
// Darwin/Linux support bounded owned-group cancellation; other platforms fail
// unsupported before starting Git. All infrastructure/bounds failures block.
func InspectCommitted(ctx context.Context, repository, baseOID, candidateOID string) GuardEvidence {
	e := GuardEvidence{BaseOID: baseOID, CandidateOID: candidateOID, Blocked: true, Findings: []verifyguard.Finding{}}
	if !guardPlatformSupported() {
		e.Reason = "unsupported_platform"
		return e
	}
	if ctx == nil {
		e.Reason = "context_missing"
		return e
	}
	if !filepath.IsAbs(repository) || filepath.Clean(repository) != repository {
		e.Reason = "repository_invalid"
		return e
	}
	info, err := os.Stat(repository)
	if err != nil || !info.IsDir() {
		e.Reason = "repository_invalid"
		return e
	}
	reader, reason := newGuardGit(repository, committedGuardLimits)
	if reason != "" {
		e.Reason = reason
		return e
	}
	return inspectCommitted(ctx, baseOID, candidateOID, reader, committedGuardLimits)
}

func inspectCommitted(ctx context.Context, baseOID, candidateOID string, git guardTransport, limits guardLimits) GuardEvidence {
	e := GuardEvidence{BaseOID: baseOID, CandidateOID: candidateOID, Blocked: true, Findings: []verifyguard.Finding{}}
	bad := func(reason string) GuardEvidence { e.Reason = reason; return e }
	if ctx == nil {
		return bad("context_missing")
	}
	if !objectID(baseOID) || !objectID(candidateOID) || len(baseOID) != len(candidateOID) {
		return bad("object_id_invalid")
	}
	baseOID, candidateOID = strings.ToLower(baseOID), strings.ToLower(candidateOID)
	e.BaseOID, e.CandidateOID = baseOID, candidateOID
	ctx, cancel := context.WithTimeout(ctx, limits.total)
	defer cancel()
	metadata := func(args ...string) guardReply {
		remaining := limits.metadata - e.MetadataBytes
		if remaining < 0 {
			return guardReply{reason: "metadata_limit"}
		}
		r := git.run(ctx, remaining, args...)
		e.MetadataBytes += r.read
		return r
	}
	// Validate object type and exact resolved identity, never a revision expression.
	for _, id := range []string{baseOID, candidateOID} {
		r := metadata("cat-file", "-t", id)
		if r.reason != "" {
			return bad(r.reason)
		}
		if string(r.data) != "commit\n" {
			return bad("object_not_commit")
		}
		r = metadata("rev-parse", "--verify", id+"^{commit}")
		if r.reason != "" {
			return bad(r.reason)
		}
		if string(r.data) != id+"\n" {
			return bad("object_identity_mismatch")
		}
	}
	r := metadata("diff", "--raw", "-z", "--no-abbrev", "--no-renames", "--no-ext-diff", "--no-textconv", baseOID, candidateOID, "--")
	if r.reason != "" {
		return bad(r.reason)
	}
	entries, reason := parseGuardRaw(r.data, len(baseOID), limits.records)
	if reason != "" {
		return bad(reason)
	}
	files := make([]verifyguard.File, 0, len(entries))
	for _, entry := range entries {
		if !strings.HasSuffix(entry.path, ".go") {
			continue
		}
		if entry.oldMode != "000000" && !regularGuardMode(entry.oldMode) || entry.newMode != "000000" && !regularGuardMode(entry.newMode) {
			return bad("source_mode_unsupported")
		}
		f := verifyguard.File{Path: entry.path, Changed: true, Added: entry.status == 'A', Deleted: entry.status == 'D'}
		e.GoFiles++
		if !f.Deleted {
			sizeReply := metadata("cat-file", "-s", entry.newOID)
			if sizeReply.reason != "" {
				return bad(sizeReply.reason)
			}
			n, ok := guardSize(sizeReply.data)
			if !ok {
				return bad("blob_size_invalid")
			}
			if n > limits.blob {
				return bad("blob_limit")
			}
			if n > limits.aggregate-e.BlobBytes {
				return bad("aggregate_limit")
			}
			content := git.run(ctx, n, "cat-file", "blob", entry.newOID)
			e.BlobBytes += content.read
			if content.reason != "" {
				return bad(content.reason)
			}
			if int64(len(content.data)) != n {
				return bad("blob_size_mismatch")
			}
			f.Content = string(content.data)
		}
		files = append(files, f)
	}
	if ctx.Err() != nil {
		return bad("inspection_canceled")
	}
	e.Findings = verifyguard.Scan(files)
	// Scan is pure but not preemptible; expired evidence must not be admitted.
	if ctx.Err() != nil {
		return bad("inspection_canceled")
	}
	if e.Findings == nil {
		e.Findings = []verifyguard.Finding{}
	}
	e.Valid = true
	e.Blocked = len(verifyguard.Severe(e.Findings)) != 0
	if e.Blocked {
		e.Reason = "severe_findings"
	} else {
		e.Reason = "no_severe_findings"
	}
	return e
}

type guardEntry struct {
	oldMode, newMode, oldOID, newOID, path string
	status                                 byte
}

func regularGuardMode(mode string) bool { return mode == "100644" || mode == "100755" }
func knownGuardMode(mode string) bool {
	return mode == "000000" || regularGuardMode(mode) || mode == "120000" || mode == "160000"
}
func guardSize(b []byte) (int64, bool) {
	if len(b) < 2 || b[len(b)-1] != '\n' {
		return 0, false
	}
	s := string(b[:len(b)-1])
	if len(s) > 1 && s[0] == '0' {
		return 0, false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil && n >= 0
}
func parseGuardRaw(raw []byte, width, max int) ([]guardEntry, string) {
	entries := []guardEntry{}
	seen := map[string]bool{}
	for len(raw) > 0 {
		if len(entries) >= max {
			return nil, "record_limit"
		}
		at := bytes.IndexByte(raw, 0)
		if at < 0 {
			return nil, "metadata_malformed"
		}
		header := raw[:at]
		raw = raw[at+1:]
		at = bytes.IndexByte(raw, 0)
		if at < 0 {
			return nil, "metadata_malformed"
		}
		path := string(raw[:at])
		raw = raw[at+1:]
		// Exact spaces in metadata, but never trim, clean or unquote a filename.
		fields := strings.Split(string(header), " ")
		if len(fields) != 5 || len(fields[0]) != 7 || fields[0][0] != ':' || len(fields[1]) != 6 || len(fields[4]) != 1 || path == "" || seen[path] {
			return nil, "metadata_malformed"
		}
		e := guardEntry{fields[0][1:], fields[1], fields[2], fields[3], path, fields[4][0]}
		if !knownGuardMode(e.oldMode) || !knownGuardMode(e.newMode) || len(e.oldOID) != width || len(e.newOID) != width || !objectID(e.oldOID) || !objectID(e.newOID) {
			return nil, "metadata_malformed"
		}
		oldAbsent, newAbsent := e.oldMode == "000000", e.newMode == "000000"
		oldZero, newZero := e.oldOID == strings.Repeat("0", width), e.newOID == strings.Repeat("0", width)
		if oldAbsent != oldZero || newAbsent != newZero {
			return nil, "metadata_malformed"
		}
		switch e.status {
		case 'A':
			if !oldAbsent || newAbsent {
				return nil, "metadata_malformed"
			}
		case 'D':
			if oldAbsent || !newAbsent {
				return nil, "metadata_malformed"
			}
		case 'M':
			if oldAbsent || newAbsent || e.oldMode[:3] != e.newMode[:3] {
				return nil, "metadata_malformed"
			}
		case 'T':
			if oldAbsent || newAbsent || e.oldMode[:3] == e.newMode[:3] {
				return nil, "metadata_malformed"
			}
		default:
			return nil, "metadata_malformed"
		}
		seen[path] = true
		entries = append(entries, e)
	}
	return entries, ""
}
