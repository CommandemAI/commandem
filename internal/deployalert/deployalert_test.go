package deployalert

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/support"
)

func home(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	t.Setenv("COMMANDEM_HOME", d)
	return d
}

func rcpt(project string, ago time.Duration, now time.Time, ok bool) Receipt {
	return Receipt{TS: now.Add(-ago).UTC().Format(time.RFC3339), Project: project, Version: "v1", OK: ok}
}

func TestFreshInstallBaselinesHistoryQuietThenAlertsNewFailureOnce(t *testing.T) {
	home(t)
	now := time.Now().UTC().Truncate(time.Second)
	old := rcpt("p", time.Hour, now, false)
	if got, err := Claim(ChannelDesktop, []Receipt{old}, now); err != nil || len(got) != 0 {
		t.Fatalf("existing failure on a fresh cursor must stay quiet: %v %v", got, err)
	}
	ok := rcpt("p", 0, now, true)
	if got, _ := Claim(ChannelDesktop, []Receipt{old, ok}, now); len(got) != 0 {
		t.Fatalf("a success must not alert: %v", got)
	}
	bad := rcpt("p", 0, now.Add(time.Second), false)
	bad.Forced = true
	got, _ := Claim(ChannelDesktop, []Receipt{old, ok, bad}, now.Add(time.Second))
	if len(got) != 1 || got[0].Key() != bad.Key() {
		t.Fatalf("a new (forced) failure must alert once: %v", got)
	}
	if got, _ := Claim(ChannelDesktop, []Receipt{old, ok, bad}, now.Add(2*time.Second)); len(got) != 0 {
		t.Fatalf("the same failure must not alert twice: %v", got)
	}
}

// A failure while no consumer runs alerts once on the next start (within 24h),
// and a failure older than the window does not.
func TestFailureDuringDowntimeAlertsOnceOnRestart(t *testing.T) {
	home(t)
	t0 := time.Now().UTC().Truncate(time.Second).Add(-10 * time.Hour)
	Claim(ChannelDesktop, nil, t0) // consumer ran once, then went down
	down := rcpt("api", 0, t0.Add(3*time.Hour), false)
	stale := rcpt("web", 0, t0.Add(-time.Hour), false) // before the baseline
	restart := t0.Add(9 * time.Hour)
	got, err := Claim(ChannelDesktop, []Receipt{stale, down}, restart)
	if err != nil || len(got) != 1 || got[0].Project != "api" {
		t.Fatalf("want exactly the downtime failure, got %v %v", got, err)
	}
	if again, _ := Claim(ChannelDesktop, []Receipt{stale, down}, restart.Add(time.Minute)); len(again) != 0 {
		t.Fatalf("a restart must not repeat it: %v", again)
	}
}

func TestFailureOlderThanCatchUpWindowStaysQuiet(t *testing.T) {
	home(t)
	t0 := time.Now().UTC().Truncate(time.Second).Add(-72 * time.Hour)
	Claim(ChannelDesktop, nil, t0)
	old := rcpt("api", 0, t0.Add(time.Hour), false) // 71h before "now"
	if got, _ := Claim(ChannelDesktop, []Receipt{old}, time.Now().UTC()); len(got) != 0 {
		t.Fatalf("older than 24h stays quiet: %v", got)
	}
}

// Stream, notify and daemon share the desktop channel: one banner. The phone
// has its own.
func TestTwoDesktopConsumersProduceOneAlertAndPhoneGetsItsOwn(t *testing.T) {
	home(t)
	now := time.Now().UTC().Truncate(time.Second)
	Claim(ChannelDesktop, nil, now)
	Claim(ChannelPhone, nil, now)
	bad := rcpt("api", 0, now.Add(time.Second), false)
	later := now.Add(2 * time.Second)
	a, _ := Claim(ChannelDesktop, []Receipt{bad}, later) // e.g. the app stream
	b, _ := Claim(ChannelDesktop, []Receipt{bad}, later) // e.g. daemon --notify
	if len(a)+len(b) != 1 {
		t.Fatalf("two desktop consumers must yield one alert, got %d and %d", len(a), len(b))
	}
	if p, _ := Claim(ChannelPhone, []Receipt{bad}, later); len(p) != 1 {
		t.Fatalf("the phone channel gets its own alert: %v", p)
	}
}

// A binary swap restarts the consumer with no memory; the cursor on disk keeps
// the claim, so nothing is lost and nothing repeats.
func TestBinarySwapNeitherLosesNorRepeats(t *testing.T) {
	home(t)
	now := time.Now().UTC().Truncate(time.Second)
	Claim(ChannelDesktop, nil, now)
	bad := rcpt("api", 0, now.Add(time.Second), false)
	if got, _ := Claim(ChannelDesktop, []Receipt{bad}, now.Add(2*time.Second)); len(got) != 1 {
		t.Fatalf("first run alerts: %v", got)
	}
	// "swap": brand-new Poller / process, same files.
	if got, _ := Claim(ChannelDesktop, []Receipt{bad}, now.Add(time.Minute)); len(got) != 0 {
		t.Fatalf("after a swap the claimed failure must not repeat: %v", got)
	}
	late := rcpt("api", 0, now.Add(90*time.Second), false)
	if got, _ := Claim(ChannelDesktop, []Receipt{bad, late}, now.Add(2*time.Minute)); len(got) != 1 {
		t.Fatalf("a failure recorded across the swap must still alert once: %v", got)
	}
}

func TestCorruptCursorIsQuarantinedAndRebaselinesQuietly(t *testing.T) {
	d := home(t)
	path := filepath.Join(d, "deploy_alerts.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	old := rcpt("p", time.Hour, now, false)
	if got, err := Claim(ChannelDesktop, []Receipt{old}, now); err != nil || len(got) != 0 {
		t.Fatalf("corrupt cursor must not re-alert history: %v %v", got, err)
	}
	if _, err := os.Stat(path + ".corrupt"); err != nil {
		t.Fatalf("corrupt bytes must be quarantined: %v", err)
	}
}

func TestNewerSchemaCursorIsNeverRewritten(t *testing.T) {
	d := home(t)
	path := filepath.Join(d, "deploy_alerts.json")
	body, _ := json.Marshal(map[string]any{"schema_version": 99, "channels": map[string]any{}})
	os.WriteFile(path, body, 0o644)
	now := time.Now().UTC()
	if got, err := Claim(ChannelDesktop, []Receipt{rcpt("p", 0, now, false)}, now); err != ErrNewerCursor || len(got) != 0 {
		t.Fatalf("want ErrNewerCursor and no alerts, got %v %v", got, err)
	}
	after, _ := os.ReadFile(path)
	if string(after) != string(body) {
		t.Fatal("a newer-schema cursor must be left untouched")
	}
}

func TestPollerSkipsReadWhenFileUnchanged(t *testing.T) {
	d := home(t)
	path := filepath.Join(d, "deploys.jsonl")
	now := time.Now().UTC().Truncate(time.Second)
	p := &Poller{Channel: ChannelDesktop}
	p.Next(now) // no file yet: baseline-creating poll
	line, _ := json.Marshal(rcpt("api", 0, now.Add(time.Second), false))
	os.WriteFile(path, append(line, '\n'), 0o644)
	if got := p.Next(now.Add(2 * time.Second)); len(got) != 1 {
		t.Fatalf("new failure after the first poll alerts: %v", got)
	}
	// Unchanged size+mtime: no read, no claim, nothing returned.
	if got := p.Next(now.Add(3 * time.Second)); got != nil {
		t.Fatalf("unchanged file must be skipped: %v", got)
	}
	_ = support.Dir
}

func TestParseSkipsMalformed(t *testing.T) {
	got := Parse([]byte("{\"ts\":\"t\",\"project\":\"p\",\"ok\":false}\nnot json\n{\"project\":\"\"}\n"))
	if len(got) != 1 || got[0].OK {
		t.Fatalf("got %+v", got)
	}
}

// A banner that failed to send must not burn the claim: Release returns the
// receipt to the channel so the next poll alerts again.
func TestReleaseLetsAFailedSendRetry(t *testing.T) {
	d := home(t)
	now := time.Now().UTC().Truncate(time.Second)
	p := &Poller{Channel: ChannelDesktop}
	p.Next(now)
	bad := rcpt("api", 0, now.Add(time.Second), false)
	line, _ := json.Marshal(bad)
	os.WriteFile(filepath.Join(d, "deploys.jsonl"), append(line, '\n'), 0o644)
	got := p.Next(now.Add(2 * time.Second))
	if len(got) != 1 {
		t.Fatalf("claim: %v", got)
	}
	if err := Release(ChannelDesktop, got[0]); err != nil {
		t.Fatal(err)
	}
	p.Forget() // re-read next tick even though the file is unchanged
	if again := p.Next(now.Add(3 * time.Second)); len(again) != 1 {
		t.Fatalf("a released receipt must alert again: %v", again)
	}
	if more := p.Next(now.Add(4 * time.Second)); len(more) != 0 {
		t.Fatalf("and then only once: %v", more)
	}
}
