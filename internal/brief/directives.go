package brief

// Directives source + the atomic CLAUDE.md writer. Unlike brief.go (pure
// content-in/content-out marker surgery), these touch the filesystem:
// the directives.md source under the support dir and the project-tracked
// CLAUDE.md. They live here, not in cmd/commandem, so both the `brief`
// verb and the `health` CLAUDE.md-currency check share one implementation
// instead of duplicating the scaffold + atomic-write logic.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// DirectivesPath is the single user-owned source of standing directives
// propagated into every registered project's CLAUDE.md. Lives beside
// commandem's other state (internal/support).
func DirectivesPath() string { return support.Path("directives.md") }

// DirectivesSeed seeds DirectivesPath() on first use with the
// iCloud-hygiene directive (the original motivating ask) so `brief` is
// immediately useful and the format is self-evident.
const DirectivesSeed = `<!-- This leading comment is guidance for editing THIS file and is
NOT propagated: ` + "`commandem brief`" + ` strips a single leading HTML
comment. Everything BELOW it is rendered VERBATIM into the "Standing
directives" block of every registered project's CLAUDE.md. Edit, then
re-run ` + "`commandem brief`" + ` (dry-run) / ` + "`commandem brief --apply`" + `. Keep
directives precise and safe - agents in every project read them. -->

## iCloud hygiene

Applies only to projects under ` + "`~/Library/Mobile Documents/.../CloudDocs/`" + `.
Source dual-backs-up to iCloud + GitHub - keep it. Keep regenerable /
churny build dirs OUT of iCloud so it doesn't thrash: move each such
dir to a sibling ` + "`<dir>.nosync`" + ` and symlink the original name to it
(iCloud ignores ` + "`.nosync`" + `). ONLY regenerable dirs, never source.
Candidates: ` + "`node_modules .venv venv __pycache__ .next dist build target .gradle .pytest_cache .mypy_cache .turbo coverage .ruff_cache DerivedData`" + `.
Idempotent: skip if already a ` + "`.nosync`" + ` symlink. Verify the dir is
git-ignored / a known build dir before moving; never move a dir
containing tracked source. Outside iCloud: do nothing.
`

// LoadOrScaffoldDirectives returns the directives text, scaffolding the
// seed file on first use. The bool reports whether a scaffold happened.
func LoadOrScaffoldDirectives() (string, bool, error) {
	p := DirectivesPath()
	if p == "" {
		if _, herr := os.UserHomeDir(); herr != nil {
			return "", false, fmt.Errorf("could not resolve the commandem support dir: %w", herr)
		}
		return "", false, errors.New("could not resolve the commandem support dir")
	}
	if b, err := os.ReadFile(p); err == nil {
		return string(b), false, nil
	} else if !os.IsNotExist(err) {
		return "", false, fmt.Errorf("read %s: %w", p, err)
	}
	// Atomic write (tmp+rename, creates the parent dir): a torn scaffold
	// would seed partial directives that `brief --apply` then propagates
	// into every project's CLAUDE.md.
	if err := store.WriteAtomic(p, []byte(DirectivesSeed), 0o644); err != nil {
		return "", false, fmt.Errorf("scaffold %s: %w", p, err)
	}
	return DirectivesSeed, true, nil
}

// AtomicWrite writes via a sibling temp file + rename so a crash mid-
// write never leaves a half-written file (CLAUDE.md, the queue file).
// Distinct from store.WriteAtomic: this targets project-tracked dirs
// with a `.commandem-tmp` sibling and no parent mkdir, not the support dir.
func AtomicWrite(path string, data []byte) error {
	tmp := path + ".polaris-tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		_ = os.Remove(tmp)
		return err
	}
	// fsync the data BEFORE the rename, else a crash can leave the renamed
	// file pointing at unflushed blocks (the "atomic" claim was vs concurrent
	// readers only, not vs a crash). Check Close too -- it can report a
	// deferred write error.
	if err := f.Sync(); err != nil {
		f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp) // cleanup; rename failed so tmp is orphaned
		return err
	}
	// fsync the parent dir so the rename entry itself is durable across a crash.
	if d, derr := os.Open(filepath.Dir(path)); derr == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}
