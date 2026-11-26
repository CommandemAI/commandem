package planfresh

import (
	"context"
	"fmt"
	"strings"
)

type commitPatch struct {
	id     string
	commit string
}

func matchingPatch(ctx context.Context, repoDir, main, common, candidate string) (string, error) {
	// --no-walk is mandatory here. Without it, filtering a merge candidate
	// with --no-merges would yield patches from its ancestors instead.
	slice, err := patchIDs(ctx, repoDir, main, "--no-walk", candidate)
	if err != nil || len(slice) == 0 {
		return "", err
	}
	if len(slice) != 1 || slice[0].commit != candidate {
		return "", fmt.Errorf("unexpected patch ID result for slice commit %s", candidate)
	}

	mainPatches, err := patchIDs(ctx, repoDir, main, common+".."+main)
	if err != nil {
		return "", err
	}
	// A patch can occur multiple times after a revert. Choose the smallest
	// matching SHA so traversal order never changes the reported evidence.
	var match string
	for _, patch := range mainPatches {
		if patch.id == slice[0].id && (match == "" || patch.commit < match) {
			match = patch.commit
		}
	}
	return match, nil
}

func patchIDs(ctx context.Context, repoDir, main string, revisions ...string) ([]commitPatch, error) {
	args := []string{
		"log", "--format=%H", "--patch", "--no-merges", "--full-index", "--binary",
		"--no-decorate", "--no-notes", "--no-show-signature", "--no-color", "--no-relative",
		"--no-ext-diff", "--no-textconv", "--no-renames", "--src-prefix=a/", "--dst-prefix=b/",
		"--diff-algorithm=myers", "--no-indent-heuristic", "--ignore-submodules=none", "--submodule=short",
	}
	diff := gitCommand(ctx, repoDir, append(args, revisions...)...)
	diff.Env = append(diff.Env, "GIT_ATTR_SOURCE="+main)
	pipe, err := diff.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("prepare patch stream for %s: %w", revisions, err)
	}
	defer pipe.Close()
	if err := diff.Start(); err != nil {
		return nil, fmt.Errorf("start patch stream for %s: %w", revisions, err)
	}

	ids := gitCommand(ctx, repoDir, "patch-id", "--stable")
	ids.Stdin = pipe
	out, patchErr := ids.Output()
	// If patch-id stopped reading early, close the pipe before waiting on log.
	pipe.Close()
	logErr := diff.Wait()
	if patchErr != nil {
		return nil, fmt.Errorf("compute stable patch IDs for %s: %w", revisions, patchErr)
	}
	if logErr != nil {
		return nil, fmt.Errorf("read patches for %s: %w", revisions, logErr)
	}

	text := strings.TrimSpace(string(out))
	if text == "" {
		return nil, nil
	}
	var patches []commitPatch
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			return nil, fmt.Errorf("invalid patch ID output for %s", revisions)
		}
		patches = append(patches, commitPatch{id: fields[0], commit: fields[1]})
	}
	return patches, nil
}
