package tokens

// Attribution of a recorded working directory to a registered project.
//
// A transcript records the cwd it ran in, which is frequently NOT a registered
// project's own directory: agents work in workbenches (git worktrees under a
// sibling `worktrees/` dir), and many of those are pruned later. The rules, in
// order, each stated so a reader can predict the outcome:
//
//  1. A path that exists and sits inside a git work tree resolves to that
//     repository's COMMON git dir (shared by every worktree of one repo) and
//     matches the registered project whose own working dir has the same common
//     dir. Registered workbench lanes never act as the base.
//  2. A path that no longer exists (or is not in git) matches the longest
//     registered working dir that contains it; a registered lane normalises to
//     its base project by the shared dash-prefix rule (workbenchlane.BaseOf).
//  3. A PRUNED workbench path of the exact shape
//     <parent of project dir>/worktrees/<slug(project)>-<agent>[/...] belongs to
//     that project, but only when exactly ONE registered project's slug is a
//     dash-prefix of the directory name. Two candidates (Commandem and
//     Commandem-site both prefixing "commandem-site-x") are ambiguous and are
//     NOT guessed.
//  4. Everything else is unattributed, with the reason recorded.
//
// Nothing is ever dropped or assigned by a fuzzy match: unattributed usage is
// reported with its reason and its top working directories.

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/CommandemAI/commandem/internal/workbenchlane"
)

// Attribution reasons (wire strings).
const (
	ReasonAmbiguousRepo  = "git repository matches more than one registered project"
	ReasonNoCwd          = "no working directory recorded"
	ReasonOutside        = "working directory is outside every registered project"
	ReasonRepoNotReg     = "git repository is not a registered project"
	ReasonAmbiguousLane  = "pruned workbench name matches more than one registered project"
	ReasonGeminiUnmapped = "gemini project directory maps to no registered project"
)

// Attribution methods (wire strings).
const (
	MethodGitCommonDir    = "git_common_dir"
	MethodRegistry        = "registry_working_dir"
	MethodPrunedWorkbench = "pruned_workbench_name"
	MethodGeminiMapped    = "gemini_project_dir"
	MethodTranscriptDir   = "transcript_dir"
)

// ArchiveProject is one registered project as the resolver needs it.
type ArchiveProject struct {
	Name       string
	WorkingDir string
	Tags       []string
}

type attrResult struct {
	Project string // empty => unattributed
	Reason  string
	Method  string // how an attributed result was decided
}

type attrResolver struct {
	projects []ArchiveProject
	lane     map[string]bool   // project name -> is a workbench lane
	base     map[string]string // lane name -> base project name ("" if orphan)
	common   map[string]string // resolved git common dir -> base project name
	byLen    []ArchiveProject  // longest working dir first, for containment
	cache    map[string]attrResult
	hashes   map[string]string // gemini sha256(cwd) -> project
}

func newAttrResolver(projects []ArchiveProject) *attrResolver {
	r := &attrResolver{
		projects: projects, lane: map[string]bool{}, base: map[string]string{},
		common: map[string]string{}, cache: map[string]attrResult{}, hashes: map[string]string{},
	}
	var baseNames []string
	for _, p := range projects {
		r.lane[p.Name] = workbenchlane.IsLaneProject(p.Tags, p.WorkingDir)
		if !r.lane[p.Name] {
			baseNames = append(baseNames, p.Name)
		}
	}
	for _, p := range projects {
		if r.lane[p.Name] {
			// BaseOf requires the lane tag; a lane recognised only by its
			// directory still resolves by the same dash-prefix rule.
			tags := p.Tags
			if !workbenchlane.IsTagged(tags) {
				tags = append(append([]string(nil), tags...), workbenchlane.Tag)
			}
			r.base[p.Name] = workbenchlane.BaseOf(p.Name, tags, baseNames)
		}
	}
	for _, p := range projects {
		if r.lane[p.Name] || p.WorkingDir == "" {
			continue
		}
		if c, ok := gitCommonDir(p.WorkingDir); ok {
			if prior, dup := r.common[c]; dup && prior != p.Name {
				r.common[c] = "" // an ambiguous common dir must never pick by list order
			} else if !dup {
				r.common[c] = p.Name
			}
		}
	}
	r.byLen = append([]ArchiveProject(nil), projects...)
	sort.SliceStable(r.byLen, func(i, j int) bool { return len(r.byLen[i].WorkingDir) > len(r.byLen[j].WorkingDir) })
	return r
}

// normalize maps a registered project name to its base project (itself for a
// non-lane or an orphan lane).
func (r *attrResolver) normalize(name string) string {
	if r.lane[name] {
		if b := r.base[name]; b != "" {
			return b
		}
	}
	return name
}

func (r *attrResolver) resolve(cwd string) attrResult {
	if cwd == "" {
		return attrResult{Reason: ReasonNoCwd}
	}
	if v, ok := r.cache[cwd]; ok {
		return v
	}
	v := r.resolveUncached(cwd)
	r.cache[cwd] = v
	return v
}

func (r *attrResolver) resolveUncached(cwd string) attrResult {
	clean := filepath.Clean(cwd)
	if info, err := os.Stat(clean); err == nil && info.IsDir() {
		if c, ok := gitCommonDir(clean); ok {
			if name, hit := r.common[c]; hit {
				if name == "" {
					return attrResult{Reason: ReasonAmbiguousRepo}
				}
				return attrResult{Project: name, Method: MethodGitCommonDir}
			}
			// A registered lane (or any registered dir) inside an unregistered
			// repo still resolves through containment below; otherwise this is a
			// repository commandem does not track.
			if res, ok := r.contained(clean); ok {
				return res
			}
			return attrResult{Reason: ReasonRepoNotReg}
		}
	}
	if res, ok := r.contained(clean); ok {
		return res
	}
	if res, ok := r.prunedLane(clean); ok {
		return res
	}
	return attrResult{Reason: ReasonOutside}
}

func (r *attrResolver) contained(clean string) (attrResult, bool) {
	for _, p := range r.byLen {
		if p.WorkingDir == "" {
			continue
		}
		wd := filepath.Clean(p.WorkingDir)
		if within(clean, wd) || withinResolved(clean, wd) {
			return attrResult{Project: r.normalize(p.Name), Method: MethodRegistry}, true
		}
	}
	return attrResult{}, false
}

// prunedLane applies rule 3.
func (r *attrResolver) prunedLane(clean string) (attrResult, bool) {
	var matches []string
	for _, p := range r.projects {
		if r.lane[p.Name] || p.WorkingDir == "" {
			continue
		}
		root := filepath.Join(filepath.Dir(filepath.Clean(p.WorkingDir)), workbenchlane.DirName)
		if !within(clean, root) {
			continue
		}
		rel, err := filepath.Rel(root, clean)
		if err != nil {
			continue
		}
		dir := strings.SplitN(rel, string(filepath.Separator), 2)[0]
		if slug := slugify(p.Name); slug != "" && strings.HasPrefix(dir, slug+"-") && len(dir) > len(slug)+1 {
			matches = append(matches, p.Name)
		}
	}
	switch len(matches) {
	case 0:
		return attrResult{}, false
	case 1:
		return attrResult{Project: matches[0], Method: MethodPrunedWorkbench}, true
	default:
		return attrResult{Reason: ReasonAmbiguousLane}, true
	}
}

func slugify(s string) string {
	var b strings.Builder
	dash := false
	for _, c := range strings.ToLower(s) {
		switch {
		case (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9'):
			b.WriteRune(c)
			dash = false
		default:
			if !dash && b.Len() > 0 {
				b.WriteByte('-')
				dash = true
			}
		}
	}
	return strings.Trim(b.String(), "-")
}

func within(path, root string) bool {
	if path == root {
		return true
	}
	return strings.HasPrefix(path, strings.TrimRight(root, string(filepath.Separator))+string(filepath.Separator))
}

func withinResolved(path, root string) bool {
	rp, err1 := filepath.EvalSymlinks(path)
	rr, err2 := filepath.EvalSymlinks(root)
	return err1 == nil && err2 == nil && within(rp, rr)
}

// gitCommonDir finds the repository containing dir without spawning git: walk
// up to the nearest `.git`; a directory is its own common dir, a file is a
// linked worktree whose `gitdir:` points at <common>/worktrees/<name>, whose
// `commondir` file names the shared directory.
func gitCommonDir(dir string) (string, bool) {
	cur := filepath.Clean(dir)
	for i := 0; i < 64; i++ {
		g := filepath.Join(cur, ".git")
		if info, err := os.Lstat(g); err == nil {
			if info.IsDir() {
				return resolveDir(g), true
			}
			b, err := os.ReadFile(g)
			if err != nil {
				return "", false
			}
			line := strings.TrimSpace(string(b))
			if !strings.HasPrefix(line, "gitdir:") {
				return "", false
			}
			gitdir := strings.TrimSpace(strings.TrimPrefix(line, "gitdir:"))
			if !filepath.IsAbs(gitdir) {
				gitdir = filepath.Join(cur, gitdir)
			}
			if cd, err := os.ReadFile(filepath.Join(gitdir, "commondir")); err == nil {
				c := strings.TrimSpace(string(cd))
				if !filepath.IsAbs(c) {
					c = filepath.Join(gitdir, c)
				}
				return resolveDir(c), true
			}
			return resolveDir(gitdir), true
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", false
		}
		cur = parent
	}
	return "", false
}

func resolveDir(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return filepath.Clean(r)
	}
	return filepath.Clean(p)
}

// resolveTranscriptDir attributes a Claude transcript directory (the encoded
// launch directory under projects/) when no event cwd could be attributed. A
// session launched from a project stays in that project's directory even after
// its working directory moves to /tmp. Only a registered project's own encoded
// directory, or a pruned workbench directory of the exact naming shape with ONE
// matching registered base, attributes; everything else stays unattributed, so
// no other project is ever pulled in. An UNREGISTERED sibling whose pruned
// workbenches share a registered project's slug prefix cannot be told apart
// from it (the registry is the only evidence); the ambiguity guard covers
// registered projects only, and attributed_by sizes the rule.
func (r *attrResolver) resolveTranscriptDir(dir string) attrResult {
	if dir == "" {
		return attrResult{Reason: ReasonNoCwd}
	}
	for _, p := range r.projects {
		if p.WorkingDir != "" && claudeEncodePath(filepath.Clean(p.WorkingDir)) == dir {
			return attrResult{Project: r.normalize(p.Name), Method: MethodTranscriptDir}
		}
	}
	var matches []string
	for _, p := range r.projects {
		if r.lane[p.Name] || p.WorkingDir == "" {
			continue
		}
		wt := filepath.Join(filepath.Dir(filepath.Clean(p.WorkingDir)), workbenchlane.DirName)
		slug := slugify(p.Name)
		prefix := claudeEncodePath(wt) + "-" + slug + "-"
		if slug != "" && strings.HasPrefix(dir, prefix) && len(dir) > len(prefix) {
			matches = append(matches, p.Name)
		}
	}
	switch len(matches) {
	case 1:
		return attrResult{Project: matches[0], Method: MethodTranscriptDir}
	case 0:
		return attrResult{Reason: ReasonOutside}
	}
	return attrResult{Reason: ReasonAmbiguousLane}
}

// ReceiptOwner is additive presentation evidence. Stored receipt project names
// are preserved. An empty Project has a reason and must not be counted as a
// job for any project.
type ReceiptOwner struct {
	Project   string `json:"project"`
	Reason    string `json:"reason,omitempty"`
	Ambiguous bool   `json:"ambiguous,omitempty"`
}

// ReceiptProjectOwners uses the SAME resolver as tokens --all-agents. A
// receipt records a registered name rather than a cwd: only the registry can
// supply that cwd. Missing registrations cannot be reconstructed from names.
func ReceiptProjectOwners(projects []ArchiveProject) map[string]ReceiptOwner {
	resolver := newAttrResolver(projects)
	owners := make(map[string]ReceiptOwner, len(projects))
	for _, p := range projects {
		if p.WorkingDir == "" {
			owners[p.Name] = ReceiptOwner{Reason: ReasonNoCwd}
			continue
		}
		result := resolver.resolve(p.WorkingDir)
		owners[p.Name] = ReceiptOwner{Project: result.Project, Reason: result.Reason, Ambiguous: result.Reason == ReasonAmbiguousRepo || result.Reason == ReasonAmbiguousLane}
	}
	return owners
}
