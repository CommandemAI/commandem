// Package textreplace plans and applies literal replacements across tracked
// project files. Planning is read-only and returns a reviewable unified diff;
// applying rechecks the plan hash and writes each file atomically.
package textreplace

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/store"
)

const (
	maxFileBytes = 8 << 20
	maxDiffBytes = 2 << 20
)

type Options struct {
	Find            string
	Replacement     string
	Extension       string
	CaseInsensitive bool
}

type Change struct {
	Path   string
	Before []byte
	After  []byte
	Mode   os.FileMode
	Count  int
}

type Plan struct {
	Hash          string
	Diff          string
	Files         int
	Replacements  int
	Changes       []Change
	SkippedBinary []string
	SkippedLarge  []string
	DiffTruncated bool
}

// Build returns the complete replacement plan without changing the project.
// It deliberately follows search's tracked-file posture through git grep.
func Build(ctx context.Context, root string, opts Options) (Plan, error) {
	if opts.Find == "" {
		return Plan{}, errors.New("find text must not be empty")
	}
	paths, err := matchingPaths(ctx, root, opts)
	if err != nil {
		return Plan{}, err
	}
	sort.Strings(paths)
	plan := Plan{}
	for _, rel := range paths {
		full, err := safePath(root, rel)
		if err != nil {
			return Plan{}, err
		}
		info, err := os.Lstat(full)
		if err != nil {
			return Plan{}, fmt.Errorf("stat %s: %w", rel, err)
		}
		if !info.Mode().IsRegular() {
			plan.SkippedBinary = append(plan.SkippedBinary, rel)
			continue
		}
		if info.Size() > maxFileBytes {
			plan.SkippedLarge = append(plan.SkippedLarge, rel)
			continue
		}
		before, err := os.ReadFile(full)
		if err != nil {
			return Plan{}, fmt.Errorf("read %s: %w", rel, err)
		}
		if bytes.IndexByte(before, 0) >= 0 || !utf8.Valid(before) {
			plan.SkippedBinary = append(plan.SkippedBinary, rel)
			continue
		}
		after, count := replace(before, opts)
		if count == 0 {
			continue
		}
		plan.Changes = append(plan.Changes, Change{
			Path: rel, Before: before, After: after, Mode: info.Mode().Perm(), Count: count,
		})
		plan.Replacements += count
	}
	plan.Files = len(plan.Changes)
	plan.Hash = planHash(opts, plan.Changes)
	plan.Diff, plan.DiffTruncated, err = previewDiff(ctx, plan.Changes)
	if err != nil {
		return Plan{}, err
	}
	return plan, nil
}

func matchingPaths(ctx context.Context, root string, opts Options) ([]string, error) {
	args := []string{"-C", root, "grep", "-l", "-z", "--fixed-strings"}
	if opts.CaseInsensitive {
		args = append(args, "--ignore-case")
	}
	args = append(args, "-e", opts.Find, "--")
	if opts.Extension != "" {
		args = append(args, "*"+opts.Extension)
	}
	cmd := exec.CommandContext(ctx, "git", args...)
	out, err := cmd.Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
			return nil, nil
		}
		return nil, fmt.Errorf("git grep replacement candidates: %w", err)
	}
	var paths []string
	for _, raw := range bytes.Split(out, []byte{0}) {
		if len(raw) > 0 {
			paths = append(paths, string(raw))
		}
	}
	return paths, nil
}

func safePath(root, rel string) (string, error) {
	if filepath.IsAbs(rel) {
		return "", fmt.Errorf("git returned absolute path %q", rel)
	}
	clean := filepath.Clean(rel)
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("git returned escaping path %q", rel)
	}
	return filepath.Join(root, clean), nil
}

func replace(before []byte, opts Options) ([]byte, int) {
	if !opts.CaseInsensitive {
		count := bytes.Count(before, []byte(opts.Find))
		if count == 0 {
			return before, 0
		}
		return bytes.ReplaceAll(before, []byte(opts.Find), []byte(opts.Replacement)), count
	}
	re := regexp.MustCompile(`(?i)` + regexp.QuoteMeta(opts.Find))
	count := len(re.FindAllIndex(before, -1))
	if count == 0 {
		return before, 0
	}
	return re.ReplaceAllFunc(before, func([]byte) []byte { return []byte(opts.Replacement) }), count
}

func planHash(opts Options, changes []Change) string {
	h := sha256.New()
	fmt.Fprintf(h, "commandem-text-replace-v1\x00%s\x00%s\x00%s\x00%t\x00",
		opts.Find, opts.Replacement, opts.Extension, opts.CaseInsensitive)
	for _, change := range changes {
		sum := sha256.Sum256(change.Before)
		fmt.Fprintf(h, "%s\x00%x\x00", change.Path, sum)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func previewDiff(ctx context.Context, changes []Change) (string, bool, error) {
	var out strings.Builder
	truncated := false
	for _, change := range changes {
		oldFile, err := os.CreateTemp("", "commandem-replace-old-*")
		if err != nil {
			return "", false, fmt.Errorf("create preview file: %w", err)
		}
		newFile, err := os.CreateTemp("", "commandem-replace-new-*")
		if err != nil {
			oldFile.Close()
			os.Remove(oldFile.Name())
			return "", false, fmt.Errorf("create preview file: %w", err)
		}
		oldName, newName := oldFile.Name(), newFile.Name()
		if _, err = oldFile.Write(change.Before); err == nil {
			_, err = newFile.Write(change.After)
		}
		oldFile.Close()
		newFile.Close()
		if err != nil {
			os.Remove(oldName)
			os.Remove(newName)
			return "", false, fmt.Errorf("write preview files: %w", err)
		}
		cmd := exec.CommandContext(ctx, "git", "diff", "--no-index", "--no-ext-diff", "--text", "--unified=3", "--", oldName, newName)
		raw, diffErr := cmd.Output()
		os.Remove(oldName)
		os.Remove(newName)
		var exitErr *exec.ExitError
		if diffErr != nil && (!errors.As(diffErr, &exitErr) || exitErr.ExitCode() != 1) {
			return "", false, fmt.Errorf("build preview for %s: %w", change.Path, diffErr)
		}
		hunks := string(raw)
		if at := strings.Index(hunks, "@@ "); at >= 0 {
			hunks = hunks[at:]
		}
		section := fmt.Sprintf("diff --git a/%s b/%s\n--- a/%s\n+++ b/%s\n%s",
			change.Path, change.Path, change.Path, change.Path, hunks)
		if out.Len()+len(section) > maxDiffBytes {
			remaining := maxDiffBytes - out.Len()
			if remaining > 0 {
				// Keep the JSON response valid when the byte cap lands in the
				// middle of a multi-byte source character.
				for remaining > 0 && !utf8.ValidString(section[:remaining]) {
					remaining--
				}
				out.WriteString(section[:remaining])
			}
			truncated = true
			break
		}
		out.WriteString(section)
	}
	return out.String(), truncated, nil
}

// Apply writes a previously built plan. Each file is replaced atomically; a
// detected race or write failure rolls already-written files back best-effort.
func Apply(root string, plan Plan) error {
	var applied []Change
	rollback := func() {
		for i := len(applied) - 1; i >= 0; i-- {
			full, _ := safePath(root, applied[i].Path)
			_ = store.WriteAtomic(full, applied[i].Before, applied[i].Mode)
		}
	}
	for _, change := range plan.Changes {
		full, err := safePath(root, change.Path)
		if err != nil {
			rollback()
			return err
		}
		current, err := os.ReadFile(full)
		if err != nil || !bytes.Equal(current, change.Before) {
			rollback()
			if err != nil {
				return fmt.Errorf("re-read %s before apply: %w", change.Path, err)
			}
			return fmt.Errorf("%s changed after the replacement plan was built", change.Path)
		}
		if err := store.WriteAtomic(full, change.After, change.Mode); err != nil {
			rollback()
			return fmt.Errorf("replace %s: %w", change.Path, err)
		}
		applied = append(applied, change)
	}
	return nil
}
