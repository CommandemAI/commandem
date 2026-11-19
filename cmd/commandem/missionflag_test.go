package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

const missionFlagFixtureManifest = `name = "MissionFlag Fixture"
[[mission]]
id = "m-1234abcd"
title = "Review source"
status = "now"
`

func missionFlagFixtureDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, registry.ManifestName), []byte(missionFlagFixtureManifest), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestResolveMissionRefFlagEmptyIsNoOp(t *testing.T) {
	dir := missionFlagFixtureDir(t)
	got, err := resolveMissionRefFlag("", "MissionFlag Fixture", dir)
	if err != nil || got != "" {
		t.Fatalf("empty --mission should be a no-op: got %q err %v", got, err)
	}
}

func TestResolveMissionRefFlagCanonicalizesAndAcceptsLegacyAlias(t *testing.T) {
	dir := missionFlagFixtureDir(t)
	got, err := resolveMissionRefFlag("MissionFlag Fixture@m-1234abcd", "MissionFlag Fixture", dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want := "MissionFlag Fixture@m-1234abcd"; got != want {
		t.Errorf("canonical ref = %q, want %q", got, want)
	}

	// The legacy Project#N alias resolves to the SAME canonical durable id.
	gotLegacy, err := resolveMissionRefFlag("MissionFlag Fixture#1", "MissionFlag Fixture", dir)
	if err != nil {
		t.Fatalf("unexpected error on legacy alias: %v", err)
	}
	if gotLegacy != got {
		t.Errorf("legacy alias canonicalized to %q, want %q (same as the durable form)", gotLegacy, got)
	}
}

func TestResolveMissionRefFlagRefusesWrongProject(t *testing.T) {
	dir := missionFlagFixtureDir(t)
	if _, err := resolveMissionRefFlag("OtherProject@m-1234abcd", "MissionFlag Fixture", dir); err == nil {
		t.Fatal("expected a refusal for a reference naming a different project")
	}
}

func TestResolveMissionRefFlagRefusesDanglingMission(t *testing.T) {
	dir := missionFlagFixtureDir(t)
	if _, err := resolveMissionRefFlag("MissionFlag Fixture@m-ffffffff", "MissionFlag Fixture", dir); err == nil {
		t.Fatal("expected a refusal for a Mission id that does not resolve in the target project's roadmap")
	}
}

func TestResolveMissionRefFlagRefusesMalformedRef(t *testing.T) {
	dir := missionFlagFixtureDir(t)
	if _, err := resolveMissionRefFlag("not-a-ref", "MissionFlag Fixture", dir); err == nil {
		t.Fatal("expected a refusal for a malformed --mission value")
	}
	// A bare "m-xxxxxxxx" shorthand with no project prefix is deliberately
	// NOT accepted (no existing helper resolves it against an implicit
	// project; see resolveMissionRefFlag's doc comment).
	if _, err := resolveMissionRefFlag("m-1234abcd", "MissionFlag Fixture", dir); err == nil {
		t.Fatal("expected a refusal for a bare Mission-id shorthand with no project prefix")
	}
}
