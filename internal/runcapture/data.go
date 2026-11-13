package runcapture

import (
	"context"
	"strings"
)

// Diff, Stat and RefValue read a captured run by object id in the owner's
// repository: data, with external diff and textconv off. No tree is opened.

// Diff is the unified diff base..tip.
func Diff(ctx context.Context, a Anchor, base, tip string) (string, error) {
	t, err := newTrusted(a)
	if err != nil {
		return "", err
	}
	if err := a.Verify(); err != nil {
		return "", err
	}
	return t.run(ctx, nil, "diff", "--no-ext-diff", "--no-textconv", base, tip)
}

// Stat is the short diffstat base..tip, trimmed.
func Stat(ctx context.Context, a Anchor, base, tip string) (string, error) {
	t, err := newTrusted(a)
	if err != nil {
		return "", err
	}
	if err := a.Verify(); err != nil {
		return "", err
	}
	out, err := t.run(ctx, nil, "diff", "--no-ext-diff", "--no-textconv", "--shortstat", base, tip)
	return strings.TrimSpace(out), err
}

// RefValue is the commit a plain branch points at ("" when missing or symbolic).
func RefValue(ctx context.Context, a Anchor, branch string) (string, error) {
	t, err := newTrusted(a)
	if err != nil {
		return "", err
	}
	if err := a.Verify(); err != nil {
		return "", err
	}
	if out, e := t.run(ctx, nil, "symbolic-ref", "-q", "refs/heads/"+branch); e == nil && strings.TrimSpace(out) != "" {
		return "", ErrRefMoved
	}
	return t.line(ctx, "rev-parse", "--verify", "-q", "refs/heads/"+branch+"^{commit}")
}
