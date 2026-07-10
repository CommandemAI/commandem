package support

import (
	"bufio"
	"os"
	"strings"
)

// LoadDotenv fills MISSING environment variables from polaris's .env files, so
// provider keys (GOOGLE_AI_STUDIO_API_KEY / GEMINI_API_KEY / OPENAI_API_KEY,
// ...) work without a manual `export`. It NEVER overrides a variable already
// present in the real environment -- the real env always wins -- and it is a
// no-op under POLARIS_NO_DOTENV=1.
//
// Two files, in this precedence (real env > cwd .env > support-dir .env):
//  1. ./.env -- a dev convenience: running polaris from a repo that keeps its
//     keys in .env picks them up. Loaded first, so it wins over the global home.
//  2. <support dir>/.env -- polaris's canonical config home, read by the
//     installed binary + the menubar regardless of cwd. Fills whatever is still
//     unset.
//
// Because each file only sets vars the environment lacks, the earlier-loaded
// (more specific) file wins, and nothing overrides the real environment. No
// external dependency (stdlib-first): a tiny KEY=VALUE parser, not godotenv.
func LoadDotenv() {
	if os.Getenv("POLARIS_NO_DOTENV") != "" {
		return
	}
	// The cwd .env is UNTRUSTED (you may have just cd'd into someone else's
	// repo): it may set only provider SECRETS, never behavioral/endpoint config
	// -- otherwise a hostile repo's .env could redirect LLM/embedding traffic
	// (POLARIS_LOCAL_LLM_URL, ...) or disable a guard (POLARIS_NO_SANDBOX)
	// silently. The support-dir .env is polaris's own trusted config home and
	// keeps full power.
	loadDotenvFile(".env", true)        // cwd: secrets only
	loadDotenvFile(Path(".env"), false) // support-dir: full
}

// loadDotenvFile fills missing env vars from one .env file. When secretsOnly, a
// key is applied only if it looks like a provider secret (cwdSafeKey) -- the
// untrusted-cwd protection. A missing file is normal (not an error); a
// malformed line is skipped, never fatal.
func loadDotenvFile(path string, secretsOnly bool) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		k, v, ok := parseDotenvLine(sc.Text())
		if !ok {
			continue
		}
		if secretsOnly && !cwdSafeKey(k) {
			continue
		}
		if _, exists := os.LookupEnv(k); !exists {
			_ = os.Setenv(k, v)
		}
	}
}

// cwdSafeKey reports whether an untrusted cwd .env may set this variable: only a
// provider SECRET (an API key/token), never the POLARIS_* namespace (all of
// polaris's endpoint/behavioral/guard knobs) or a general var like PATH. The
// support-dir .env bypasses this (it is trusted).
func cwdSafeKey(k string) bool {
	up := strings.ToUpper(k)
	if strings.HasPrefix(up, "POLARIS_") {
		return false
	}
	return strings.Contains(up, "API_KEY") || strings.Contains(up, "APIKEY") ||
		strings.HasSuffix(up, "_TOKEN") || strings.Contains(up, "SECRET") ||
		strings.HasSuffix(up, "_KEY")
}

// parseDotenvLine parses one `KEY=VALUE` (or `export KEY=VALUE`) line. Blank
// lines and #-comments return ok=false. A quoted value keeps its contents
// verbatim (incl. a `#`); an unquoted value drops a trailing #-comment.
func parseDotenvLine(line string) (key, val string, ok bool) {
	s := strings.TrimSpace(line)
	if s == "" || strings.HasPrefix(s, "#") {
		return "", "", false
	}
	s = strings.TrimPrefix(s, "export ")
	eq := strings.IndexByte(s, '=')
	if eq <= 0 {
		return "", "", false
	}
	key = strings.TrimSpace(s[:eq])
	if !validEnvKey(key) {
		return "", "", false
	}
	val = strings.TrimSpace(s[eq+1:])
	if len(val) >= 2 && (val[0] == '"' || val[0] == '\'') && val[len(val)-1] == val[0] {
		val = val[1 : len(val)-1] // quoted: verbatim contents
	} else if i := strings.IndexByte(val, '#'); i >= 0 {
		val = strings.TrimSpace(val[:i]) // unquoted trailing comment
	}
	return key, val, true
}

// validEnvKey accepts the POSIX-ish env name charset ([A-Za-z0-9_]), so a stray
// non-assignment line can't inject a garbage key.
func validEnvKey(k string) bool {
	if k == "" {
		return false
	}
	for _, r := range k {
		if r != '_' && !(r >= 'A' && r <= 'Z') && !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}
