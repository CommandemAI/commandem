// Package webshot renders a URL to a PNG via headless Chrome -- the load-bearing
// primitive of the visual-verify loop (roadmap phase 28): screenshot a running
// dev server, then judge the render against its design with `analyze --against`.
// It shells the browser already on the machine (no Puppeteer/Playwright dep),
// consistent with the commandem tool-shelling doctrine.
package webshot

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/CommandemAI/commandem/internal/tempclean"
)

// defaultTimeout bounds a capture when the caller's context has no deadline --
// headless Chrome can hang, and this must never wedge the loop.
const defaultTimeout = 30 * time.Second

// Options tunes the capture. Zero values are sensible defaults (1280x900, a
// short settle wait).
type Options struct {
	Width  int           // viewport width  (default 1280)
	Height int           // viewport height (default 900)
	Wait   time.Duration // settle time before the shot, for JS/fonts (default 800ms)
}

// Capture renders url to a PNG at outPath via headless Chrome. Returns a clear
// error when no browser is found (with the install/override hint) or the shot
// wasn't produced. A fresh temp user-data-dir is used so it never touches the
// user's real Chrome profile.
func Capture(ctx context.Context, url, outPath string, opts Options) error {
	if err := validateCaptureArgs(url, outPath); err != nil {
		return err
	}
	chrome, ok := ChromePath()
	if !ok {
		return errors.New("webshot: no headless browser found (install Google Chrome, or set COMMANDEM_CHROME to a chrome/chromium binary)")
	}
	if abs, err := filepath.Abs(outPath); err == nil {
		outPath = abs
	}

	udd, err := os.MkdirTemp("", "polaris-webshot")
	if err != nil {
		return fmt.Errorf("webshot: temp dir: %w", err)
	}
	defer os.RemoveAll(udd)

	// Bound the run: headless Chrome can hang, and it must never wedge the loop.
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultTimeout)
		defer cancel()
	}

	cloneDir := tempclean.CloneDir()
	cloneBefore := tempclean.Snapshot(cloneDir)
	cmd := exec.CommandContext(ctx, chrome, AdaptArgs(chrome, chromeArgs(url, outPath, udd, opts))...)
	// `--headless=new` writes the PNG and then often does NOT exit promptly (it
	// keeps child processes alive), so waiting on the process blocks for the full
	// timeout even though the shot is already done. Instead: start it, POLL for
	// the finished PNG, and kill Chrome the instant the file is complete.
	var buf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &buf, &buf
	cmd.WaitDelay = 3 * time.Second
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("webshot: start chrome: %w", err)
	}
	defer func() {
		// SIGTERM first so Chrome removes its own code_sign_clone; SIGKILL
		// only after the grace period. Then drop any clone this launch left.
		Stop(cmd, StopGrace, nil, nil)
		if MakesCodeSignClone(chrome) {
			tempclean.RemoveNew(cloneDir, cloneBefore)
		}
	}()

	poll := time.NewTicker(150 * time.Millisecond)
	defer poll.Stop()
	var lastSize int64 = -1
	for {
		select {
		case <-ctx.Done():
			if fi, err := os.Stat(outPath); err == nil && fi.Size() > 0 {
				return nil // shot landed right at the deadline
			}
			return fmt.Errorf("webshot: timed out capturing %s: %s", url, firstBytes(buf.Bytes(), 300))
		case <-poll.C:
			fi, err := os.Stat(outPath)
			if err != nil || fi.Size() == 0 {
				continue
			}
			// A stable non-empty size across two polls == the PNG is fully
			// written (Chrome writes it, then hangs), so it's safe to return.
			if fi.Size() == lastSize {
				return nil
			}
			lastSize = fi.Size()
		}
	}
}

// validateCaptureArgs is the pure precondition check Capture runs before it
// touches the filesystem or spawns Chrome. Factored out so it's testable
// without a browser.
func validateCaptureArgs(url, outPath string) error {
	if url == "" || outPath == "" {
		return errors.New("webshot: url and outPath are required")
	}
	return nil
}

// chromeArgs builds the headless-Chrome argv. Pure + tested. The
// user-data-dir isolates the run; virtual-time-budget gives the page a moment
// to settle (JS, web fonts) before the shot.
func chromeArgs(url, outPath, userDataDir string, opts Options) []string {
	w, h := opts.Width, opts.Height
	if w <= 0 {
		w = 1280
	}
	if h <= 0 {
		h = 900
	}
	wait := opts.Wait
	if wait <= 0 {
		wait = 800 * time.Millisecond
	}
	return []string{
		"--headless=new",
		"--disable-gpu",
		"--no-sandbox",            // required in many sandboxed/headless environments
		"--disable-dev-shm-usage", // avoid /dev/shm exhaustion on constrained hosts
		"--hide-scrollbars",
		"--no-first-run",
		"--no-default-browser-check",
		"--user-data-dir=" + userDataDir,
		fmt.Sprintf("--window-size=%d,%d", w, h),
		fmt.Sprintf("--virtual-time-budget=%d", wait.Milliseconds()),
		"--screenshot=" + outPath,
		url,
	}
}

// chromeAppPaths are the standard macOS app-bundle install locations,
// checked in order after the COMMANDEM_CHROME override and before a PATH
// lookup.
var chromeAppPaths = []string{
	"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
	"/Applications/Chromium.app/Contents/MacOS/Chromium",
	"/Applications/Google Chrome Canary.app/Contents/MacOS/Google Chrome Canary",
	"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
}

// chromePathNames are the binary names tried via PATH as the last resort.
var chromePathNames = []string{"google-chrome", "chromium", "chromium-browser", "chrome"}

// ChromePath locates a headless-capable browser: COMMANDEM_CHROME override, then
// an installed Playwright headless shell, then the standard macOS app
// locations, then PATH.
func ChromePath() (string, bool) {
	// A managed headless shell comes before the system app: it creates no
	// code_sign_clone (see browser.go). COMMANDEM_CHROME still wins.
	paths := append(managedHeadlessShells(userHome()), chromeAppPaths...)
	return findChrome(os.Getenv("COMMANDEM_CHROME"), paths, chromePathNames, exec.LookPath)
}

// findChrome is the pure search/fallback logic behind ChromePath: an
// explicit override (if it exists), then a fixed list of app-bundle
// locations, then a PATH lookup by name. Factored out of ChromePath so the
// fallback ordering is testable against fake paths and a stubbed PATH
// lookup, without depending on whether this machine actually has Chrome
// installed.
func findChrome(override string, appPaths, pathNames []string, lookPath func(string) (string, error)) (string, bool) {
	if override != "" && isExec(override) {
		return override, true
	}
	for _, c := range appPaths {
		if isExec(c) {
			return c, true
		}
	}
	for _, n := range pathNames {
		if p, err := lookPath(n); err == nil {
			return p, true
		}
	}
	return "", false
}

func isExec(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir()
}

func firstBytes(b []byte, n int) string {
	if len(b) > n {
		b = b[:n]
	}
	return string(b)
}
