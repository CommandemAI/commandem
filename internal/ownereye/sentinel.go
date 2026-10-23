package ownereye

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// SurfaceJSON is one --json surface's raw wire bytes, exactly as the apps
// receive them. The caller gathers these (self-exec'ing the real binary, or
// marshaling the same in-process struct the verb marshals) -- this package
// only scans bytes it is handed.
type SurfaceJSON struct {
	Surface string
	JSON    []byte
}

// zeroTimePattern matches Go's time.Time zero value serialized by
// encoding/json: "0001-01-01T00:00:00Z" (RFC3339) with an optional
// fractional-second suffix. A field holding this is either a legitimate
// "never happened" sentinel the consumer must IsZero()-guard before
// formatting, or -- if the consumer doesn't guard it -- an age/duration
// computed from the year 1 (a multi-millennium number on screen).
var zeroTimePattern = regexp.MustCompile(`^0001-01-01T00:00:00(\.0+)?Z?$`)

// A formatted non-finite duration such as NaNh needs its own hit; another
// negative age must not mask it. Restrict unit-bearing tokens to age fields
// so genuine display names containing NaN or Inf remain ordinary text.
var nonFiniteAgePattern = regexp.MustCompile(`^(?:NaN|[+-]?Inf)(?:ns|us|µs|μs|ms|s|m|h)$`)

// nameFields are the display-name-shaped keys worth flagging when empty.
// Deliberately short: most empty strings in a JSON payload are legitimate
// (an unset icon, an empty detail); these three are the ones a list row
// renders AS the row's identity, so an empty value is a blank row the
// owner can't act on.
var nameFields = map[string]bool{"name": true, "project": true, "title": true}

// ScanSentinels walks each surface's parsed JSON for the wire-level
// symptoms of a render bug waiting to happen, without needing the Swift/TS
// consumer to actually run: a Go zero-time value, a literal non-finite
// number (NaN/Inf, which encoding/json can only have escaped into a
// string), a negative age/duration, or an empty display name. A surface
// whose own JSON fails to parse is itself a failing finding -- a surface
// the apps read must emit valid JSON, full stop.
func ScanSentinels(surfaces []SurfaceJSON) []Finding {
	var findings []Finding
	for _, surf := range surfaces {
		var v any
		if err := json.Unmarshal(surf.JSON, &v); err != nil {
			findings = append(findings, Finding{
				Name:    surf.Surface,
				Status:  StatusFail,
				Message: fmt.Sprintf("%s: --json output did not parse: %v", surf.Surface, err),
				Fix:     fmt.Sprintf("fix %s's --json encoder; every surface the apps read must emit valid JSON", surf.Surface),
			})
			continue
		}
		var hits []string
		walkSentinel("", v, &hits)
		if len(hits) == 0 {
			findings = append(findings, Finding{
				Name:    surf.Surface,
				Status:  StatusPass,
				Message: fmt.Sprintf("%s: no zero-time, non-finite, negative-age, or empty-name sentinels found", surf.Surface),
			})
			continue
		}
		sort.Strings(hits)
		const maxShown = 8
		shown := hits
		var more int
		if len(shown) > maxShown {
			more = len(shown) - maxShown
			shown = shown[:maxShown]
		}
		msg := fmt.Sprintf("%s: %d sentinel hit(s): %s", surf.Surface, len(hits), strings.Join(shown, "; "))
		if more > 0 {
			msg += fmt.Sprintf(" (+%d more)", more)
		}
		findings = append(findings, Finding{
			Name:     surf.Surface,
			Status:   StatusFail,
			Message:  msg,
			Fix:      fmt.Sprintf("%s is leaking a zero-value time, a non-finite/negative age, or an empty display name onto the wire -- guard time.IsZero() and the computed duration before serializing, or omit the field entirely when there is nothing to report", surf.Surface),
			Evidence: map[string]any{"hits": hits},
		})
	}
	return findings
}

// walkSentinel recurses through a parsed JSON value, checking every string
// and number leaf against the sentinel patterns above. path is the
// JSON-pointer-ish breadcrumb reported in a hit (e.g.
// "sources.polaris[12].claude.waiting_since").
func walkSentinel(path string, v any, hits *[]string) {
	switch t := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			child := t[k]
			childPath := k
			if path != "" {
				childPath = path + "." + k
			}
			checkLeaf(k, childPath, child, hits)
			walkSentinel(childPath, child, hits)
		}
	case []any:
		for i, el := range t {
			childPath := fmt.Sprintf("%s[%d]", path, i)
			walkSentinel(childPath, el, hits)
		}
	}
}

func checkLeaf(key, path string, v any, hits *[]string) {
	switch s := v.(type) {
	case string:
		switch {
		case zeroTimePattern.MatchString(s):
			*hits = append(*hits, fmt.Sprintf("%s = %q (zero time)", path, s))
		case s == "NaN" || s == "Inf" || s == "-Inf" || s == "+Inf" || looksLikeAgeField(key) && nonFiniteAgePattern.MatchString(s):
			*hits = append(*hits, fmt.Sprintf("%s = %q (non-finite)", path, s))
		case looksLikeAgeField(key) && strings.HasPrefix(strings.TrimSpace(s), "-"):
			*hits = append(*hits, fmt.Sprintf("%s = %q (negative age)", path, s))
		case nameFields[key] && s == "":
			*hits = append(*hits, fmt.Sprintf("%s = \"\" (empty display name)", path))
		}
	case float64:
		if looksLikeAgeField(key) && s < 0 {
			*hits = append(*hits, fmt.Sprintf("%s = %v (negative)", path, s))
		}
	}
}

func looksLikeAgeField(key string) bool {
	lower := strings.ToLower(key)
	return lower == "age" || strings.HasSuffix(lower, "_age") || strings.HasSuffix(lower, "_ago") ||
		strings.HasSuffix(lower, "_ms") || strings.HasSuffix(lower, "_seconds") || strings.HasSuffix(lower, "elapsed")
}

// CountClaim is one surface's self-reported count placed next to the
// ACTUAL count computed from the same payload (e.g. inbox's top-level
// "total" vs len(items), or status's summary.attention vs
// len(summary.attention_projects)). This is exactly the "bell's actionable
// count vs inbox total vs sidebar attention count" class: a dashboard whose
// badge disagrees with the list underneath it.
type CountClaim struct {
	Surface string
	Field   string
	Claimed int
	Actual  int
}

// ScoreCountConsistency flags any claim where the surface's own reported
// count does not match the count this package (or the caller) derived from
// the same data.
func ScoreCountConsistency(claims []CountClaim) []Finding {
	var findings []Finding
	for _, c := range claims {
		name := fmt.Sprintf("%s:%s", c.Surface, c.Field)
		if c.Claimed == c.Actual {
			findings = append(findings, Finding{
				Name:    name,
				Status:  StatusPass,
				Message: fmt.Sprintf("%s claims %d, matches the actual count %d", name, c.Claimed, c.Actual),
			})
			continue
		}
		findings = append(findings, Finding{
			Name:     name,
			Status:   StatusFail,
			Message:  fmt.Sprintf("%s claims %d but the actual count is %d", name, c.Claimed, c.Actual),
			Fix:      fmt.Sprintf("recompute %s's %q field from the same slice it is reported against, or the badge and the list will read as disagreeing to the owner", c.Surface, c.Field),
			Evidence: map[string]any{"claimed": c.Claimed, "actual": c.Actual},
		})
	}
	return findings
}

// ScoreRenderSentinels combines the generic sentinel scan with the explicit
// count-consistency claims into one Check -- the "render sentinels" audit
// item.
func ScoreRenderSentinels(surfaces []SurfaceJSON, claims []CountClaim) Check {
	findings := append(ScanSentinels(surfaces), ScoreCountConsistency(claims)...)
	return rollUp("render_sentinels", "no zero-time, non-finite/negative-age, empty-name, or count-mismatch sentinels found", findings)
}
