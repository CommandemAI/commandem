package support

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
)

// LoadDotenv fills MISSING environment variables from commandem's .env files, so
// provider keys (GOOGLE_AI_STUDIO_API_KEY / GEMINI_API_KEY / OPENAI_API_KEY,
// ...) work without a manual `export`. It NEVER overrides a variable already
// present in the real environment -- the real env always wins -- and it is a
// no-op under POLARIS_NO_DOTENV=1.
//
// Two files, precedence real env > cwd .env > support-dir .env:
//  1. ./.env -- loaded ONLY if you have TRUSTED this directory (`commandem env
//     --allow`), direnv-style. Trust is pinned to the file's content, so a
//     changed .env re-requires trust. An untrusted (or drifted) .env is ignored
//     with a one-line notice -- so cd'ing into someone else's repo can't
//     silently pull in its env (redirect LLM traffic, disable a guard, ...).
//  2. <support dir>/.env -- commandem's own TRUSTED config home, always loaded,
//     read by the installed binary + the menubar regardless of cwd.
//
// No external dependency (stdlib-first): a tiny KEY=VALUE parser, not godotenv.
func LoadDotenv() {
	if os.Getenv("POLARIS_NO_DOTENV") != "" {
		return
	}
	loadCwdDotenv()              // cwd first (wins) -- gated on directory trust
	loadDotenvFile(Path(".env")) // support-dir home -- always trusted
}

// AliasCommandemEnv mirrors every COMMANDEM_* environment variable onto its
// legacy POLARIS_* name when the POLARIS_ one is UNSET, so the brand rename
// accepts the new COMMANDEM_* names without touching the ~60 os.Getenv call
// sites (they still read POLARIS_*). The real POLARIS_* always wins if both are
// set, so nobody's existing setup changes. Idempotent -- safe to call before
// AND after LoadDotenv (once for shell-set control vars like
// COMMANDEM_NO_DOTENV, once for vars a .env file provides).
func AliasCommandemEnv() {
	const newPrefix, oldPrefix = "COMMANDEM_", "POLARIS_"
	for _, kv := range os.Environ() {
		i := strings.IndexByte(kv, '=')
		if i < 0 {
			continue
		}
		k := kv[:i]
		if !strings.HasPrefix(k, newPrefix) {
			continue
		}
		legacy := oldPrefix + k[len(newPrefix):]
		if _, ok := os.LookupEnv(legacy); !ok {
			os.Setenv(legacy, kv[i+1:])
		}
	}
}

// loadDotenvFile fills missing env vars from one TRUSTED .env file. A missing
// file is normal (not an error).
func loadDotenvFile(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	applyDotenv(f)
}

// loadCwdDotenv loads ./.env only when the current directory is trusted and the
// file still matches the trusted content; otherwise it is ignored with a notice.
func loadCwdDotenv() {
	data, err := os.ReadFile(".env")
	if err != nil {
		return // absent is normal
	}
	if cwdEnvTrusted(data) {
		applyDotenv(bytes.NewReader(data))
		return
	}
	// Notice only at an interactive terminal -- a human who might be confused why
	// their key isn't loading. Never spam the menubar / scripts / piped output
	// (which run this on every command).
	if fi, err := os.Stderr.Stat(); err == nil && fi.Mode()&os.ModeCharDevice != 0 {
		fmt.Fprintln(os.Stderr,
			"commandem: ./.env present but this directory is not trusted -- ignoring it. `commandem env --allow` to load it.")
	}
}

// applyDotenv sets each parsed KEY=VALUE that the environment does not already
// have. A malformed line is skipped, never fatal.
func applyDotenv(r io.Reader) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		k, v, ok := parseDotenvLine(sc.Text())
		if !ok {
			continue
		}
		if _, exists := os.LookupEnv(k); !exists {
			_ = os.Setenv(k, v)
		}
	}
}

// --- directory trust (direnv-style) --------------------------------------

type envTrustStore struct {
	// Trusted maps an absolute directory to the sha256 (hex) of the .env content
	// that was trusted there. Pinning to content means editing .env re-requires
	// `commandem env --allow`, so a trusted dir's .env can't be swapped silently.
	Trusted map[string]string `json:"trusted"`
}

func envTrustPath() string { return Path("env_trust.json") }

func loadEnvTrust() envTrustStore {
	var t envTrustStore
	if data, err := os.ReadFile(envTrustPath()); err == nil {
		_ = json.Unmarshal(data, &t)
	}
	if t.Trusted == nil {
		t.Trusted = map[string]string{}
	}
	return t
}

func saveEnvTrust(t envTrustStore) error {
	data, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(Dir(), 0o755); err != nil {
		return err
	}
	tmp := envTrustPath() + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, envTrustPath())
}

func dotenvHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func cwdEnvTrusted(data []byte) bool {
	dir, err := os.Getwd()
	if err != nil {
		return false
	}
	want, ok := loadEnvTrust().Trusted[dir]
	return ok && want == dotenvHash(data)
}

// EnvStatus is the current directory's .env trust state, for `commandem env`.
type EnvStatus struct {
	Dir     string   `json:"dir"`
	Present bool     `json:"present"`
	Trusted bool     `json:"trusted"`
	Drifted bool     `json:"drifted"` // trusted once, but the file changed since
	Keys    []string `json:"keys,omitempty"`
}

// CwdEnvStatus reports whether the current directory has a .env and its trust.
func CwdEnvStatus() EnvStatus {
	dir, _ := os.Getwd()
	st := EnvStatus{Dir: dir}
	data, err := os.ReadFile(".env")
	if err != nil {
		return st
	}
	st.Present = true
	st.Keys = dotenvKeys(data)
	if h, ok := loadEnvTrust().Trusted[dir]; ok {
		if h == dotenvHash(data) {
			st.Trusted = true
		} else {
			st.Drifted = true
		}
	}
	return st
}

// TrustCwdEnv records the current directory's .env as trusted, pinned to its
// current content. Returns the dir and the keys it will now load.
func TrustCwdEnv() (dir string, keys []string, err error) {
	dir, err = os.Getwd()
	if err != nil {
		return "", nil, err
	}
	data, err := os.ReadFile(".env")
	if err != nil {
		return dir, nil, fmt.Errorf("no ./.env to trust in %s", dir)
	}
	t := loadEnvTrust()
	t.Trusted[dir] = dotenvHash(data)
	return dir, dotenvKeys(data), saveEnvTrust(t)
}

// RevokeCwdEnv removes trust for the current directory's .env.
func RevokeCwdEnv() (dir string, wasTrusted bool, err error) {
	dir, err = os.Getwd()
	if err != nil {
		return "", false, err
	}
	t := loadEnvTrust()
	_, wasTrusted = t.Trusted[dir]
	delete(t.Trusted, dir)
	return dir, wasTrusted, saveEnvTrust(t)
}

// TrustedEnvDirs returns the trusted directories, sorted.
func TrustedEnvDirs() []string {
	t := loadEnvTrust()
	dirs := make([]string, 0, len(t.Trusted))
	for d := range t.Trusted {
		dirs = append(dirs, d)
	}
	sort.Strings(dirs)
	return dirs
}

func dotenvKeys(data []byte) []string {
	var keys []string
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		if k, _, ok := parseDotenvLine(sc.Text()); ok {
			keys = append(keys, k)
		}
	}
	return keys
}

// --- KEY=VALUE parsing ----------------------------------------------------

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
