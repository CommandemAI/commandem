package registry

import (
	"errors"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

// These fixed categories never contain a parser message, path, or draft value.
var (
	ErrManifestTOMLSyntax = errors.New("manifest TOML syntax is invalid")
	ErrManifestTOMLValues = errors.New("manifest TOML values are invalid")
)

// ValidateManifestTOML validates draft bytes with an explicit absolute lexical
// base. It does not read a manifest, stat paths, expand home, self-heal a moved
// project, migrate legacy state, or publish a registry entry. No resolved path
// is returned; existence and eventual registration are separate concerns.
// Callers resolve a relative or omitted base at their command boundary before
// calling; this helper itself never consults the process working directory.
func ValidateManifestTOML(data []byte, baseDir string) error {
	var syntax map[string]interface{}
	if err := toml.Unmarshal(data, &syntax); err != nil {
		return ErrManifestTOMLSyntax
	}
	var draft tomlProject
	if err := toml.Unmarshal(data, &draft); err != nil {
		return ErrManifestTOMLValues
	}
	if !filepath.IsAbs(baseDir) {
		return ErrManifestTOMLValues
	}
	baseDir = filepath.Clean(baseDir)
	workingDir := strings.TrimSpace(draft.WorkingDir)
	switch {
	case workingDir == "" || workingDir == ".":
		workingDir = baseDir
	case filepath.IsAbs(workingDir):
		workingDir = filepath.Clean(workingDir)
	default:
		workingDir = filepath.Join(baseDir, workingDir)
	}
	// Validate currently consumes exactly these fields. Keep this projection
	// aligned if Validate gains another field; don't duplicate its policy rules.
	// Home shorthand is not expanded here: lexical anchoring cannot certify an
	// effective filesystem path, and no path is returned or written.
	config := ProjectConfig{
		Name:           draft.Name,
		WorkingDir:     workingDir,
		CheckCommand:   draft.CheckCommand,
		ProcessPattern: draft.ProcessPattern,
		Privacy:        draft.Privacy,
		Credentials:    draft.Credentials,
	}
	if err := Validate(config); err != nil {
		return ErrManifestTOMLValues
	}
	return nil
}
