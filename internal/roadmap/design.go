package roadmap

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// DesignPreference applies manifest > global > off. Unknown settings fail closed
// at the CLI boundary instead of silently disabling an approval requirement.
func DesignPreference(cfg registry.ProjectConfig) (string, error) {
	v := cfg.Roadmap.Design
	if v == "" {
		p, err := support.LoadPreferences()
		if err != nil {
			return "", err
		}
		v = p.RoadmapDesign
	}
	if v == "" {
		v = "off"
	}
	switch v {
	case "off", "auto", "approve":
		return v, nil
	}
	return "", fmt.Errorf("invalid roadmap design preference %q (want off|auto|approve)", v)
}

// DesignDocument is derived, never persisted in the manifest. Remote links are
// surfaced without network I/O; approval requires a local, hashable document.
type DesignDocument struct{ Resolved, Status, Body string }

// ConventionLink is the fallback filename prefix when an item carries no
// explicit link: docs/design-<N>-*.md for Mission N and
// docs/design-campaign-<N>-*.md for Campaign N.
func ConventionPrefix(kind string, index int) string {
	if kind == "campaign" || kind == "milestone" {
		return fmt.Sprintf("design-campaign-%d-", index)
	}
	return fmt.Sprintf("design-%d-", index)
}

// conventionMatch finds the first docs/ entry (sorted) with the prefix and a
// .md suffix; names is the listing of docs/ (nil = list it now).
func conventionMatch(wd, kind string, index int, names []string) string {
	if names == nil {
		names = listDesignDocs(wd)
	}
	prefixes := []string{ConventionPrefix(kind, index)}
	if kind == "campaign" || kind == "milestone" {
		prefixes = append(prefixes, fmt.Sprintf("design-milestone-%d-", index))
	}
	for _, prefix := range prefixes {
		for _, n := range names {
			if strings.HasPrefix(n, prefix) && strings.HasSuffix(n, ".md") {
				if (kind == "mission" || kind == "phase") &&
					(strings.HasPrefix(n, "design-campaign-") || strings.HasPrefix(n, "design-milestone-")) {
					continue
				}
				return filepath.Join(wd, "docs", n)
			}
		}
	}
	return ""
}

func listDesignDocs(wd string) []string {
	entries, err := os.ReadDir(filepath.Join(wd, "docs"))
	if err != nil {
		return []string{}
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), "design-") {
			names = append(names, e.Name())
		}
	}
	return names
}

func ReadDesign(wd, link string, index int) (DesignDocument, error) {
	return ReadDesignKind(wd, "mission", link, index)
}

func ReadDesignKind(wd, kind, link string, index int) (DesignDocument, error) {
	return readDesign(wd, kind, link, index, nil)
}

func readDesign(wd, kind, link string, index int, docs []string) (DesignDocument, error) {
	d := DesignDocument{Status: "draft"}
	if link == "" {
		link = conventionMatch(wd, kind, index, docs)
		if link == "" {
			return d, fmt.Errorf("no design document for %s %d", kind, index)
		}
	}
	if strings.HasPrefix(link, "https://") || strings.HasPrefix(link, "http://") {
		d.Resolved = link
		return d, fmt.Errorf("remote design %s: open the URL; approval requires a local document", link)
	}
	if !filepath.IsAbs(link) {
		link = filepath.Join(wd, link)
	}
	d.Resolved = filepath.Clean(link)
	raw, err := os.ReadFile(d.Resolved)
	if err != nil {
		return d, err
	}
	meta, body := designParts(string(raw))
	d.Body = body
	if meta["status"] == "approved" && meta["approved_hash"] == designHash(body) {
		d.Status = "approved"
	}
	return d, nil
}

// Split on complete delimiter lines, preserving every byte of the body (also
// CRLF) so approval means the exact text following the frontmatter.
func designParts(raw string) (map[string]string, string) {
	meta := map[string]string{}
	lines := strings.SplitAfter(raw, "\n")
	if len(lines) == 0 || strings.TrimRight(lines[0], "\r\n") != "---" {
		return meta, raw
	}
	offset := len(lines[0])
	for _, line := range lines[1:] {
		offset += len(line)
		if strings.TrimRight(line, "\r\n") == "---" {
			return meta, raw[offset:]
		}
		key, value, ok := strings.Cut(strings.TrimSpace(line), ":")
		if ok {
			meta[key] = strings.Trim(strings.TrimSpace(value), "\"'")
		}
	}
	return map[string]string{}, raw
}
func designHash(body string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(body))) }

// ApproveDesign stamps the CURRENT body: approval is of a specific text, never
// of a file. The owner-only refusal (no unattended agent may approve) is
// enforced at the CLI boundary, which knows whether it is an agent child.
func ApproveDesign(wd, link string, index int) error {
	return ApproveDesignKind(wd, "mission", link, index)
}

func ApproveDesignKind(wd, kind, link string, index int) error {
	d, err := ReadDesignKind(wd, kind, link, index)
	if err != nil {
		return err
	}
	raw := fmt.Sprintf("---\nstatus: approved\napproved_at: %s\napproved_hash: %s\n---\n%s", time.Now().UTC().Format(time.RFC3339), designHash(d.Body), d.Body)
	info, err := os.Stat(d.Resolved)
	if err != nil {
		return err
	}
	return store.WriteAtomic(d.Resolved, []byte(raw), info.Mode().Perm())
}

// CapDesignBody caps bytes on a line boundary, never inside a UTF-8 scalar.
func CapDesignBody(body string) (string, bool) {
	const limit = 48 * 1024
	if len(body) <= limit {
		return body, false
	}
	end := strings.LastIndexByte(body[:limit], '\n')
	if end < 0 {
		return "", true
	}
	return body[:end+1], true
}

// DesignInfo is the computed JSON contract. It belongs to the read view, not
// the registry's persisted mission/campaign schema, and cannot be written back
// to commandem.toml by the roadmap writer.
type DesignInfo struct {
	// DesignStatus is none (no doc linked or found), draft, or approved.
	DesignStatus    string `json:"design_status"`
	DesignResolved  string `json:"design_resolved,omitempty"`
	DesignBody      string `json:"design_body,omitempty"`
	DesignTruncated bool   `json:"design_truncated,omitempty"`
}

type MissionView struct {
	Index int `json:"index"` // 1-based position in the source manifest, before display sorting
	registry.Mission
	DesignInfo
	// Pinned is owner view state from the support-dir pin store (pins.go),
	// never written to commandem.toml. Set by AnnotatePinned; zero value
	// (false, omitted) for a caller that never annotates, so this field is
	// purely additive to every existing consumer.
	Pinned bool `json:"pinned,omitempty"`
}

type CampaignView struct {
	registry.Campaign
	DesignInfo
	// Pinned mirrors MissionView.Pinned; see AnnotatePinned.
	Pinned bool `json:"pinned,omitempty"`
}

// designInfo is the LIST-view slice: status + resolved path, no body. The
// whole-roadmap --json is read by the app on every tab open across ~500
// missions; inlining every design body there would make it megabytes under the
// auto preference. The body rides only on `roadmap --design N --json`
// (DesignInfoWithBody), one item at a time.
func designInfo(wd, kind, link string, index int, docs []string) DesignInfo {
	d, err := readDesign(wd, kind, link, index, docs)
	if err != nil && d.Resolved == "" {
		return DesignInfo{DesignStatus: "none"}
	}
	return DesignInfo{DesignStatus: d.Status, DesignResolved: d.Resolved}
}

// DesignInfoWithBody is the per-item read: the capped body plus the list slice.
func DesignInfoWithBody(wd, kind, link string, index int) (DesignInfo, error) {
	d, err := ReadDesignKind(wd, kind, link, index)
	if err != nil {
		return DesignInfo{DesignStatus: "none", DesignResolved: d.Resolved}, err
	}
	body, truncated := CapDesignBody(d.Body)
	return DesignInfo{DesignStatus: d.Status, DesignResolved: d.Resolved,
		DesignBody: body, DesignTruncated: truncated}, nil
}

// Resolve before display sorting/merging so convention filenames always use
// authored indices and shared designs resolve in their source repository.
// docs/ is listed ONCE per view, not once per mission.
func MissionViews(wd string, missions []registry.Mission) []MissionView {
	docs := listDesignDocs(wd)
	out := make([]MissionView, 0, len(missions))
	for i, p := range missions {
		out = append(out, MissionView{Index: i + 1, Mission: p, DesignInfo: designInfo(wd, "mission", p.Design, i+1, docs)})
	}
	return out
}

func CampaignViews(wd string, campaigns []registry.Campaign) []CampaignView {
	docs := listDesignDocs(wd)
	out := make([]CampaignView, 0, len(campaigns))
	for i, m := range campaigns {
		out = append(out, CampaignView{Campaign: m, DesignInfo: designInfo(wd, "campaign", m.Design, i+1, docs)})
	}
	return out
}

// ScaffoldDesign never overwrites an existing draft or approved document.
func ScaffoldDesign(wd, kind string, index int, title string) (string, error) {
	var slug strings.Builder
	separator := false
	for _, r := range strings.ToLower(title) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if separator && slug.Len() > 0 {
				slug.WriteByte('-')
			}
			slug.WriteRune(r)
			separator = false
		} else {
			separator = true
		}
		if slug.Len() >= 80 {
			break
		}
	}
	if slug.Len() == 0 {
		slug.WriteString("untitled")
	}
	link := filepath.Join("docs", ConventionPrefix(kind, index)+slug.String()+".md")
	path := filepath.Join(wd, link)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return "", err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		if os.IsExist(err) {
			return link, nil
		}
		return "", err
	}
	body := fmt.Sprintf("---\nstatus: draft\n---\n# %s\n\n## Trigger\n\n## Evidence\n\n## Mechanism\n\n## Change\n\n## Verify gate\n\n## Confidence\n", strings.Join(strings.Fields(title), " "))
	_, err = f.WriteString(body)
	closeErr := f.Close()
	if err != nil {
		return "", err
	}
	return link, closeErr
}

func GateDesign(wd string, mission *registry.Mission, index int, force bool) error {
	d, err := ReadDesign(wd, mission.Design, index)
	if err == nil && d.Status == "approved" {
		return nil
	}
	if !force {
		return fmt.Errorf("Mission %d design is missing or draft; review it and run --set %d --approve-design before --status now (or use --force)", index, index)
	}
	mission.Comments = append(mission.Comments, registry.MissionComment{Text: "moved to now with an unapproved design (--force)", At: time.Now().UTC().Format(time.RFC3339)})
	return nil
}
