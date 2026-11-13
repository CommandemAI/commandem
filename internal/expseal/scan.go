package expseal

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type fileEnt struct {
	Rel      string
	Size     int64
	ModTime  time.Time
	Checkout bool // a file of a kept-whole checkout
}

type checkout struct {
	Rel     string
	Bytes   int64
	Files   int
	Dropped bool
	Row     CheckoutRow
}

type plan struct {
	opts     Options
	id       string
	root     string
	kept     []fileEnt
	dropped  []DropEntry
	checks   []*checkout
	excluded []Excluded
	refusals []string
	notes    []string

	newest     time.Time
	newestPath string
	livePID    []string

	keepWhole       bool
	keepWholeReason string

	planCells []planCell
	planSrc   string
	planDoc   *planDoc

	units  []UnitRow
	census Census
	report Report
}

// sizeTask measures a tree with lstat only; done receives the totals on the
// calling goroutine after every task finished.
type sizeTask struct {
	abs      string
	bytes    int64
	files    int
	newest   time.Time
	newestPt string
	done     func(bytes int64, files int)
}

// Scan walks the study read-only and builds the full plan. It never writes
// and never opens a credential-shaped path.
func Scan(opts Options) (*plan, error) {
	opts.defaults()
	root := filepath.Clean(opts.StudyPath)
	info, err := os.Stat(root)
	if err != nil {
		return nil, fmt.Errorf("study path: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("study path %s is not a directory", root)
	}
	p := &plan{opts: opts, id: filepath.Base(root), root: root}

	var tasks []*sizeTask
	err = filepath.WalkDir(root, func(abs string, d fs.DirEntry, werr error) error {
		if werr != nil {
			p.refuse("unreadable path %s: %v", p.rel(abs), werr)
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if abs == root {
			return nil
		}
		rel := p.rel(abs)
		name := d.Name()
		if d.IsDir() {
			switch {
			case IsCredentialShaped(name):
				p.excluded = append(p.excluded, Excluded{Path: rel, Dir: true, Reason: "excluded: credential-shaped"})
				i := len(p.excluded) - 1
				tasks = append(tasks, &sizeTask{abs: abs, done: func(b int64, _ int) { p.excluded[i].Bytes = b }})
				return fs.SkipDir
			case alwaysDropDir(name):
				p.dropped = append(p.dropped, DropEntry{Path: rel, Class: "cache", Reason: "regenerable by name: " + name})
				i := len(p.dropped) - 1
				tasks = append(tasks, &sizeTask{abs: abs, done: func(b int64, n int) { p.dropped[i].Bytes, p.dropped[i].Files = b, n }})
				return fs.SkipDir
			}
			if _, e := os.Lstat(filepath.Join(abs, ".git")); e == nil {
				c := &checkout{Rel: rel}
				p.checks = append(p.checks, c)
				tasks = append(tasks, &sizeTask{abs: abs, done: func(b int64, n int) { c.Bytes, c.Files = b, n }})
				return fs.SkipDir
			}
			return nil
		}
		fi, ierr := d.Info() // lstat: never opens the file
		if ierr != nil {
			p.refuse("cannot stat %s: %v", rel, ierr)
			return nil
		}
		switch {
		case fi.Mode()&fs.ModeSymlink != 0:
			p.excluded = append(p.excluded, Excluded{Path: rel, Bytes: fi.Size(), Reason: "excluded: symlink not followed"})
		case IsCredentialShaped(name):
			p.excluded = append(p.excluded, Excluded{Path: rel, Bytes: fi.Size(), Reason: "excluded: credential-shaped"})
		case !fi.Mode().IsRegular():
			p.excluded = append(p.excluded, Excluded{Path: rel, Bytes: fi.Size(), Reason: "excluded: not a regular file"})
		default:
			if strings.HasSuffix(name, ".pid") {
				p.checkPID(abs, rel)
			}
			p.noteTime(fi.ModTime(), rel)
			if alwaysDropFile(name) {
				p.dropped = append(p.dropped, DropEntry{Path: rel, Class: "lock", Bytes: fi.Size(), Files: 1, Reason: "lock/pid/finder file"})
			} else {
				p.kept = append(p.kept, fileEnt{Rel: rel, Size: fi.Size(), ModTime: fi.ModTime()})
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	runSizeTasks(tasks, opts.Workers)
	for _, t := range tasks {
		t.done(t.bytes, t.files)
		p.noteTime(t.newest, t.newestPt)
	}

	// Whole-keep decision: kept + checkouts (caches excluded) under the threshold.
	var total int64
	for _, f := range p.kept {
		total += f.Size
	}
	for _, c := range p.checks {
		total += c.Bytes
	}
	if total < opts.SmallStudyBytes {
		p.keepWhole = true
		p.keepWholeReason = fmt.Sprintf("%s without caches, under %s: kept whole, checkouts included", human(total), human(opts.SmallStudyBytes))
	}
	for _, c := range p.checks {
		c.Dropped = !p.keepWhole
		if p.keepWhole {
			p.addCheckoutFiles(c)
		}
	}

	p.loadPlan()
	p.buildUnits()
	p.probeCheckouts()
	p.guards()
	p.buildReport()
	return p, nil
}

func (p *plan) rel(abs string) string {
	r, err := filepath.Rel(p.root, abs)
	if err != nil {
		return abs
	}
	return filepath.ToSlash(r)
}

func (p *plan) refuse(f string, a ...any) { p.refusals = append(p.refusals, fmt.Sprintf(f, a...)) }

func (p *plan) noteTime(t time.Time, rel string) {
	if t.After(p.newest) {
		p.newest, p.newestPath = t, rel
	}
}

func (p *plan) checkPID(abs, rel string) {
	b, err := os.ReadFile(abs)
	if err != nil || len(b) > 64 {
		return
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || pid <= 0 {
		return
	}
	if processAlive(pid) {
		p.livePID = append(p.livePID, fmt.Sprintf("%s (pid %d)", rel, pid))
	}
}

// addCheckoutFiles lists every file of a kept-whole checkout (including
// .git) so it is copied like any other kept file.
func (p *plan) addCheckoutFiles(c *checkout) {
	base := filepath.Join(p.root, filepath.FromSlash(c.Rel))
	_ = filepath.WalkDir(base, func(abs string, d fs.DirEntry, err error) error {
		if err != nil {
			p.refuse("unreadable path %s: %v", p.rel(abs), err)
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		rel := p.rel(abs)
		if d.IsDir() {
			if IsCredentialShaped(d.Name()) {
				p.excluded = append(p.excluded, Excluded{Path: rel, Dir: true, Reason: "excluded: credential-shaped"})
				return fs.SkipDir
			}
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			p.refuse("cannot stat %s: %v", rel, err)
			return nil
		}
		switch {
		case fi.Mode()&fs.ModeSymlink != 0:
			p.excluded = append(p.excluded, Excluded{Path: rel, Bytes: fi.Size(), Reason: "excluded: symlink not followed"})
		case IsCredentialShaped(d.Name()):
			p.excluded = append(p.excluded, Excluded{Path: rel, Bytes: fi.Size(), Reason: "excluded: credential-shaped"})
		case !fi.Mode().IsRegular():
			p.excluded = append(p.excluded, Excluded{Path: rel, Bytes: fi.Size(), Reason: "excluded: not a regular file"})
		default:
			p.kept = append(p.kept, fileEnt{Rel: rel, Size: fi.Size(), ModTime: fi.ModTime(), Checkout: true})
		}
		return nil
	})
}

func runSizeTasks(tasks []*sizeTask, workers int) {
	var wg sync.WaitGroup
	ch := make(chan *sizeTask)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for t := range ch {
				t.run()
			}
		}()
	}
	for _, t := range tasks {
		ch <- t
	}
	close(ch)
	wg.Wait()
}

func (t *sizeTask) run() {
	_ = filepath.WalkDir(t.abs, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if fi, e := d.Info(); e == nil {
			t.bytes += fi.Size()
			t.files++
			if fi.ModTime().After(t.newest) {
				t.newest, t.newestPt = fi.ModTime(), path
			}
		}
		return nil
	})
}

func human(n int64) string {
	f := float64(n)
	for _, u := range []string{"B", "KB", "MB", "GB", "TB"} {
		if f < 1024 || u == "TB" {
			if u == "B" {
				return fmt.Sprintf("%d B", n)
			}
			return fmt.Sprintf("%.1f %s", f, u)
		}
		f /= 1024
	}
	return ""
}

func sortedKeys(m map[string]int) []string {
	k := make([]string, 0, len(m))
	for s := range m {
		k = append(k, s)
	}
	sort.Strings(k)
	return k
}
