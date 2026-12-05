package main

// `commandem backup` exports all state to a portable tar.gz archive.
// Restore extracts the archive back to the support directory after a
// confirmation prompt on stderr. Uses Go stdlib archive/tar +
// compress/gzip (no external deps).

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/support"
)

// backupExcludes lists filenames/patterns excluded from backups.
// These are regenerated at runtime and would bloat the archive.
var backupExcludes = map[string]bool{
	"snapshot-cache.json":  true,
	"matrix_index_v2.json": true,
}

// backupLargeExclude names a large NON-STATE tree or file the default backup
// skips. Sizes are the real support dir measured 2026-11-12 (318 GB total; a
// walk of it did not finish in two minutes). The class is printed instead of
// measured live so that saying what was skipped never costs a walk of it.
type backupLargeExclude struct {
	Name   string // exact top-level entry name, or a prefix when Prefix is true
	Prefix bool
	Class  string
	Why    string
}

// backupLargeExcludes is the documented exclude list. Everything here is
// regenerable, a scratch copy, or evidence the owner keeps elsewhere; none of
// it is registry, preference or run state. `backup --include-large` walks it.
var backupLargeExcludes = []backupLargeExclude{
	{Name: "orchestration", Class: "very large (167 GB seen)", Why: "per-run worktree copies"},
	{Name: "research-archive", Class: "very large (140 GB seen)", Why: "experiment study workspaces and results"},
	{Name: "codex-accounts", Class: "large (10 GB seen)", Why: "per-account Codex homes (sessions, caches); sign in again to restore"},
	{Name: "test-harness", Class: "medium (0.2 GB seen)", Why: "harness scratch"},
	{Name: "cache", Class: "medium (0.1 GB seen)", Why: "regenerable caches"},
	{Name: "quick_cache", Class: "small", Why: "regenerable quick-action cache"},
	{Name: "hang_samples", Class: "small to medium", Why: "auto-captured process samples"},
	{Name: "diagnostics", Class: "small to medium", Why: "captured window images and diagnostics"},
	{Name: "backups", Class: "variable", Why: "earlier backup copies; would nest archives"},
	{Name: "cf-test-registry", Class: "small", Why: "test registry scratch"},
	{Name: "workbench-roadmap-", Prefix: true, Class: "small each", Why: "copies of workbench manifests"},
	{Name: "before_switch.txt", Class: "medium (45 MB seen)", Why: "loose diagnostic capture"},
	{Name: "after_switch.txt", Class: "medium (41 MB seen)", Why: "loose diagnostic capture"},
	{Name: "before_typing.txt", Class: "small", Why: "loose diagnostic capture"},
	{Name: "after_typing.txt", Class: "small", Why: "loose diagnostic capture"},
	{Name: "pre-scrub-backup.bundle", Class: "medium (47 MB seen)", Why: "git bundle backup"},
}

// matchLargeExclude reports the rule for a top-level support-dir entry.
func matchLargeExclude(name string) (backupLargeExclude, bool) {
	for _, e := range backupLargeExcludes {
		if e.Name == name || (e.Prefix && strings.HasPrefix(name, e.Name)) {
			return e, true
		}
	}
	return backupLargeExclude{}, false
}

// backupOptions tunes createBackupWithOptions.
type backupOptions struct {
	IncludeLarge   bool           // walk the trees in backupLargeExcludes too
	Encrypt        bool           // AES-256-GCM container, key in the key store
	Passphrase     string         // when set, encrypt with a PBKDF2-derived key
	KeyStore       backupKeyStore // nil means defaultBackupKeyStore()
	ClaudeSessions bool           // also archive ~/.claude/projects
	Home           string         // "" means os.UserHomeDir()
}

// Archive prefix for Claude chat transcripts taken from ~/.claude/projects.
// Restore maps it back to $HOME/.claude/projects.
const claudeSessionsPrefix = "claude-sessions/home/"

// backupDeniedName reports whether a file must never enter a backup:
// credentials and auth tokens, and private key material.
func backupDeniedName(name string) bool {
	n := strings.ToLower(name)
	switch {
	case strings.Contains(n, "credentials"),
		strings.Contains(n, "oauth"),
		strings.Contains(n, "auth_token"), strings.Contains(n, "auth-token"),
		n == "auth.json", n == ".netrc", n == ".env",
		strings.HasSuffix(n, ".key"), strings.HasSuffix(n, ".p8"), strings.HasSuffix(n, ".pem"):
		return true
	}
	return false
}

// backupDefaultName is the default archive file name.
func backupDefaultName(encrypted bool, now time.Time) string {
	name := "commandem-backup-" + now.Format("20060102-150405") + ".tar.gz"
	if encrypted {
		name += ".enc"
	}
	return name
}

func cmdBackup(cmd *cobra.Command, args []string) int {
	output, _ := cmd.Flags().GetString("output")
	restore, _ := cmd.Flags().GetString("restore")
	yes, _ := cmd.Flags().GetBool("yes")
	includeLarge, _ := cmd.Flags().GetBool("include-large")
	encrypt, _ := cmd.Flags().GetBool("encrypt")
	usePass, _ := cmd.Flags().GetBool("passphrase")
	keyFile, _ := cmd.Flags().GetString("key-file")
	claude, _ := cmd.Flags().GetBool("claude-sessions")
	restoreClaude, _ := cmd.Flags().GetBool("restore-claude-sessions")

	if len(args) > 0 {
		if len(args) == 2 && args[0] == "key" && args[1] == "export" {
			return backupKeyExport(yes, defaultBackupKeyStore())
		}
		fmt.Fprintln(os.Stderr, "commandem: usage: backup [flags] | backup key export")
		return 2
	}

	supportDir := support.Dir()
	if supportDir == "" {
		fmt.Fprintln(os.Stderr, "commandem: could not resolve support directory.")
		return 1
	}

	if restore != "" {
		ro := restoreOptions{SkipConfirm: yes, RequireEncrypted: encrypt, KeyStore: defaultBackupKeyStore(), RestoreClaudeSessions: restoreClaude}
		if keyFile != "" {
			if keyFile == "-" && !yes {
				fmt.Fprintln(os.Stderr, "commandem: --key-file - reads stdin; pass --yes to skip the confirmation prompt.")
				return 2
			}
			text, err := readKeyFileText(keyFile)
			if err != nil {
				fmt.Fprintf(os.Stderr, "commandem: key file: %v\n", err)
				return 1
			}
			ro.KeyText = text
		}
		if usePass {
			if keyFile == "-" {
				fmt.Fprintln(os.Stderr, "commandem: stdin can carry the key or the passphrase, not both.")
				return 2
			}
			if !yes && !stdinIsTerminal() {
				fmt.Fprintln(os.Stderr, "commandem: --passphrase from stdin needs --yes to skip the confirmation prompt.")
				return 2
			}
			p, err := readBackupPassphrase("Backup passphrase: ", false)
			if err != nil {
				fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
				return 1
			}
			ro.Passphrase = p
		}
		return restoreBackupWithOptions(restore, supportDir, ro)
	}
	opts := backupOptions{IncludeLarge: includeLarge, Encrypt: encrypt || usePass, ClaudeSessions: claude}
	if usePass {
		p, err := readBackupPassphrase("New backup passphrase: ", true)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		opts.Passphrase = p
	}
	return createBackupWithOptions(output, supportDir, opts)
}

func createBackup(output, supportDir string) int {
	return createBackupWithOptions(output, supportDir, backupOptions{})
}

func createBackupWithOptions(output, supportDir string, opts backupOptions) int {
	home := opts.Home
	if home == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: home dir: %v\n", err)
			return 1
		}
		home = h
	}
	encrypted := opts.Encrypt || opts.Passphrase != ""
	if output == "" {
		output = filepath.Join(home, backupDefaultName(encrypted, time.Now()))
	}

	// Resolve the key before creating any file.
	var hdr *backupHeader
	var key []byte
	if encrypted {
		var err error
		if opts.Passphrase != "" {
			var salt [16]byte
			if _, err = rand.Read(salt[:]); err == nil {
				if key, err = derivePassphraseKey(opts.Passphrase, salt[:], backupPBKDF2Iter); err == nil {
					hdr, err = newBackupHeader(backupModePassphrase, [8]byte{}, salt, backupPBKDF2Iter)
				}
			}
		} else {
			ks := opts.KeyStore
			if ks == nil {
				ks = defaultBackupKeyStore()
			}
			var id [8]byte
			if id, key, err = loadOrCreateBackupKey(ks); err == nil {
				hdr, err = newBackupHeader(backupModeKey, id, [16]byte{}, 0)
			}
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: backup key: %v\n", err)
			return 1
		}
	}

	// Write to a temp file beside the target and rename it into place after an
	// fsync, so a failed run never leaves a partial archive or clobbers an
	// existing backup at the same path.
	f, err := os.CreateTemp(filepath.Dir(output), "."+filepath.Base(output)+".tmp-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: create backup: %v\n", err)
		return 1
	}
	var sink io.Writer = f
	var cw *chunkWriter
	if encrypted {
		if cw, err = newChunkWriter(f, hdr, key); err != nil {
			f.Close()
			fmt.Fprintf(os.Stderr, "commandem: encrypt: %v\n", err)
			return 1
		}
		sink = cw
	}
	gw := gzip.NewWriter(sink)
	tw := tar.NewWriter(gw)

	fileCount := 0
	var skipped []backupLargeExclude
	walkErr := filepath.WalkDir(supportDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(supportDir, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		if backupExcludes[d.Name()] || strings.HasSuffix(d.Name(), ".lock") {
			return nil
		}
		if !d.IsDir() && backupDeniedName(d.Name()) {
			return nil
		}
		// Skip large non-state trees (top level only) unless asked. SkipDir
		// matters: returning nil for a directory would still walk all of it.
		if !opts.IncludeLarge && filepath.Dir(rel) == "." {
			if rule, ok := matchLargeExclude(d.Name()); ok {
				skipped = append(skipped, rule)
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
		}
		n, err := addToTar(tw, path, filepath.ToSlash(rel), d)
		fileCount += n
		return err
	})
	if walkErr == nil && opts.ClaudeSessions {
		n, err := addClaudeSessions(tw, filepath.Join(home, ".claude", "projects"))
		fileCount += n
		walkErr = err
	}
	// Close in order: tar, gzip, encryption (writes the final frame), file.
	closeErr := errors.Join(tw.Close(), gw.Close())
	if cw != nil {
		closeErr = errors.Join(closeErr, cw.Close())
	}
	if walkErr == nil && closeErr == nil {
		closeErr = f.Sync()
	}
	closeErr = errors.Join(closeErr, f.Close())
	if walkErr == nil && closeErr == nil {
		closeErr = os.Rename(f.Name(), output)
	}
	if walkErr != nil || closeErr != nil {
		os.Remove(f.Name())
		fmt.Fprintf(os.Stderr, "commandem: backup failed: %v\n", errors.Join(walkErr, closeErr))
		return 1
	}

	st, err := os.Stat(output)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: stat backup: %v\n", err)
		return 1
	}
	fmt.Printf("Backup created: %s (%d files, %s)\n", output, fileCount, formatBytes(st.Size()))
	if encrypted {
		if opts.Passphrase != "" {
			fmt.Println("Encrypted with your passphrase (PBKDF2-SHA256, AES-256-GCM). Losing the passphrase loses the backup.")
		} else {
			fmt.Printf("Encrypted (AES-256-GCM, key id %s, held in the login Keychain). Losing the key loses the backup:\n"+
				"run `commandem backup key export` and store the key in a password manager.\n", hex.EncodeToString(hdr.KeyID[:]))
		}
	}
	if len(skipped) > 0 {
		fmt.Printf("Skipped %d large non-state item(s) (use --include-large to include them):\n", len(skipped))
		for _, r := range skipped {
			fmt.Printf("  %-26s %-26s %s\n", strings.TrimSuffix(r.Name, "-")+suffixIfPrefix(r), r.Class, r.Why)
		}
	}
	return 0
}

// addToTar writes one directory or regular file (streamed, not read whole).
// Other kinds (symlinks, sockets) are skipped. It returns files written.
func addToTar(tw *tar.Writer, path, name string, d fs.DirEntry) (int, error) {
	info, err := d.Info()
	if err != nil {
		return 0, err
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return 0, nil
	}
	header, err := tar.FileInfoHeader(info, "")
	if err != nil {
		return 0, err
	}
	header.Name = name
	if info.IsDir() {
		header.Name += "/"
		return 0, tw.WriteHeader(header)
	}
	if err := tw.WriteHeader(header); err != nil {
		return 0, err
	}
	src, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer src.Close()
	if _, err := io.CopyN(tw, src, header.Size); err != nil {
		return 0, err
	}
	return 1, nil
}

// addClaudeSessions archives a Claude projects tree under claudeSessionsPrefix,
// applying the credential denylist. A missing tree is not an error.
func addClaudeSessions(tw *tar.Writer, root string) (int, error) {
	if _, err := os.Stat(root); err != nil {
		return 0, nil
	}
	count := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil || rel == "." {
			return err
		}
		if !d.IsDir() && backupDeniedName(d.Name()) {
			return nil
		}
		n, err := addToTar(tw, path, claudeSessionsPrefix+filepath.ToSlash(rel), d)
		count += n
		return err
	})
	return count, err
}

// restoreOptions tunes restoreBackupWithOptions.
type restoreOptions struct {
	SkipConfirm      bool
	RequireEncrypted bool           // refuse an archive that is not an encrypted container
	KeyStore         backupKeyStore // nil means defaultBackupKeyStore()
	KeyText          string         // contents of --key-file, tried when the store has no key
	Passphrase       string
	Home             string // "" means os.UserHomeDir()
	// RestoreClaudeSessions writes archived Claude chat transcripts back under
	// ~/.claude/projects. Without it they are skipped and counted.
	RestoreClaudeSessions bool
}

func restoreBackup(archive, supportDir string, skipConfirm bool) int {
	return restoreBackupWithOptions(archive, supportDir, restoreOptions{SkipConfirm: skipConfirm})
}

func restoreBackupWithOptions(archive, supportDir string, ro restoreOptions) int {
	f, err := os.Open(archive)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: open archive: %v\n", err)
		return 1
	}
	defer f.Close()

	// Decide the container before prompting or touching anything.
	var hdr *backupHeader
	var key []byte
	needEnc := ro.RequireEncrypted || strings.HasSuffix(archive, ".enc")
	hdr, herr := readBackupHeader(f)
	switch {
	case herr == nil:
		if key, err = resolveRestoreKey(hdr, ro); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
	case errors.Is(herr, errNotEncryptedBackup):
		if needEnc {
			fmt.Fprintln(os.Stderr, "commandem: refusing: this archive is expected to be an encrypted commandem backup but is not one.")
			return 1
		}
		hdr = nil
	default:
		fmt.Fprintf(os.Stderr, "commandem: %v\n", herr)
		return 1
	}

	// open returns a fresh plaintext (gzip'd tar) reader positioned at the start.
	open := func() (io.Reader, error) {
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
		if hdr == nil {
			return f, nil
		}
		if _, err := readBackupHeader(f); err != nil {
			return nil, err
		}
		return newChunkReader(f, hdr, key)
	}

	// Pass 1 (encrypted only): authenticate every frame before extracting
	// anything, so a tampered or truncated archive writes nothing.
	if hdr != nil {
		r, err := open()
		if err == nil {
			_, err = io.Copy(io.Discard, r)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: refusing to restore: %v\n", err)
			return 1
		}
	}

	// Confirm before overwriting, unless --yes was passed (scripts).
	if !ro.SkipConfirm {
		fmt.Fprintf(os.Stderr,
			"Restore from %s into %s?\nThis will overwrite existing state files. Type 'yes' to confirm: ",
			archive, supportDir)
		scanner := bufio.NewScanner(os.Stdin)
		if !scanner.Scan() || strings.TrimSpace(scanner.Text()) != "yes" {
			fmt.Fprintln(os.Stderr, "Aborted.")
			return 0
		}
	}

	home := ro.Home
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	claudeRoot := ""
	if home != "" {
		claudeRoot = filepath.Join(home, ".claude", "projects")
	}

	// Pass 2: validate every entry before writing anything. Only directories
	// and regular files are ever restored; links of any kind are refused.
	if err := scanBackupTar(open); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: refusing to restore: %v\n", err)
		return 1
	}

	// Pass 3: extract. Nothing is written through a symlink.
	r, err := open()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	gr, err := gzip.NewReader(r)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: gzip reader: %v\n", err)
		return 1
	}
	defer gr.Close()

	supportRoot, err := openPinnedRoot(supportDir, true)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: restore root: %v\n", err)
		return 1
	}
	defer supportRoot.Close()
	var claudeRootH *os.Root

	tr := tar.NewReader(gr)
	fileCount, skippedClaude := 0, 0
	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: tar next: %v\n", err)
			return 1
		}

		rootDir, name := supportDir, header.Name
		rt := supportRoot
		if rest, ok := strings.CutPrefix(header.Name, claudeSessionsPrefix); ok {
			if !ro.RestoreClaudeSessions || claudeRoot == "" {
				skippedClaude++
				continue
			}
			if claudeRootH == nil {
				if claudeRootH, err = openPinnedRoot(claudeRoot, true); err != nil {
					fmt.Fprintf(os.Stderr, "commandem: restore root: %v\n", err)
					return 1
				}
				defer claudeRootH.Close()
			}
			rootDir, name, rt = claudeRoot, rest, claudeRootH
		}
		target, ok := withinDir(rootDir, name)
		if !ok {
			fmt.Fprintf(os.Stderr, "commandem: skipping unsafe path: %s\n", header.Name)
			continue
		}
		rel, err := filepath.Rel(filepath.Clean(rootDir), target)
		if err != nil || rel == "." {
			continue
		}
		// Every filesystem write below goes through the pinned root handle, so
		// a path component swapped for a symlink between a check and a write
		// cannot lead outside the restore target. The Lstat check is policy
		// (never follow a symlink at all); the root is the confinement.
		if err := refuseRootSymlink(rt, rel); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: refusing to restore through a symlink: %v\n", err)
			return 1
		}

		switch header.Typeflag {
		case tar.TypeDir:
			if restoreRaceHook != nil {
				restoreRaceHook(target)
			}
			if err := rt.MkdirAll(rel, 0o755); err != nil {
				fmt.Fprintf(os.Stderr, "commandem: mkdir: %v\n", err)
				return 1
			}
		case tar.TypeReg:
			if parent := filepath.Dir(rel); parent != "." {
				if err := rt.MkdirAll(parent, 0o755); err != nil {
					fmt.Fprintf(os.Stderr, "commandem: mkdir parent: %v\n", err)
					return 1
				}
			}
			if err := refuseRootSymlink(rt, rel); err != nil {
				fmt.Fprintf(os.Stderr, "commandem: refusing to restore through a symlink: %v\n", err)
				return 1
			}
			if restoreRaceHook != nil {
				restoreRaceHook(target)
			}
			out, err := rt.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_TRUNC|openNoFollow, os.FileMode(header.Mode)&0o777)
			if err != nil {
				fmt.Fprintf(os.Stderr, "commandem: write: %v\n", err)
				return 1
			}
			_, cerr := io.Copy(out, tr)
			if err := errors.Join(cerr, out.Close()); err != nil {
				fmt.Fprintf(os.Stderr, "commandem: write: %v\n", err)
				return 1
			}
			fileCount++
		}
	}

	fmt.Printf("Restored %d file(s) to %s.\n", fileCount, supportDir)
	if skippedClaude > 0 {
		fmt.Printf("Skipped %d Claude session entr(ies); pass --restore-claude-sessions to restore them to ~/.claude/projects.\n", skippedClaude)
	}
	return 0
}

// scanBackupTar reads every tar header once and refuses the archive if any
// entry is a link or other special file. Unsafe paths are left to the
// extractor, which skips them.
func scanBackupTar(open func() (io.Reader, error)) error {
	r, err := open()
	if err != nil {
		return err
	}
	gr, err := gzip.NewReader(r)
	if err != nil {
		return fmt.Errorf("gzip reader: %w", err)
	}
	defer gr.Close()
	tr := tar.NewReader(gr)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("tar: %w", err)
		}
		switch h.Typeflag {
		case tar.TypeDir, tar.TypeReg:
		default:
			return fmt.Errorf("entry %q is a link or special file (type %q); backups never contain them", h.Name, string(h.Typeflag))
		}
	}
}

// restoreRaceHook, when set (tests only), runs after the symlink checks and
// before each write, so a test can swap a path component for a symlink at the
// worst moment. It is nil in the shipped binary.
var restoreRaceHook func(target string)

// openPinnedRoot opens dir once as an os.Root after verifying it is a real
// directory (not a symlink at the final component) and that the opened handle
// is the same directory (device and inode) as the one that was checked.
func openPinnedRoot(dir string, create bool) (*os.Root, error) {
	if create {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
	}
	before, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if before.Mode()&os.ModeSymlink != 0 || !before.IsDir() {
		return nil, fmt.Errorf("%s is a symlink or not a directory", dir)
	}
	r, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	after, err := r.Stat(".")
	if err != nil || !os.SameFile(before, after) {
		r.Close()
		return nil, fmt.Errorf("%s changed while it was being opened", dir)
	}
	return r, nil
}

// refuseRootSymlink returns an error when any existing component of rel under
// the pinned root is a symlink.
func refuseRootSymlink(r *os.Root, rel string) error {
	cur := ""
	for _, part := range strings.Split(rel, string(os.PathSeparator)) {
		cur = filepath.Join(cur, part)
		fi, err := r.Lstat(cur)
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s", filepath.Join(r.Name(), cur))
		}
	}
	return nil
}

// resolveRestoreKey finds the key for an encrypted archive: passphrase mode
// derives it; key mode tries the key store, then --key-file.
func resolveRestoreKey(h *backupHeader, ro restoreOptions) ([]byte, error) {
	if h.Mode == backupModePassphrase {
		if ro.Passphrase == "" {
			return nil, errors.New("this backup is passphrase-protected; pass --passphrase")
		}
		return derivePassphraseKey(ro.Passphrase, h.Salt[:], int(h.Iter))
	}
	ks := ro.KeyStore
	if ks == nil {
		ks = defaultBackupKeyStore()
	}
	if k, err := ks.Get(h.keyIDHex()); err == nil && len(k) == 32 {
		return k, nil
	}
	if ro.KeyText != "" {
		id, k, err := parseBackupKeyText(ro.KeyText)
		if err != nil {
			return nil, err
		}
		if id != "" && id != h.keyIDHex() {
			return nil, fmt.Errorf("the supplied key is for key id %s but this backup needs %s", id, h.keyIDHex())
		}
		return k, nil
	}
	return nil, fmt.Errorf("key %s is not in the Keychain; pass --key-file <path> (or - for stdin) with the exported key", h.keyIDHex())
}

// backupKeyExport prints the current key once so the owner can store it in a
// password manager. Refused in unattended runs and plugins.
func backupKeyExport(yes bool, ks backupKeyStore) int {
	if os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1" {
		fmt.Fprintln(os.Stderr, "commandem: `backup key export` is refused inside an unattended agent run or a plugin; run it yourself.")
		return 1
	}
	id, err := ks.Current()
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: no backup key yet; run `commandem backup --encrypt` first.")
		return 1
	}
	key, err := ks.Get(id)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: key %s is missing from the key store.\n", id)
		return 1
	}
	if !yes {
		fmt.Fprint(os.Stderr, "This prints the backup key. Anyone holding it and a backup can read the backup.\nType 'yes' to print it: ")
		sc := bufio.NewScanner(os.Stdin)
		if !sc.Scan() || strings.TrimSpace(sc.Text()) != "yes" {
			fmt.Fprintln(os.Stderr, "Aborted.")
			return 1
		}
	}
	fmt.Fprintln(os.Stderr, "Store this in a password manager (for example Passwords). Without it, an encrypted backup cannot be restored if this Mac's Keychain is lost.")
	fmt.Printf("%s:%s\n", id, hex.EncodeToString(key))
	return 0
}

func readKeyFileText(path string) (string, error) {
	if path == "-" {
		b, err := io.ReadAll(io.LimitReader(os.Stdin, 4096))
		return string(b), err
	}
	b, err := os.ReadFile(path)
	return string(b), err
}

func stdinIsTerminal() bool {
	st, err := os.Stdin.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// readBackupPassphrase reads a passphrase from the terminal without echo, or
// one line from piped stdin. It never comes from argv.
func readBackupPassphrase(prompt string, confirm bool) (string, error) {
	if !stdinIsTerminal() {
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && line == "" {
			return "", errors.New("no passphrase on stdin")
		}
		return strings.TrimRight(line, "\r\n"), nil
	}
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return "", fmt.Errorf("no terminal for the passphrase prompt: %w", err)
	}
	defer tty.Close()
	stty := func(arg string) { c := exec.Command("stty", arg); c.Stdin = tty; _ = c.Run() }
	stty("-echo")
	defer func() { stty("echo"); fmt.Fprintln(tty) }()
	ask := func(p string) (string, error) {
		fmt.Fprint(tty, p)
		line, err := bufio.NewReader(tty).ReadString('\n')
		return strings.TrimRight(line, "\r\n"), err
	}
	a, err := ask(prompt)
	if err != nil || a == "" {
		return "", errors.New("empty passphrase")
	}
	if confirm {
		b, _ := ask("Repeat passphrase: ")
		if a != b {
			return "", errors.New("passphrases did not match")
		}
	}
	return a, nil
}

// withinDir resolves a tar entry name against dir and reports whether
// the result stays inside dir. The trailing-separator prefix check is
// load-bearing: without it a name like "../dir-evil/x" cleans to a
// SIBLING of dir that a bare HasPrefix(dir) would wrongly admit, letting
// a crafted archive write outside the restore root.
func withinDir(dir, name string) (string, bool) {
	target := filepath.Join(dir, name)
	cleanDir := filepath.Clean(dir)
	cleanTarget := filepath.Clean(target)
	if cleanTarget == cleanDir {
		return target, true
	}
	return target, strings.HasPrefix(cleanTarget, cleanDir+string(os.PathSeparator))
}

func formatBytes(b int64) string {
	const (
		kb = 1024
		mb = 1024 * kb
	)
	switch {
	case b >= mb:
		return fmt.Sprintf("%.1f MB", float64(b)/float64(mb))
	case b >= kb:
		return fmt.Sprintf("%.1f KB", float64(b)/float64(kb))
	default:
		return fmt.Sprintf("%d B", b)
	}
}

func suffixIfPrefix(r backupLargeExclude) string {
	if r.Prefix {
		return "-*"
	}
	return ""
}
