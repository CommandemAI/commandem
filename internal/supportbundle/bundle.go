// Package supportbundle builds the tester's bug-report archive: versions,
// registered project names, a bounded tail of recent logs and a doctor report,
// every byte scrubbed of secrets, email addresses and home paths. It only
// builds and writes a local file; it never sends anything anywhere.
package supportbundle

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/secrets"
)

const (
	// MaxTailLines bounds how much of one log is kept.
	MaxTailLines = 2000
	maxTailBytes = 256 * 1024
	maxLogFiles  = 20
)

// File is one entry of the bundle, already scrubbed.
type File struct {
	Name       string
	Data       []byte
	Redactions int
}

// Options describe one bundle. Doctor and the other probes are injected so the
// package stays hermetic under test.
type Options struct {
	Home     string
	LogDirs  []string // directories whose recent top-level text files are tailed
	LogsDir  string   // convenience: one more directory
	Since    time.Duration
	Now      time.Time
	Version  string
	Projects []string
	// Extra returns additional named text (for example `doctor --json`).
	Extra map[string]func() (string, error)
}

// skipScrubForTest turns scrubbing off so a test can prove the post-scan still
// refuses. Only a _test.go file sets it; no product path, env var or flag does.
var skipScrubForTest bool

var (
	emailRE    = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9\-]+(\.[A-Za-z0-9\-]+)*\.[A-Za-z]{2,}`)
	homeUserRE = regexp.MustCompile(`(/Users|/home)/[^/\s"'<>]+`)
)

// Scrub masks secrets, email addresses and home paths. It returns the clean
// text and how many replacements it made. It ignores COMMANDEM_NO_REDACT: a
// bundle is always scrubbed.
func Scrub(text, home string) (string, int) {
	out, n := secrets.Redact(text)
	out = emailRE.ReplaceAllStringFunc(out, func(string) string { n++; return "[redacted:email]" })
	for _, h := range homeForms(home) {
		if c := strings.Count(out, h); c > 0 {
			n += c
			out = strings.ReplaceAll(out, h, "~")
		}
	}
	out = homeUserRE.ReplaceAllStringFunc(out, func(m string) string {
		n++
		return m[:strings.LastIndex(m, "/")] + "/<user>"
	})
	return out, n
}

func homeForms(home string) []string {
	if len(home) < 2 {
		return nil
	}
	forms := []string{home}
	if r, err := filepath.EvalSymlinks(home); err == nil && r != home {
		forms = append(forms, r)
	}
	sort.Slice(forms, func(i, j int) bool { return len(forms[i]) > len(forms[j]) })
	return forms
}

// Leaks names what in text a scrub would still need to remove. The bundle is
// refused when any file has a leak.
func Leaks(text, home string) []string {
	var out []string
	for _, f := range secrets.Scan(text) {
		out = append(out, "secret:"+f.Kind)
	}
	if emailRE.MatchString(text) {
		out = append(out, "email")
	}
	for _, h := range homeForms(home) {
		if strings.Contains(text, h) {
			out = append(out, "home-path")
			break
		}
	}
	if loc := homeUserRE.FindAllString(text, -1); len(loc) > 0 {
		for _, m := range loc {
			if !strings.HasSuffix(m, "/<user>") {
				out = append(out, "user-path")
				break
			}
		}
	}
	return out
}

// Build collects, scrubs and verifies the bundle. A failed verification refuses
// the whole bundle, naming the file and the kind, never the value.
func Build(o Options) ([]File, error) {
	now := o.Now
	if now.IsZero() {
		now = time.Now()
	}
	var files []File
	add := func(name, text string) {
		if skipScrubForTest {
			files = append(files, File{Name: name, Data: []byte(text)})
			return
		}
		clean, n := Scrub(text, o.Home)
		files = append(files, File{Name: name, Data: []byte(clean), Redactions: n})
	}
	add("versions.txt", versionsText(o.Version, now))
	add("projects.txt", strings.Join(o.Projects, "\n")+"\n")
	names := make([]string, 0, len(o.Extra))
	for n := range o.Extra {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		text, err := o.Extra[n]()
		if err != nil {
			text = "unavailable: " + err.Error() + "\n"
		}
		add(n, text)
	}
	dirs := append([]string{}, o.LogDirs...)
	if o.LogsDir != "" {
		dirs = append(dirs, o.LogsDir)
	}
	for _, lf := range recentLogs(dirs, o.Since, now) {
		add("logs/"+lf.name, lf.text)
	}
	for _, f := range files {
		if leaks := Leaks(string(f.Data), o.Home); len(leaks) > 0 {
			return nil, fmt.Errorf("bundle refused: %s still contains %s; nothing was written", f.Name, strings.Join(leaks, ", "))
		}
	}
	return files, nil
}

func versionsText(version string, now time.Time) string {
	var b strings.Builder
	fmt.Fprintf(&b, "commandem: %s\n", version)
	fmt.Fprintf(&b, "os/arch: %s/%s\n", runtime.GOOS, runtime.GOARCH)
	fmt.Fprintf(&b, "go: %s\n", runtime.Version())
	fmt.Fprintf(&b, "generated: %s\n", now.UTC().Format(time.RFC3339))
	return b.String()
}

type logFile struct {
	name string
	text string
	mod  time.Time
}

// recentLogs returns the tails of recently modified top-level text files.
func recentLogs(dirs []string, since time.Duration, now time.Time) []logFile {
	var found []logFile
	seen := map[string]bool{}
	for _, dir := range dirs {
		ents, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range ents {
			if !e.Type().IsRegular() {
				continue
			}
			info, err := e.Info()
			if err != nil || now.Sub(info.ModTime()) > since {
				continue
			}
			p := filepath.Join(dir, e.Name())
			if seen[p] {
				continue
			}
			seen[p] = true
			text, ok := tail(p, info.Size())
			if !ok {
				continue
			}
			found = append(found, logFile{name: safeName(filepath.Base(dir) + "__" + e.Name()), text: text, mod: info.ModTime()})
		}
	}
	sort.Slice(found, func(i, j int) bool { return found[i].mod.After(found[j].mod) })
	if len(found) > maxLogFiles {
		found = found[:maxLogFiles]
	}
	return found
}

func tail(path string, size int64) (string, bool) {
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()
	off := int64(0)
	if size > maxTailBytes {
		off = size - maxTailBytes
	}
	buf := make([]byte, size-off)
	if _, err := f.ReadAt(buf, off); err != nil && !errors.Is(err, io.EOF) {
		return "", false
	}
	if bytes.IndexByte(buf, 0) >= 0 {
		return "", false
	}
	lines := strings.Split(string(buf), "\n")
	if off > 0 && len(lines) > 1 {
		lines = lines[1:] // the first line is cut mid-way
	}
	if len(lines) > MaxTailLines+1 {
		lines = lines[len(lines)-MaxTailLines-1:]
	}
	return strings.Join(lines, "\n"), true
}

func safeName(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == 0 {
			return '_'
		}
		return r
	}, s)
	return strings.TrimLeft(s, ".")
}

// WriteZip writes the files to path with mode 0600, never overwriting.
func WriteZip(path string, files []File) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(f)
	for _, file := range files {
		w, err := zw.Create(file.Name)
		if err == nil {
			_, err = w.Write(file.Data)
		}
		if err != nil {
			_ = zw.Close()
			_ = f.Close()
			_ = os.Remove(path)
			return err
		}
	}
	if err := zw.Close(); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return err
	}
	return nil
}

var _ fs.DirEntry
