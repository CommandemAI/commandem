// Package squadfanout validates a squadron's explicit slice plan and checks it
// against the same committed main snapshot before any worker can be dispatched.
package squadfanout

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/planfresh"
	"github.com/CommandemAI/commandem/internal/privacyrecovery"
	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/teambrief"
	"github.com/CommandemAI/commandem/internal/workbenchlane"
)

const (
	SchemaVersion = 1
	MaxLoad       = 40
	maxPlanBytes  = 256 << 10
)

var identifier = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

type Plan struct {
	SchemaVersion int     `json:"schema_version"`
	Title         string  `json:"title"`
	Mission       string  `json:"mission"`
	Slices        []Slice `json:"slices"`
}

type Slice struct {
	ID        string    `json:"id"`
	Provider  string    `json:"provider"`
	Objective string    `json:"objective"`
	Paths     []string  `json:"paths"`
	Verify    string    `json:"verify"`
	Freshness Freshness `json:"freshness"`
}

type Freshness struct {
	Commit string   `json:"commit,omitempty"`
	Paths  []string `json:"paths,omitempty"`
}

func Read(r io.Reader) (Plan, error) {
	var doc Plan
	data, err := io.ReadAll(io.LimitReader(r, maxPlanBytes+1))
	if err != nil {
		return doc, err
	}
	if len(data) > maxPlanBytes {
		return doc, fmt.Errorf("slice plan exceeds %d bytes", maxPlanBytes)
	}
	if err := privacyrecovery.DecodeStrictJSON(data, &doc); err != nil {
		return doc, errors.New("invalid slice plan JSON (unknown or duplicate keys are not accepted)")
	}
	return doc, nil
}

// Validate refuses ambiguous scope and checks provider capacity before Git IO.
func (p Plan) Validate(pool int) error {
	if p.SchemaVersion != SchemaVersion || len(p.Slices) == 0 || len(p.Slices) >= squadron.MaxMembers {
		return fmt.Errorf("slice plan needs schema_version %d and 1 to %d slices", SchemaVersion, squadron.MaxMembers-1)
	}
	if !oneLine(p.Title, teambrief.MaxItemChars) || strings.TrimSpace(p.Mission) == "" {
		return errors.New("slice plan requires a one-line title and a Mission")
	}
	ids := make(map[string]bool, len(p.Slices))
	counts := make(map[string]int)
	type claim struct{ owner, path string }
	var claimed []claim
	for _, s := range p.Slices {
		if !identifier.MatchString(s.ID) || len(s.ID) > 80 || s.ID == "launcher" || ids[s.ID] {
			return fmt.Errorf("slice ID %q is invalid, duplicated, or reserved for the launcher", s.ID)
		}
		ids[s.ID] = true
		if !identifier.MatchString(s.Provider) || len(s.Provider) > 80 {
			return fmt.Errorf("slice %s requires a provider slug", s.ID)
		}
		counts[s.Provider]++
		if capacity := workbenchlane.PoolSize(s.Provider, pool); counts[s.Provider] > capacity {
			return fmt.Errorf("provider %s capacity is %d slices", s.Provider, capacity)
		}
		// The lease and squadron both display the objective as their task line.
		if !oneLine(s.Objective, 200) || !oneLine(s.Verify, teambrief.MaxItemChars) {
			return fmt.Errorf("slice %s requires a one-line objective and verify command", s.ID)
		}
		if len(s.Paths) == 0 || len(s.Paths) > teambrief.MaxListItems {
			return fmt.Errorf("slice %s needs 1 to %d scope paths", s.ID, teambrief.MaxListItems)
		}
		for _, raw := range s.Paths {
			if !scopePath(raw) {
				return fmt.Errorf("slice %s has an invalid repo-relative path %q", s.ID, raw)
			}
			// Portable case-folding is conservative on case-sensitive Git
			// filesystems and catches aliases on default macOS and Windows.
			key := strings.ToLower(raw)
			for _, c := range claimed {
				if c.owner != s.ID && pathOverlap(c.path, key) {
					return fmt.Errorf("scope overlap between slices %s and %s at %q and %q", c.owner, s.ID, c.path, raw)
				}
			}
			claimed = append(claimed, claim{s.ID, key})
		}
		if (s.Freshness.Commit == "") == (len(s.Freshness.Paths) == 0) {
			return fmt.Errorf("slice %s requires either a freshness commit or landing-marker paths", s.ID)
		}
	}
	return nil
}

func oneLine(s string, cap int) bool {
	return strings.TrimSpace(s) != "" && utf8.RuneCountInString(s) <= cap && !strings.ContainsFunc(s, unicode.IsControl)
}

func scopePath(s string) bool {
	if !fs.ValidPath(s) || s == "." || strings.ContainsAny(s, `\:`) || !oneLine(s, teambrief.MaxItemChars) {
		return false
	}
	for _, component := range strings.Split(s, "/") {
		if strings.EqualFold(component, ".git") {
			return false
		}
	}
	return true
}

func pathOverlap(a, b string) bool {
	return a == b || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/")
}

// CheckFresh returns the one main commit used for every slice. It reports each
// already-landed slice in plan order before refusing the entire plan.
func (p Plan) CheckFresh(ctx context.Context, repo string) (string, error) {
	var base string
	var rejected []error
	for _, s := range p.Slices {
		result, err := planfresh.Check(ctx, repo, planfresh.Slice{Commit: s.Freshness.Commit, Paths: s.Freshness.Paths})
		if err != nil {
			rejected = append(rejected, fmt.Errorf("slice %s freshness: %w", s.ID, err))
			continue
		}
		if base == "" {
			base = result.BaseCommit
		}
		if result.BaseCommit != base {
			return "", errors.New("main moved during the freshness checks; rerun the fanout")
		}
		if result.Status == planfresh.AlreadyLanded {
			reason := "landing markers already exist"
			if result.MatchingCommit != "" {
				reason = "equivalent patch reached main as " + result.MatchingCommit
			} else if s.Freshness.Commit != "" {
				reason = "slice commit is reachable from main"
			}
			rejected = append(rejected, fmt.Errorf("slice %s already_landed at %s: %s", s.ID, base, reason))
		}
	}
	return base, errors.Join(rejected...)
}
