package termshare

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// Evidence limits (design 2.1, item 8).
const (
	MaxEvidenceBytes = 64 << 10
	MaxEvidenceLines = 5000
	MaxEvidenceFiles = 200
	EvidenceTTL      = 90 * 24 * time.Hour
	maxEvidenceCmd   = 2048
	maxEvidenceCwd   = 512
)

var evidenceIDRe = regexp.MustCompile(`^te-[a-f0-9]{16}$`)

// EvidenceHeader is the first line of a terminal-evidence/<id>.txt file.
type EvidenceHeader struct {
	SchemaVersion int    `json:"schema_version"`
	ID            string `json:"id,omitempty"`
	Project       string `json:"project"`
	Command       string `json:"command"`
	Exit          int    `json:"exit"`
	DurationMS    int64  `json:"duration_ms"`
	Cwd           string `json:"cwd"`
	CapturedAt    string `json:"captured_at"`
	Redactions    int    `json:"redactions"`
	Lines         int    `json:"lines"`
	Truncated     bool   `json:"truncated,omitempty"`
}

// EvidenceInput is a command and the output it produced.
type EvidenceInput struct {
	Command    string
	Exit       int
	DurationMS int64
	Cwd        string
	Output     string
}

// EvidenceDir is terminal-evidence under the support directory.
func EvidenceDir() string { return support.Path("terminal-evidence") }

func cleanLine(s string, max int) (string, int) {
	s = strings.Join(strings.Fields(Sanitize(s)), " ")
	s, n := secrets.Redact(s)
	if len(s) > max {
		s = strings.ToValidUTF8(s[:max], "")
	}
	return s, n
}

// SaveEvidence stores redacted, capped output for one command (0600, under a
// 0700 directory), then prunes by age and count. Redaction is forced: the
// COMMANDEM_NO_REDACT switch does not apply to files an agent can later read.
func SaveEvidence(project string, in EvidenceInput) (EvidenceHeader, error) {
	dir := EvidenceDir()
	if dir == "" {
		return EvidenceHeader{}, errors.New("terminal evidence: no support directory")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return EvidenceHeader{}, err
	}
	_ = os.Chmod(dir, 0o700)
	text, redactions, truncated := Prepare(in.Output, MaxEvidenceLines, MaxEvidenceBytes)
	cmd, n1 := cleanLine(in.Command, maxEvidenceCmd)
	cwd, n2 := cleanLine(in.Cwd, maxEvidenceCwd)
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return EvidenceHeader{}, err
	}
	h := EvidenceHeader{
		SchemaVersion: SchemaVersion,
		ID:            "te-" + hex.EncodeToString(raw[:]),
		Project:       project,
		Command:       cmd,
		Exit:          in.Exit,
		DurationMS:    in.DurationMS,
		Cwd:           cwd,
		CapturedAt:    time.Now().UTC().Format(time.RFC3339),
		Redactions:    redactions + n1 + n2,
		Truncated:     truncated,
	}
	if text != "" {
		h.Lines = strings.Count(text, "\n") + 1
	}
	head, err := json.Marshal(h)
	if err != nil {
		return EvidenceHeader{}, err
	}
	body := append(append(head, '\n'), text...)
	if text != "" {
		body = append(body, '\n')
	}
	if err := store.WriteAtomic(filepath.Join(dir, h.ID+".txt"), body, 0o600); err != nil {
		return EvidenceHeader{}, err
	}
	pruneEvidence(dir, time.Now())
	return h, nil
}

// pruneEvidence drops files past the TTL, then the oldest beyond the count cap.
func pruneEvidence(dir string, now time.Time) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type file struct {
		path string
		mod  time.Time
	}
	var files []file
	for _, e := range entries {
		name := strings.TrimSuffix(e.Name(), ".txt")
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".txt") || !evidenceIDRe.MatchString(name) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		if now.Sub(info.ModTime()) > EvidenceTTL {
			_ = os.Remove(filepath.Join(dir, e.Name()))
			continue
		}
		files = append(files, file{filepath.Join(dir, e.Name()), info.ModTime()})
	}
	if len(files) <= MaxEvidenceFiles {
		return
	}
	sort.Slice(files, func(i, j int) bool { return files[i].mod.Before(files[j].mod) })
	for _, f := range files[:len(files)-MaxEvidenceFiles] {
		_ = os.Remove(f.path)
	}
}

// LoadEvidence reads one saved record for a project. The text is sanitized and
// redacted again on the way out, so a file edited on disk cannot carry a
// secret or an escape sequence to the reader.
func LoadEvidence(project, id string) (EvidenceHeader, string, error) {
	var h EvidenceHeader
	if !evidenceIDRe.MatchString(id) {
		return h, "", fmt.Errorf("%q is not an evidence id (te-<16 hex>)", id)
	}
	dir := EvidenceDir()
	if dir == "" {
		return h, "", errors.New("terminal evidence: no support directory")
	}
	path := filepath.Join(dir, id+".txt")
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() > MaxEvidenceBytes+maxEvidenceCmd+maxEvidenceCwd+4096 {
		return h, "", fmt.Errorf("no evidence %s", id)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return h, "", fmt.Errorf("no evidence %s", id)
	}
	head, body, _ := strings.Cut(string(b), "\n")
	if json.Unmarshal([]byte(head), &h) != nil || h.Project != project {
		return EvidenceHeader{}, "", fmt.Errorf("no evidence %s", id)
	}
	h.ID = id
	text, _, _ := Prepare(body, MaxEvidenceLines, MaxEvidenceBytes)
	h.Command, _ = cleanLine(h.Command, maxEvidenceCmd)
	h.Cwd, _ = cleanLine(h.Cwd, maxEvidenceCwd)
	return h, text, nil
}
