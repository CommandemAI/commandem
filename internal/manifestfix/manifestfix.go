// Package manifestfix names and repairs the one failure that stalls a whole
// project: a commandem.toml that no longer parses. The usual cause is a git
// merge that left conflict markers in the roadmap section, which changes
// constantly and so conflicts often. The package is deterministic and has no
// dependency on the policy or registry packages, so every surface (the policy
// loader, doctor, health, the roadmap repair verb and the git merge driver)
// can share one diagnosis.
package manifestfix

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

// Region is one conflicted hunk. Line numbers are 1-based and name the marker
// lines themselves, so Start..End is the span to look at in an editor.
type Region struct {
	Start     int      `json:"start"`      // "<<<<<<<" line
	BaseStart int      `json:"base_start"` // "|||||||" line (diff3 style), 0 if absent
	Sep       int      `json:"sep"`        // "=======" line
	End       int      `json:"end"`        // ">>>>>>>" line
	Ours      []string `json:"-"`
	Base      []string `json:"-"`
	Theirs    []string `json:"-"`
}

// Kind classifies a manifest read.
const (
	KindOK        = "ok"
	KindConflict  = "conflict_markers"
	KindInvalid   = "invalid_toml"
	KindUnreadble = "unreadable"
)

// Diagnosis is the named cause of an unparseable manifest.
type Diagnosis struct {
	Kind         string   `json:"kind"`
	Regions      []Region `json:"regions,omitempty"`
	Unterminated bool     `json:"unterminated,omitempty"` // a marker with no partner
	Line         int      `json:"line,omitempty"`         // TOML error position
	Col          int      `json:"col,omitempty"`
	Detail       string   `json:"detail,omitempty"`
}

func isStart(l string) bool { return l == "<<<<<<<" || strings.HasPrefix(l, "<<<<<<< ") }
func isBase(l string) bool  { return l == "|||||||" || strings.HasPrefix(l, "||||||| ") }
func isSep(l string) bool   { return strings.TrimRight(l, " \t\r") == "=======" }
func isEnd(l string) bool   { return l == ">>>>>>>" || strings.HasPrefix(l, ">>>>>>> ") }

func splitLines(raw string) []string {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	return strings.Split(raw, "\n")
}

// FindConflicts returns every complete conflict region. unterminated is true
// when a marker line has no partner (a hand-edited or truncated file).
func FindConflicts(raw []byte) (regions []Region, unterminated bool) {
	lines := splitLines(string(raw))
	for i := 0; i < len(lines); i++ {
		if !isStart(lines[i]) {
			if isSep(lines[i]) || isEnd(lines[i]) || isBase(lines[i]) {
				// A stray marker outside any region is only a marker when it
				// follows a start; "=======" alone can be legitimate text.
				if isEnd(lines[i]) {
					unterminated = true
				}
			}
			continue
		}
		r := Region{Start: i + 1}
		mode := "ours"
		j := i + 1
		closed := false
		for ; j < len(lines); j++ {
			l := lines[j]
			switch {
			case isBase(l) && mode == "ours":
				r.BaseStart = j + 1
				mode = "base"
				continue
			case isSep(l) && mode != "theirs":
				r.Sep = j + 1
				mode = "theirs"
				continue
			case isEnd(l) && mode == "theirs":
				r.End = j + 1
				closed = true
			case isStart(l):
				// nested start: malformed
				unterminated = true
			}
			if closed {
				break
			}
			switch mode {
			case "ours":
				r.Ours = append(r.Ours, l)
			case "base":
				r.Base = append(r.Base, l)
			default:
				r.Theirs = append(r.Theirs, l)
			}
		}
		if !closed {
			unterminated = true
			break
		}
		regions = append(regions, r)
		i = j
	}
	return regions, unterminated
}

// Diagnose reports why raw is not a usable manifest, or KindOK.
func Diagnose(raw []byte) Diagnosis {
	if regions, unterm := FindConflicts(raw); len(regions) > 0 || unterm {
		return Diagnosis{Kind: KindConflict, Regions: regions, Unterminated: unterm}
	}
	var v map[string]any
	if _, err := toml.Decode(string(raw), &v); err != nil {
		d := Diagnosis{Kind: KindInvalid, Detail: err.Error()}
		var pe toml.ParseError
		if errors.As(err, &pe) {
			d.Line, d.Col = pe.Position.Line, pe.Position.Col
			// Prefer the byte offset: for an unterminated token the parser
			// reports the line AFTER the one that needs the fix.
			if off := pe.Position.Start; off > 0 && off <= len(raw) {
				d.Line = strings.Count(string(raw[:off]), "\n") + 1
				d.Col = off - strings.LastIndex(string(raw[:off]), "\n")
			}
			d.Detail = pe.Message
		}
		return d
	}
	return Diagnosis{Kind: KindOK}
}

func spans(regions []Region) string {
	var parts []string
	for _, r := range regions {
		parts = append(parts, fmt.Sprintf("%d-%d", r.Start, r.End))
	}
	return strings.Join(parts, ", ")
}

// Message is the one-line cause for the named file (a base name or path).
func (d Diagnosis) Message(name string) string {
	switch d.Kind {
	case KindConflict:
		if len(d.Regions) == 0 {
			return fmt.Sprintf("%s has git conflict markers from a merge (a marker line has no partner)", name)
		}
		s := fmt.Sprintf("%s has git conflict markers from a merge at lines %s", name, spans(d.Regions))
		if d.Unterminated {
			s += " (and an unpaired marker)"
		}
		return s
	case KindInvalid:
		if d.Line > 0 {
			return fmt.Sprintf("%s is invalid TOML at line %d, column %d: %s", name, d.Line, d.Col, d.Detail)
		}
		return fmt.Sprintf("%s is invalid TOML: %s", name, d.Detail)
	}
	return ""
}

// Fix is the owner-facing next step. mergeInProgress comes from MergeInProgress.
func (d Diagnosis) Fix(project string, mergeInProgress bool) string {
	switch d.Kind {
	case KindConflict:
		var parts []string
		if mergeInProgress {
			parts = append(parts, "a merge is in progress: `git merge --abort` undoes it")
		}
		parts = append(parts, fmt.Sprintf("if both sides only appended Missions, `commandem roadmap repair %s --keep-both --apply` keeps both", project),
			"otherwise resolve the marked lines by hand")
		return strings.Join(parts, "; ")
	case KindInvalid:
		return "repair commandem.toml: fix the TOML at the line named above"
	}
	return ""
}

// MergeInProgress reports whether the repository holding dir has a merge in
// progress (MERGE_HEAD exists). It reads files only; no subprocess.
func MergeInProgress(dir string) bool {
	gitPath := filepath.Join(dir, ".git")
	fi, err := os.Stat(gitPath)
	if err != nil {
		return false
	}
	gitDir := gitPath
	if !fi.IsDir() {
		b, err := os.ReadFile(gitPath)
		if err != nil {
			return false
		}
		s := strings.TrimSpace(string(b))
		if !strings.HasPrefix(s, "gitdir:") {
			return false
		}
		gitDir = strings.TrimSpace(strings.TrimPrefix(s, "gitdir:"))
		if !filepath.IsAbs(gitDir) {
			gitDir = filepath.Join(dir, gitDir)
		}
	}
	_, err = os.Stat(filepath.Join(gitDir, "MERGE_HEAD"))
	return err == nil
}

const (
	blockStartPrefix       = "# >>> commandem roadmap"
	blockEnd               = "# <<< commandem roadmap <<<"
	legacyBlockStartPrefix = "# >>> polaris roadmap"
	legacyBlockEnd         = "# <<< polaris roadmap <<<"
)

func isFamilyHeader(t string) bool {
	switch t {
	case "[[mission]]", "[[campaign]]", "[[mission.task]]", "[[mission.comment]]",
		"[[campaign.comment]]", "[[phase]]", "[[milestone]]", "[[phase.task]]",
		"[[phase.comment]]", "[[milestone.comment]]":
		return true
	}
	return false
}

func isTopHeader(t string) bool {
	switch t {
	case "[[mission]]", "[[campaign]]", "[[phase]]", "[[milestone]]":
		return true
	}
	return false
}

// sideBlocks validates one side of a region as a run of complete roadmap
// blocks, optionally preceded by comments appended to the current Mission.
func sideBlocks(side []string, allowMissionComments bool) ([][]string, error) {
	var blocks [][]string
	seenTop := false
	for _, l := range side {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "[") {
			if !isFamilyHeader(t) {
				return nil, fmt.Errorf("a conflicted side holds the table %s, not only Mission or Campaign blocks", t)
			}
			if isTopHeader(t) {
				seenTop = true
				blocks = append(blocks, nil)
			} else if !seenTop && allowMissionComments && t == "[[mission.comment]]" {
				blocks = append(blocks, nil)
			} else if !seenTop {
				return nil, fmt.Errorf("a conflicted side starts inside a block (%s)", t)
			}
		} else if len(blocks) == 0 {
			if t == "" || strings.HasPrefix(t, "#") {
				continue
			}
			return nil, fmt.Errorf("a conflicted side starts with a field (%q), so the conflict is inside a block", t)
		}
		if len(blocks) > 0 {
			blocks[len(blocks)-1] = append(blocks[len(blocks)-1], l)
		}
	}
	if len(blocks) == 0 {
		return nil, errors.New("a conflicted side has no Mission or Campaign block (one side deleted or emptied it)")
	}
	return blocks, nil
}

func blockID(b []string) string {
	if !isTopHeader(strings.TrimSpace(b[0])) {
		return ""
	}
	for _, l := range b[1:] {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "[") {
			break
		}
		if strings.HasPrefix(t, "id") {
			rest := strings.TrimSpace(strings.TrimPrefix(t, "id"))
			if strings.HasPrefix(rest, "=") {
				return strings.Trim(strings.TrimSpace(strings.TrimPrefix(rest, "=")), `"'`)
			}
		}
	}
	return ""
}

func trimBlank(l []string) []string {
	for len(l) > 0 && strings.TrimSpace(l[len(l)-1]) == "" {
		l = l[:len(l)-1]
	}
	return l
}

// mergeSides keeps both sides' blocks. Each side stays together and sides are
// ordered by their first block id, so the result is the same whichever side a
// merge calls "ours".
func mergeSides(ours, theirs [][]string) []string {
	// Leading comments belong to the base Mission. Emit them before either
	// side introduces a new Mission, or TOML binds them to the new one.
	var out []string
	appendBlock := func(block []string) {
		if len(out) > 0 {
			out = append(out, "")
		}
		out = append(out, trimBlank(block)...)
	}
	comments, ours := splitLeadingComments(ours)
	theirComments, theirs := splitLeadingComments(theirs)
	if strings.Join(flattenBlocks(comments), "\n") > strings.Join(flattenBlocks(theirComments), "\n") {
		comments, theirComments = theirComments, comments
	}
	for _, block := range append(comments, theirComments...) {
		appendBlock(block)
	}
	if len(ours) > 0 && len(theirs) > 0 && blockID(ours[0]) > blockID(theirs[0]) {
		ours, theirs = theirs, ours
	}
	for _, block := range append(ours, theirs...) {
		appendBlock(block)
	}
	return out
}

func splitLeadingComments(blocks [][]string) (comments, tables [][]string) {
	i := 0
	for i < len(blocks) && strings.TrimSpace(blocks[i][0]) == "[[mission.comment]]" {
		i++
	}
	return blocks[:i:i], blocks[i:]
}

func startsWithBlank(lines []string) bool {
	return len(lines) > 0 && strings.TrimSpace(lines[0]) == ""
}

func flattenBlocks(blocks [][]string) []string {
	var lines []string
	for _, block := range blocks {
		lines = append(lines, block...)
	}
	return lines
}

func hasMissionParent(lines []string) bool {
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if strings.HasPrefix(line, "[") {
			switch line {
			case "[[mission]]", "[[mission.task]]", "[[mission.comment]]":
				return true
			default:
				return false
			}
		}
	}
	return false
}

// inRoadmapSection reports whether line index i (0-based) of lines sits where
// roadmap blocks live: inside the managed block, or after a Mission/Campaign
// header with no other table in between.
func inRoadmapSection(lines []string, i int) bool {
	inBlock := false
	lastHeader := ""
	for k := 0; k < i; k++ {
		l := lines[k]
		t := strings.TrimSpace(l)
		switch {
		case strings.HasPrefix(t, blockStartPrefix) || strings.HasPrefix(t, legacyBlockStartPrefix):
			inBlock = true
		case t == blockEnd || t == legacyBlockEnd:
			inBlock = false
		case isStart(l) || isBase(l) || isSep(l) || isEnd(l):
		case strings.HasPrefix(t, "["):
			lastHeader = t
		}
	}
	return inBlock || isFamilyHeader(lastHeader)
}

// RepairKeepBoth resolves conflicts where both sides appended complete
// Mission or Campaign blocks, or complete comments on an existing Mission. It
// refuses everything else, and refuses a result that does not parse. n is the
// number of regions resolved.
func RepairKeepBoth(raw []byte) (out []byte, n int, err error) {
	regions, unterm := FindConflicts(raw)
	if unterm {
		return nil, 0, errors.New("a conflict marker has no partner; resolve the file by hand")
	}
	if len(regions) == 0 {
		return nil, 0, errors.New("no git conflict markers found")
	}
	lines := splitLines(string(raw))
	var res []string
	cursor := 0
	for _, r := range regions {
		if strings.TrimSpace(strings.Join(r.Base, "")) != "" {
			return nil, 0, fmt.Errorf("lines %d-%d: the base had content here, so a side edited existing text; resolve by hand", r.Start, r.End)
		}
		if !inRoadmapSection(lines, r.Start-1) {
			return nil, 0, fmt.Errorf("lines %d-%d: the conflict is outside the roadmap section", r.Start, r.End)
		}
		// Nested tables require a diff3 insertion and an existing Mission.
		res = append(res, lines[cursor:r.Start-1]...)
		allowComments := r.BaseStart != 0 && hasMissionParent(res)
		ours, err := sideBlocks(r.Ours, allowComments)
		if err != nil {
			return nil, 0, fmt.Errorf("lines %d-%d: %w", r.Start, r.End, err)
		}
		theirs, err := sideBlocks(r.Theirs, allowComments)
		if err != nil {
			return nil, 0, fmt.Errorf("lines %d-%d: %w", r.Start, r.End, err)
		}
		ids := map[string]bool{}
		for _, b := range ours {
			if id := blockID(b); id != "" {
				ids[id] = true
			}
		}
		for _, b := range theirs {
			if id := blockID(b); id != "" && ids[id] {
				return nil, 0, fmt.Errorf("lines %d-%d: both sides carry %s with different content; resolve by hand", r.Start, r.End, id)
			}
		}
		if allowComments && len(res) > 0 && strings.TrimSpace(res[len(res)-1]) != "" &&
			(startsWithBlank(r.Ours) || startsWithBlank(r.Theirs)) {
			res = append(res, "")
		}
		res = append(res, mergeSides(ours, theirs)...)
		cursor = r.End
	}
	res = append(res, lines[cursor:]...)
	text := strings.Join(res, "\n")
	if err := checkParses(text); err != nil {
		return nil, 0, fmt.Errorf("the repaired file would not parse (%v); left untouched", err)
	}
	return []byte(text), len(regions), nil
}

func checkParses(text string) error {
	var v struct {
		Mission []struct {
			ID string `toml:"id"`
		} `toml:"mission"`
		Campaign []struct {
			ID string `toml:"id"`
		} `toml:"campaign"`
	}
	if _, err := toml.Decode(text, &v); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, m := range v.Mission {
		if m.ID != "" && seen[m.ID] {
			return fmt.Errorf("duplicate Mission id %s", m.ID)
		}
		seen[m.ID] = true
	}
	seen = map[string]bool{}
	for _, c := range v.Campaign {
		if c.ID != "" && seen[c.ID] {
			return fmt.Errorf("duplicate Campaign id %s", c.ID)
		}
		seen[c.ID] = true
	}
	return nil
}
