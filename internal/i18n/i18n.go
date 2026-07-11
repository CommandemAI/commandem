// Package i18n is commandem's stdlib-only message catalog for localizing the
// high-traffic user-facing strings. The verb surface stays English-first (flag
// names, keys, JSON fields never localize -- those are a machine contract); this
// only translates what a human READS: footers, section headers, confirmations,
// the common error sentences.
//
// Hand-rolled rather than golang.org/x/text, consistent with the in-house
// MCP / stream / llm protocol pattern: a key -> locale -> fmt-template map, an
// env/pref-driven active locale, and a strict fallback chain (requested locale
// -> English -> the key itself). A partial catalog is therefore never broken,
// and ADDING A LOCALE IS PURE DATA -- a deliberately good "good first issue"
// (see CONTRIBUTING). The JSON / golden contracts are unaffected because tests
// run under the default "en" locale and English templates stay byte-identical
// to the literals they replaced.
package i18n

import (
	"fmt"
	"os"
	"strings"
	"sync"
)

// DefaultLocale is the mandatory base locale: every key MUST have an "en"
// template (it is the ultimate fallback), and an unset/unknown locale resolves
// here.
const DefaultLocale = "en"

var (
	mu     sync.RWMutex
	active = DefaultLocale
)

// T returns the template for key in the active locale with args applied
// (fmt.Sprintf). Fallback chain: active locale -> English -> the key string
// itself (so a missing key is visible and debuggable, never a panic or blank).
func T(key string, args ...any) string {
	mu.RLock()
	loc := active
	mu.RUnlock()

	tmpl := lookup(key, loc)
	if tmpl == "" {
		return key // last resort: surface the key so the gap is obvious
	}
	if len(args) == 0 {
		return tmpl
	}
	return fmt.Sprintf(tmpl, args...)
}

// Plural selects base+".one" when n == 1, else base+".other", then applies
// args (the caller passes n explicitly where the template needs it, e.g.
// Plural(k, "items", k)). English-centric two-form plural; languages with
// richer plural rules can still localize each of the two forms, which covers
// the CLI's needs without a full CLDR plural engine.
func Plural(n int, base string, args ...any) string {
	suffix := ".other"
	if n == 1 {
		suffix = ".one"
	}
	return T(base+suffix, args...)
}

// lookup resolves key for loc with English fallback. Returns "" only when the
// key is absent entirely (T then surfaces the key).
func lookup(key, loc string) string {
	m, ok := messages[key]
	if !ok {
		return ""
	}
	if t, ok := m[loc]; ok && t != "" {
		return t
	}
	return m[DefaultLocale]
}

// Detect resolves a language subtag from the environment, in precedence order:
// COMMANDEM_LANG (commandem-specific override), then the POSIX LC_ALL / LC_MESSAGES
// / LANG. The value is reduced to its primary subtag and lowercased
// ("es_ES.UTF-8" -> "es"). Returns "" when nothing is set.
func Detect() string {
	for _, k := range []string{"COMMANDEM_LANG", "LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := os.Getenv(k); strings.TrimSpace(v) != "" {
			return primarySubtag(v)
		}
	}
	return ""
}

// primarySubtag strips the encoding (".UTF-8"), modifier ("@euro") and region
// ("_ES" / "-ES") to the lowercased primary language subtag.
func primarySubtag(v string) string {
	v = strings.TrimSpace(v)
	if i := strings.IndexAny(v, ".@"); i >= 0 {
		v = v[:i]
	}
	if i := strings.IndexAny(v, "_-"); i >= 0 {
		v = v[:i]
	}
	return strings.ToLower(v)
}

// SetLocale sets the active locale. An empty arg falls back to env Detect();
// an unsupported locale (no catalog entry) falls back to English -- so a stray
// LANG never selects an empty, key-only experience. Returns the locale actually
// set. Concurrency-safe.
func SetLocale(loc string) string {
	if loc == "" {
		loc = Detect()
	}
	loc = primarySubtag(loc)
	if loc == "" || !Available(loc) {
		loc = DefaultLocale
	}
	mu.Lock()
	active = loc
	mu.Unlock()
	return loc
}

// Available reports whether the catalog carries ANY template for loc (English
// is always available). Used to reject an unsupported locale before it becomes
// active.
func Available(loc string) bool {
	loc = primarySubtag(loc)
	if loc == DefaultLocale {
		return true
	}
	for _, m := range messages {
		if _, ok := m[loc]; ok {
			return true
		}
	}
	return false
}

// Locale returns the active locale subtag.
func Locale() string {
	mu.RLock()
	defer mu.RUnlock()
	return active
}

// Locales lists every locale the catalog has at least one translation for
// (always includes English), sorted with English first. For `commandem prefs`
// to advertise what's available.
func Locales() []string {
	seen := map[string]bool{DefaultLocale: true}
	for _, m := range messages {
		for loc := range m {
			seen[loc] = true
		}
	}
	out := []string{DefaultLocale}
	for loc := range seen {
		if loc != DefaultLocale {
			out = append(out, loc)
		}
	}
	// stable-ish: English first, rest in a deterministic order
	for i := 1; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j] < out[i] {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}
