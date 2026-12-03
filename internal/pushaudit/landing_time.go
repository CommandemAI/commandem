package pushaudit

import (
	"encoding/hex"
	"strings"
	"time"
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
}

// MeasureReadyLandings reads local reflog history without contacting the remote.
// It needs an observed predecessor without the READY head to prove a transition.
// Rewritten or cherry-picked heads without the original SHA in ancestry do not
// provide that proof.
func MeasureReadyLandings(repoDir string, ready []ReadyBranch) ([]ReadyLanding, error) {
	if len(ready) == 0 {
		return nil, nil
	}
	advances, _, err := reflogAdvances(repoDir, DefaultRemote, DefaultBranch)
	if err != nil {
		return nil, err
	}
	var samples []ReadyLanding
	for _, branch := range ready {
		if sample, ok := readyLanding(repoDir, branch, advances); ok {
			samples = append(samples, sample)
		}
	}
	return samples, nil
}

func readyLanding(repoDir string, branch ReadyBranch, advances []Advance) (ReadyLanding, bool) {
	if branch.Branch == "" || branch.ReadyAt.IsZero() || !validFullSHA(branch.SHA) || len(advances) < 2 ||
		!isAncestor(repoDir, branch.SHA, advances[0].SHA) {
		return ReadyLanding{}, false
	}
	// git log -g returns newest first. Work from a retained observation
	// preceding READY, so expired history cannot manufacture a sample.
	baseline := 0
	for baseline < len(advances) && !advances[baseline].Time.Before(branch.ReadyAt) {
		baseline++
	}
	if baseline == 0 || baseline == len(advances) || isAncestor(repoDir, branch.SHA, advances[baseline].SHA) {
		return ReadyLanding{}, false
	}
	for i := baseline - 1; i >= 0; i-- {
		advance := advances[i]
		if !isAncestor(repoDir, branch.SHA, advance.SHA) {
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
		}, true
	}
	return ReadyLanding{}, false
}

func validFullSHA(sha string) bool {
	if len(sha) != 40 && len(sha) != 64 {
		return false
	}
	_, err := hex.DecodeString(sha)
	return err == nil
}
