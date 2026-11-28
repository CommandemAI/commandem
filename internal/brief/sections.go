package brief

// Section-level read/write of the user's directives.md, so a shell (Mac, web,
// iOS) can edit one "## " section without owning any markdown surgery. The
// file hash is the optimistic-concurrency token: a write names the hash the
// caller read and is refused when the file changed since.

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/store"
)

// Section is one top-level "## " section of directives.md. ID is a stable
// slug of the title (deduplicated with -2, -3 on a repeat); Body is the text
// under the heading line with surrounding blank lines trimmed.
type Section struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Body  string `json:"body"`
}

// SectionDoc is the sections plus the SHA-256 of the whole file as read.
type SectionDoc struct {
	Sections []Section `json:"sections"`
	Hash     string    `json:"hash"`
}

// SectionEdit is one write. Action is "replace" (ID, Body, optional new
// Title), "add" (Title, Body; appended) or "delete" (ID).
type SectionEdit struct {
	Action string
	ID     string
	Title  string
	Body   string
}

// SectionResult reports a completed write.
type SectionResult struct {
	ID           string `json:"id"`
	Action       string `json:"action"`
	Hash         string `json:"hash"`
	PreviousHash string `json:"previous_hash"`
	Backup       string `json:"backup"`
}

var (
	// ErrSectionConflict: the file changed since the caller read it.
	ErrSectionConflict = errors.New("directives changed since they were read")
	// ErrSectionUnattended: writes are owner-only.
	ErrSectionUnattended = errors.New("directives are owner-only; an unattended run or plugin cannot edit them")
)

func hashBytes(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func slugID(title string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(title) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	id := strings.Trim(b.String(), "-")
	if id == "" {
		id = "section"
	}
	return id
}

// parsed splits file text into its raw parts (kept for byte-exact rewrite)
// and the listed sections (parts that start at a heading).
type parsedSections struct {
	parts []proseSection
	ids   []string // parallel to parts; "" for the preamble
}

func parseSections(text string) parsedSections {
	p := parsedSections{parts: splitSections(text)}
	seen := map[string]int{}
	for _, s := range p.parts {
		if s.heading == "" {
			p.ids = append(p.ids, "")
			continue
		}
		id := slugID(s.heading)
		seen[id]++
		if n := seen[id]; n > 1 {
			id = fmt.Sprintf("%s-%d", id, n)
		}
		p.ids = append(p.ids, id)
	}
	return p
}

func sectionBody(s proseSection) string {
	if i := strings.Index(s.text, "\n"); i >= 0 {
		return strings.TrimSpace(s.text[i+1:])
	}
	return ""
}

// ReadSections lists the sections of directives.md (scaffolding the file on
// first use, as `brief` does) with the hash of the file as read.
func ReadSections() (SectionDoc, error) {
	if _, _, err := LoadOrScaffoldDirectives(); err != nil {
		return SectionDoc{}, err
	}
	b, err := os.ReadFile(DirectivesPath())
	if err != nil {
		return SectionDoc{}, err
	}
	doc := SectionDoc{Sections: []Section{}, Hash: hashBytes(b)}
	p := parseSections(string(b))
	for i, s := range p.parts {
		if s.heading != "" {
			doc.Sections = append(doc.Sections, Section{ID: p.ids[i], Title: s.heading, Body: sectionBody(s)})
		}
	}
	return doc, nil
}

func fenceBalanced(body string) bool {
	open := false
	for _, ln := range strings.Split(body, "\n") {
		if strings.HasPrefix(strings.TrimSpace(ln), "```") {
			open = !open
		}
	}
	return !open
}

func validateSectionText(title, body string, needTitle bool) error {
	if needTitle && (strings.TrimSpace(title) == "" || strings.ContainsAny(title, "\r\n") || strings.HasPrefix(strings.TrimSpace(title), "#")) {
		return errors.New("a section title must be one line of plain text")
	}
	for _, s := range splitSections(body) {
		if s.heading != "" {
			return fmt.Errorf("the body may not contain a top-level \"## \" heading (%q); add a separate section instead", s.heading)
		}
	}
	if !fenceBalanced(body) {
		return errors.New("the body has an unclosed ``` fence, which would swallow the sections after it")
	}
	return nil
}

func renderSection(title, body string) string {
	return "## " + strings.TrimSpace(title) + "\n\n" + strings.TrimSpace(body) + "\n"
}

// WriteSection applies one edit when expectHash still matches the file. The
// previous file is kept at DirectivesPath()+".bak". Other sections are
// preserved byte for byte.
func WriteSection(expectHash string, e SectionEdit) (SectionResult, error) {
	if os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1" {
		return SectionResult{}, ErrSectionUnattended
	}
	if expectHash == "" {
		return SectionResult{}, errors.New("a hash from `brief --sections --json` is required")
	}
	if _, _, err := LoadOrScaffoldDirectives(); err != nil {
		return SectionResult{}, err
	}
	path := DirectivesPath()
	old, err := os.ReadFile(path)
	if err != nil {
		return SectionResult{}, err
	}
	cur := hashBytes(old)
	if cur != expectHash {
		return SectionResult{}, fmt.Errorf("%w (expected %s, found %s); re-read with `commandem brief --sections --json`", ErrSectionConflict, expectHash, cur)
	}
	p := parseSections(string(old))
	idx := -1
	for i, id := range p.ids {
		if id != "" && id == e.ID {
			idx = i
		}
	}
	texts := make([]string, len(p.parts))
	for i, s := range p.parts {
		texts[i] = s.text
	}
	res := SectionResult{Action: e.Action, PreviousHash: cur, ID: e.ID}
	switch e.Action {
	case "replace":
		if idx < 0 {
			return SectionResult{}, fmt.Errorf("no section %q", e.ID)
		}
		title := e.Title
		if strings.TrimSpace(title) == "" {
			title = p.parts[idx].heading
		}
		if err := validateSectionText(title, e.Body, true); err != nil {
			return SectionResult{}, err
		}
		for i, s := range p.parts {
			if i != idx && s.heading != "" && normHeading(s.heading) == normHeading(title) {
				return SectionResult{}, fmt.Errorf("a section titled %q already exists", title)
			}
		}
		texts[idx] = renderSection(title, e.Body)
	case "add":
		if err := validateSectionText(e.Title, e.Body, true); err != nil {
			return SectionResult{}, err
		}
		for _, s := range p.parts {
			if s.heading != "" && normHeading(s.heading) == normHeading(e.Title) {
				return SectionResult{}, fmt.Errorf("a section titled %q already exists", e.Title)
			}
		}
		texts = append(texts, renderSection(e.Title, e.Body))
		res.ID = slugID(e.Title)
	case "delete":
		if idx < 0 {
			return SectionResult{}, fmt.Errorf("no section %q", e.ID)
		}
		texts = append(texts[:idx], texts[idx+1:]...)
	default:
		return SectionResult{}, fmt.Errorf("unknown section action %q", e.Action)
	}
	out := strings.Join(texts, "\n")
	if len(old) > 0 && !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	res.Backup = path + ".bak"
	if err := store.WriteAtomic(res.Backup, old, 0o600); err != nil {
		return SectionResult{}, fmt.Errorf("write backup: %w", err)
	}
	if err := store.WriteAtomic(path, []byte(out), 0o644); err != nil {
		return SectionResult{}, fmt.Errorf("write %s: %w", path, err)
	}
	res.Hash = hashBytes([]byte(out))
	return res, nil
}
