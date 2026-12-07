package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/CommandemAI/commandem/internal/gitro"
)

// branchDiffReadCeiling bounds how much of git's output is read for one
// branch diff. Per-file caps (web_project_diff.go) bound what is returned; this
// bounds what is held while splitting, so a huge branch cannot exhaust memory.
const branchDiffReadCeiling = 8 << 20

// branchDiffFile is one file of `diff <pattern> --branch <ref> --json`. The
// shape is frozen (docs/verb-index.md); fields only ever get added.
type branchDiffFile struct {
	Path      string `json:"path"`
	OldPath   string `json:"old_path"`
	Status    string `json:"status"`
	Binary    bool   `json:"binary"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Patch     string `json:"patch"`
	Truncated bool   `json:"truncated"`
}

type branchDiff struct {
	Project        string           `json:"project"`
	Branch         string           `json:"branch"`
	BaseOID        string           `json:"base_oid"`
	HeadOID        string           `json:"head_oid"`
	MergeBaseFound bool             `json:"merge_base_found"`
	Stat           string           `json:"stat"`
	Files          []branchDiffFile `json:"files"`
	Truncated      bool             `json:"truncated"`
	TotalFiles     int              `json:"total_files"`
	Error          string           `json:"error"`
}

// cmdDiffBranch prints the whole branch (merge-base of HEAD and ref, through
// ref), split per file with the web diff's caps and secret redaction. Read-only.
func cmdDiffBranch(project, dir, ref string, asJSON bool) int {
	if !validGitRef(ref) {
		fmt.Fprintf(os.Stderr, "commandem: %q is not a usable branch ref.\n", ref)
		return 2
	}
	bd, err := buildBranchDiff(project, dir, ref)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %s\n", err.Error())
		return 1
	}
	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(map[string]any{"branch_diff": bd}); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: encode json: %v\n", err)
			return 1
		}
		return 0
	}
	fmt.Printf("=== %s: %s ===\n", bd.Project, bd.Branch)
	if bd.Stat != "" {
		fmt.Println(bd.Stat)
	}
	if !bd.MergeBaseFound {
		fmt.Println("(no merge base with HEAD; showing the branch against HEAD)")
	}
	for _, f := range bd.Files {
		if f.Binary {
			fmt.Printf("\n%s (binary file)\n", f.Path)
			continue
		}
		fmt.Println()
		fmt.Println(f.Patch)
	}
	if bd.Truncated {
		fmt.Printf("\n... showing %d of %d files; open on the Mac for the rest\n", len(bd.Files), bd.TotalFiles)
	}
	return 0
}

func buildBranchDiff(project, dir, ref string) (branchDiff, error) {
	bd := branchDiff{Project: project, Branch: ref, Files: []branchDiffFile{}}
	head, err := runGitRO(dir, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
	if err != nil || strings.TrimSpace(head) == "" {
		return bd, fmt.Errorf("branch %q was not found in %s", ref, project)
	}
	bd.HeadOID = strings.TrimSpace(head)
	if mb, err := runGitRO(dir, "merge-base", "HEAD", bd.HeadOID); err == nil && strings.TrimSpace(mb) != "" {
		bd.BaseOID, bd.MergeBaseFound = strings.TrimSpace(mb), true
	} else {
		cur, err := runGitRO(dir, "rev-parse", "--verify", "--quiet", "HEAD^{commit}")
		if err != nil || strings.TrimSpace(cur) == "" {
			return bd, fmt.Errorf("%s has no commits to compare %q with", project, ref)
		}
		bd.BaseOID = strings.TrimSpace(cur)
	}
	stat, _ := runGitRO(dir, "diff", "--shortstat", bd.BaseOID, bd.HeadOID, "--")
	bd.Stat = strings.TrimSpace(stat)

	raw, readTruncated, err := readGitCapped(dir, branchDiffReadCeiling,
		"diff", "--no-color", "--no-ext-diff", "--no-textconv", "-M", bd.BaseOID, bd.HeadOID, "--")
	if err != nil {
		return bd, fmt.Errorf("git diff: %w", err)
	}
	files, truncated, total := buildCappedDiffFiles(splitDiffFiles(raw, false))
	for _, f := range files {
		bd.Files = append(bd.Files, branchDiffFile{Path: f.Path, OldPath: f.OldPath, Status: f.Status,
			Binary: f.Binary, Additions: f.Additions, Deletions: f.Deletions, Patch: f.Patch, Truncated: f.Truncated})
	}
	bd.TotalFiles = total
	bd.Truncated = truncated || readTruncated
	return bd, nil
}

// readGitCapped runs a read-only git command and keeps at most limit bytes of
// stdout. Past the limit it stops git and reports truncated.
func readGitCapped(dir string, limit int, args ...string) (string, bool, error) {
	cmd := gitro.Apply(exec.Command("git", append([]string{"-C", dir}, args...)...))
	out, err := cmd.StdoutPipe()
	if err != nil {
		return "", false, err
	}
	if err := cmd.Start(); err != nil {
		return "", false, err
	}
	b, rerr := io.ReadAll(io.LimitReader(out, int64(limit)+1))
	truncated := len(b) > limit
	if truncated {
		b = b[:limit]
		_ = cmd.Process.Kill()
	}
	werr := cmd.Wait()
	if rerr != nil {
		return "", false, rerr
	}
	if werr != nil && !truncated {
		return "", false, werr
	}
	return string(b), truncated, nil
}
