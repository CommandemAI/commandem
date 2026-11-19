package recipe

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/CommandemAI/commandem/internal/store"
)

// Per-version recipe IMMUTABILITY.
//
// A recipe can opt into versioning by carrying a `version` frontmatter field.
// Once a (name, version) pair is installed its content is FROZEN: a later
// install of the same name+version with different bytes is refused, and you
// bump the version to change it. This mirrors the plugin hub's per-version
// immutability (no rug-pull, no silent content change under a stable version),
// applied to recipes -- but scoped so it is fully additive: an UNVERSIONED
// recipe (Version == "") never touches the ledger and keeps the original
// overwrite semantics, so nothing existing changes.
//
// Two durable artifacts back it, both under the user recipe dir:
//   - versions/<name>/<version>.md : the immutable snapshot of each version
//     (canonical markdown), retrievable via GetVersion.
//   - versions.json                : the ledger, name -> version -> content
//     hash. It is the integrity anchor -- GetVersion verifies a snapshot
//     against its recorded hash, so a hand-edited snapshot is caught rather
//     than silently served.

// versionLedgerSchema bumps ONLY on a breaking change to the ledger shape;
// added fields are additive (same discipline as the other state files).
const versionLedgerSchema = 1

// versionRe validates a version string so it maps cleanly to a filename and can
// never traverse out of the versions dir: alphanumeric start, then alphanumeric
// plus the dotted-semver punctuation (`. _ + -`). No slash, no leading dot, so
// "..", "a/b", and "/etc" are all rejected.
var versionRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]*$`)

// versionLedger is the durable record of every (recipe, version) ever
// installed, keyed name -> version -> content hash.
type versionLedger struct {
	SchemaVersion int                          `json:"schema_version"`
	Recipes       map[string]map[string]string `json:"recipes"`
}

// VersionInfo is one recorded immutable version of a recipe.
type VersionInfo struct {
	Version string `json:"version"`
	Hash    string `json:"hash"`
}

// ContentHash is a stable fingerprint of a recipe's intrinsic content
// EXCLUDING its version string, so identical content under the same version
// hashes the same (idempotent reinstall) while the same body under a bumped
// version is a distinct, allowed record. It is the value the immutability check
// compares.
func ContentHash(r Recipe) string {
	c := r
	c.Version = ""
	sum := sha256.Sum256([]byte(ToMarkdown(c)))
	return hex.EncodeToString(sum[:])
}

func versionLedgerPath() (string, error) {
	dir, err := userDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "versions.json"), nil
}

func versionSnapshotPath(name, version string) (string, error) {
	dir, err := userDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "versions", name, version+".md"), nil
}

// loadVersionLedger reads the ledger, self-healing to empty on a missing file
// and QUARANTINING (never silently overwriting) a corrupt one, per the
// state-file durability doctrine.
func loadVersionLedger() versionLedger {
	empty := versionLedger{SchemaVersion: versionLedgerSchema, Recipes: map[string]map[string]string{}}
	path, err := versionLedgerPath()
	if err != nil {
		return empty
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return empty // missing -> empty (the common first-run case)
	}
	var got versionLedger
	if err := json.Unmarshal(b, &got); err != nil {
		_, _ = store.QuarantineCorrupt(path) // keep the bytes as versions.json.corrupt
		return empty
	}
	if got.Recipes == nil {
		got.Recipes = map[string]map[string]string{}
	}
	return got
}

func saveVersionLedger(l versionLedger) error {
	path, err := versionLedgerPath()
	if err != nil {
		return err
	}
	l.SchemaVersion = versionLedgerSchema
	data, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(path, data, 0o644)
}

// installVersioned is the Install path for a recipe that carries a version. It
// enforces immutability and, for a genuinely new version, writes an immutable
// snapshot + records its hash + updates the current <name>.md pointer.
//
// Return value matches Install's contract: (true, nil) wrote a new version,
// (false, nil) was an idempotent no-op (this exact version+content already
// present), (false, err) refused (immutability violation or a bad version).
func installVersioned(r Recipe) (bool, error) {
	if !versionRe.MatchString(r.Version) {
		return false, fmt.Errorf("recipe version %q must be alphanumeric with . _ + - (e.g. 1.0.0)", r.Version)
	}
	dir, err := userDir()
	if err != nil {
		return false, err
	}
	hash := ContentHash(r)
	ledger := loadVersionLedger()

	if existing, ok := ledger.Recipes[r.Name][r.Version]; ok {
		if existing != hash {
			return false, fmt.Errorf("recipe %q version %s is immutable: different content is already recorded under that version -- bump the version to change it", r.Name, r.Version)
		}
		// Idempotent: this exact (name, version, content) is already present.
		// Restore the current pointer only if it went missing; never downgrade
		// an existing current on a reinstall of an already-known version.
		curr := filepath.Join(dir, r.Name+".md")
		if _, statErr := os.Stat(curr); statErr != nil {
			if err := store.WriteAtomic(curr, []byte(ToMarkdown(r)), 0o644); err != nil {
				return false, err
			}
		}
		return false, nil
	}

	// New version: freeze a snapshot, record its hash, then point current at it.
	snap, err := versionSnapshotPath(r.Name, r.Version)
	if err != nil {
		return false, err
	}
	if err := os.MkdirAll(filepath.Dir(snap), 0o755); err != nil {
		return false, err
	}
	md := []byte(ToMarkdown(r))
	if err := store.WriteAtomic(snap, md, 0o644); err != nil {
		return false, err
	}
	if ledger.Recipes[r.Name] == nil {
		ledger.Recipes[r.Name] = map[string]string{}
	}
	ledger.Recipes[r.Name][r.Version] = hash
	if err := saveVersionLedger(ledger); err != nil {
		return false, err
	}
	// The current file tracks the most-recently-installed version.
	if err := store.WriteAtomic(filepath.Join(dir, r.Name+".md"), md, 0o644); err != nil {
		return false, err
	}
	return true, nil
}

// Versions lists the recorded immutable versions of a recipe, highest first
// when they parse as dotted-numeric versions (1.10.0 before 1.9.0), else
// reverse-lexical. An unversioned or unknown recipe returns nil.
func Versions(name string) ([]VersionInfo, error) {
	ledger := loadVersionLedger()
	vs := ledger.Recipes[name]
	if len(vs) == 0 {
		return nil, nil
	}
	out := make([]VersionInfo, 0, len(vs))
	for v, h := range vs {
		out = append(out, VersionInfo{Version: v, Hash: h})
	}
	sort.Slice(out, func(i, j int) bool { return versionLess(out[j].Version, out[i].Version) })
	return out, nil
}

// GetVersion returns a specific immutable version snapshot of a recipe,
// verifying it against the recorded content hash so a tampered snapshot is
// reported rather than silently served.
func GetVersion(name, version string) (Recipe, error) {
	ledger := loadVersionLedger()
	want, ok := ledger.Recipes[name][version]
	if !ok {
		return Recipe{}, fmt.Errorf("no recorded version %s of recipe %q (see `commandem recipe versions %s`)", version, name, name)
	}
	snap, err := versionSnapshotPath(name, version)
	if err != nil {
		return Recipe{}, err
	}
	b, err := os.ReadFile(snap)
	if err != nil {
		return Recipe{}, fmt.Errorf("version %s of recipe %q is recorded but its snapshot is missing: %w", version, name, err)
	}
	r := parse(name, string(b), false)
	if got := ContentHash(r); got != want {
		return Recipe{}, fmt.Errorf("version %s of recipe %q was modified on disk (hash mismatch); the recorded version is immutable", version, name)
	}
	return r, nil
}

// versionLess reports whether version a sorts before b. It compares
// dot-separated components numerically where both are integers (so 2 < 10),
// falling back to a lexical compare for non-numeric components (e.g. rc / beta
// suffixes); a shorter prefix sorts before its extension (1.0 < 1.0.1).
func versionLess(a, b string) bool {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(as) && i < len(bs); i++ {
		ai, aerr := strconv.Atoi(as[i])
		bi, berr := strconv.Atoi(bs[i])
		if aerr == nil && berr == nil {
			if ai != bi {
				return ai < bi
			}
			continue
		}
		if as[i] != bs[i] {
			return as[i] < bs[i]
		}
	}
	return len(as) < len(bs)
}
