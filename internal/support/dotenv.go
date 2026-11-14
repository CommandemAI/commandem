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
// no-op under COMMANDEM_NO_DOTENV=1.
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
	if os.Getenv("COMMANDEM_NO_DOTENV") != "" {
		return
	}
	loadCwdDotenv() // cwd first (wins) -- gated on directory trust
	// The support-dir .env is TRUSTED BY DESIGN, and audit H2 asks that the
	// design be stated rather than implied: it is the user's own home for
	// provider keys, written by `commandem env`. It is also agent-WRITABLE
	// like every file under the support dir, so an unattended run could in
	// principle plant a var there -- which is why the escalation-relevant
	// vars it could set (COMMANDEM_POWER_MODE, CHAT_ALLOW_OVERRIDE,
	// NO_SANDBOX, PLUGIN/AGENT_RUN markers) are IGNORED from this file:
	// posture belongs to settings.toml + the policy verbs, which
	// agentSelfGate refuses inside a run.
	loadDotenvFileFiltered(Path(".env"), escalationVars)
}

// AliasCommandemEnv accepts the LEGACY POLARIS_* environment variables by
// mirroring each onto its canonical COMMANDEM_* name when the COMMANDEM_ one is
// UNSET. The code reads COMMANDEM_* everywhere; this keeps an older setup that
// still exports POLARIS_* working. An explicit COMMANDEM_* always wins.
// Idempotent -- safe to call before AND after LoadDotenv (once for shell-set
// control vars like POLARIS_NO_DOTENV, once for vars a .env file provides).
func AliasCommandemEnv() {
	const canonPrefix, legacyPrefix = "COMMANDEM_", "POLARIS_"
	for _, kv := range os.Environ() {
		i := strings.IndexByte(kv, '=')
		if i < 0 {
			continue
		}
		k := kv[:i]
		if !strings.HasPrefix(k, legacyPrefix) {
			continue
		}
		canon := canonPrefix + k[len(legacyPrefix):]
		if _, ok := os.LookupEnv(canon); !ok {
			os.Setenv(canon, kv[i+1:])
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

// escalationVars are environment names the SUPPORT-DIR .env may not set
// (audit H2): these select traffic destinations or change guardrail posture,
// and the file is writable by the agents those controls constrain. Provider
// credential payloads and ordinary config still load normally.
var escalationVars = func() map[string]bool {
	vars := map[string]bool{
		"COMMANDEM_POWER_MODE":          true,
		"COMMANDEM_CHAT_ALLOW_OVERRIDE": true,
		"COMMANDEM_CHAT_ALLOW_ELEVATED": true,
		"COMMANDEM_CHAT_AUTONOMY":       true,
		"COMMANDEM_NO_SANDBOX":          true,
		"COMMANDEM_AGENT_RUN":           true,
		"COMMANDEM_RUN_ID":              true, // attribution: a planted id would forge parent_run_id
		"COMMANDEM_PLUGIN":              true,
		// internal/stashguard's two env vars change the git-stash guardrail
		// posture exactly like COMMANDEM_NO_SANDBOX changes the sandbox one, and
		// the support-dir .env is writable by the very agents this guard
		// constrains -- same self-escalation shape the 2026-07-24 hard-floor
		// hole closed for unsafe_allow. An agent that could write its own
		// override/disable into this file would defeat the guard silently on
		// every subsequent spawn.
		"COMMANDEM_ALLOW_STASH":    true,
		"COMMANDEM_NO_STASH_GUARD": true,
		// Choosing a provider executable changes what code an unattended run starts.
		"COMMANDEM_CLAUDE_BIN": true,
		// Writable support state cannot choose data destinations, expand the
		// egress policy, or turn display masking off. Explicit process and
		// content-trusted cwd inputs keep their existing authority.
		"COMMANDEM_LOCAL_LLM_URL": true,
		"ANTHROPIC_BASE_URL":      true,
		"COMMANDEM_EGRESS_ALLOW":  true,
		"COMMANDEM_NO_REDACT":     true,
	}
	// AliasCommandemEnv runs after dotenv loading. Refuse every legacy twin
	// alongside its canonical name so aliasing cannot reactivate a refused key.
	for key := range vars {
		if strings.HasPrefix(key, "COMMANDEM_") {
			vars["POLARIS_"+strings.TrimPrefix(key, "COMMANDEM_")] = true
		}
	}
	return vars
}()

// loadDotenvFileFiltered is loadDotenvFile with a refusal set. A refused
// assignment is skipped with a stderr note -- never silent, per the
// disclosure invariant.
func loadDotenvFileFiltered(path string, refuse map[string]bool) {
	prev := map[string]string{}
	for k := range refuse {
		if v, ok := os.LookupEnv(k); ok {
			prev[k] = v
		}
	}
	loadDotenvFile(path)
	for k := range refuse {
		cur, ok := os.LookupEnv(k)
		was, had := prev[k]
		if ok && (!had || cur != was) {
			fmt.Fprintf(os.Stderr, "commandem: ignoring %s from the support-dir .env (this source cannot set routing or guardrail authority; use an explicit owner environment or content-trusted cwd .env; see docs)\n", k)
			if had {
				_ = os.Setenv(k, was)
			} else {
				_ = os.Unsetenv(k)
			}
		}
	}
}
