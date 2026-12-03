package screenshot

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeMachine struct {
	mu       sync.Mutex
	calls    []string
	defaults map[string]string
	mdfind   func(n int) ([]byte, error)
	mdutil   string
	n        int
}

func (f *fakeMachine) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, name)
	switch name {
	case "defaults":
		if v, ok := f.defaults[args[len(args)-1]]; ok {
			return []byte(v + "\n"), nil
		}
		return nil, errors.New("does not exist")
	case "mdfind":
		f.n++
		if f.mdfind != nil {
			return f.mdfind(f.n)
		}
		return nil, nil
	case "mdutil":
		return []byte(f.mdutil), nil
	}
	return nil, errors.New("unexpected " + name)
}

func (f *fakeMachine) count(name string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := 0
	for _, n := range f.calls {
		if n == name {
			c++
		}
	}
	return c
}

func (f *fakeMachine) total() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func baseConfig(f *fakeMachine, mode func() string, out *bytes.Buffer, onNew func(Shot)) WatchConfig {
	return WatchConfig{
		Run: f.Run, Mode: mode,
		Interval: 10 * time.Millisecond, SettingsEvery: 20 * time.Millisecond,
		SpotlightEvery: 10 * time.Millisecond, SpotlightTimeout: time.Second,
		Start: time.Now().Add(-time.Second), OnNew: onNew, Out: out, Label: "test",
	}
}

func TestWatchOffAtEntryTouchesNothing(t *testing.T) {
	f := &fakeMachine{}
	var out bytes.Buffer
	code := Watch(context.Background(), baseConfig(f, func() string { return ModeOff }, &out, func(Shot) { t.Fatal("announced") }))
	if code != 0 || f.total() != 0 || !strings.Contains(out.String(), "screenshot_sources") {
		t.Fatalf("code=%d calls=%v out=%q", code, f.calls, out.String())
	}
}

func TestWatchFolderOnlyNeverCallsSpotlight(t *testing.T) {
	d := t.TempDir()
	f := &fakeMachine{defaults: map[string]string{"location-screenshot": d}}
	var out bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	Watch(ctx, baseConfig(f, func() string { return SourceFolder }, &out, func(Shot) {}))
	if f.count("mdfind") != 0 || f.count("mdutil") != 0 {
		t.Fatalf("folder-only touched Spotlight: %v", f.calls)
	}
}

func TestWatchModeChangeToOffStopsAndSilencesSpotlight(t *testing.T) {
	d := t.TempDir()
	f := &fakeMachine{defaults: map[string]string{"location-screenshot": d}}
	var mode atomic.Value
	mode.Store(SourceBoth)
	var out bytes.Buffer
	done := make(chan int, 1)
	go func() {
		done <- Watch(context.Background(), baseConfig(f, func() string { return mode.Load().(string) }, &out, func(Shot) {}))
	}()
	for f.count("mdfind") == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	mode.Store(ModeOff)
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("code %d", code)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("watch did not stop after the preference became off")
	}
	after := f.count("mdfind")
	time.Sleep(60 * time.Millisecond)
	if f.count("mdfind") != after {
		t.Fatal("mdfind still running after off")
	}
	if !strings.Contains(out.String(), "turned off") {
		t.Fatalf("no off message: %q", out.String())
	}
}

func TestWatchModeChangeStartsAndStopsSpotlight(t *testing.T) {
	d := t.TempDir()
	f := &fakeMachine{defaults: map[string]string{"location-screenshot": d}}
	var mode atomic.Value
	mode.Store(SourceFolder)
	var out bytes.Buffer
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() {
		done <- Watch(ctx, baseConfig(f, func() string { return mode.Load().(string) }, &out, func(Shot) {}))
	}()
	time.Sleep(60 * time.Millisecond)
	if f.count("mdfind") != 0 {
		t.Fatal("spotlight ran in folder mode")
	}
	mode.Store(SourceBoth)
	for f.count("mdfind") == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-done
}

func TestWatchSpotlightOnlyBannerNamesNoFolder(t *testing.T) {
	d := t.TempDir()
	f := &fakeMachine{defaults: map[string]string{"location-screenshot": d}}
	var out bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	Watch(ctx, baseConfig(f, func() string { return SourceSpotlight }, &out, func(Shot) {}))
	if strings.Contains(out.String(), d) || !strings.Contains(out.String(), "Spotlight") {
		t.Fatalf("banner: %q", out.String())
	}
}

func TestWatchAnnouncesOnceAcrossBothSources(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("spotlight source is darwin-only")
	}
	d := t.TempDir()
	p := filepath.Join(d, "Screenshot 1.png")
	os.WriteFile(p, []byte("x"), 0o600)
	f := &fakeMachine{
		defaults: map[string]string{"location-screenshot": d},
		mdfind:   func(int) ([]byte, error) { return []byte(p + "\n"), nil },
	}
	var mu sync.Mutex
	var got []string
	var out bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	cfg := baseConfig(f, func() string { return SourceBoth }, &out, func(s Shot) { mu.Lock(); got = append(got, s.Path); mu.Unlock() })
	Watch(ctx, cfg)
	if len(got) != 1 {
		t.Fatalf("announced %d times: %v", len(got), got)
	}
}

func TestWatchTimeoutRecoversWithoutGivingUp(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("spotlight source is darwin-only")
	}
	d := t.TempDir()
	image := filepath.Join(d, "fixture.png")
	if err := os.WriteFile(image, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	f := &fakeMachine{
		defaults: map[string]string{"location-screenshot": d},
		mdfind: func(n int) ([]byte, error) {
			if n <= 2 {
				return nil, context.DeadlineExceeded
			}
			// Plant one delayed successful query beyond the fixture's old
			// outer budget, after two real transient errors.
			if n == 3 {
				time.Sleep(350 * time.Millisecond)
			}
			return []byte(image + "\n"), nil
		},
	}
	out := &bytes.Buffer{}
	start := time.Now()
	const deadline = 3 * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), deadline)
	defer cancel()
	var recovered Shot
	// Let only the recovered Spotlight result end a successful run. The
	// deadline is a failure bound, independent of the ticker period.
	Watch(ctx, baseConfig(f, func() string { return SourceSpotlight }, out, func(shot Shot) {
		recovered = shot
		cancel()
	}))
	s := out.String()
	if recovered.Path != image || recovered.Source != SourceSpotlight ||
		!strings.Contains(s, "will keep retrying") || !strings.Contains(s, "recovered") || strings.Contains(s, "unavailable") {
		t.Fatalf("a transient timeout must read as retrying then recovered (elapsed %s of %s deadline, mdfind calls=%d, load %s):\n%s",
			time.Since(start), deadline, f.count("mdfind"), loadAvg(), s)
	}
}

// loadAvg reports the 1-minute load average for failure messages.
func loadAvg() string {
	b, err := exec.Command("sysctl", "-n", "vm.loadavg").Output()
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(b))
}

func TestWatchMissingBinaryIsPermanentAndStopsRetrying(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("spotlight source is darwin-only")
	}
	d := t.TempDir()
	f := &fakeMachine{
		defaults: map[string]string{"location-screenshot": d},
		mdfind:   func(int) ([]byte, error) { return nil, exec.ErrNotFound },
	}
	var out bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	Watch(ctx, baseConfig(f, func() string { return SourceBoth }, &out, func(Shot) {}))
	if f.count("mdfind") != 1 || !strings.Contains(out.String(), "unavailable") {
		t.Fatalf("mdfind calls=%d out=%q", f.count("mdfind"), out.String())
	}
}

func TestSpotlightErrorKinds(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("darwin-only")
	}
	cases := []struct {
		name string
		ctx  func() (context.Context, context.CancelFunc)
		err  error
		want string
	}{
		{"missing", bg, exec.ErrNotFound, ErrKindMissing},
		{"timeout", func() (context.Context, context.CancelFunc) {
			return context.WithTimeout(context.Background(), time.Nanosecond)
		}, errors.New("signal: killed"), ErrKindTimeout},
		{"canceled", func() (context.Context, context.CancelFunc) {
			c, cancel := context.WithCancel(context.Background())
			cancel()
			return c, cancel
		}, errors.New("signal: killed"), ErrKindCanceled},
		{"failed", bg, errors.New("exit status 1"), ErrKindFailed},
	}
	for _, c := range cases {
		ctx, cancel := c.ctx()
		time.Sleep(time.Millisecond)
		_, err := SpotlightSince(ctx, func(context.Context, string, ...string) ([]byte, error) { return nil, c.err }, time.Now())
		cancel()
		if ErrorKind(err) != c.want || !errors.Is(err, ErrSpotlightUnavailable) {
			t.Errorf("%s: kind=%q err=%v", c.name, ErrorKind(err), err)
		}
	}
	if Permanent(&SpotlightError{Kind: ErrKindTimeout}) || !Permanent(&SpotlightError{Kind: ErrKindMissing}) {
		t.Error("only missing/unsupported are permanent")
	}
}

func bg() (context.Context, context.CancelFunc) { return context.WithCancel(context.Background()) }

func TestProbeIndexingAndEmptyNote(t *testing.T) {
	mk := func(out string, err error) Runner {
		return func(context.Context, string, ...string) ([]byte, error) { return []byte(out), err }
	}
	for out, want := range map[string]string{
		"/:\n\tIndexing enabled. \n":     IndexEnabled,
		"/:\n\tIndexing disabled.\n":     IndexDisabled,
		"Error: unknown indexing state.": IndexUnknown,
	} {
		if got := ProbeIndexing(context.Background(), mk(out, nil), "/x"); got != want {
			t.Errorf("%q -> %s want %s", out, got, want)
		}
	}
	if ProbeIndexing(context.Background(), mk("", errors.New("no mdutil")), "/x") != IndexUnknown {
		t.Error("failure must be unknown")
	}
	for _, st := range []string{IndexEnabled, IndexDisabled, IndexUnknown} {
		if !strings.Contains(EmptyNote(st), "Spotlight returned nothing") {
			t.Errorf("note for %s", st)
		}
	}
	if strings.Contains(EmptyNote(IndexEnabled), "no screenshots") {
		t.Error("an empty result must never read as 'no screenshots'")
	}
}

func TestParseMdfindLineEndingsAndSpaces(t *testing.T) {
	d := t.TempDir()
	lead := filepath.Join(d, " lead.png")
	trail := filepath.Join(d, "trail .png")
	os.WriteFile(lead, []byte("x"), 0o600)
	os.WriteFile(trail, []byte("x"), 0o600)
	got := parseMdfind([]byte(lead + "\r\n" + trail + "\n"))
	if len(got) != 2 || got[0].Path != lead || got[1].Path != trail {
		t.Fatalf("got %+v", got)
	}
}
