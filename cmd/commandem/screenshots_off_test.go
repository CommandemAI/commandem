package main

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/CommandemAI/commandem/internal/screenshot"
)

// recordingRunner stands in for defaults/mdfind/mdutil and records every call,
// so these tests never reach the real machine.
type recordingRunner struct {
	mu    sync.Mutex
	calls []string
}

func (r *recordingRunner) run(_ context.Context, name string, args ...string) ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, name)
	return nil, errors.New("fake: no such thing")
}

func (r *recordingRunner) names() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return strings.Join(r.calls, ",")
}

func withScreenshotFakes(t *testing.T, mode string) *recordingRunner {
	t.Helper()
	r := &recordingRunner{}
	oldRun, oldMode := screenshotRun, screenshotModeFn
	screenshotRun = r.run
	screenshotModeFn = func() string { return mode }
	t.Cleanup(func() { screenshotRun, screenshotModeFn = oldRun, oldMode })
	t.Setenv("HOME", t.TempDir())
	return r
}

func TestScreenshotsOffWatchExitsAndTouchesNothing(t *testing.T) {
	r := withScreenshotFakes(t, screenshot.ModeOff)
	code, out := execVerb(t, "screenshots", "--watch")
	if code != 0 || !strings.Contains(out, "screenshot_sources") || !strings.Contains(out, "folder+spotlight") || strings.Contains(out, "watching") {
		t.Fatalf("off --watch: code=%d %q", code, out)
	}
	if r.names() != "" {
		t.Fatalf("off must run no command, ran: %s", r.names())
	}
}

func TestScreenshotsOffListingPrintsOffAndReadsNothing(t *testing.T) {
	r := withScreenshotFakes(t, screenshot.ModeOff)
	code, out := execVerb(t, "screenshots")
	if code != 0 || !strings.Contains(out, "detection is off") || !strings.Contains(out, "--folder") {
		t.Fatalf("listing: code=%d %q", code, out)
	}
	if r.names() != "" {
		t.Fatalf("plain listing under off ran commands: %s", r.names())
	}
	code, out = execVerb(t, "screenshots", "--json")
	if code != 0 || !strings.Contains(out, `"off": true`) || !strings.Contains(out, `"location": ""`) {
		t.Fatalf("json: code=%d %q", code, out)
	}
	if r.names() != "" {
		t.Fatalf("json listing under off ran commands: %s", r.names())
	}
}

func TestScreenshotsFolderFlagListsOnceWithoutSpotlightEvenWhenOff(t *testing.T) {
	r := withScreenshotFakes(t, screenshot.ModeOff)
	code, out := execVerb(t, "screenshots", "--folder")
	if code != 0 || strings.Contains(out, "detection is off") {
		t.Fatalf("--folder: code=%d %q", code, out)
	}
	if strings.Contains(r.names(), "mdfind") || strings.Contains(r.names(), "mdutil") {
		t.Fatalf("--folder used Spotlight: %s", r.names())
	}
	if !strings.Contains(r.names(), "defaults") {
		t.Fatalf("--folder should read the folder setting: %q", r.names())
	}
}

func TestScreenshotsSpotlightOnlyEmptyIsUnknownNotNone(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("Spotlight is darwin-only")
	}
	// A successful but empty mdfind in spotlight-only mode must not read as "none found".
	r := &recordingRunner{}
	oldRun, oldMode := screenshotRun, screenshotModeFn
	screenshotRun = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		r.run(ctx, name, args...)
		if name == "mdfind" {
			return nil, nil
		}
		return []byte("/:\n\tIndexing disabled.\n"), nil
	}
	screenshotModeFn = func() string { return screenshot.SourceSpotlight }
	t.Cleanup(func() { screenshotRun, screenshotModeFn = oldRun, oldMode })
	t.Setenv("HOME", t.TempDir())
	_, out := execVerb(t, "screenshots")
	if strings.Contains(out, "none found") || !strings.Contains(out, "unknown") || !strings.Contains(out, "indexing is off") {
		t.Fatalf("empty spotlight result misreported: %q", out)
	}
	_, js := execVerb(t, "screenshots", "--json")
	if !strings.Contains(js, `"result_unknown": true`) || !strings.Contains(js, `"spotlight_indexing": "disabled"`) {
		t.Fatalf("json: %s", js)
	}
}
