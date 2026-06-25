package sessiongraph

import "strings"

// MinGraphMessages is the floor on user+assistant turns for a session to enter
// the graph. Below it a session is a one-shot fragment with nothing meaningful
// to relate -- it only adds a noisy node.
const MinGraphMessages = 4

// IsProbe reports whether a session title looks like a throwaway probe/canary
// rather than real work: the byproducts of provider self-checks
// (`eval --check --live`, `route --run`), connectivity pings, and quota/credit
// lookups. These pollute the similarity graph -- they cluster tightly with each
// other (often cosine ~1.0) and drown out the genuine work sessions -- so the
// graph build skips them. Conservative by design: it matches only clear probe
// shapes, not merely short titles.
func IsProbe(title string) bool {
	t := strings.ToLower(strings.TrimSpace(title))
	if t == "" {
		return false
	}
	if probeExact[t] {
		return true
	}
	for _, p := range probePrefixes {
		if strings.HasPrefix(t, p) {
			return true
		}
	}
	return false
}

var probeExact = map[string]bool{
	"hi": true, "hey": true, "ping": true, "pong": true, "ok": true, "test": true,
	"quota": true, "credits": true, "usage": true, "usage-credits": true,
	"usage credits": true,
}

var probePrefixes = []string{
	"reply ", "reply with", "respond with", "reply concisely",
	"what model are you", "in one short sentence, what model",
}
