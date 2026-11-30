package aab

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/playstore/aabtest"
)

func TestReadVersionAndSigner(t *testing.T) {
	s := aabtest.NewSigner("upload")
	info, err := ReadBytes(aabtest.Build(s, "ai.commandem", 42, "1.2.0"))
	if err != nil {
		t.Fatal(err)
	}
	if info.VersionCode != 42 || info.VersionName != "1.2.0" || info.Package != "ai.commandem" {
		t.Fatalf("info: %+v", info)
	}
	if info.SigningSHA256 != s.SHA256() || len(info.SigningSHA1) != 59 {
		t.Fatalf("fingerprints: %+v want %s", info, s.SHA256())
	}
}

func TestReadCompiledOnlyVersionCode(t *testing.T) {
	s := aabtest.NewSigner("upload")
	b := aabtest.BuildManifest(s, aabtest.Manifest("ai.commandem", 300, "x", true))
	info, err := ReadBytes(b)
	if err != nil || info.VersionCode != 300 {
		t.Fatalf("%+v %v", info, err)
	}
}

func TestRefusesUnsignedAndNonBundle(t *testing.T) {
	if _, err := ReadBytes(aabtest.Build(nil, "p", 1, "v")); err == nil || !strings.Contains(err.Error(), "not signed") {
		t.Fatalf("unsigned: %v", err)
	}
	if _, err := ReadBytes([]byte("not a zip")); err == nil || !strings.Contains(err.Error(), "not a zip") {
		t.Fatalf("junk: %v", err)
	}
}

func TestNormalizeFingerprint(t *testing.T) {
	if NormalizeFingerprint("9A:60:6f") != NormalizeFingerprint(" 9a606F ") {
		t.Fatal("spellings differ")
	}
}
