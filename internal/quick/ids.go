package quick

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// FrequentID is the stable id of a Frequent item: a hash of the normalized
// text (lowercased, whitespace collapsed, trailing punctuation trimmed -- the
// same normalization suggest.Retrieve uses to collapse duplicates), so the id
// survives re-ranking and re-harvesting.
func FrequentID(text string) string {
	s := strings.ToLower(strings.TrimSpace(text))
	s = strings.Join(strings.Fields(s), " ")
	s = strings.TrimRight(s, ".!?, ")
	sum := sha256.Sum256([]byte(s))
	return "freq:" + hex.EncodeToString(sum[:])[:12]
}

// SavedID is the stable id of a saved template.
func SavedID(name string) string { return "saved:" + name }
