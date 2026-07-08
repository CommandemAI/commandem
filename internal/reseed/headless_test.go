package reseed

import (
	"context"
	"testing"
)

// The seeder's guard paths yield no seed and never panic: nil receiver, empty
// session id, empty working dir, and a session with no transcript on disk. (The
// full detect->distill->compose path needs a live on-device model + a real
// transcript, covered by the DroppedTurns/Distill/Compose unit tests and the
// autopilot loop test.)
func TestHeadlessSeederGuards(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	ctx := context.Background()

	var nilSeeder *HeadlessSeeder
	if nilSeeder.SeedForNextTurn(ctx, "x") != "" {
		t.Error("nil seeder should yield no seed")
	}

	s := NewHeadlessSeeder("/tmp/does-not-exist", "proj")
	if s.SeedForNextTurn(ctx, "") != "" {
		t.Error("empty session id should yield no seed")
	}
	if s.SeedForNextTurn(ctx, "nonexistent-session") != "" {
		t.Error("missing session transcript should yield no seed")
	}

	if NewHeadlessSeeder("", "proj").SeedForNextTurn(ctx, "s") != "" {
		t.Error("empty working dir should yield no seed")
	}
}
