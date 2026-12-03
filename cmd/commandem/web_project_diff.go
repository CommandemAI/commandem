package main

// --- GET /api/project/diff: a project's own UNCOMMITTED changes --------
//
// The web/mobile analog of `commandem diff <project>` (cmd/commandem/
// diff.go) and the menubar's Diff tab: redacted, capped, read-only. This
// is distinct from GET /api/run/diff (web_chat.go), which reviews an
// agent run's already-COMMITTED branch against its merge-base -- that
// endpoint stays the Fleet/Needs-You "review this run's changes" surface.
// This one is the project's live working tree, the per-project Diff
// screen's data source (docs/design-web-client.md section 2.8).
//
//   GET /api/project/diff?name=X
//
// Project resolution mirrors the other /api/project* routes
// (handleProject/handleProjectNews): an exact, case-insensitive match
// against the registry -- never a fuzzy CLI-style pattern, and never a
// caller-supplied directory. Every git invocation runs with the resolved
// project's OWN registered working_dir as `-C`; there is no path
// parameter on this endpoint at all, so there is nothing for a caller to
// escape with (the confinement is structural, not a traversal check).

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/secrets"
)

// Per-file and per-response bounds. CLAUDE.md's hard lesson (the
// detail:Diff SwiftUI wedge) is that a read cap is not a render cap on
// its own; the web client additionally renders each file as ONE text
// block rather than one row per line (the render-performance doctrine),
// so these byte/line caps exist to bound the RESPONSE, not to compensate
// for a per-row client architecture that doesn't exist here.
const (
	projectDiffFileCap     = 64 * 1024  // per-file patch cap, bytes
	projectDiffFileLineCap = 2000       // per-file patch cap, lines
	projectDiffTotalCap    = 512 * 1024 // whole-response patch budget, bytes (matches webDiffCap)
	projectDiffMaxFiles    = 300        // file-list cap, independent of byte size
)

const projectDiffTruncateNote = "\n... [diff truncated -- open on the Mac for the rest]\n"

func (s *webServer) handleProjectDiff(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	if name == "" {
		http.Error(w, `{"error":"missing name"}`, http.StatusBadRequest)
		return
	}
	configs, err := registry.Load()
	if err != nil {
		webReadFailure(w, http.StatusInternalServerError, "read project registry for diff", err)
		return
	}
	var dir, canonical string
	found := false
	for _, c := range configs {
		if strings.EqualFold(c.Name, name) {
			dir, canonical, found = c.WorkingDir, c.Name, true
			break
		}
	}
	if !found {
		http.Error(w, `{"error":"project not found"}`, http.StatusNotFound)
		return
	}

	resp := contract.ProjectDiffResponse{Project: canonical, WorkingDir: dir}
	if !isGitRepo(dir) {
		// Not an error (many registered Documents/Simple/Blank projects
		// are never git-backed): disclosed as a clean, informational
		// state, never a false "no changes" with no explanation.
		resp.Error = "project is not a git repository"
		writeJSON(w, resp)
		return
	}

	raw, err := gitUncommittedFiles(dir)
	if err != nil {
		// A git failure must not masquerade as a clean tree (the same
		// invariant diff.go's collectDiff states for the CLI path):
		// Keep the existing response envelope while withholding git's details.
		logWebReadFailure("read project diff", err)
		_, resp.Error = webReadFailureCopy(http.StatusInternalServerError)
		writeJSON(w, resp)
		return
	}
	files, truncated, total := buildCappedDiffFiles(raw)
	resp.Files = files
	resp.Dirty = len(raw) > 0
	if truncated {
		resp.Truncated = true
		resp.TotalFiles = total
	}
	writeJSON(w, resp)
}

// gitUncommittedFiles runs `git diff` (unstaged) and `git diff --cached`
// (staged) in dir -- the exact two commands `commandem diff` itself runs
// (cmd/commandem/diff.go's collectDiff) -- and splits each into one entry
// per changed file. A file with both staged and unstaged hunks produces
// TWO entries (same Path, opposite Staged), matching git's own model.
func gitUncommittedFiles(dir string) ([]contract.ProjectDiffFile, error) {
	var files []contract.ProjectDiffFile
	unstaged, err := runGitRO(dir, "diff")
	if err != nil {
		return nil, fmt.Errorf("git diff: %w", err)
	}
	files = append(files, splitDiffFiles(unstaged, false)...)
	staged, err := runGitRO(dir, "diff", "--cached")
	if err != nil {
		return nil, fmt.Errorf("git diff --cached: %w", err)
	}
	files = append(files, splitDiffFiles(staged, true)...)
	return files, nil
}

// diffGitHeaderRe parses a "diff --git a/X b/Y" line. Last-resort path
// source only (see buildDiffFile): ambiguous when a filename itself
// contains " b/", which git does not escape by default. Every real case
// below resolves the path from the unambiguous ---/+++ or
// "rename from"/"rename to" lines first.
var diffGitHeaderRe = regexp.MustCompile(`^diff --git a/(.*) b/(.*)$`)

// binaryFilesRe parses "Binary files a/X and b/Y differ" (or with one
// side "/dev/null" for an added/deleted binary file).
var binaryFilesRe = regexp.MustCompile(`^Binary files (.*) and (.*) differ$`)

// splitDiffFiles splits one `git diff` invocation's full output into
// per-file sections, delimited by "diff --git " header lines (every
// file's section in a unified diff starts with exactly one such line).
func splitDiffFiles(diffText string, staged bool) []contract.ProjectDiffFile {
	diffText = strings.TrimRight(diffText, "\n")
	if diffText == "" {
		return nil
	}
	var out []contract.ProjectDiffFile
	var cur []string
	flush := func() {
		if len(cur) > 0 {
			out = append(out, buildDiffFile(cur, staged))
		}
		cur = nil
	}
	for _, line := range strings.Split(diffText, "\n") {
		if strings.HasPrefix(line, "diff --git ") {
			flush()
		}
		cur = append(cur, line)
	}
	flush()
	return out
}

// buildDiffFile classifies one file's diff section and computes its
// additions/deletions from the SAME lines that become Patch, so a
// client's displayed +N/-N can never disagree with what it scrolls to.
func buildDiffFile(lines []string, staged bool) contract.ProjectDiffFile {
	f := contract.ProjectDiffFile{Staged: staged, Status: "modified"}

	var fallbackA, fallbackB string
	if len(lines) > 0 {
		if m := diffGitHeaderRe.FindStringSubmatch(lines[0]); m != nil {
			fallbackA, fallbackB = m[1], m[2]
		}
	}

	inHunks := false
	for _, l := range lines {
		switch {
		case strings.HasPrefix(l, "new file mode"):
			f.Status = "added"
		case strings.HasPrefix(l, "deleted file mode"):
			f.Status = "deleted"
		case strings.HasPrefix(l, "rename from "):
			f.OldPath = strings.TrimPrefix(l, "rename from ")
			f.Status = "renamed"
		case strings.HasPrefix(l, "rename to "):
			f.Path = strings.TrimPrefix(l, "rename to ")
		case strings.HasPrefix(l, "Binary files "):
			f.Binary = true
			if m := binaryFilesRe.FindStringSubmatch(l); m != nil {
				if p := diffSidePath(m[1], "a/"); p != "" {
					f.OldPath = p
				}
				if p := diffSidePath(m[2], "b/"); p != "" {
					f.Path = p
				}
			}
		case strings.HasPrefix(l, "GIT binary patch"):
			f.Binary = true
		case strings.HasPrefix(l, "--- "):
			if p := diffSidePath(strings.TrimPrefix(l, "--- "), "a/"); p != "" && f.Path == "" {
				f.OldPath = p
			}
		case strings.HasPrefix(l, "+++ "):
			if p := diffSidePath(strings.TrimPrefix(l, "+++ "), "b/"); p != "" {
				f.Path = p
			}
		case strings.HasPrefix(l, "@@"):
			inHunks = true
		}
		if inHunks {
			if strings.HasPrefix(l, "+") && !strings.HasPrefix(l, "+++") {
				f.Additions++
			} else if strings.HasPrefix(l, "-") && !strings.HasPrefix(l, "---") {
				f.Deletions++
			}
		}
	}

	if f.Path == "" {
		f.Path = fallbackB
	}
	if f.Status == "deleted" {
		if f.Path == "" {
			f.Path = f.OldPath
		}
		f.OldPath = ""
	}
	if f.Status == "added" {
		f.OldPath = ""
	}
	if f.Status == "modified" && f.OldPath != "" && f.Path != "" && f.OldPath != f.Path {
		f.Status = "renamed"
	}
	if f.Path == "" {
		f.Path = fallbackA
	}
	// OldPath is only meaningful for an actual rename: an ordinary
	// modified file's "--- a/x" line set it as a provisional value before
	// "+++ b/x" confirmed the SAME path, which would otherwise render as
	// a spurious "x -> x" in the client.
	if f.Status != "renamed" {
		f.OldPath = ""
	}
	if !f.Binary {
		f.Patch = strings.Join(lines, "\n")
	}
	return f
}

// diffSidePath strips a "---"/"+++ " value down to its repo-relative
// path: trims a trailing tab (git appends one after a path containing
// a space, in some configurations), strips the "a/"/"b/" prefix, and
// reports "" for /dev/null (the added/deleted-file sentinel) so the
// caller never mistakes it for a real path named "/dev/null".
func diffSidePath(raw, prefix string) string {
	rest := raw
	if idx := strings.IndexByte(rest, '\t'); idx >= 0 {
		rest = rest[:idx]
	}
	rest = strings.TrimSpace(rest)
	if rest == "/dev/null" {
		return ""
	}
	return strings.TrimPrefix(rest, prefix)
}

// buildCappedDiffFiles applies the byte/line/count bounds, redacting
// each kept file's patch. Files beyond projectDiffMaxFiles or the
// aggregate byte budget are dropped ENTIRELY (never partially, and
// never silently -- the caller sets Truncated + TotalFiles so the
// client can say "N more files, open on the Mac"). The first file is
// always kept even alone (len(out) > 0 guards the budget check), since
// it was already capped per-file to well under the total budget.
func buildCappedDiffFiles(raw []contract.ProjectDiffFile) (out []contract.ProjectDiffFile, truncated bool, total int) {
	total = len(raw)
	usedBytes := 0
	for _, f := range raw {
		if len(out) >= projectDiffMaxFiles {
			truncated = true
			break
		}
		if !f.Binary {
			f.Patch, f.Truncated = capAndRedactPatch(f.Patch)
		}
		if usedBytes+len(f.Patch) > projectDiffTotalCap && len(out) > 0 {
			truncated = true
			break
		}
		usedBytes += len(f.Patch)
		out = append(out, f)
	}
	return out, truncated, total
}

// capAndRedactPatch truncates raw patch text at the per-file byte/line
// caps FIRST, then redacts the (possibly truncated) result -- the same
// order gitBranchDiff/handleRunDiff already use for the sibling
// GET /api/run/diff endpoint, so truncation and redaction behave
// identically across both diff surfaces.
func capAndRedactPatch(patch string) (string, bool) {
	truncated := false
	if lines := strings.Split(patch, "\n"); len(lines) > projectDiffFileLineCap {
		patch = strings.Join(lines[:projectDiffFileLineCap], "\n")
		truncated = true
	}
	if len(patch) > projectDiffFileCap {
		patch = patch[:projectDiffFileCap]
		truncated = true
	}
	if truncated {
		patch += projectDiffTruncateNote
	}
	redacted, _ := secrets.Redact(patch)
	return redacted, truncated
}
