package landing

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/CommandemAI/commandem/internal/safegit"
)

var ErrCandidateConflict = errors.New("candidate conflicts with main")

type PreparedMerge struct {
	Base, Candidate, Tree string
}

// PrepareMergeTree reads pins and objects from primary, creates an independent
// scratch repository, and materializes the exact merge tree for the gate.
// It does not run hooks or change any primary refs, index, or worktree.
func PrepareMergeTree(ctx context.Context, primary, scratch, candidate string) (PreparedMerge, error) {
	if !filepath.IsAbs(primary) || !filepath.IsAbs(scratch) || !commitID.MatchString(candidate) {
		return PreparedMerge{}, errors.New("landing preparation requires absolute paths and a full commit ID")
	}
	readPrimary := func(args ...string) (string, error) {
		out, err := safegit.CommandWithoutInheritedGitEnv(ctx, primary, args...).Output()
		if err != nil {
			return "", fmt.Errorf("inspect primary Git state: %w", err)
		}
		return strings.TrimSpace(string(out)), nil
	}
	base, err := readPrimary("rev-parse", "--verify", "refs/heads/main^{commit}")
	if err != nil {
		return PreparedMerge{}, err
	}
	if !commitID.MatchString(base) || len(base) != len(candidate) {
		return PreparedMerge{}, errors.New("invalid primary or candidate object format")
	}
	resolved, err := readPrimary("rev-parse", "--verify", "--end-of-options", candidate+"^{commit}")
	if err != nil || resolved != candidate {
		return PreparedMerge{}, errors.New("landing candidate must name an existing commit directly")
	}
	objects, err := readPrimary("rev-parse", "--path-format=absolute", "--git-path", "objects")
	if err != nil {
		return PreparedMerge{}, err
	}
	if !filepath.IsAbs(objects) || strings.ContainsAny(objects, "\r\n\x00") {
		return PreparedMerge{}, errors.New("invalid primary Git objects directory")
	}
	objects, err = filepath.EvalSymlinks(objects)
	if err != nil {
		return PreparedMerge{}, fmt.Errorf("resolve primary Git objects directory: %w", err)
	}
	if err := os.Mkdir(scratch, 0700); err != nil {
		return PreparedMerge{}, fmt.Errorf("create new landing scratch repository: %w", err)
	}
	git, err := exec.LookPath("git")
	if err != nil {
		return PreparedMerge{}, err
	}
	runScratch := func(args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, git, args...)
		cmd.Dir = scratch
		cmd.Env = []string{
			"PATH=" + os.Getenv("PATH"), "HOME=" + scratch,
			"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull,
			"GIT_TERMINAL_PROMPT=0",
		}
		out, err := cmd.CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("scratch git %s: %w: %s", args[0], err, strings.TrimSpace(string(out)))
		}
		return strings.TrimSpace(string(out)), nil
	}
	format := "sha1"
	if len(base) == 64 {
		format = "sha256"
	}
	if _, err := runScratch("init", "-q", "--template=", "--object-format="+format); err != nil {
		return PreparedMerge{}, err
	}
	alternates := filepath.Join(scratch, ".git", "objects", "info", "alternates")
	if err := os.WriteFile(alternates, []byte(objects+"\n"), 0600); err != nil {
		return PreparedMerge{}, fmt.Errorf("record read source for scratch Git objects: %w", err)
	}
	subjects, err := runScratch("log", "--format=%s", base+".."+candidate)
	if err != nil {
		return PreparedMerge{}, err
	}
	for _, subject := range strings.Split(subjects, "\n") {
		if isWIPSubject(subject) {
			return PreparedMerge{}, errors.New("landing candidate contains a WIP commit")
		}
	}
	tree, err := runScratch("merge-tree", "--write-tree", base, candidate)
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return PreparedMerge{}, fmt.Errorf("%w: %v", ErrCandidateConflict, err)
		}
		return PreparedMerge{}, err
	}
	if !commitID.MatchString(tree) || len(tree) != len(base) {
		return PreparedMerge{}, errors.New("scratch Git did not return an exact merge tree")
	}
	if _, err := runScratch("read-tree", tree); err != nil {
		return PreparedMerge{}, err
	}
	if _, err := runScratch("checkout-index", "--all"); err != nil {
		return PreparedMerge{}, err
	}
	return PreparedMerge{Base: base, Candidate: candidate, Tree: tree}, nil
}

// isWIPSubject reports an unfinished-work subject: wip (any case, any
// punctuation after it) or a fixup!/squash!/amend! autosquash marker.
func isWIPSubject(subject string) bool {
	s := strings.ToLower(strings.TrimSpace(subject))
	for _, marker := range []string{"fixup!", "squash!", "amend!"} {
		if strings.HasPrefix(s, marker) {
			return true
		}
	}
	if !strings.HasPrefix(s, "wip") {
		return false
	}
	rest := s[3:]
	return rest == "" || !(rest[0] >= 'a' && rest[0] <= 'z' || rest[0] >= '0' && rest[0] <= '9')
}
