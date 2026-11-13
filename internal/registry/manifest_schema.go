package registry

import (
	"fmt"

	"github.com/BurntSushi/toml"
)

// CurrentManifestSchema is the commandem.toml layout version this binary
// understands. The key is the optional top-level `manifest_schema = N`; an
// absent key means version 1, which is every manifest written before the key
// existed. Shipping the guard first means a binary that predates a later
// layout change (for example one-file-per-Mission) refuses to rewrite a
// migrated manifest instead of writing the old layout back over it.
const CurrentManifestSchema = 1

// ManifestSchemaVersion reads the manifest_schema key from raw manifest bytes.
// Absent, unreadable or non-positive values read as 1: this function only
// decides whether a write may proceed, and a manifest that does not parse is
// refused by the writers' own validation. Reads never consult it.
func ManifestSchemaVersion(raw []byte) int {
	var probe struct {
		ManifestSchema int `toml:"manifest_schema"`
	}
	if _, err := toml.Decode(string(raw), &probe); err != nil || probe.ManifestSchema < 1 {
		return 1
	}
	return probe.ManifestSchema
}

// checkManifestWritable refuses a rewrite of a manifest stamped newer than
// this binary. Same rule as the state files' schema-version ceiling: reads
// tolerate a future version, write-back does not.
func checkManifestWritable(path string, raw []byte) error {
	if v := ManifestSchemaVersion(raw); v > CurrentManifestSchema {
		return fmt.Errorf("%s: manifest_schema %d is newer than this commandem understands (%d); refusing to rewrite it (run `commandem update`)",
			path, v, CurrentManifestSchema)
	}
	return nil
}
