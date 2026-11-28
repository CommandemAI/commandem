package claude

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// SessionLocation is one transcript found under an account home.
type SessionLocation struct {
	Home       string // the account's CLAUDE_CONFIG_DIR
	Path       string // the transcript file
	WorkingDir string // the candidate working dir whose encoded folder holds it
}

// ErrCarryConflict means the target transcript exists with different content.
var ErrCarryConflict = errors.New("claude: target transcript exists with different content")

// FindInHomes lists every transcript for session id under the given account
// homes, looking only in the encoded folders of workingDirs. Each account has
// its own CLAUDE_CONFIG_DIR, so a session recorded under one account is
// invisible to --resume under another; this is how a caller learns which
// account still holds it. Callers pass SIBLING homes (not the active one).
func FindInHomes(homes, workingDirs []string, id string) []SessionLocation {
	var out []SessionLocation
	seen := map[string]bool{}
	for _, home := range homes {
		if home == "" {
			continue
		}
		for _, wd := range workingDirs {
			if wd == "" {
				continue
			}
			p, ok := SessionPathAt(home, wd, id)
			if !ok || seen[p] {
				continue
			}
			seen[p] = true
			out = append(out, SessionLocation{Home: home, Path: p, WorkingDir: wd})
		}
	}
	return out
}

// CarryOver copies the located transcript, and its sidecar folder
// (<id>/ with subagents/ and tool-results/) when present, into dstHome's
// folder for workingDir and returns the new path. It never moves or alters the source,
// so the original account keeps its backup. An identical existing target is
// accepted; a different one yields ErrCarryConflict and is left untouched.
func CarryOver(src SessionLocation, dstHome, workingDir string) (string, error) {
	root, err := projectsRootAt(dstHome)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(src.Path)
	if err != nil {
		return "", fmt.Errorf("carry over: read source: %w", err)
	}
	dir := filepath.Join(root, EncodePath(workingDir))
	dst := filepath.Join(dir, filepath.Base(src.Path))
	srcSide := strings.TrimSuffix(src.Path, ".jsonl")
	dstSide := strings.TrimSuffix(dst, ".jsonl")
	// Decide on the sidecar BEFORE writing anything, so a conflict is atomic.
	sideCopy := false
	if info, serr := os.Stat(srcSide); serr == nil && info.IsDir() {
		same, derr := sameTree(srcSide, dstSide)
		if derr != nil {
			return "", derr
		}
		if same == treeDiffers {
			return "", ErrCarryConflict
		}
		sideCopy = same == treeAbsent
	}
	if existing, rerr := os.ReadFile(dst); rerr == nil {
		if !bytes.Equal(existing, data) {
			return "", ErrCarryConflict
		}
		if sideCopy {
			return dst, copyTree(srcSide, dstSide)
		}
		return dst, nil
	} else if !os.IsNotExist(rerr) {
		return "", fmt.Errorf("carry over: read target: %w", rerr)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(dir, ".carry-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Chmod(tmp.Name(), 0o600); err != nil {
		return "", err
	}
	// Link fails if the target appeared meanwhile, so a racing writer is never overwritten.
	if err := os.Link(tmp.Name(), dst); err != nil {
		if os.IsExist(err) {
			return "", ErrCarryConflict
		}
		return "", err
	}
	if sideCopy {
		if err := copyTree(srcSide, dstSide); err != nil {
			return dst, err
		}
	}
	return dst, nil
}

type treeState int

const (
	treeAbsent treeState = iota
	treeIdentical
	treeDiffers
)

// sameTree compares src to dst: absent, identical in files and bytes, or
// different. Extra files in dst count as different.
func sameTree(src, dst string) (treeState, error) {
	if _, err := os.Stat(dst); err != nil {
		if os.IsNotExist(err) {
			return treeAbsent, nil
		}
		return treeDiffers, err
	}
	want := map[string][]byte{}
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		b, rerr := os.ReadFile(p)
		want[rel] = b
		return rerr
	})
	if err != nil {
		return treeDiffers, err
	}
	state := treeIdentical
	seen := 0
	err = filepath.WalkDir(dst, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dst, p)
		b, rerr := os.ReadFile(p)
		if rerr != nil {
			return rerr
		}
		if w, ok := want[rel]; !ok || !bytes.Equal(w, b) {
			state = treeDiffers
		} else {
			seen++
		}
		return nil
	})
	if err != nil {
		return treeDiffers, err
	}
	if seen != len(want) {
		state = treeDiffers
	}
	return state, nil
}

// copyTree copies src to a new dst, never touching src. It first tries an
// APFS clone (cp -c) on macOS and falls back to a plain copy. The tree is
// built beside dst and renamed into place, so a failure leaves nothing partial.
func copyTree(src, dst string) error {
	tmp, err := os.MkdirTemp(filepath.Dir(dst), ".carry-side-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	stage := filepath.Join(tmp, "t")
	cloned := false
	if runtime.GOOS == "darwin" {
		cloned = exec.Command("/bin/cp", "-cR", src, stage).Run() == nil
	}
	if !cloned {
		os.RemoveAll(stage)
		if err := plainCopyTree(src, stage); err != nil {
			return err
		}
	}
	if err := os.Rename(stage, dst); err != nil {
		if _, serr := os.Stat(dst); serr == nil {
			return ErrCarryConflict
		}
		return err
	}
	return nil
}

func plainCopyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		if !d.Type().IsRegular() {
			return nil // symlinks and specials are not carried
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	})
}

// MessageCount returns the number of user and assistant turns in the
// transcript at path (0 when unreadable). It uses the same cached summary as
// `commandem sessions`, so a repeat call on an unchanged file is cheap.
func MessageCount(path string) int {
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return summarizeCached(path, info.ModTime(), info.Size()).Messages
}

// SameTranscript reports whether two transcript files hold identical bytes.
func SameTranscript(a, b string) bool {
	ia, err := os.Stat(a)
	if err != nil {
		return false
	}
	ib, err := os.Stat(b)
	if err != nil || ia.Size() != ib.Size() {
		return false
	}
	fa, err := os.Open(a)
	if err != nil {
		return false
	}
	defer fa.Close()
	fb, err := os.Open(b)
	if err != nil {
		return false
	}
	defer fb.Close()
	bufA, bufB := make([]byte, 1<<20), make([]byte, 1<<20)
	for {
		na, ea := io.ReadFull(fa, bufA)
		nb, eb := io.ReadFull(fb, bufB)
		if na != nb || !bytes.Equal(bufA[:na], bufB[:nb]) {
			return false
		}
		if ea != nil || eb != nil {
			// Short reads end the file; sizes already matched.
			return (ea == nil) == (eb == nil)
		}
	}
}
