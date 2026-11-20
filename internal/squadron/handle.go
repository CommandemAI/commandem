package squadron

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

// maxHandleWords bounds a slug: "Beta week lanes" reads best as beta-week.
const maxHandleWords = 3

var handleFiller = map[string]bool{
	"a": true, "an": true, "the": true, "and": true, "of": true, "for": true, "to": true,
	"in": true, "on": true, "lane": true, "lanes": true, "squadron": true, "squadrons": true,
}

// Slug makes the readable handle for a title: lowercase words, filler dropped,
// at most three words, joined with hyphens. A title with nothing left reads
// "squadron".
func Slug(title string) string {
	words := strings.FieldsFunc(strings.ToLower(title), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	var kept []string
	for _, w := range words {
		if handleFiller[w] {
			continue
		}
		kept = append(kept, w)
		if len(kept) == maxHandleWords {
			break
		}
	}
	if len(kept) == 0 {
		// Only filler: fall back to the raw words so the handle still says something.
		for _, w := range words {
			kept = append(kept, w)
			if len(kept) == maxHandleWords {
				break
			}
		}
	}
	if len(kept) == 0 {
		return "squadron"
	}
	return strings.Join(kept, "-")
}

// UniqueHandle returns slug, or slug-2, slug-3, ... until it is not in taken.
func UniqueHandle(slug string, taken map[string]bool) string {
	if !taken[slug] {
		return slug
	}
	for n := 2; ; n++ {
		if h := slug + "-" + strconv.Itoa(n); !taken[h] {
			return h
		}
	}
}

func candidateList(hits []*Squadron) string {
	parts := make([]string, len(hits))
	for i, h := range hits {
		name := h.Handle
		if name == "" {
			name = h.Title
		}
		parts[i] = fmt.Sprintf("%s (%s)", name, h.ID)
	}
	return strings.Join(parts, ", ")
}
