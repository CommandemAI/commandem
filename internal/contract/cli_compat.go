package contract

import (
	"encoding/json"
	"fmt"
	"os"

	contractdata "github.com/CommandemAI/commandem/contract"
	"github.com/CommandemAI/commandem/internal/clitracking"
)

// CLICompatSchemaVersion is the newest cli-compat.json schema this build reads.
const CLICompatSchemaVersion = 1

// Support states for an installed CLI version against the declared set.
const (
	CLISupported   = "supported"    // declared by this build
	CLINewer       = "newer"        // newer than anything this build declares
	CLIUnverified  = "unverified"   // outside the declared set
	CLIKnownBroken = "known_broken" // declared broken, with a reason
)

// CLICompat is the declared set: a CLI version is supported only when a
// Commandem build lists it.
type CLICompat struct {
	SchemaVersion int                     `json:"schema_version"`
	Note          string                  `json:"note,omitempty"`
	CLIs          map[string]CLICompatCLI `json:"clis"`
}

type CLICompatCLI struct {
	Verified    []CLICompatEntry `json:"verified"`
	KnownBroken []CLICompatEntry `json:"known_broken"`
}

// CLICompatEntry is one version, or Version..Through inclusive, with the date
// and evidence that put it in the set. Reason is required for known_broken.
type CLICompatEntry struct {
	Version  string `json:"version"`
	Through  string `json:"through,omitempty"`
	Basis    string `json:"basis,omitempty"`
	Date     string `json:"date"`
	Evidence string `json:"evidence"`
	Reason   string `json:"reason,omitempty"`
}

// ParseCLICompat decodes and validates a manifest. A newer schema is refused,
// not read as if it were understood.
func ParseCLICompat(data []byte) (CLICompat, error) {
	var m CLICompat
	if err := json.Unmarshal(data, &m); err != nil {
		return m, err
	}
	if m.SchemaVersion < 1 || m.SchemaVersion > CLICompatSchemaVersion {
		return m, fmt.Errorf("cli-compat schema_version %d not supported by this build", m.SchemaVersion)
	}
	for name, c := range m.CLIs {
		for _, e := range append(append([]CLICompatEntry{}, c.Verified...), c.KnownBroken...) {
			if _, err := clitracking.NormalizeVersion(e.Version); err != nil {
				return m, fmt.Errorf("cli-compat %s: bad version %q", name, e.Version)
			}
			if e.Through != "" {
				if _, err := clitracking.NormalizeVersion(e.Through); err != nil {
					return m, fmt.Errorf("cli-compat %s: bad through %q", name, e.Through)
				}
			}
			if e.Date == "" || e.Evidence == "" {
				return m, fmt.Errorf("cli-compat %s %s: date and evidence are required", name, e.Version)
			}
		}
		for _, e := range c.KnownBroken {
			if e.Reason == "" {
				return m, fmt.Errorf("cli-compat %s %s: known_broken needs a reason", name, e.Version)
			}
		}
	}
	return m, nil
}

// CLICompatDeclared loads the manifest embedded in this build.
func CLICompatDeclared() (CLICompat, error) {
	return ParseCLICompat([]byte(contractdata.CLICompatJSON))
}

// CLICompatEnv names a manifest file that replaces the embedded one. It exists
// so tests can run a fake manifest through the real binary.
const CLICompatEnv = "COMMANDEM_CLI_COMPAT_FILE"

// CLICompatActive is the embedded manifest unless CLICompatEnv names a file.
func CLICompatActive() (CLICompat, error) {
	if p := os.Getenv(CLICompatEnv); p != "" {
		data, err := os.ReadFile(p)
		if err != nil {
			return CLICompat{}, err
		}
		return ParseCLICompat(data)
	}
	return CLICompatDeclared()
}

func (e CLICompatEntry) covers(version string) bool {
	lo := e.Version
	hi := e.Version
	if e.Through != "" {
		hi = e.Through
	}
	a, err1 := clitracking.CompareVersions(version, lo)
	b, err2 := clitracking.CompareVersions(version, hi)
	return err1 == nil && err2 == nil && a >= 0 && b <= 0
}

// Classify says where an installed (or candidate) version stands. The reason is
// plain text for the owner.
func (m CLICompat) Classify(name, version string) (state, reason string) {
	c, ok := m.CLIs[name]
	if !ok || len(c.Verified) == 0 {
		return CLIUnverified, "this Commandem build declares no verified version of " + name
	}
	if _, err := clitracking.NormalizeVersion(version); err != nil {
		return CLIUnverified, "version could not be read"
	}
	for _, e := range c.KnownBroken {
		if e.covers(version) {
			return CLIKnownBroken, e.Reason
		}
	}
	newest := ""
	for _, e := range c.Verified {
		if e.covers(version) {
			return CLISupported, ""
		}
		top := e.Version
		if e.Through != "" {
			top = e.Through
		}
		if newest == "" {
			newest = top
		} else if o, err := clitracking.CompareVersions(top, newest); err == nil && o > 0 {
			newest = top
		}
	}
	if o, err := clitracking.CompareVersions(version, newest); err == nil && o > 0 {
		return CLINewer, "newer than the newest version this Commandem build declares (" + newest + "): available, waiting for a Commandem update"
	}
	return CLIUnverified, "installed outside the versions this Commandem build declares"
}

// Allows reports whether a version is inside the declared set and not broken.
func (m CLICompat) Allows(name, version string) bool {
	s, _ := m.Classify(name, version)
	return s == CLISupported
}
