package runcapture

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
)

// The capture must produce what the owner's own `git add -A && git commit`
// would have produced in that worktree, or refuse. That depends on git
// configuration the confined step does not inherit (its HOME is scratch and its
// gitdir is authored by Commandem): clean filters, ignore rules, case and
// normalisation settings. The trusted side reads them from OWNER-trusted
// sources only (the primary's common-dir config, the owner's global config, the
// primary's info/exclude and info/attributes), never from a file in the run
// tree, and writes the subset below into the scratch gitdir before the confined
// step starts.

type ownerConfig struct {
	drivers    map[string]bool // filter names with a clean or process driver
	attributes []attrSource    // trusted attribute files, scanned for filter names
}

type attrSource struct {
	name string
	data []byte
}

var coreKeys = map[string]bool{
	"core.ignorecase": true, "core.precomposeunicode": true, "core.autocrlf": true, "core.eol": true,
	"core.safecrlf": true, "core.symlinks": true, "core.filemode": true, "core.whitespace": true,
	"core.checkstat": true, "core.trustctime": true,
	// sparse checkout state, so skip-worktree entries and out-of-cone paths are
	// handled as the owner's git handles them
	"core.sparsecheckout": true, "core.sparsecheckoutcone": true, "index.sparse": true,
}

// "required" is never copied: every driver is written required=true below, so a
// driver that cannot run inside the confinement refuses the capture instead of
// git storing the file unfiltered.
var filterVars = map[string]bool{"clean": true, "smudge": true, "process": true}

const maxOwnerFile = 1 << 20

// readRegular reads a regular file by path without following a final symlink,
// capped, as the trusted side's own read of an owner file.
func readRegular(path string) ([]byte, bool) {
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, false
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() > maxOwnerFile {
		return nil, false
	}
	b, err := io.ReadAll(io.LimitReader(f, maxOwnerFile))
	return b, err == nil
}

func writeOwnerConfig(ctx context.Context, tg *trusted, in Input, gitdir string) (*ownerConfig, error) {
	oc := &ownerConfig{drivers: map[string]bool{}}
	cfgPath := filepath.Join(gitdir, "config")
	list, err := tg.run(ctx, nil, "config", "--list", "-z")
	if err != nil {
		return nil, fmt.Errorf("%w: cannot read your git configuration: %v", ErrInvalidCapture, err)
	}
	for _, ent := range strings.Split(list, "\x00") {
		key, val, ok := strings.Cut(ent, "\n")
		if !ok || key == "" {
			continue
		}
		keep := coreKeys[key]
		if strings.HasPrefix(key, "filter.") {
			i := strings.LastIndex(key, ".")
			name := key[len("filter."):i]
			if i > len("filter.") && filterVars[key[i+1:]] && validFilterName(name) {
				keep = true
				if v := key[i+1:]; (v == "clean" || v == "process") && strings.TrimSpace(val) != "" {
					oc.drivers[name] = true
				}
			}
		}
		if !keep {
			continue
		}
		if _, err := tg.run(ctx, nil, "config", "--file", cfgPath, "--add", key, val); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidCapture, err)
		}
	}
	for name := range oc.drivers {
		if _, err := tg.run(ctx, nil, "config", "--file", cfgPath, "filter."+name+".required", "true"); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidCapture, err)
		}
	}
	home := os.Getenv("HOME")
	xdg := os.Getenv("XDG_CONFIG_HOME")
	if xdg == "" {
		xdg = filepath.Join(home, ".config")
	}
	copyOwner := func(cfgKey, defPath, dst, dstKey string) {
		p := defPath
		if out, err := tg.run(ctx, nil, "config", "--type=path", "--get", cfgKey); err == nil && strings.TrimSpace(out) != "" {
			p = strings.TrimSpace(out)
		}
		b, ok := readRegular(p)
		if !ok {
			return
		}
		full := filepath.Join(gitdir, dst)
		if os.WriteFile(full, b, 0o600) != nil {
			return
		}
		_, _ = tg.run(ctx, nil, "config", "--file", cfgPath, dstKey, full)
		if dstKey == "core.attributesFile" {
			oc.attributes = append(oc.attributes, attrSource{"your global git attributes file", b})
		}
	}
	copyOwner("core.excludesfile", filepath.Join(xdg, "git", "ignore"), "global-exclude", "core.excludesFile")
	copyOwner("core.attributesfile", filepath.Join(xdg, "git", "attributes"), "global-attributes", "core.attributesFile")
	if b, ok := readRegular(filepath.Join(in.Primary.CommonDir, "info", "exclude")); ok {
		_ = os.WriteFile(filepath.Join(gitdir, "info", "exclude"), b, 0o600)
	}
	if b, ok := readRegular(filepath.Join(in.Primary.CommonDir, "info", "sparse-checkout")); ok {
		_ = os.WriteFile(filepath.Join(gitdir, "info", "sparse-checkout"), b, 0o600)
	}
	if b, ok := readRegular(filepath.Join(in.Primary.CommonDir, "info", "attributes")); ok {
		_ = os.WriteFile(filepath.Join(gitdir, "info", "attributes"), b, 0o600)
		oc.attributes = append(oc.attributes, attrSource{"the repository's info/attributes", b})
	}
	// git-crypt keeps its keys in the common dir; a clean filter looking for them
	// under GIT_DIR must find them. Read access only: the profile cannot write
	// outside the scratch directory.
	if st, err := os.Lstat(filepath.Join(in.Primary.CommonDir, "git-crypt")); err == nil && st.IsDir() {
		_ = os.Symlink(filepath.Join(in.Primary.CommonDir, "git-crypt"), filepath.Join(gitdir, "git-crypt"))
	}
	return oc, nil
}

var filterNameRE = regexp.MustCompile(`^[A-Za-z0-9_.+-]+$`)

func validFilterName(n string) bool { return filterNameRE.MatchString(n) }

// checkFilters refuses a capture whose attributes name a filter the owner has no
// driver for: git would silently store the file unfiltered (plaintext where the
// base holds ciphertext or an LFS pointer). The attribute files are the
// owner-trusted ones and every .gitattributes in the claimed tree, read from
// the imported objects by the trusted side.
func (oc *ownerConfig) checkFilters(ctx context.Context, tq *trusted, tree string) error {
	check := func(where string, data []byte) error {
		for _, name := range filterNames(data) {
			if !oc.drivers[name] {
				return fmt.Errorf("%w: %s names the filter %q, but neither your repository nor your global git config defines a clean driver for it; capturing would store those files unfiltered (plaintext), so the capture is refused. Install or configure the filter, or remove the attribute", ErrInvalidCapture, where, name)
			}
		}
		return nil
	}
	for _, a := range oc.attributes {
		if err := check(a.name, a.data); err != nil {
			return err
		}
	}
	out, err := tq.run(ctx, nil, "ls-tree", "-r", "-z", tree)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidCapture, err)
	}
	for _, ent := range strings.Split(out, "\x00") {
		meta, path, ok := strings.Cut(ent, "\t")
		if !ok || (path != ".gitattributes" && !strings.HasSuffix(path, "/.gitattributes")) {
			continue
		}
		f := strings.Fields(meta)
		if len(f) != 3 || f[1] != "blob" {
			continue
		}
		sz, err := tq.line(ctx, "cat-file", "-s", f[2])
		if err != nil || len(sz) > 7 { // more than ~9 MB of attributes: not plausible
			return fmt.Errorf("%w: %s is not readable", ErrInvalidCapture, path)
		}
		body, err := tq.run(ctx, nil, "cat-file", "blob", f[2])
		if err != nil {
			return fmt.Errorf("%w: %v", ErrInvalidCapture, err)
		}
		if err := check("the file "+path, []byte(body)); err != nil {
			return err
		}
	}
	return nil
}

// filterNames returns every filter=<name> attribute assigned in an attributes
// file's text.
func filterNames(data []byte) []string {
	var out []string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		for _, tok := range strings.Fields(line)[1:] {
			if strings.HasPrefix(tok, "filter=") {
				out = append(out, strings.TrimPrefix(tok, "filter="))
			}
		}
	}
	return out
}

// snapshotIndex copies the index the add step left into O, which the profile
// cannot write: a regular file, never a symlink, capped.
func snapshotIndex(src, O string) (string, error) {
	fd, err := syscall.Open(src, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", fmt.Errorf("%w: the capture index is unreadable: %v", ErrInvalidCapture, err)
	}
	f := os.NewFile(uintptr(fd), src)
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() > 512<<20 {
		return "", fmt.Errorf("%w: the capture index is not a regular file of a sane size", ErrInvalidCapture)
	}
	dst := filepath.Join(O, "index.snap")
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	defer out.Close()
	if _, err := io.Copy(out, io.LimitReader(f, 512<<20)); err != nil {
		return "", err
	}
	return dst, nil
}

// verifySnapshot proves the claimed tree is the snapshot's content: every path
// equal, except a gitlink in the snapshot, which must be absent from the tree or
// the base's own. A process that outlived the confined step and edited the live
// index (or the objects) afterwards produces a mismatch here and the capture is
// refused; it cannot add a file to the tip.
func verifySnapshot(ctx context.Context, tq *trusted, snap, tree string, baseLinks map[string]string) error {
	t := *tq
	t.index = snap
	sOut, err := t.run(ctx, nil, "ls-files", "-s", "-z")
	if err != nil {
		return fmt.Errorf("%w: cannot read the index snapshot: %v", ErrInvalidCapture, err)
	}
	cOut, err := tq.run(ctx, nil, "ls-tree", "-r", "-z", tree)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidCapture, err)
	}
	type ent struct{ mode, sha string }
	snapM, claimM := map[string]ent{}, map[string]ent{}
	for _, e := range strings.Split(sOut, "\x00") {
		meta, path, ok := strings.Cut(e, "\t")
		if !ok {
			continue
		}
		f := strings.Fields(meta)
		if len(f) != 3 || f[2] != "0" {
			return fmt.Errorf("%w: the index snapshot has an unmerged or malformed entry for %q", ErrInvalidCapture, path)
		}
		snapM[path] = ent{f[0], f[1]}
	}
	for _, e := range strings.Split(cOut, "\x00") {
		meta, path, ok := strings.Cut(e, "\t")
		if !ok {
			continue
		}
		f := strings.Fields(meta)
		if len(f) != 3 {
			return fmt.Errorf("%w: malformed tree entry for %q", ErrInvalidCapture, path)
		}
		claimM[path] = ent{f[0], f[2]}
	}
	for path, s := range snapM {
		c, inTree := claimM[path]
		if s.mode == "160000" {
			if inTree && (c.mode != "160000" || c.sha != baseLinks[path]) {
				return fmt.Errorf("%w: %q is a nested repository the capture must not carry", ErrInvalidCapture, path)
			}
			continue
		}
		if !inTree || c != s {
			return fmt.Errorf("%w: %q in the captured tree differs from what the add step recorded (something changed the capture after it ran)", ErrInvalidCapture, path)
		}
	}
	for path := range claimM {
		if _, ok := snapM[path]; !ok {
			return fmt.Errorf("%w: %q is in the captured tree but was never added (something changed the capture after the add step)", ErrInvalidCapture, path)
		}
	}
	return nil
}

// copyIndex copies the run worktree's index into the scratch directory without
// parsing it: a regular file (never a symlink), capped, with the source's
// modification time so racy-clean detection behaves as it would in place.
func copyIndex(src, dst string) error {
	fd, err := syscall.Open(src, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(fd), src)
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() > 512<<20 {
		return fmt.Errorf("the worktree index is not a regular file of a sane size")
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, io.LimitReader(f, 512<<20)); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Chtimes(dst, st.ModTime(), st.ModTime())
}

// indexPathFor is the run worktree's index file: the recorded one, or (for a
// caller with no record) derived from the tree's .git pointer, and only when
// that points inside the primary's worktrees directory.
func indexPathFor(in Input) string {
	if in.IndexPath != "" {
		return in.IndexPath
	}
	b, ok := readBig(filepath.Join(in.TreeDir, ".git"), 4096)
	if !ok {
		return ""
	}
	gd := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(b)), "gitdir:"))
	if gd == "" {
		return ""
	}
	if rp, err := filepath.EvalSymlinks(gd); err == nil {
		gd = rp
	}
	common := in.Primary.CommonDir
	if rp, err := filepath.EvalSymlinks(common); err == nil {
		common = rp
	}
	if !strings.HasPrefix(filepath.Clean(gd), filepath.Join(common, "worktrees")+string(os.PathSeparator)) {
		return ""
	}
	return filepath.Join(gd, "index")
}
