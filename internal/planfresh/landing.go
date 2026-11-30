package planfresh

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// Landing is how a branch relates to trunk.
//
// Ahead is the ordinary ancestry count (commits on the branch not on trunk)
// and is never changed by content detection, so existing consumers of it keep
// their meaning. Landed with ByContent false is the ordinary case: every
// commit is an ancestor of trunk. ByContent true means the commits are not
// ancestors but trunk's current content already holds the branch's work.
type Landing struct {
	Landed    bool `json:"landed"`
	ByContent bool `json:"landed_by_content,omitempty"`
	Ahead     int  `json:"ahead"`
	// MatchingCommit is the short id of the newest trunk commit that touched
	// the branch's files since the fork point, set only when ByContent.
	MatchingCommit string `json:"matching_commit,omitempty"`
}

// BranchLanding decides whether branch has landed on trunk. Ancestry is the
// fast path. Otherwise it compares content: every path the branch changed
// since its fork point must hold the identical blob (or be identically
// absent) at trunk's tip. Comparing the tips, not patches, is what makes the
// answer correct for a landed-then-reverted patch (trunk's blob went back to
// the fork point's, so it differs), for a squash merge (one combined commit
// yields the same blobs), and for a conflict-resolved landing (the blobs
// differ, so it is reported not landed). Any doubt reports not landed.
func BranchLanding(ctx context.Context, repoDir, trunk, branch string) (Landing, error) {
	out, err := readGit(ctx, repoDir, "rev-list", "--count", trunk+".."+branch)
	if err != nil {
		return Landing{}, fmt.Errorf("count commits of %s not on %s: %w", branch, trunk, err)
	}
	ahead, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil {
		return Landing{}, fmt.Errorf("parse commit count for %s: %w", branch, err)
	}
	if ahead == 0 {
		return Landing{Landed: true}, nil
	}
	res := Landing{Ahead: ahead}
	matching, ok := contentLanded(ctx, repoDir, trunk, branch)
	if ok {
		res.Landed, res.ByContent, res.MatchingCommit = true, true, matching
	}
	return res, nil
}

// contentLanded is conservative: every failure or ambiguity returns false.
func contentLanded(ctx context.Context, repoDir, trunk, branch string) (string, bool) {
	base, err := mergeBase(ctx, repoDir, trunk, branch)
	if err != nil {
		return "", false
	}
	out, err := readGit(ctx, repoDir, "diff", "--name-only", "-z", "--no-renames", "--no-ext-diff", base, branch)
	if err != nil {
		return "", false
	}
	var paths []string
	for _, p := range strings.Split(out, "\x00") {
		if p != "" {
			paths = append(paths, p)
		}
	}
	if len(paths) == 0 {
		return "", false
	}
	want, err := blobs(ctx, repoDir, branch, paths)
	if err != nil {
		return "", false
	}
	have, err := blobs(ctx, repoDir, trunk, paths)
	if err != nil {
		return "", false
	}
	for _, p := range paths {
		if want[p] != have[p] {
			return "", false
		}
	}
	args := append([]string{"--literal-pathspecs", "log", "-1", "--format=%h", trunk, "^" + base, "--"}, paths...)
	short, err := readGit(ctx, repoDir, args...)
	short = strings.TrimSpace(short)
	if err != nil || short == "" {
		return "", false
	}
	return short, true
}

// blobs maps each path to "mode blob" at rev; an absent path is absent.
func blobs(ctx context.Context, repoDir, rev string, paths []string) (map[string]string, error) {
	args := append([]string{"--literal-pathspecs", "ls-tree", "-r", "-z", "--full-tree", rev, "--"}, paths...)
	out, err := readGit(ctx, repoDir, args...)
	if err != nil {
		return nil, err
	}
	m := make(map[string]string, len(paths))
	for _, rec := range strings.Split(out, "\x00") {
		meta, path, ok := strings.Cut(rec, "\t")
		if ok {
			m[path] = meta
		}
	}
	return m, nil
}
