package gates

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/buildslot"
	"github.com/CommandemAI/commandem/internal/checks"
)

// Collect resolves the real locations for a project and returns Newest.
func Collect(project, workDir string, report *checks.Report, now time.Time) []Gate {
	common := gitCommonDir(workDir)
	in := Inputs{
		Project:    project,
		Report:     report,
		NightlyDir: nightlyDir(),
		Roots:      append([]string{workDir}, worktreeDirs(common)...),
		Slot:       buildslot.ReadRecords(now.Add(-30 * 24 * time.Hour)),
	}
	if common != "" {
		in.HookDir = filepath.Join(common, "commandem-hook", "tested")
	}
	return Newest(in, now)
}

func nightlyDir() string {
	if d := os.Getenv("COMMANDEM_NIGHTLY_LOG_DIR"); d != "" {
		return d
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "Library", "Logs", "Commandem", "nightly")
}

// gitCommonDir finds the common git dir of workDir without a subprocess.
func gitCommonDir(workDir string) string {
	if workDir == "" {
		return ""
	}
	g := filepath.Join(workDir, ".git")
	st, err := os.Stat(g)
	if err != nil {
		return ""
	}
	if st.IsDir() {
		return g
	}
	b, err := os.ReadFile(g)
	if err != nil {
		return ""
	}
	gd, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir: ")
	if !ok {
		return ""
	}
	if c, err := os.ReadFile(filepath.Join(gd, "commondir")); err == nil {
		cd := strings.TrimSpace(string(c))
		if !filepath.IsAbs(cd) {
			cd = filepath.Join(gd, cd)
		}
		return filepath.Clean(cd)
	}
	return ""
}

// worktreeDirs lists linked worktree checkouts from <common>/worktrees/*/gitdir.
func worktreeDirs(common string) []string {
	if common == "" {
		return nil
	}
	ents, err := os.ReadDir(filepath.Join(common, "worktrees"))
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		if len(out) >= 64 {
			break
		}
		b, err := os.ReadFile(filepath.Join(common, "worktrees", e.Name(), "gitdir"))
		if err != nil {
			continue
		}
		out = append(out, filepath.Dir(strings.TrimSpace(string(b))))
	}
	return out
}
