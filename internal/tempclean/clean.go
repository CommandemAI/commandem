package tempclean

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Thresholds are the limits past which health warns.
type Thresholds struct {
	TmpEntries   int
	Clones       int
	GoBuildBytes int64
}

// Default limits: a healthy $TMPDIR holds hundreds of entries, Chrome should
// leave at most a few clones, and the Go build cache stays under 100 GB.
var Default = Thresholds{TmpEntries: 5000, Clones: 5, GoBuildBytes: 100 << 30}

// CleanCommand is what every warning names.
const CleanCommand = "commandem doctor --clean-temp --apply"

// Env locates the three areas. Tests point it at fixtures.
type Env struct {
	TmpDir     string
	CloneDir   string
	GoBuildDir string
	// Budget bounds the go-build size walk; the cache can hold millions of files.
	Budget time.Duration
}

// DefaultEnv resolves the real locations without spawning the go tool.
func DefaultEnv() Env {
	// Test seam: COMMANDEM_TEMPCLEAN_ROOT points every scan at one private
	// root so a test never measures the host's real temp state.
	if root := os.Getenv("COMMANDEM_TEMPCLEAN_ROOT"); root != "" {
		return Env{TmpDir: filepath.Join(root, "tmp"), CloneDir: filepath.Join(root, "clone"),
			GoBuildDir: filepath.Join(root, "go-build"), Budget: 2 * time.Second}
	}
	tmp := os.TempDir()
	e := Env{TmpDir: tmp, CloneDir: CloneDirFor(tmp), Budget: 2 * time.Second}
	if v := os.Getenv("GOCACHE"); v != "" {
		e.GoBuildDir = v
	} else if d, err := os.UserCacheDir(); err == nil {
		e.GoBuildDir = filepath.Join(d, "go-build")
	}
	return e
}

// Report is what a scan found.
type Report struct {
	TmpEntries       int
	Clones           int
	GoBuildBytes     int64
	GoBuildEstimated bool // GoBuildBytes is extrapolated from sampled hash folders, not summed
}

// Scan counts. It never deletes.
func Scan(e Env) Report {
	var r Report
	if f, err := os.Open(e.TmpDir); err == nil {
		names, _ := f.Readdirnames(-1)
		r.TmpEntries = len(names)
		f.Close()
	}
	r.Clones = len(Snapshot(e.CloneDir))
	if e.GoBuildDir != "" {
		r.GoBuildBytes, r.GoBuildEstimated = cacheSize(e.GoBuildDir, e.Budget)
	}
	return r
}

// Findings lists one sentence per exceeded limit, each naming the cleanup.
func (r Report) Findings(t Thresholds) []string {
	var out []string
	if r.TmpEntries > t.TmpEntries {
		out = append(out, itoa(r.TmpEntries)+" entries in the temp folder (limit "+itoa(t.TmpEntries)+")")
	}
	if r.Clones > t.Clones {
		out = append(out, itoa(r.Clones)+" Chrome code_sign_clone folders (limit "+itoa(t.Clones)+")")
	}
	if r.GoBuildBytes > t.GoBuildBytes {
		s := itoa(int(r.GoBuildBytes>>30)) + " GB in the Go build cache (limit " + itoa(int(t.GoBuildBytes>>30)) + " GB"
		if r.GoBuildEstimated {
			s = "about " + s
		}
		out = append(out, s+")")
	}
	return out
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	if neg {
		b = append([]byte{'-'}, b...)
	}
	return string(b)
}

var hexDir = regexp.MustCompile(`^[0-9a-f]{2}$`)

// cacheSize sizes a Go build cache. The cache holds millions of files spread
// evenly over 256 two-hex-digit folders, so a full walk takes minutes; sum
// eight evenly spaced folders and scale up instead. Any other layout is
// walked, bounded by budget.
func cacheSize(root string, budget time.Duration) (int64, bool) {
	ents, err := os.ReadDir(root)
	if err != nil {
		return 0, false
	}
	var shards []string
	for _, e := range ents {
		if e.IsDir() && hexDir.MatchString(e.Name()) {
			shards = append(shards, filepath.Join(root, e.Name()))
		}
	}
	const samples = 8
	if len(shards) < 16 {
		return dirSize(root, budget)
	}
	var sum int64
	for i := 0; i < samples; i++ {
		n, _ := dirSize(shards[i*len(shards)/samples], budget)
		sum += n
	}
	return sum * int64(len(shards)) / samples, true
}

func dirSize(root string, budget time.Duration) (int64, bool) {
	var total int64
	capped := false
	deadline := time.Now().Add(budget)
	_ = filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if time.Now().After(deadline) {
			capped = true
			return fs.SkipAll
		}
		if !d.IsDir() {
			if info, err := d.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total, capped
}

// leakPatterns are the temp names this repo's tests, hooks and browser runs
// create, plus the generic shapes of the stray private homes found in
// $TMPDIR. Only these are ever removed.
var leakPatterns = []*regexp.Regexp{
	regexp.MustCompile(`^commandem-(cmd|agents|llm)-test-home-`),
	regexp.MustCompile(`^swarmmerge-test-home-`),
	regexp.MustCompile(`^commandem-(go-test|prepush|browser-verify|e2e-chrome|e2e-)`),
	regexp.MustCompile(`^polaris-(wt|webshot|e2e-bin)`),
	regexp.MustCompile(`^TemporaryDirectory\.`),
	regexp.MustCompile(`^tmp\.[A-Za-z0-9]{6,}$`),
	regexp.MustCompile(`^tmp[a-z0-9_]{8}$`),
}

func isLeak(name string) bool {
	for _, p := range leakPatterns {
		if p.MatchString(name) {
			return true
		}
	}
	return false
}

// Plan is what CleanTemp would remove (apply=false) or removed.
type Plan struct {
	Items  []string
	Bytes  int64 // sizes are only measured for clones, which share blocks; left 0 otherwise
	Failed []string
}

// CleanTemp removes leaked temp entries and stale Chrome clones older than
// olderThan. The newest clone is never touched. Dry-run unless apply.
func CleanTemp(e Env, olderThan time.Duration, apply bool, now time.Time) Plan {
	cutoff := now.Add(-olderThan)
	var p Plan
	if ents, err := os.ReadDir(e.TmpDir); err == nil {
		for _, ent := range ents {
			if !isLeak(ent.Name()) || strings.HasPrefix(ent.Name(), "..") {
				continue
			}
			info, err := ent.Info()
			if err != nil || !info.ModTime().Before(cutoff) {
				continue
			}
			p.Items = append(p.Items, filepath.Join(e.TmpDir, ent.Name()))
		}
	}
	p.Items = append(p.Items, staleClones(e.CloneDir, cutoff)...)
	if apply {
		for _, it := range p.Items {
			if err := removeTree(it); err != nil {
				p.Failed = append(p.Failed, it)
			}
		}
	}
	return p
}

// removeTree deletes a tree without following symlinks. Go's module cache is
// written read-only, so a failed delete retries after making directories
// writable.
func removeTree(path string) error {
	if err := os.RemoveAll(path); err == nil {
		return nil
	}
	_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			_ = os.Chmod(p, 0o700)
		}
		return nil
	})
	return os.RemoveAll(path)
}
