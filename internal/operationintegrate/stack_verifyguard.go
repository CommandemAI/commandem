package operationintegrate

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"

	"github.com/CommandemAI/commandem/internal/operation"
	"github.com/CommandemAI/commandem/internal/verifyguard"
)

// These bounds apply only to this Git/source inspection adapter, not the
// operation record, scanner's semantics, legacy shell runner or Git's memory.
// Oversize inputs are unknown evidence and require review rather than merge.
const (
	maxStackGuardBlobBytes     = 1 << 20
	maxStackGuardSourceBytes   = 16 << 20
	maxStackGuardMetadataBytes = 16 << 20
)

// inspectStackVerifier reuses the canonical scanner policy on the exact
// committed stack. Severity is decided on FULL findings before receipt bounds
// are applied; compact evidence must never grant merge authority.
func inspectStackVerifier(ctx context.Context, repo, trunkHead, stackHead string) (*operation.VerifierGuardEvidence, bool) {
	findings, err := committedStackFindings(ctx, repo, trunkHead, stackHead)
	blocked := err != nil || len(verifyguard.Severe(findings)) > 0
	evidence := &operation.VerifierGuardEvidence{Findings: findings}
	if err != nil {
		evidence.Error = err.Error()
	}
	return operation.BoundVerifierGuard(evidence), blocked
}

// committedStackFindings compares immutable Git trees, not working-tree
// status: finished lane edits/deletes are already committed and clean.
// --no-renames retains an old verifier's deletion when its path is renamed.
func committedStackFindings(ctx context.Context, repo, trunkHead, stackHead string) ([]verifyguard.Finding, error) {
	raw, err := verifierGit(ctx, repo, maxStackGuardMetadataBytes, "diff", "--raw", "-z", "--no-abbrev", "--no-renames", "--no-ext-diff", trunkHead, stackHead, "--")
	if err != nil {
		return nil, fmt.Errorf("cannot inspect committed stack changes: %w", err)
	}
	changes, err := parseStackGoChanges(raw)
	if err != nil {
		return nil, err
	}
	files := make([]verifyguard.File, 0, len(changes))
	var sourceBytes int64
	for _, change := range changes {
		file := verifyguard.File{Path: change.path, Changed: true, Added: change.status == "A", Deleted: change.status == "D"}
		if !file.Deleted {
			// Read exact object bytes; never open a path supplied by the lane.
			// A Git symlink is not a regular Go source blob to inspect. Treat
			// it as unknown evidence rather than following its target or
			// presenting the symlink text as clean source.
			if change.mode != "100644" && change.mode != "100755" {
				return verifyguard.Scan(files), fmt.Errorf("cannot inspect Go source %q: Git mode %s is not a regular source file", change.path, change.mode)
			}
			sizeText, err := verifierGit(ctx, repo, 64, "cat-file", "-s", change.object)
			if err != nil {
				return verifyguard.Scan(files), fmt.Errorf("cannot size committed Go source %q: %w", change.path, err)
			}
			size, err := strconv.ParseInt(strings.TrimSpace(sizeText), 10, 64)
			if err != nil || size < 0 {
				return verifyguard.Scan(files), fmt.Errorf("cannot inspect committed Go source %q: invalid blob size", change.path)
			}
			if size > maxStackGuardBlobBytes {
				return verifyguard.Scan(files), fmt.Errorf("cannot inspect committed Go source %q: blob exceeds %d-byte inspection limit", change.path, maxStackGuardBlobBytes)
			}
			if size > maxStackGuardSourceBytes-sourceBytes {
				return verifyguard.Scan(files), fmt.Errorf("cannot inspect committed Go source %q: changed Go sources exceed %d-byte aggregate inspection limit", change.path, maxStackGuardSourceBytes)
			}
			content, err := verifierGit(ctx, repo, maxStackGuardBlobBytes, "cat-file", "blob", change.object)
			if err != nil {
				return verifyguard.Scan(files), fmt.Errorf("cannot read committed Go source %q: %w", change.path, err)
			}
			if int64(len(content)) != size {
				return verifyguard.Scan(files), fmt.Errorf("cannot inspect committed Go source %q: blob size changed during inspection", change.path)
			}
			sourceBytes += size
			file.Content = content
		}
		files = append(files, file)
	}
	return verifyguard.Scan(files), nil
}

type stackGoChange struct {
	path, mode, object, status string
}

// --raw -z emits metadata NUL path NUL for each non-rename entry. Do not
// trim/unquote paths: tabs, quotes and newlines are valid Git filename bytes.
func parseStackGoChanges(raw string) ([]stackGoChange, error) {
	if raw == "" {
		return nil, nil
	}
	parts := strings.Split(raw, "\x00")
	if parts[len(parts)-1] != "" || (len(parts)-1)%2 != 0 {
		return nil, fmt.Errorf("cannot decode committed stack changes: incomplete NUL records")
	}
	var changes []stackGoChange
	for i := 0; i < len(parts)-1; i += 2 {
		metadata, path := strings.Fields(parts[i]), parts[i+1]
		if len(metadata) != 5 || !strings.HasPrefix(metadata[0], ":") || path == "" {
			return nil, fmt.Errorf("cannot decode committed stack changes: invalid Git record")
		}
		if !strings.HasSuffix(path, ".go") {
			continue
		}
		switch metadata[4] {
		case "A", "M", "D", "T":
		default:
			return nil, fmt.Errorf("cannot inspect committed Go change %q: unsupported Git status %s", path, metadata[4])
		}
		changes = append(changes, stackGoChange{path: path, mode: metadata[1], object: metadata[3], status: metadata[4]})
	}
	return changes, nil
}

// guardOutput stops copying as soon as a subprocess exceeds its stdout
// budget. Returning a write error closes the os/exec copy pipe, so a large
// diff/blob cannot keep accumulating in the parent's capture buffer.
type guardOutput struct {
	buffer   bytes.Buffer
	limit    int
	overflow bool
}

func (out *guardOutput) Write(p []byte) (int, error) {
	remaining := out.limit - out.buffer.Len()
	if len(p) > remaining {
		n, _ := out.buffer.Write(p[:remaining])
		out.overflow = true
		return n, fmt.Errorf("verifier inspection output limit exceeded")
	}
	return out.buffer.Write(p)
}

func verifierGit(ctx context.Context, repo string, limit int, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", repo}, args...)...)
	cmd.Env = cleanGitEnv()
	out := &guardOutput{limit: limit}
	cmd.Stdout = out
	cmd.Stderr = io.Discard
	err := cmd.Run()
	if out.overflow {
		return "", fmt.Errorf("git %s output exceeds %d-byte verifier inspection limit", args[0], limit)
	}
	if err != nil {
		// Git diagnostics may include file contents or arbitrary config text;
		// keep this adapter's failure structural and leave source out of it.
		return "", fmt.Errorf("git %s failed: %w", args[0], err)
	}
	return out.buffer.String(), nil
}

func stackVerifierRefusal(evidence *operation.VerifierGuardEvidence) string {
	if evidence.Error != "" {
		return "stacked suite passed, but verifyguard inspection failed: " + evidence.Error + "; awaiting review, nothing landed"
	}
	for _, finding := range verifyguard.Severe(evidence.Findings) {
		return fmt.Sprintf("stacked suite passed, but verifyguard [%s] %s: %s; awaiting review, nothing landed", finding.Kind, finding.File, finding.Detail)
	}
	// Authority was decided before bounds; even unexpectedly empty compact
	// evidence must keep the refusal rather than turn it into a clean pass.
	return "stacked suite passed, but verifyguard rejected its source evidence; awaiting review, nothing landed"
}
