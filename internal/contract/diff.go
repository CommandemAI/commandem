package contract

// ProjectDiffFile is one changed file's UNCOMMITTED diff, as GET
// /api/project/diff?name=X renders it: a single file's own patch text
// (header + hunks), pre-redacted and pre-capped server-side. Restructured
// per-file (rather than one combined blob, like GET /api/run/diff) so the
// web client can show a file list first and a file's hunks second
// (docs/design-web-client.md section 2.8's "diff viewer" + the render-
// performance doctrine's "one text block per file, never one row per
// line"). Mirrors `commandem diff <project>` (cmd/commandem/diff.go) and
// the menubar's Diff tab, restructured for this two-level navigation.
type ProjectDiffFile struct {
	// Path is the file's current (post-change) path, relative to the
	// project's working_dir.
	Path string `json:"path"`
	// OldPath is set only for a detected rename, to the pre-rename path.
	OldPath string `json:"old_path,omitempty"`
	// Status is one of: added, modified, deleted, renamed. Never empty.
	Status string `json:"status"`
	// Staged is true for a `git diff --cached` entry, false for a
	// worktree (unstaged) entry. A partially-staged file produces TWO
	// entries with the same Path and opposite Staged values, matching
	// `git`'s own model (and `commandem diff`'s Unstaged/Staged split).
	Staged bool `json:"staged"`
	// Binary is true when git reports a binary diff; Patch is then empty
	// (a binary diff has no textual hunks to render).
	Binary bool `json:"binary,omitempty"`
	// Additions/Deletions are hunk line counts, computed from the SAME
	// patch text served below (never a second, possibly-disagreeing
	// source) so a client's displayed +N/-N always matches what it can
	// scroll to.
	Additions int `json:"additions"`
	Deletions int `json:"deletions"`
	// Patch is this file's unified diff text (the "diff --git" header
	// through its last hunk), redacted and capped at a per-file byte
	// ceiling. Empty for a Binary file.
	Patch string `json:"patch"`
	// Truncated reports whether Patch was cut short at the per-file cap.
	Truncated bool `json:"truncated,omitempty"`
}

// ProjectDiffResponse is the body of GET /api/project/diff?name=X: one
// registered project's live UNCOMMITTED changes (staged + unstaged),
// redacted and capped. Distinct from GET /api/run/diff, which reviews an
// agent run's already-committed BRANCH against its merge-base (the Fleet
// review-a-run flow); this is the project's own current working tree --
// the web/mobile analog of `commandem diff <project>` and the menubar's
// Diff tab. Read-only: the handler runs `git diff`/`git diff --cached`,
// never mutates (no stage/unstage/discard on this surface).
type ProjectDiffResponse struct {
	Project    string `json:"project"`
	WorkingDir string `json:"working_dir"`
	// Dirty is true only when real uncommitted changes were found; never
	// true merely because an Error is set (a git failure must not
	// masquerade as a dirty OR a clean tree -- see diff.go's collectDiff
	// comment for the same invariant on the CLI side).
	Dirty bool              `json:"dirty"`
	Files []ProjectDiffFile `json:"files"`
	// TotalFiles is the real file count before FilesCap truncation;
	// absent (omitted) when no truncation happened, so an old client
	// that ignores it still reads len(Files) as the true count.
	TotalFiles int `json:"total_files,omitempty"`
	// Truncated is true when the file LIST itself was capped (too many
	// changed files for one response) -- distinct from a per-file
	// Truncated, which caps one file's byte length.
	Truncated bool `json:"truncated,omitempty"`
	// Error names a non-fatal condition: the project is not a git
	// repository, or a `git diff` invocation failed. Dirty/Files reflect
	// only what was actually observed; a client shows this message
	// instead of (never alongside) a false "no changes" state.
	Error string `json:"error,omitempty"`
}
