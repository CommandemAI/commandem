package runcapture

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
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
	// sparse keys are handled separately (sparseKeys): from the repository's
	// shared config, then from the RUN worktree's own config.worktree
	"core.sparsecheckout": true, "core.sparsecheckoutcone": true, "index.sparse": true,
}

// sparseKeys select paths only; they cannot name a program.
var sparseKeys = map[string]bool{"core.sparsecheckout": true, "core.sparsecheckoutcone": true, "index.sparse": true}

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

func writeOwnerConfig(ctx context.Context, tg *trusted, in Input, gitdir, runGitDir string) (*ownerConfig, error) {
	if err := captureCheckSystemAttributes(ctx, tg); err != nil {
		return nil, err
	}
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
		keep := coreKeys[key] && !sparseKeys[key]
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
	// Sparse state: the repository's SHARED config first (never the primary
	// worktree's own config.worktree), then the RUN worktree's own
	// config.worktree and info/sparse-checkout read as data. An agent that widens
	// or disables sparse checkout in its own worktree is captured accordingly.
	if sl, err := tg.run(ctx, nil, "config", "--local", "--list", "-z"); err == nil {
		for _, ent := range strings.Split(sl, "\x00") {
			if k, v, ok := strings.Cut(ent, "\n"); ok && sparseKeys[k] && validBool(v) {
				_, _ = tg.run(ctx, nil, "config", "--file", cfgPath, k, v)
			}
		}
	}
	if runGitDir != "" {
		// git reads <gitdir>/config.worktree ONLY when the shared config sets
		// extensions.worktreeConfig; gate on it exactly as git does.
		if out, err := tg.run(ctx, nil, "config", "--local", "--type=bool", "--get", "extensions.worktreeconfig"); err == nil && strings.TrimSpace(out) == "true" {
			if b, ok := readRegular(filepath.Join(runGitDir, "config.worktree")); ok {
				kv, other, perr := parseWorktreeConfig(string(b))
				if perr != nil {
					return nil, fmt.Errorf("%w: the run's worktree git settings could not be read (%v), so the capture is refused and the worktree kept", ErrInvalidCapture, perr)
				}
				if len(other) > 0 {
					sort.Strings(other)
					return nil, fmt.Errorf("%w: the run changed worktree git settings Commandem does not carry: %s; the capture is refused and the worktree kept (undo them with `git config --worktree --unset <key>`)", ErrInvalidCapture, strings.Join(other, ", "))
				}
				for k, v := range kv {
					if _, err := tg.run(ctx, nil, "config", "--file", cfgPath, k, v); err != nil {
						return nil, fmt.Errorf("%w: %v", ErrInvalidCapture, err)
					}
				}
			}
		}
		if b, ok := readRegular(filepath.Join(runGitDir, "info", "sparse-checkout")); ok {
			_ = os.WriteFile(filepath.Join(gitdir, "info", "sparse-checkout"), b, 0o600)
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

// verifySnapshot proves the claimed tree is the protected copy's content:
// every path equal, except a gitlink in the snapshot, which must be absent from
// the tree or the base's own. A later change that differs from this copy is
// refused. This is consistency with a post-add copy, not proof of add-exit
// provenance or exclusion of an independently granted same-scratch writer.
func verifySnapshot(ctx context.Context, tq *trusted, sOut, tree string, baseLinks map[string]string) error {
	cOut, err := tq.run(ctx, nil, "ls-tree", "-r", "-t", "-z", tree)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidCapture, err)
	}
	type ent struct{ mode, sha string }
	snapM, claimM := map[string]ent{}, map[string]ent{}
	sparseDirs := map[string]string{} // sparse directory entry of a sparse index -> tree id
	claimTrees := map[string]string{}
	for _, e := range strings.Split(sOut, "\x00") {
		meta, path, ok := strings.Cut(e, "\t")
		if !ok {
			continue
		}
		f := strings.Fields(meta)
		if len(f) != 3 || f[2] != "0" {
			return fmt.Errorf("%w: the index snapshot has an unmerged or malformed entry for %q", ErrInvalidCapture, path)
		}
		if f[0] == "040000" {
			sparseDirs[strings.TrimSuffix(path, "/")] = f[1]
			continue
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
		if f[1] == "tree" {
			claimTrees[path] = f[2]
			continue
		}
		claimM[path] = ent{f[0], f[2]}
	}
	for d, sha := range sparseDirs {
		if claimTrees[d] != sha {
			return fmt.Errorf("%w: the sparse directory %q in the captured tree differs from what the add step recorded (something changed the capture after it ran)", ErrInvalidCapture, d)
		}
	}
	under := func(path string) bool {
		for d := range sparseDirs {
			if strings.HasPrefix(path, d+"/") {
				return true
			}
		}
		return false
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
		if _, ok := snapM[path]; !ok && !under(path) {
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

func validBool(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "true", "false", "yes", "no", "on", "off", "1", "0":
		return true
	}
	return false
}

// worktreeKey validates the value of one setting Commandem carries from a run
// worktree's config.worktree as DATA (booleans and small enums; nothing that can
// name a program or a path). pass=false accepts the key without carrying it.
type worktreeKey struct {
	ok   func(v string) bool
	pass bool
}

var enumRE = func(vals ...string) func(string) bool {
	return func(v string) bool {
		for _, x := range vals {
			if v == x {
				return true
			}
		}
		return false
	}
}

var whitespaceRE = regexp.MustCompile(`^[A-Za-z0-9,=\-]*$`)

var worktreeKeys = map[string]worktreeKey{
	"core.ignorecase": {validBool, true}, "core.precomposeunicode": {validBool, true}, "core.symlinks": {validBool, true},
	"core.filemode": {validBool, true}, "core.trustctime": {validBool, true},
	"core.sparsecheckout": {validBool, true}, "core.sparsecheckoutcone": {validBool, true}, "index.sparse": {validBool, true},
	"core.autocrlf":   {enumRE("true", "false", "input"), true},
	"core.safecrlf":   {func(v string) bool { return validBool(v) || v == "warn" }, true},
	"core.eol":        {enumRE("lf", "crlf", "native"), true},
	"core.checkstat":  {enumRE("default", "minimal"), true},
	"core.whitespace": {whitespaceRE.MatchString, true},
	"core.bare":       {validBool, false}, // git writes core.bare=false here; harmless, not carried
}

// ignoredWorktreeKeys / ignoredWorktreePrefixes are settings in a run worktree's
// config.worktree that cannot change what `git add -A` produces: bookkeeping git
// writes, identity, and settings for operations the capture never performs
// (fetching, gc, hooks of other commands). They are accepted and CARRY NOTHING:
// in particular core.fsmonitor is never enabled in the scratch gitdir.
// Anything that can name a program the capture would run, or change the tree,
// and is not in worktreeKeys (core.hooksPath, filter.*, diff.*, merge.*,
// core.attributesFile, core.excludesFile, core.worktree, core.sshCommand,
// include/includeIf, alias.*, credential.*, ...) still refuses.
var ignoredWorktreeKeys = map[string]bool{
	"core.untrackedcache": true, "core.fsmonitor": true, "core.repositoryformatversion": true,
	"core.logallrefupdates": true, "core.editor": true, "core.pager": true, "core.preloadindex": true,
	"core.fscache": true, "core.commitgraph": true, "core.multipackindex": true, "core.compression": true,
	"core.loosecompression": true, "core.abbrev": true, "core.quotepath": true, "core.hidedotfiles": true,
	"core.splitindex": true, "core.warnambiguousrefs": true,
}

var ignoredWorktreePrefixes = []string{
	"user.", "gc.", "maintenance.", "branch.", "remote.", "advice.", "color.", "pull.", "push.", "fetch.",
	"rerere.", "help.", "log.", "format.", "tag.", "init.", "feature.", "pack.", "repack.", "splitindex.", "protocol.version",
}

func ignoredWorktreeKey(key string) bool {
	if ignoredWorktreeKeys[key] {
		return true
	}
	for _, p := range ignoredWorktreePrefixes {
		if strings.HasPrefix(key, p) {
			return true
		}
	}
	return false
}

// parseWorktreeConfig reads the run worktree's config.worktree with a strict
// minimal parser. kv holds the allowed, validated settings; other lists every
// key it does not carry (or whose value is not acceptable); an error means a
// line this parser does not recognise (the caller refuses).
func parseWorktreeConfig(text string) (kv map[string]string, other []string, err error) {
	kv = map[string]string{}
	section := ""
	handle := func(key, val string, hasVal bool) {
		if !hasVal {
			val = "true"
		}
		val = strings.ToLower(strings.TrimSpace(val))
		if ignoredWorktreeKey(key) {
			return // cannot change the tree `git add -A` produces; carries nothing
		}
		wk, known := worktreeKeys[key]
		if !known || !wk.ok(val) {
			other = append(other, key)
			return
		}
		if wk.pass {
			kv[key] = val
		}
	}
	parseKV := func(line string) error {
		if line == "" {
			return nil
		}
		k, v, hasVal := strings.Cut(line, "=")
		k = strings.TrimSpace(k)
		if k == "" || strings.ContainsAny(k, " \t\"") {
			return fmt.Errorf("unrecognised line %q", shortMsg(line, 60))
		}
		v = strings.TrimSpace(v)
		if strings.HasSuffix(v, "\\") {
			return fmt.Errorf("a continued line is not supported")
		}
		if strings.HasPrefix(v, `"`) {
			end := strings.Index(v[1:], `"`)
			if end < 0 || strings.Contains(v[1:1+end], `\`) {
				return fmt.Errorf("unrecognised quoted value")
			}
			v = v[1 : 1+end]
		} else if i := strings.IndexAny(v, "#;"); i >= 0 {
			v = strings.TrimSpace(v[:i])
		}
		handle(section+"."+strings.ToLower(k), v, hasVal)
		return nil
	}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' || line[0] == ';' {
			continue
		}
		if line[0] == '[' {
			end := strings.Index(line, "]")
			if end < 0 {
				return nil, nil, fmt.Errorf("unrecognised section line %q", shortMsg(line, 60))
			}
			head := strings.TrimSpace(line[1:end])
			name, sub, hasSub := strings.Cut(head, " ")
			section = strings.ToLower(name)
			if hasSub {
				section += "." + strings.Trim(strings.TrimSpace(sub), `"`)
			}
			if rest := strings.TrimSpace(line[end+1:]); rest != "" && rest[0] != '#' && rest[0] != ';' {
				if err := parseKV(rest); err != nil {
					return nil, nil, err
				}
			}
			continue
		}
		if err := parseKV(line); err != nil {
			return nil, nil, err
		}
	}
	return kv, other, nil
}

var sharedIndexRE = regexp.MustCompile(`^sharedindex\.[0-9a-f]{40,64}$`)

// copySharedIndexes copies the split-index shared parts (sharedindex.<hex>) next
// to the run worktree's index into the scratch gitdir: validated names, regular
// files, at most 50 and 1 GB in total, checked against the deadline between files.
func copySharedIndexes(ctx context.Context, srcDir, gitdir string) error {
	ents, err := os.ReadDir(srcDir)
	if err != nil {
		return nil // no gitdir listing: the index copy will have failed first
	}
	n, total := 0, int64(0)
	for _, e := range ents {
		if !sharedIndexRE.MatchString(e.Name()) {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if n++; n > 50 {
			return fmt.Errorf("the worktree has more than 50 shared index files; run `git update-index --no-split-index` in it, then capture again")
		}
		src := filepath.Join(srcDir, e.Name())
		if st, err := os.Lstat(src); err == nil {
			if total += st.Size(); total > 1<<30 {
				return fmt.Errorf("the shared index files are over 1 GB in total; run `git update-index --no-split-index` in the worktree, then capture again")
			}
		}
		if err := copyIndex(src, filepath.Join(gitdir, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

// snapshotAll sequentially copies the post-add index and split-index parts
// into O, which the profile cannot write. These copies provide a consistency
// reference, not an atomic add-exit receipt against an independently granted
// scratch writer. Production capture denies Git descendants that could become
// such writers; a protected producer is needed before filters return.
func snapshotAll(ctx context.Context, S, O string) (snap, sg string, err error) {
	sg = filepath.Join(O, "snapgit")
	if err := os.MkdirAll(filepath.Join(sg, "objects", "info"), 0o700); err != nil {
		return "", "", err
	}
	if err := os.MkdirAll(filepath.Join(sg, "refs"), 0o700); err != nil {
		return "", "", err
	}
	snap, err = snapshotIndex(filepath.Join(S, "index"), O)
	if err != nil {
		return "", "", err
	}
	ents, e := os.ReadDir(filepath.Join(S, "git"))
	if e != nil {
		return snap, sg, nil
	}
	n, total := 0, int64(0)
	for _, en := range ents {
		if !sharedIndexRE.MatchString(en.Name()) {
			continue
		}
		if err := ctx.Err(); err != nil {
			return "", "", err
		}
		src := filepath.Join(S, "git", en.Name())
		if n++; n > 50 {
			return "", "", fmt.Errorf("%w: the capture scratch holds more than 50 shared index files", ErrInvalidCapture)
		}
		if st, err := os.Lstat(src); err == nil {
			if total += st.Size(); total > 1<<30 {
				return "", "", fmt.Errorf("%w: the shared index files in the capture scratch are over 1 GB", ErrInvalidCapture)
			}
		}
		if err := copyIndex(src, filepath.Join(sg, en.Name())); err != nil {
			return "", "", err
		}
	}
	return snap, sg, nil
}

func shortMsg(m string, n int) string {
	m = strings.Join(strings.Fields(m), " ")
	if len(m) > n {
		m = m[:n]
	}
	return m
}

// listSnapshot produces, INSIDE the confinement, the entry list and the
// per-path flags of the snapshot index, so the trusted side never parses
// agent-written index bytes. The snapshot and its shared index files live in O,
// which the profile cannot write; the config is the trusted-authored one.
func listSnapshot(ctx context.Context, cg func(io.Reader, io.Writer, ...string) (string, error), stderr func() string, curEnv *[]string, env []string, S, sg, snap string, cfg []byte, in Input) (list string, flagged map[string]bool, err error) {
	_ = os.WriteFile(filepath.Join(sg, "HEAD"), []byte("ref: refs/heads/capture\n"), 0o600)
	_ = os.WriteFile(filepath.Join(sg, "config"), cfg, 0o600)
	snapEnv := append([]string{}, env...)
	for i, e := range snapEnv {
		switch {
		case strings.HasPrefix(e, "GIT_DIR="):
			snapEnv[i] = "GIT_DIR=" + sg
		case strings.HasPrefix(e, "GIT_INDEX_FILE="):
			snapEnv[i] = "GIT_INDEX_FILE=" + snap
		}
	}
	// The listing git must not read the agent-writable $HOME/.gitconfig.
	snapEnv = append(snapEnv, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	// A sparse index is expanded (its sparse directories read as trees, cache-tree
	// repaired), which may write tree objects: they go to a scratch object dir the
	// profile can write, while the primary's objects and the ones the add step just
	// wrote are READ-ONLY alternates. Without them git prints "invalid object" or
	// "Could not read" and exits 0 with entries missing. These alternates are
	// read-only to this confined phase, not immutable against an independently
	// granted scratch writer. Verification checks consistency with the protected
	// index copy and does not establish atomic add-exit provenance.
	_ = os.MkdirAll(filepath.Join(S, "snapobjs"), 0o700)
	snapEnv = append(snapEnv, "GIT_OBJECT_DIRECTORY="+filepath.Join(S, "snapobjs"),
		"GIT_ALTERNATE_OBJECT_DIRECTORIES="+filepath.Join(in.Primary.CommonDir, "objects")+":"+filepath.Join(S, "git", "objects"))
	bad := func(msg string) bool {
		l := strings.ToLower(msg)
		return strings.Contains(l, "error:") || strings.Contains(l, "fatal:") || strings.Contains(l, "could not read")
	}
	old := *curEnv
	*curEnv = snapEnv
	defer func() { *curEnv = old }()
	list, err = cg(nil, nil, "ls-files", "-s", "-z")
	if err != nil {
		return "", nil, fmt.Errorf("the index snapshot cannot be listed: %w", err)
	}
	if bad(stderr()) { // exit 0 with entries missing is not a listing
		return "", nil, fmt.Errorf("the index snapshot could not be listed completely: %s", shortMsg(stderr(), 200))
	}
	vout, err := cg(nil, nil, "ls-files", "-v", "-z")
	if err != nil {
		return "", nil, fmt.Errorf("the index snapshot cannot be listed: %w", err)
	}
	if bad(stderr()) {
		return "", nil, fmt.Errorf("the index snapshot could not be listed completely: %s", shortMsg(stderr(), 200))
	}
	flagged = map[string]bool{}
	for _, e := range strings.Split(vout, "\x00") {
		if len(e) > 2 && e[1] == ' ' {
			switch e[0] {
			case 'S', 'h', 's':
				flagged[e[2:]] = true
			}
		}
	}
	return list, flagged, nil
}

// caveatsFor lists the paths the run marked assume-unchanged or skip-worktree
// that the owner's own index did not have flagged. Review notes only.
func caveatsFor(ctx context.Context, tg *trusted, flagged map[string]bool) []string {
	if len(flagged) == 0 {
		return nil
	}
	owner := map[string]bool{}
	if out, err := tg.run(ctx, nil, "ls-files", "-v", "-z"); err == nil {
		for _, e := range strings.Split(out, "\x00") {
			if len(e) > 2 && e[1] == ' ' {
				switch e[0] {
				case 'S', 'h', 's':
					owner[e[2:]] = true
				}
			}
		}
	}
	var out []string
	for p := range flagged {
		if !owner[p] {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	if len(out) > 50 {
		n := len(out)
		out = append(out[:50], fmt.Sprintf("... and %d more", n-50))
	}
	return out
}

// plainGitReason maps the raw text of a failed confined step to a reason a
// person can read. The cause is named when it can be told, never guessed: a
// process the run left running is blamed only when git says a lock is held.
func plainGitReason(msg string) string {
	l := strings.ToLower(msg)
	switch {
	case strings.Contains(l, "index.lock") || strings.Contains(l, "unable to create") && strings.Contains(l, ".lock"):
		return "a process the run left running is holding the capture's files, so the capture could not finish (" + shortMsg(msg, 160) + ")"
	case strings.Contains(l, "invalid path") || strings.Contains(l, "outside repository") || strings.Contains(l, "is outside") || strings.Contains(l, "empty filename"):
		return "the run's index names a path outside the repository (" + shortMsg(msg, 160) + "); the capture is refused and the worktree kept"
	case strings.Contains(l, "missing blob") || strings.Contains(l, "bad object") || strings.Contains(l, "invalid object") ||
		strings.Contains(l, "not a valid object") || strings.Contains(l, "could not read") || strings.Contains(l, "unable to read") ||
		strings.Contains(l, "missing object") || strings.Contains(l, "unable to find"):
		return "the run's index refers to an object that does not exist in your repository (" + shortMsg(msg, 160) + "); the capture is refused and the worktree kept"
	}
	return "git could not finish reading the run's index (" + shortMsg(msg, 200) + "); the capture is refused and the worktree kept"
}

// plainImportReason maps index-pack --strict / validator text to a reason that
// names what is unsafe about the captured tree.
func plainImportReason(msg string) string {
	l := strings.ToLower(msg)
	switch {
	case strings.Contains(l, "hasdotgit") || strings.Contains(l, "hasdot") || strings.Contains(l, "hasdotdot") || strings.Contains(l, "contains '.git'") || strings.Contains(l, "has dot"):
		return "the captured tree has an entry named .git, . or .. (a path git itself would never store); the capture is refused and the worktree kept"
	case strings.Contains(l, "duplicateentries") || strings.Contains(l, "duplicate"):
		return "the captured tree names the same path twice; the capture is refused and the worktree kept"
	case strings.Contains(l, "treenotsorted"):
		return "the captured tree is not sorted the way git writes trees; the capture is refused and the worktree kept"
	case strings.Contains(l, "fullpathname") || strings.Contains(l, "full pathname"):
		return "the captured tree has an entry with a full path as its name; the capture is refused and the worktree kept"
	case strings.Contains(l, "fsck error") || strings.Contains(l, "fsck"):
		return "git's strict object check refused the captured data (" + shortMsg(msg, 200) + "); the capture is refused and the worktree kept"
	}
	return "the captured data failed validation (" + shortMsg(msg, 200) + "); the capture is refused and the worktree kept"
}

// These are Git run-command diagnostics with an explicit failed process
// primitive and permission errno. A bare EPERM can instead be a denied read or
// write and must never be called a child-process refusal. Keep LC_ALL=C.
var captureProcessDeniedRE = regexp.MustCompile(`(?m)^(?:error|fatal): cannot (?:fork\(\) for|spawn|exec) ([^\r\n]+): (?:Operation not permitted|Permission denied)\r?$`)
var captureCleanFilterFailedRE = regexp.MustCompile(`(?m)^(?:error|fatal): [^\r\n]*clean filter '([A-Za-z0-9_.+-]+)' failed\r?$`)
var captureHelperNameRE = regexp.MustCompile(`^[A-Za-z0-9_./+-]+$`)

// The read wall can stop Git's helper lookup before fork is attempted.
// This paired diagnostic proves a required submodule status helper, not a
// permission errno or a successful child. Do not classify arbitrary ENOENT.
var captureStatusLookupFailedRE = regexp.MustCompile(`(?m)^error: cannot run status: No such file or directory\r?$`)
var captureSubmoduleStatusFailedRE = regexp.MustCompile(`(?m)^fatal: Could not run 'git status --porcelain=2' in submodule .+\r?$`)

// captureProcessRefusal runs at the common confined-command seam, before
// refresh/add can replace the reason or continue with a partial index. A filter
// name is used only when Git reports it. All carried drivers stay required;
// neither failure path disables conversion or retries under the old profile.
func captureProcessRefusal(phase, stderr string, failed bool) error {
	denied := captureProcessDeniedRE.FindStringSubmatch(stderr)
	filter := captureCleanFilterFailedRE.FindStringSubmatch(stderr)
	statusLookup := (phase == "add" || phase == "diff-files") &&
		captureStatusLookupFailedRE.MatchString(stderr) && captureSubmoduleStatusFailedRE.MatchString(stderr)
	if denied == nil && !statusLookup {
		if failed && filter != nil {
			// This proves the required filter failed, not that a particular
			// process primitive was denied. Preserve that distinction.
			return fmt.Errorf("%w: git %s could not apply required clean filter %q under confinement; capture does not allow child processes and will not store unfiltered bytes or retry unconfined. Capture refused and worktree kept. Inspect or commit the worktree changes with your own Git, or bring reviewed changes in by hand", ErrInvalidCapture, phase, filter[1])
		}
		return nil
	}
	requirement := "another process or executable"
	if filter != nil {
		requirement = fmt.Sprintf("the clean filter %q to start another process", filter[1])
	} else if statusLookup {
		requirement = `the helper "status"`
	} else if captureHelperNameRE.MatchString(strings.Trim(denied[1], "'")) {
		// Do not echo configured shell commands or their arguments: they
		// may contain secrets. A single program name/path is sufficient.
		requirement = fmt.Sprintf("the helper %q", filepath.Base(strings.Trim(denied[1], "'")))
	}
	context := ""
	if phase == "diff-files" {
		context = " while inspecting submodules"
	}
	return fmt.Errorf("%w: %w: git %s%s requires %s; capture does not allow child processes or alternate executables. Capture refused and worktree kept. Inspect or commit the worktree changes with your own Git, or bring reviewed changes in by hand", ErrInvalidCapture, ErrCaptureNeedsChildProcess, phase, context, requirement)
}
