package support

import (
	"errors"

	"github.com/BurntSushi/toml"
)

// These categories deliberately contain no parser message, key, or draft value.
var (
	ErrPreferencesTOMLSyntax = errors.New("preferences TOML syntax is invalid")
	ErrPreferencesTOMLValues = errors.New("preferences TOML values are invalid")
)

// ValidatePreferencesTOML validates only the supplied bytes. It does not locate,
// load, migrate, or save settings. Unknown keys retain the existing decoder's
// compatibility behavior. A successful result is validation, not publication.
func ValidatePreferencesTOML(data []byte) error {
	// Parse without typed fields first so syntax and type/value errors remain
	// distinguishable. Never forward a decoder error: it may quote the draft.
	var syntax map[string]interface{}
	if err := toml.Unmarshal(data, &syntax); err != nil {
		return ErrPreferencesTOMLSyntax
	}
	var prefs Preferences
	if err := toml.Unmarshal(data, &prefs); err != nil {
		return ErrPreferencesTOMLValues
	}
	if err := validatePreferences(prefs); err != nil {
		return ErrPreferencesTOMLValues
	}
	return nil
}
