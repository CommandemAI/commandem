package teambrief

import (
	"regexp"
	"strings"
)

// Report is a parsed closing report (report.v1). Every field is a CLAIM by the
// lane: it fills the member's result text and claimed fail-first, and only a
// verifier record makes a gate seen or verified.
type Report struct {
	Found      bool     `json:"found"`
	Unclosed   bool     `json:"unclosed,omitempty"` // opening tag without </report>
	Status     string   `json:"status,omitempty"`   // one of ReportStatuses, else empty
	Did        string   `json:"did,omitempty"`
	Checked    []string `json:"checked,omitempty"` // one entry per <checked> tag
	NotChecked string   `json:"not_checked,omitempty"`
	Next       string   `json:"next,omitempty"`
	Missing    []string `json:"missing,omitempty"` // in order: status, did, checked, not_checked, next
}

// MissingText is the recorded fact a leader sees, or "" when nothing is
// missing: "report: missing did, checked".
func (r Report) MissingText() string {
	if len(r.Missing) == 0 {
		return ""
	}
	return "report: missing " + strings.Join(r.Missing, ", ")
}

var (
	reportOpen   = regexp.MustCompile(`(?i)<report(\s[^>]*)?>`)
	statusAttr   = regexp.MustCompile(`(?i)status\s*=\s*"([^"]*)"`)
	reportClose  = regexp.MustCompile(`(?i)</report\s*>`)
	tagBodyCache = map[string]*regexp.Regexp{}
)

func tagBodies(name string) *regexp.Regexp {
	if re, ok := tagBodyCache[name]; ok {
		return re
	}
	re := regexp.MustCompile(`(?is)<` + name + `>(.*?)</` + name + `>`)
	tagBodyCache[name] = re
	return re
}

// ParseReport reads the LAST <report> block in text (an agent may quote the
// template earlier), tolerates missing tags and an unclosed block, and names
// what is missing. It never errors and never guesses: an echoed template
// status such as "done|blocked|partial" is not a status.
func ParseReport(text string) Report {
	var r Report
	opens := reportOpen.FindAllStringSubmatchIndex(text, -1)
	if len(opens) == 0 {
		r.Missing = []string{"status", "did", "checked", "not_checked", "next"}
		return r
	}
	r.Found = true
	last := opens[len(opens)-1]
	attrs := ""
	if last[2] >= 0 {
		attrs = text[last[2]:last[3]]
	}
	body := text[last[1]:]
	if loc := reportClose.FindStringIndex(body); loc != nil {
		body = body[:loc[0]]
	} else {
		r.Unclosed = true
	}
	if m := statusAttr.FindStringSubmatch(attrs); m != nil {
		if s := strings.ToLower(strings.TrimSpace(m[1])); inSet(ReportStatuses, s) {
			r.Status = s
		}
	}
	one := func(name string) string {
		if m := tagBodies(name).FindAllStringSubmatch(body, -1); len(m) > 0 {
			return strings.TrimSpace(m[len(m)-1][1])
		}
		return ""
	}
	r.Did = one("did")
	r.NotChecked = one("not_checked")
	r.Next = one("next")
	for _, m := range tagBodies("checked").FindAllStringSubmatch(body, -1) {
		if s := strings.TrimSpace(m[1]); s != "" {
			r.Checked = append(r.Checked, s)
		}
	}
	for _, f := range []struct {
		name string
		ok   bool
	}{{"status", r.Status != ""}, {"did", r.Did != ""}, {"checked", len(r.Checked) > 0}, {"not_checked", r.NotChecked != ""}, {"next", r.Next != ""}} {
		if !f.ok {
			r.Missing = append(r.Missing, f.name)
		}
	}
	return r
}
