package workbench

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDecideReservationExpiry(t *testing.T) {
	now := time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC)
	mk := func(age time.Duration) Reservation {
		return Reservation{Slot: "claude-1", PID: 99999, OwnerKnown: true, At: now.Add(-age)}
	}
	cases := []struct {
		name           string
		age            time.Duration
		clean, atTrunk bool
		alive          bool
		want           ReservationVerdict
	}{
		{"fresh, owner alive", time.Minute, true, true, true, ReservationLive},
		{"owner dead but inside grace", 30 * time.Second, true, true, false, ReservationLive},
		{"owner dead after grace (a)", 3 * time.Minute, true, true, false, ReservationExpired},
		{"owner alive, after TTL (b)", 31 * time.Minute, true, true, true, ReservationExpired},
		{"owner alive, before TTL", 29 * time.Minute, true, true, true, ReservationLive},
		{"dirty tree drops it (c)", time.Minute, false, true, true, ReservationWork},
		{"commits ahead drops it (c)", time.Minute, true, false, true, ReservationWork},
		{"dead owner but dirty is work, not expiry", 5 * time.Minute, false, true, false, ReservationWork},
	}
	// Unknown owner (fallback to the exiting take process): grace never applies.
	unk := Reservation{Slot: "claude-1", PID: 99999, At: now.Add(-10 * time.Minute)}
	if v, why := DecideReservation(unk, true, true, false, now, ReservationTTL, ReservationGrace); v != ReservationLive {
		t.Errorf("unknown owner must hold until TTL, got %v (%s)", v, why)
	}
	unk.At = now.Add(-31 * time.Minute)
	if v, _ := DecideReservation(unk, true, true, false, now, ReservationTTL, ReservationGrace); v != ReservationExpired {
		t.Errorf("unknown owner must expire at TTL, got %v", v)
	}
	if v, _ := DecideReservation(unk, false, true, false, now, ReservationTTL, ReservationGrace); v != ReservationWork {
		t.Errorf("work must drop an unknown-owner reservation, got %v", v)
	}
	for _, c := range cases {
		got, why := DecideReservation(mk(c.age), c.clean, c.atTrunk, c.alive, now, ReservationTTL, ReservationGrace)
		if got != c.want {
			t.Errorf("%s: got %v (%s) want %v", c.name, got, why, c.want)
		}
	}
}

func TestOwnerAliveDeadPID(t *testing.T) {
	if OwnerAlive(Reservation{PID: 2147483000}) {
		t.Fatal("nonexistent pid reported alive")
	}
	start := ProcessStart(os.Getpid())
	if start == "" {
		t.Skip("ps is unavailable (sandboxed lane); own-pid and pid-reuse checks need it")
	}
	self := Reservation{PID: os.Getpid(), PIDStart: start}
	if !OwnerAlive(self) {
		t.Fatal("own pid reported dead")
	}
	self.PIDStart = "Thu Jan  1 00:00:00 1970"
	if OwnerAlive(self) {
		t.Fatal("pid reuse (different start time) must not count as alive")
	}
}

func TestReservationsStoreRoundTripCorruptAndNewer(t *testing.T) {
	dir := t.TempDir()
	s := Reservations{Path: filepath.Join(dir, "r", "p.json")}
	if rs, _, err := s.Load(); err != nil || len(rs) != 0 {
		t.Fatalf("missing file: %v %v", rs, err)
	}
	want := []Reservation{{Slot: "claude-1", PID: 5, At: time.Now().UTC().Truncate(time.Second)}}
	if err := s.Save(want); err != nil {
		t.Fatal(err)
	}
	got, _, err := s.Load()
	if err != nil || len(got) != 1 || got[0].Slot != "claude-1" {
		t.Fatalf("round trip: %v %v", got, err)
	}
	if err := s.Clear("claude-1"); err != nil {
		t.Fatal(err)
	}
	if got, _, _ = s.Load(); len(got) != 0 {
		t.Fatalf("clear left %v", got)
	}

	// Corrupt: quarantined, read as empty, original bytes kept.
	if err := os.WriteFile(s.Path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, _, err = s.Load(); err != nil || len(got) != 0 {
		t.Fatalf("corrupt: %v %v", got, err)
	}
	if b, err := os.ReadFile(s.Path + ".corrupt"); err != nil || string(b) != "{not json" {
		t.Fatalf("not quarantined: %v %q", err, b)
	}

	// Newer schema: refused, never rewritten.
	newer := `{"schema":99,"reservations":[]}`
	if err := os.WriteFile(s.Path, []byte(newer), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Load(); err == nil {
		t.Fatal("newer schema must be refused")
	}
	if err := s.Save(want); err == nil {
		t.Fatal("save over a newer schema must be refused")
	}
	if b, _ := os.ReadFile(s.Path); string(b) != newer {
		t.Fatalf("newer file was rewritten: %s", b)
	}
}

func TestWithLockFailsClosedAfterBoundedWait(t *testing.T) {
	s := Reservations{Path: filepath.Join(t.TempDir(), "p.json")}
	entered := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- s.WithLock(time.Second, func() error { close(entered); <-release; return nil })
	}()
	<-entered
	start := time.Now()
	err := s.WithLock(200*time.Millisecond, func() error { t.Error("ran without the lock"); return nil })
	if err == nil || time.Since(start) < 150*time.Millisecond {
		t.Fatalf("want bounded refusal, got %v after %s", err, time.Since(start))
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestMatchesAgentProcess(t *testing.T) {
	cases := []struct {
		comm, args string
		want       bool
	}{
		{"claude", "claude --dangerously-skip-permissions --resume x", true}, // observed here
		{"codex", "codex exec --json -", true},                               // observed here
		{"codex-code-mode-host", "codex-code-mode-host --socket s", true},    // observed helper
		{"/opt/x/claude/versions/2.1.263", "/opt/x/claude/versions/2.1.263 -p hi", true},
		{"2.1.263", "/home/u/.local/share/claude/versions/2.1.263 --print", true},
		{"node", "node /usr/lib/node_modules/@openai/codex/bin/codex.js exec", true}, // wrapper
		{"node", "node /usr/lib/node_modules/@google/gemini-cli/dist/index.js", true},
		{"node", "node /app/server.js --name claude-notes", false},
		{"zsh", "-zsh", false},
		{"commandem", "commandem workbench take claude Commandem", false},
		{"bash", "/bin/bash -c claude", false},
	}
	for _, c := range cases {
		if got := MatchesAgentProcess(c.comm, c.args); got != c.want {
			t.Errorf("%q / %q: got %v want %v", c.comm, c.args, got, c.want)
		}
	}
}
