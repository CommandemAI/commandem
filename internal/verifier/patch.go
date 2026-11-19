package verifier

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/CommandemAI/commandem/internal/verifyguard"
)

// prepared is what preparing a subject in a scratch checkout learned.
type prepared struct {
	Changed bool
	Files   []verifyguard.File
	N       int
	// All is every changed path with its status (A, M, D); Overlaid names the
	// check files a base arm had laid over it.
	All      []changedFile
	Overlaid []string
}

// prepFn turns a clean checkout of the base into the work subject.
type prepFn func(dir string) (prepared, error)

// patchHash identifies a patch subject: the patch bytes, then each added
// file's name and data.
func patchHash(patch []byte, added []AddedFile) string {
	h := sha256.New()
	h.Write(patch)
	for _, a := range added {
		h.Write([]byte{0})
		h.Write([]byte(a.Name))
		h.Write([]byte{0})
		h.Write(a.Data)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// patchPrep applies a binary patch and writes added files into the scratch
// checkout, then reads back what changed (tracked edits and new files) so the
// verifier guard sees the same Go files a commit would show it.
func patchPrep(patch []byte, added []AddedFile) prepFn {
	return func(dir string) (prepared, error) {
		root, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return prepared{}, fmt.Errorf("resolve the scratch checkout: %w", err)
		}
		if len(patch) > 0 {
			if _, err := runGitIn(dir, patch, "apply", "--whitespace=nowarn", "--binary", "-"); err != nil {
				return prepared{}, fmt.Errorf("the patch does not apply to the base: %w", err)
			}
		}
		for _, a := range added {
			if a.Name == "" || !filepath.IsLocal(a.Name) {
				return prepared{}, fmt.Errorf("added file %q is not a relative path inside the checkout", a.Name)
			}
			target := filepath.Join(dir, a.Name)
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return prepared{}, fmt.Errorf("added file %q: %w", a.Name, err)
			}
			parent, err := filepath.EvalSymlinks(filepath.Dir(target))
			if err != nil || (parent != root && !strings.HasPrefix(parent, root+string(filepath.Separator))) {
				return prepared{}, fmt.Errorf("added file %q resolves outside the checkout", a.Name)
			}
			if st, err := os.Lstat(target); err == nil && st.Mode()&os.ModeSymlink != 0 {
				return prepared{}, fmt.Errorf("added file %q would overwrite a symlink", a.Name)
			}
			mode := a.Mode.Perm()
			if mode == 0 {
				mode = 0o644
			}
			if err := os.WriteFile(target, a.Data, mode); err != nil {
				return prepared{}, fmt.Errorf("added file %q: %w", a.Name, err)
			}
			_ = os.Chmod(target, mode)
		}
		out, err := runGit(dir, "status", "--porcelain=v1", "-z", "--untracked-files=all")
		if err != nil {
			return prepared{}, fmt.Errorf("read back the patched checkout: %w", err)
		}
		var p prepared
		for _, entry := range strings.Split(out, "\x00") {
			if len(entry) < 4 {
				continue
			}
			xy, path := entry[:2], entry[3:]
			p.N++
			status := "M"
			switch {
			case xy == "??" || strings.Contains(xy, "A"):
				status = "A"
			case strings.Contains(xy, "D"):
				status = "D"
			}
			p.All = append(p.All, changedFile{Status: status, Path: path})
			if filepath.Ext(path) != ".go" {
				continue
			}
			file := verifyguard.File{Path: path, Changed: true, Added: xy == "??" || strings.Contains(xy, "A"), Deleted: strings.Contains(xy, "D")}
			if !file.Deleted {
				if data, err := os.ReadFile(filepath.Join(dir, path)); err == nil {
					file.Content = string(data)
				}
			}
			p.Files = append(p.Files, file)
		}
		p.Changed = p.N > 0
		return p, nil
	}
}
