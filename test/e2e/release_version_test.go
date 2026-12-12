package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The release version scheme (release/version.env + scripts/release-version.sh):
// the marketing version is a single constant, and Sparkle orders updates by the
// build number (CFBundleVersion = total commit count). These prove the ordering
// rather than the formatting: 1.0.0-beta.1 must sort above a 1.1.0 build and
// above every developer build, and a later build must sort above an earlier one.

func releaseVersionScript(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func runReleaseVersion(t *testing.T, script, envFile string, args ...string) string {
	t.Helper()
	cmd := exec.Command("bash", append([]string{script}, args...)...)
	cmd.Env = append(os.Environ(), "COMMANDEM_VERSION_ENV="+envFile)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("release-version %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestReleaseVersionBetaOrdersAboveBuildsOf110(t *testing.T) {
	t.Parallel()
	root := releaseVersionScript(t)
	script := filepath.Join(root, "scripts", "release-version.sh")
	envFile := filepath.Join(root, "release", "version.env")

	envData, err := os.ReadFile(envFile)
	if err != nil {
		t.Fatal(err)
	}
	want := ""
	for _, line := range strings.Split(string(envData), "\n") {
		if v, ok := strings.CutPrefix(line, "MARKETING_VERSION="); ok {
			want = strings.TrimSpace(v)
		}
	}
	if want == "" {
		t.Fatal("release/version.env has no MARKETING_VERSION")
	}
	if v := runReleaseVersion(t, script, envFile, "--version"); v != want {
		t.Fatalf("marketing version = %q, want %s (release/version.env)", v, want)
	}

	// A fixture repo shaped like ours: a tag, then more commits. Sparkle's
	// ordering key is an integer compare of CFBundleVersion.
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(script)
	if err != nil {
		t.Fatal(err)
	}
	fixtureScript := filepath.Join(repo, "scripts", "release-version.sh")
	if err := os.WriteFile(fixtureScript, data, 0o755); err != nil {
		t.Fatal(err)
	}
	releaseGit(t, repo, "init", "-q")
	releaseGit(t, repo, "config", "user.email", "t@example.invalid")
	releaseGit(t, repo, "config", "user.name", "t")
	for _, f := range []string{"a", "b", "c"} {
		releaseCommit(t, repo, f+".txt", "chore: "+f)
	}
	releaseGit(t, repo, "tag", "v1.1.0")
	for _, f := range []string{"d", "e"} {
		releaseCommit(t, repo, f+".txt", "feat: "+f)
	}
	buildAt := func(ref string) int {
		n, err := strconv.Atoi(runReleaseVersion(t, fixtureScript, envFile, "--build", ref))
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	tagBuild, headBuild := buildAt("v1.1.0"), buildAt("HEAD")
	// build.sh's developer stamp: commits since the nearest tag.
	devStamp, _ := strconv.Atoi(strings.TrimSpace(releaseGit(t, repo, "rev-list", "--count", "v1.1.0..HEAD")))
	if headBuild <= tagBuild {
		t.Fatalf("beta build %d must sort above the 1.1.0 build %d", headBuild, tagBuild)
	}
	if headBuild <= devStamp {
		t.Fatalf("beta build %d must sort above a developer build stamped %d", headBuild, devStamp)
	}
	releaseCommit(t, repo, "f.txt", "fix: f")
	if next := buildAt("HEAD"); next <= headBuild {
		t.Fatalf("a later build %d must sort above the earlier %d", next, headBuild)
	}

	// The real repo, when it has the tag and full history: same property.
	if err := exec.Command("git", "-C", root, "rev-parse", "-q", "--verify", "v1.1.0").Run(); err == nil {
		if out, _ := exec.Command("git", "-C", root, "rev-parse", "--is-shallow-repository").Output(); strings.TrimSpace(string(out)) == "false" {
			real := runReleaseVersion(t, script, envFile)
			f := strings.Fields(real)
			if len(f) != 2 {
				t.Fatalf("release-version output %q, want \"<version> <build>\"", real)
			}
			head, _ := strconv.Atoi(f[1])
			old, _ := strconv.Atoi(runReleaseVersion(t, script, envFile, "--build", "v1.1.0"))
			if head <= old {
				t.Fatalf("real repo: beta build %d must exceed v1.1.0 build %d", head, old)
			}
		}
	}
}

func TestReleaseVersionRejectsAMalformedConstant(t *testing.T) {
	t.Parallel()
	root := releaseVersionScript(t)
	bad := filepath.Join(t.TempDir(), "version.env")
	writeF(t, bad, "MARKETING_VERSION=beta one\n")
	cmd := exec.Command("bash", filepath.Join(root, "scripts", "release-version.sh"), "--version")
	cmd.Env = append(os.Environ(), "COMMANDEM_VERSION_ENV="+bad)
	if out, err := cmd.CombinedOutput(); err == nil {
		t.Fatalf("a malformed MARKETING_VERSION was accepted: %s", out)
	}
}
