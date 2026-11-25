// Package shellinteg builds the launch argv and environment that give a
// Commandem terminal tab command marks (prompt, input, command, exit). It
// never edits the owner's dotfiles: zsh gets a ZDOTDIR shim that sources the
// owner's own files, bash an init file that emulates a login shell, fish a
// vendor_conf.d snippet. The scripts are embedded and rewritten on every
// create when the copy on disk differs from the embedded bytes.
package shellinteg

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/CommandemAI/commandem/internal/store"
)

//go:embed all:scripts
var scripts embed.FS

// Kinds recorded on the session record.
const (
	KindZsh      = "zsh"
	KindBash     = "bash"
	KindFish     = "fish"
	KindNone     = "none"
	KindDisabled = "disabled"
)

// OptOutEnv set to (owner request) (in the launching environment or in the owner's own
// .zshenv/.bash_profile/config.fish) turns the hooks off.
const OptOutEnv = "COMMANDEM_SHELL_INTEGRATION"

// Paths locates the materialized scripts and this tab's marks file.
type Paths struct {
	Dir   string // <support>/shell-integration/v1
	Marks string // <support>/terminal-sessions/<id>.marks
}

// Launch is what the holder runs for the shell.
type Launch struct {
	Argv []string // shell argv (shell first), integration flags included
	Env  []string // extra KEY=VALUE entries for the holder environment
	Kind string
}

// LauncherPath is the sh script that holds the shell back until the first
// attach reports its size.
func (p Paths) LauncherPath() string { return filepath.Join(p.Dir, "launch.sh") }

// Build decides the integration for a shell. base is the environment the
// holder would otherwise get (to read ZDOTDIR and XDG_DATA_DIRS). disabled
// means the owner turned integration off for this tab. The caller must have
// called Materialize for any kind other than none or disabled.
func Build(shell string, args []string, id, nonce string, p Paths, base []string, disabled bool) Launch {
	argv := append([]string{shell}, args...)
	kind := KindNone
	switch filepath.Base(shell) {
	case "zsh":
		kind = KindZsh
	case "bash":
		kind = KindBash
	case "fish":
		kind = KindFish
	}
	if disabled || envValue(base, OptOutEnv) == "0" {
		if kind != KindNone {
			kind = KindDisabled
		}
		return Launch{Argv: argv, Kind: kind}
	}
	if kind == KindNone {
		return Launch{Argv: argv, Kind: kind}
	}
	env := []string{
		"COMMANDEM_TERM_ID=" + id,
		"COMMANDEM_TERM_MARKS=" + p.Marks,
		"COMMANDEM_TERM_NONCE=" + nonce,
	}
	switch kind {
	case KindZsh:
		if v, ok := lookupEnv(base, "ZDOTDIR"); ok {
			env = append(env, "COMMANDEM_USER_ZDOTDIR="+v)
		}
		env = append(env, "ZDOTDIR="+filepath.Join(p.Dir, "zsh"))
	case KindBash:
		// --init-file only applies to a non-login interactive shell, so the
		// init file emulates login itself.
		argv = []string{shell, "--init-file", filepath.Join(p.Dir, "bash", "commandem.bash"), "-i"}
		for _, a := range args {
			if a != "-l" && a != "--login" {
				argv = append(argv, a)
			}
		}
		env = append(env, "COMMANDEM_BASH_LOGIN=1")
	case KindFish:
		orig, _ := lookupEnv(base, "XDG_DATA_DIRS")
		dirs := orig
		if dirs == "" {
			dirs = "/usr/local/share:/usr/share"
		}
		env = append(env,
			"COMMANDEM_TERM_XDG_ORIG="+orig,
			"XDG_DATA_DIRS="+filepath.Join(p.Dir, "fish-data")+":"+dirs)
	}
	return Launch{Argv: argv, Env: env, Kind: kind}
}

func lookupEnv(env []string, key string) (string, bool) {
	var val string
	found := false
	for _, e := range env {
		if strings.HasPrefix(e, key+"=") {
			val, found = e[len(key)+1:], true
		}
	}
	return val, found
}

func envValue(env []string, key string) string { v, _ := lookupEnv(env, key); return v }

// Materialize writes the embedded scripts under p.Dir (0700 dirs, 0600 files),
// replacing any file whose bytes, type, owner or mode differ from the
// embedded copy, and records a manifest of their hashes. The manifest is
// informational: the bytes on disk are what is compared, so a tampered
// manifest cannot hide a tampered script.
func Materialize(p Paths) error {
	if p.Dir == "" {
		return errors.New("shell integration directory is not set")
	}
	manifest := map[string]string{}
	var names []string
	err := fs.WalkDir(scripts, "scripts", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		names = append(names, path)
		return nil
	})
	if err != nil {
		return err
	}
	sort.Strings(names)
	for _, embedded := range names {
		rel := strings.TrimPrefix(embedded, "scripts/")
		data, err := scripts.ReadFile(embedded)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		manifest[rel] = hex.EncodeToString(sum[:])
		dst := filepath.Join(p.Dir, filepath.FromSlash(rel))
		if err := ensureDirs(p.Dir, filepath.Dir(dst)); err != nil {
			return err
		}
		if err := ensureFile(dst, data); err != nil {
			return err
		}
	}
	mb, err := json.Marshal(map[string]any{"schema_version": 1, "files": manifest})
	if err != nil {
		return err
	}
	return ensureFile(filepath.Join(p.Dir, "manifest.json"), mb)
}

// ensureDirs creates root and every directory down to dir as owned real 0700
// directories, refusing symlinks and foreign owners.
func ensureDirs(root, dir string) error {
	rel, err := filepath.Rel(root, dir)
	if err != nil || strings.HasPrefix(rel, "..") {
		return fmt.Errorf("shell integration path escapes its directory: %s", dir)
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return err
	}
	cur := root
	parts := []string{""}
	if rel != "." {
		parts = append(parts, strings.Split(rel, string(filepath.Separator))...)
	}
	for _, part := range parts {
		cur = filepath.Join(cur, part)
		if part != "" {
			if err := os.Mkdir(cur, 0700); err != nil && !errors.Is(err, os.ErrExist) {
				return err
			}
		}
		st, err := os.Lstat(cur)
		if err != nil {
			return err
		}
		if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 || !owned(st) {
			return fmt.Errorf("shell integration directory must be an owned real directory: %s", cur)
		}
		if st.Mode().Perm() != 0700 {
			if err := os.Chmod(cur, 0700); err != nil {
				return err
			}
		}
	}
	return nil
}

func ensureFile(path string, want []byte) error {
	if st, err := os.Lstat(path); err == nil {
		if st.Mode().IsRegular() && owned(st) && st.Mode().Perm() == 0600 {
			if have, err := os.ReadFile(path); err == nil && string(have) == string(want) {
				return nil
			}
		}
		if st.IsDir() {
			return fmt.Errorf("shell integration path is a directory: %s", path)
		}
		// A symlink, foreign file or edited copy: replace the entry itself.
		if err := os.Remove(path); err != nil {
			return err
		}
	}
	return store.WriteAtomic(path, want, 0600)
}
