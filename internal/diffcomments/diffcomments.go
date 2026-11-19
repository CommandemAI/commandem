// Package diffcomments holds the owner's pending line comments on a project's
// diff. A comment is anchored to a file, a line and the content around that
// line; when the agent edits the file the comment is judged against the new
// bytes and is marked outdated if its anchor no longer matches. A comment is
// never silently re-anchored to a different line (the failure mode where
// review comments vanish after an edit). Business rules live here; the app
// and the `commandem review comment|comments|send` verbs are thin shells.
package diffcomments

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// SchemaVersion stamps the state file. A writer refuses a newer stamp.
const SchemaVersion = 1

// Status values of a comment judged against the current file.
const (
	StatusCurrent  = "current"
	StatusOutdated = "outdated"
)

// Comment is one pending line comment. Line is the 1-based line in the NEW
// side of the diff (the file as it is in the worktree). Quote is that line's
// text; Before and After are its neighbors, together the hunk content the
// anchor must still match.
type Comment struct {
	ID        string     `json:"id"`
	File      string     `json:"file"`
	Line      int        `json:"line"`
	Quote     string     `json:"quote"`
	Before    string     `json:"before,omitempty"`
	After     string     `json:"after,omitempty"`
	Text      string     `json:"text"`
	CreatedAt time.Time  `json:"created_at"`
	SentAt    *time.Time `json:"sent_at,omitempty"`
	// Status is derived at read time, never stored.
	Status string `json:"status,omitempty"`
}

type state struct {
	SchemaVersion int       `json:"schema_version"`
	Project       string    `json:"project"`
	Comments      []Comment `json:"comments"`
}

func statePath(project string) string {
	clean := strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == 0 {
			return '_'
		}
		return r
	}, project)
	return support.Path("review-comments", clean+".json")
}

func load(path, project string) (state, error) {
	st := state{SchemaVersion: SchemaVersion, Project: project}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	var got state
	if err := json.Unmarshal(raw, &got); err != nil {
		// Corrupt: keep the bytes, read as empty, never overwrite in place.
		_, _ = store.QuarantineCorrupt(path)
		return st, nil
	}
	if got.SchemaVersion > SchemaVersion {
		return st, fmt.Errorf("review comments file is schema %d, newer than this commandem (%d); update commandem", got.SchemaVersion, SchemaVersion)
	}
	got.Project = project
	return got, nil
}

func save(path string, st state) error {
	st.SchemaVersion = SchemaVersion
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(path, append(raw, '\n'), 0o600)
}

// Anchor reads the worktree file and captures the anchor for file:line.
func Anchor(workingDir, file string, line int) (Comment, error) {
	lines, err := fileLines(workingDir, file)
	if err != nil {
		return Comment{}, err
	}
	if line < 1 || line > len(lines) {
		return Comment{}, fmt.Errorf("%s has %d lines; line %d does not exist", file, len(lines), line)
	}
	c := Comment{File: file, Line: line, Quote: lines[line-1]}
	if line >= 2 {
		c.Before = lines[line-2]
	}
	if line < len(lines) {
		c.After = lines[line]
	}
	return c, nil
}

// Evaluate is THE anchoring rule. A comment is current only when the line at
// its recorded number still equals the quoted line and its neighbors still
// equal the recorded neighbors. Anything else is outdated. The comment is
// never moved: a line that merely shifted is reported outdated and the owner
// decides, because guessing a new home is how comments get attached to the
// wrong code.
func Evaluate(c Comment, lines []string, fileExists bool) string {
	if !fileExists || c.Line < 1 || c.Line > len(lines) || lines[c.Line-1] != c.Quote {
		return StatusOutdated
	}
	before, after := "", ""
	if c.Line >= 2 {
		before = lines[c.Line-2]
	}
	if c.Line < len(lines) {
		after = lines[c.Line]
	}
	if before != c.Before || after != c.After {
		return StatusOutdated
	}
	return StatusCurrent
}

// fileLines reads a worktree file as lines, refusing paths outside the dir.
func fileLines(workingDir, file string) ([]string, error) {
	rel := filepath.Clean(file)
	if filepath.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, fmt.Errorf("%q is not a path inside the project", file)
	}
	raw, err := os.ReadFile(filepath.Join(workingDir, rel))
	if err != nil {
		return nil, err
	}
	text := strings.TrimSuffix(string(raw), "\n")
	if text == "" {
		return nil, nil
	}
	return strings.Split(text, "\n"), nil
}

// ParseRef splits "path/to/file.go:42".
func ParseRef(ref string) (string, int, error) {
	i := strings.LastIndex(ref, ":")
	if i <= 0 || i == len(ref)-1 {
		return "", 0, fmt.Errorf("%q is not file:line", ref)
	}
	n, err := strconv.Atoi(ref[i+1:])
	if err != nil || n < 1 {
		return "", 0, fmt.Errorf("%q is not file:line (line must be a positive number)", ref)
	}
	return ref[:i], n, nil
}

// Add queues one comment, anchored against the worktree as it is now.
func Add(project, workingDir, file string, line int, text string, now time.Time) (Comment, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return Comment{}, errors.New("comment text is empty")
	}
	c, err := Anchor(workingDir, file, line)
	if err != nil {
		return Comment{}, err
	}
	c.Text = text
	c.CreatedAt = now.UTC()
	c.ID = fmt.Sprintf("c%d-%d", now.UnixNano()/1e6, line)
	path := statePath(project)
	err = store.WithLock(path, func() error {
		st, err := load(path, project)
		if err != nil {
			return err
		}
		st.Comments = append(st.Comments, c)
		return save(path, st)
	})
	if err != nil {
		return Comment{}, err
	}
	c.Status = StatusCurrent
	return c, nil
}

// Pending lists unsent comments with their status judged against the
// worktree right now.
func Pending(project, workingDir string) ([]Comment, error) {
	st, err := load(statePath(project), project)
	if err != nil {
		return nil, err
	}
	return judge(st.Comments, workingDir), nil
}

func judge(all []Comment, workingDir string) []Comment {
	out := []Comment{}
	cache := map[string][]string{}
	missing := map[string]bool{}
	for _, c := range all {
		if c.SentAt != nil {
			continue
		}
		if _, ok := cache[c.File]; !ok && !missing[c.File] {
			lines, err := fileLines(workingDir, c.File)
			if err != nil {
				missing[c.File] = true
			} else {
				cache[c.File] = lines
			}
		}
		c.Status = Evaluate(c, cache[c.File], !missing[c.File])
		out = append(out, c)
	}
	return out
}

// Message renders every comment as one block: the file:line reference, the
// quoted line, then the owner's text. Outdated comments are included and
// say so, so the agent sees what the owner wrote against code that changed.
func Message(project string, comments []Comment) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Review comments on %s (%d):\n", project, len(comments))
	for i, c := range comments {
		fmt.Fprintf(&b, "\n%d. %s:%d", i+1, c.File, c.Line)
		if c.Status == StatusOutdated {
			b.WriteString(" (outdated: this line has changed since the comment was written)")
		}
		fmt.Fprintf(&b, "\n> %s\n%s\n", c.Quote, c.Text)
	}
	return b.String()
}

// Send builds the single message for every pending comment and hands it to
// post, then marks them sent. If post fails nothing is marked sent. Returns
// the message and the comments it carried.
func Send(project, workingDir string, now time.Time, post func(message string) error) (string, []Comment, error) {
	path := statePath(project)
	var msg string
	var sent []Comment
	err := store.WithLock(path, func() error {
		st, err := load(path, project)
		if err != nil {
			return err
		}
		sent = judge(st.Comments, workingDir)
		if len(sent) == 0 {
			return errors.New("no pending comments to send")
		}
		msg = Message(project, sent)
		if err := post(msg); err != nil {
			return err
		}
		ids := map[string]bool{}
		for _, c := range sent {
			ids[c.ID] = true
		}
		t := now.UTC()
		for i := range st.Comments {
			if ids[st.Comments[i].ID] {
				st.Comments[i].SentAt = &t
			}
		}
		return save(path, st)
	})
	return msg, sent, err
}

// Discard removes one pending comment by id, or all of them when id is "".
func Discard(project, id string) (int, error) {
	path := statePath(project)
	n := 0
	err := store.WithLock(path, func() error {
		st, err := load(path, project)
		if err != nil {
			return err
		}
		keep := st.Comments[:0]
		for _, c := range st.Comments {
			if c.SentAt == nil && (id == "" || c.ID == id) {
				n++
				continue
			}
			keep = append(keep, c)
		}
		st.Comments = keep
		return save(path, st)
	})
	return n, err
}

// TurnBase answers "what did the chat's last turn change": the base commit
// to diff the worktree against. Commandem records no per-turn start commit,
// so it is computed from git: the newest commit whose committer date is at
// or before the turn's start. `git diff <base>` then shows everything the
// turn committed plus everything still uncommitted. A repo with no commit
// that old uses the empty tree (the whole project counts as the turn's).
func TurnBase(workingDir string, since time.Time) (sha, how string, err error) {
	cmd := exec.Command("git", "-C", workingDir, "rev-list", "-1",
		"--before="+strconv.FormatInt(since.Unix(), 10), "HEAD")
	out, err := cmd.Output()
	if err != nil {
		return "", "", fmt.Errorf("git rev-list: %w", err)
	}
	sha = strings.TrimSpace(string(out))
	if sha == "" {
		return emptyTree, "no commit at or before the turn start; the empty tree is the base", nil
	}
	return sha, "newest commit at or before the turn start (git rev-list --before)", nil
}

const emptyTree = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"
