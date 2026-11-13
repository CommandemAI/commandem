package verifier

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// A killed verifier leaves polaris/verify-* branches behind (audit V5): Verify
// removes the ones older than a day and keeps a recent one.
func TestVerifySweepsStaleScratchBranches(t *testing.T) {
	fx := withFeature(t)
	old := time.Now().Add(-48 * time.Hour).UnixNano()
	fresh := time.Now().Add(-time.Hour).UnixNano()
	staleName := fmt.Sprintf("polaris/verify-base-%d-1-abcd", old)
	freshName := fmt.Sprintf("polaris/verify-work-%d-2-efgh", fresh)
	otherName := "polaris/someone-elses-lane"
	for _, n := range []string{staleName, freshName, otherName} {
		fixtureGit(t, fx.Dir, "branch", n, fx.Base)
	}
	b := commandCase(fx, hasFeature, false)
	Verify(context.Background(), b.Req, b.Deps)
	branches := fixtureGit(t, fx.Dir, "for-each-ref", "--format=%(refname:short)", "refs/heads/polaris/")
	if strings.Contains(branches, staleName) {
		t.Fatalf("stale scratch branch survived: %s", branches)
	}
	for _, keep := range []string{freshName, otherName} {
		if !strings.Contains(branches, keep) {
			t.Fatalf("%s was swept: %s", keep, branches)
		}
	}
}

// Both arms run with a pinned environment (audit V4).
func TestPinnedEnvironment(t *testing.T) {
	t.Setenv("GOFLAGS", "-mod=vendor")
	t.Setenv("GOENV", "/tmp/poisoned-go-env")
	t.Setenv("SECRET_TOKEN", "x")
	env := map[string]string{}
	for _, e := range pinnedEnv("/scratch/home", false) {
		k, v, _ := strings.Cut(e, "=")
		env[k] = v
	}
	if env["GOFLAGS"] != "" || env["GOENV"] != "off" || env["HOME"] != "/scratch/home" {
		t.Fatalf("not pinned: GOFLAGS=%q GOENV=%q HOME=%q", env["GOFLAGS"], env["GOENV"], env["HOME"])
	}
	if _, leaked := env["SECRET_TOKEN"]; leaked {
		t.Fatal("an unlisted variable leaked into the pinned environment")
	}
	if env["PATH"] == "" {
		t.Fatal("PATH lost")
	}
	real := map[string]string{}
	for _, e := range pinnedEnv("/scratch/home", true) {
		k, v, _ := strings.Cut(e, "=")
		real[k] = v
	}
	if real["HOME"] == "/scratch/home" {
		t.Fatal("RealHome did not keep the owner's HOME")
	}
}

// The record names the files overlaid on the base arm.
func TestRecordNamesOverlaidFiles(t *testing.T) {
	fx := newFixture(t, map[string]ffile{}).work(t, map[string]ffile{"check.py": f("import sys\nsys.exit(0)\n")})
	b := commandCase(fx, "python3 check.py", false)
	rec := Verify(context.Background(), b.Req, b.Deps)
	if len(rec.Arms) < 2 || strings.Join(rec.Arms[0].Overlaid, ",") != "check.py" || len(rec.Arms[1].Overlaid) != 0 {
		t.Fatalf("arms: %+v", rec.Arms)
	}
}
