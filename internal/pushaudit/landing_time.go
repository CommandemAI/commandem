package pushaudit

import (
	"context"
	"encoding/hex"
	"errors"
	"os/exec"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/safegit"
)

// ReadyBranch identifies an exact branch head with independently verified READY evidence.
type ReadyBranch struct {
	Branch  string
	SHA     string
	ReadyAt time.Time
}

// ReadyLanding measures the time to the first observed introduction of a verified
// head into origin/main. A fetch observation can lag the actual remote landing.
type ReadyLanding struct {
	Branch      string    `json:"branch"`
	ReadySHA    string    `json:"ready_sha"`
	ReadyAt     time.Time `json:"ready_at"`
	ObservedSHA string    `json:"observed_sha"`
	ObservedAt  time.Time `json:"observed_at"`
	Seconds     int64     `json:"seconds"`
	Source      string    `json:"source"`
	// PatchEquivalent is measurement evidence only, never exact-head landing proof.
	PatchEquivalent bool `json:"patch_equivalent,omitempty"`
}

// MeasureReadyLandings reads local reflog history without contacting the remote.
// It needs an observed predecessor without the READY head to prove a transition.
// Rewritten or cherry-picked heads without the original SHA in ancestry do not
// provide that proof.
func MeasureReadyLandings(repoDir string, ready []ReadyBranch) ([]ReadyLanding, error) {
	return measureReadyLandings(repoDir, ready, false)
}

// MeasureReadyLandingTiming includes patch-equivalent observations in timing
// reports. It leaves exact-head authorization to MeasureReadyLandings.
func MeasureReadyLandingTiming(repoDir string, ready []ReadyBranch) ([]ReadyLanding, error) {
	return measureReadyLandings(repoDir, ready, true)
}

func measureReadyLandings(repoDir string, ready []ReadyBranch, patchEquivalent bool) ([]ReadyLanding, error) {
	if len(ready) == 0 {
		return nil, nil
	}
	advances, _, err := reflogAdvances(repoDir, DefaultRemote, DefaultBranch)
	if err != nil {
		return nil, err
	}
	var samples []ReadyLanding
	for _, branch := range ready {
		if sample, ok := readyLanding(repoDir, branch, advances, patchEquivalent); ok {
			samples = append(samples, sample)
		}
	}
	return samples, nil
}

func readyLanding(repoDir string, branch ReadyBranch, advances []Advance, allowEquivalent bool) (ReadyLanding, bool) {
	if branch.Branch == "" || branch.ReadyAt.IsZero() || !validFullSHA(branch.SHA) || len(advances) < 2 {
		return ReadyLanding{}, false
	}
	// git log -g returns newest first. Work from a retained observation
	// preceding READY, so expired history cannot manufacture a sample.
	baseline := 0
	for baseline < len(advances) && !advances[baseline].Time.Before(branch.ReadyAt) {
		baseline++
	}
	if baseline == 0 || baseline == len(advances) {
		return ReadyLanding{}, false
	}

	var equivalent func(string) (present, known bool)
	if allowEquivalent {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		equivalent = readyPatchMatcher(ctx, repoDir, branch.SHA, advances[baseline].SHA)
	}
	contains := func(sha string) (present, patch, known bool) {
		if isAncestor(repoDir, branch.SHA, sha) {
			return true, false, true
		}
		if equivalent == nil {
			return false, false, true
		}
		present, known = equivalent(sha)
		return present, present, known
	}
	atLatest, _, latestKnown := contains(advances[0].SHA)
	beforeReady, _, beforeKnown := contains(advances[baseline].SHA)
	if !latestKnown || !beforeKnown || !atLatest || beforeReady {
		return ReadyLanding{}, false
	}
	for i := baseline - 1; i >= 0; i-- {
		advance := advances[i]
		present, patch, known := contains(advance.SHA)
		if !known {
			return ReadyLanding{}, false
		}
		if !present {
			continue
		}
		source := ""
		if advance.ByPush {
			source = "push"
		} else if strings.HasPrefix(advance.Subject, "fetch ") || strings.HasPrefix(advance.Subject, "pull ") {
			source = "fetch"
		}
		if source == "" {
			break
		}
		return ReadyLanding{
			Branch: branch.Branch, ReadySHA: branch.SHA, ReadyAt: branch.ReadyAt.UTC(),
			ObservedSHA: advance.SHA, ObservedAt: advance.Time.UTC(),
			Seconds: int64(advance.Time.Sub(branch.ReadyAt) / time.Second), Source: source,
			PatchEquivalent: patch,
		}, true
	}
	return ReadyLanding{}, false
}

// readyPatchMatcher pins the complete linear source range against the trunk
// observation before READY. Git's patch equivalence can ignore whitespace,
// so this evidence is only suitable for timing. Merge histories need ancestry
// evidence because cherry does not compare merge commits.
func readyPatchMatcher(ctx context.Context, repoDir, head, predecessor string) func(string) (present, known bool) {
	run := func(args ...string) (string, error) {
		cmd := safegit.Command(ctx, repoDir, args...)
		cmd.Env = append(cmd.Environ(), "GIT_NO_LAZY_FETCH=1")
		out, err := cmd.Output()
		return string(out), err
	}
	raw, err := run("merge-base", "--all", predecessor, head)
	bases := strings.Fields(raw)
	if err != nil || len(bases) != 1 || !validFullSHA(bases[0]) {
		return nil
	}
	base := bases[0]
	raw, err = run("rev-list", "--parents", base+".."+head)
	commits := strings.Split(strings.TrimSpace(raw), "\n")
	if err != nil || strings.TrimSpace(raw) == "" {
		return nil
	}
	for _, row := range commits {
		if len(strings.Fields(row)) != 2 {
			return nil
		}
	}

	// An equivalent patch can remain in reachable history after its
	// changes were reverted. Compare the exact tree entries touched by the
	// READY branch before treating an observation as a landing.
	diffFlags := []string{"--no-ext-diff", "--no-textconv", "--no-renames", "--ignore-submodules=none"}
	pathArgs := append([]string{"diff", "--name-only", "-z"}, diffFlags...)
	pathsRaw, err := run(append(pathArgs, base, head, "--")...)
	if err != nil || pathsRaw == "" || !strings.HasSuffix(pathsRaw, "\x00") {
		return nil
	}
	paths := strings.Split(strings.TrimSuffix(pathsRaw, "\x00"), "\x00")

	return func(observed string) (present, known bool) {
		raw, err := run("cherry", observed, head, base)
		if err != nil {
			return false, false
		}
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return false, true
		}
		for _, row := range strings.Split(raw, "\n") {
			fields := strings.Fields(row)
			if len(fields) != 2 || !validFullSHA(fields[1]) {
				return false, false
			}
			switch fields[0] {
			case "+":
				return false, true
			case "-":
			default:
				return false, false
			}
		}
		args := append([]string{"--literal-pathspecs", "diff", "--quiet"}, diffFlags...)
		args = append(args, head, observed, "--")
		_, err = run(append(args, paths...)...)
		if err == nil {
			return true, true
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return false, true
		}
		return false, false
	}
}

func validFullSHA(sha string) bool {
	if len(sha) != 40 && len(sha) != 64 {
		return false
	}
	_, err := hex.DecodeString(sha)
	return err == nil
}
