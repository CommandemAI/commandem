package privacy

import (
	"net/url"
	"regexp"
	"sort"
	"strings"
)

var httpURLPattern = regexp.MustCompile("(?i)\\bhttps?://[^\\s<>\"'`]+")

// Preserve explicit payment language outside an ordinary URL as well as
// payment-bearing path/query names. A checksum alone is not such context.
var paymentTextPattern = regexp.MustCompile(`(?i)\b(?:(?:payment|credit|debit)[ _-]*card|card(?:[ _-]*(?:number|no))?|pan)\s*[:=]`)

type urlIdentifierRange struct{ start, end int }

// opaqueURLIdentifierRanges recognizes only complete, valid HTTP(S) URLs.
// These ranges exclude only numeric payment-card candidates; secrets, email,
// SSN and operator detectors continue to inspect the original unmodified text.
// No URL is fetched. This is contextual precision, not a claim that URL
// contents are safe or that a checksum can identify real payment information.
func opaqueURLIdentifierRanges(line string) []urlIdentifierRange {
	if paymentTextPattern.MatchString(line) {
		return nil
	}
	var ranges []urlIdentifierRange
	for _, match := range httpURLPattern.FindAllStringIndex(line, -1) {
		raw := strings.TrimRight(line[match[0]:match[1]], ".,;:!?)]}")
		parsed, err := url.Parse(raw)
		if err != nil || parsed.Hostname() == "" || parsed.User != nil ||
			(!strings.EqualFold(parsed.Scheme, "http") && !strings.EqualFold(parsed.Scheme, "https")) {
			continue
		}
		query, err := url.ParseQuery(parsed.RawQuery)
		if err != nil {
			continue // malformed URL-like input retains ordinary scanning
		}
		payment := false
		for key := range query {
			payment = payment || paymentURLField(key)
		}
		for _, segment := range strings.Split(parsed.Path, "/") {
			payment = payment || paymentURLField(segment)
		}
		if payment {
			continue
		}
		// Use raw byte boundaries, not parsed.Host length: URL parsing may
		// unescape host bytes. Neither authority nor fragment is in this
		// path/query-only precision exception.
		authorityStart := strings.Index(raw, "://") + 3
		delimiter := strings.IndexAny(raw[authorityStart:], "/?#")
		if delimiter < 0 {
			continue
		}
		authorityEnd, end := authorityStart+delimiter, len(raw)
		if fragment := strings.IndexByte(raw, '#'); fragment >= 0 {
			end = fragment
		}
		if authorityEnd < end {
			ranges = append(ranges, urlIdentifierRange{match[0] + authorityEnd, match[0] + end})
		}
	}
	return ranges
}

func paymentURLField(value string) bool {
	// Common structured query keys such as card[number] must retain their
	// payment meaning; an opaque record_id remains an ordinary identifier.
	for _, component := range strings.FieldsFunc(value, func(r rune) bool { return r == '[' || r == ']' || r == '.' }) {
		key := strings.ToLower(strings.NewReplacer("_", "", "-", "", " ", "").Replace(component))
		switch key {
		case "card", "cards", "cardnumber", "cardno", "creditcard", "creditcardnumber",
			"debitcard", "debitcardnumber", "payment", "payments", "paymentcard",
			"paymentcardnumber", "checkout", "pan", "cc", "ccn", "ccnumber", "bankaccount", "iban":
			return true
		}
	}
	return false
}

func inOpaqueURLIdentifier(start, end int, ranges []urlIdentifierRange) bool {
	i := sort.Search(len(ranges), func(i int) bool { return ranges[i].end > start })
	return i < len(ranges) && start >= ranges[i].start && end <= ranges[i].end
}
