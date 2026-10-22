package support

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

const privacyOverrideSettingsLimit int64 = 1 << 20
const privacyOverrideRecordLimit = 256

// ProjectPrivacyOverride reports configured state only. It is not permission,
// owner authentication or a run capture. No launch path consumes this reader.
type ProjectPrivacyOverride struct {
	SensitiveReview   bool
	ClassifiedPosture bool
	Binding           PrivacyOverrideBinding
}

type PrivacyOverrideBinding string

const (
	PrivacyOverrideUnconfigured PrivacyOverrideBinding = ""
	PrivacyOverrideExact        PrivacyOverrideBinding = "exact"
	PrivacyOverrideStale        PrivacyOverrideBinding = "stale_identity"
)

type PrivacyOverrideReadCause string

const (
	PrivacyReadIdentity    PrivacyOverrideReadCause = "invalid_identity"
	PrivacyReadUnavailable PrivacyOverrideReadCause = "settings_unavailable"
	PrivacyReadUnsupported PrivacyOverrideReadCause = "safe_open_unsupported"
	PrivacyReadNotRegular  PrivacyOverrideReadCause = "not_regular"
	PrivacyReadOversize    PrivacyOverrideReadCause = "settings_too_large"
	PrivacyReadChanged     PrivacyOverrideReadCause = "settings_changed"
	PrivacyReadIO          PrivacyOverrideReadCause = "read_failed"
	PrivacyReadClose       PrivacyOverrideReadCause = "close_failed"
	PrivacyReadParse       PrivacyOverrideReadCause = "invalid_toml"
	PrivacyReadSchema      PrivacyOverrideReadCause = "unsupported_schema"
	PrivacyReadUnknownKey  PrivacyOverrideReadCause = "unknown_authorization_key"
	PrivacyReadRecord      PrivacyOverrideReadCause = "invalid_record"
	PrivacyReadDuplicate   PrivacyOverrideReadCause = "duplicate_identity"
	PrivacyReadCount       PrivacyOverrideReadCause = "too_many_records"
)

// PrivacyOverrideReadError is deliberately content-free. Underlying parser and
// filesystem errors may contain a settings value/path, so they are not exposed.
type PrivacyOverrideReadError struct{ Cause PrivacyOverrideReadCause }

func (e *PrivacyOverrideReadError) Error() string {
	cause := e.Cause
	switch cause {
	case PrivacyReadIdentity, PrivacyReadUnavailable, PrivacyReadUnsupported, PrivacyReadNotRegular, PrivacyReadOversize, PrivacyReadChanged, PrivacyReadIO, PrivacyReadClose, PrivacyReadParse, PrivacyReadSchema, PrivacyReadUnknownKey, PrivacyReadRecord, PrivacyReadDuplicate, PrivacyReadCount:
	default:
		cause = PrivacyReadUnavailable
	}
	return "privacy override settings: " + string(cause) + "; no configured selection returned. Review owner settings.toml [privacy]."
}
func privacyReadError(c PrivacyOverrideReadCause) error { return &PrivacyOverrideReadError{Cause: c} }

// ReadProjectPrivacyOverride inspects only the owner settings location. It never
// uses the migrating preferences loader, creates state, imports legacy JSON or
// searches a repository. The caller supplies an already-resolved retained name
// and canonical project root; this function checks shape and exact identity,
// not registry membership or filesystem canonicalization. Missing settings is
// the normal all-off result. Every failure returns the zero result.
func ReadProjectPrivacyOverride(projectName, canonicalRoot string) (ProjectPrivacyOverride, error) {
	return readProjectPrivacyOverrideAt(InspectionPath("settings.toml"), projectName, canonicalRoot, privacyOverrideDefaultOps())
}

type privacyOverrideFile interface {
	io.Reader
	Stat() (os.FileInfo, error)
	Close() error
}
type privacyOverrideReadOps struct {
	lstat func(string) (os.FileInfo, error)
	open  func(string, int) (privacyOverrideFile, error)
	flags func() (int, bool)
}

func privacyOverrideDefaultOps() privacyOverrideReadOps {
	return privacyOverrideReadOps{lstat: os.Lstat, open: func(path string, flags int) (privacyOverrideFile, error) { return os.OpenFile(path, flags, 0) }, flags: privacyOverrideOpenFlags}
}
func validPrivacyProjectIdentity(name, root string) bool {
	return strings.TrimSpace(name) != "" && !strings.ContainsRune(root, 0) && filepath.IsAbs(root) && filepath.Clean(root) == root
}
func readProjectPrivacyOverrideAt(path, name, root string, ops privacyOverrideReadOps) (ProjectPrivacyOverride, error) {
	if !validPrivacyProjectIdentity(name, root) {
		return ProjectPrivacyOverride{}, privacyReadError(PrivacyReadIdentity)
	}
	if path == "" {
		return ProjectPrivacyOverride{}, privacyReadError(PrivacyReadUnavailable)
	}
	data, missing, err := readPrivacyOverrideSettings(path, ops)
	if err != nil {
		return ProjectPrivacyOverride{}, err
	}
	if missing {
		return ProjectPrivacyOverride{}, nil
	}
	return decodePrivacyProjectOverride(data, name, root)
}

func samePrivacySettings(before, after os.FileInfo) bool {
	return before.Mode().IsRegular() && after.Mode().IsRegular() && os.SameFile(before, after) && before.Size() == after.Size() && before.ModTime().Equal(after.ModTime())
}

func readPrivacyOverrideSettings(path string, ops privacyOverrideReadOps) (data []byte, missing bool, err error) {
	before, e := ops.lstat(path)
	if errors.Is(e, os.ErrNotExist) {
		return nil, true, nil
	}
	if e != nil {
		return nil, false, privacyReadError(PrivacyReadUnavailable)
	}
	if !before.Mode().IsRegular() {
		return nil, false, privacyReadError(PrivacyReadNotRegular)
	}
	if before.Size() < 0 || before.Size() > privacyOverrideSettingsLimit {
		return nil, false, privacyReadError(PrivacyReadOversize)
	}
	flags, supported := ops.flags()
	if !supported {
		return nil, false, privacyReadError(PrivacyReadUnsupported)
	}
	f, e := ops.open(path, flags)
	if e != nil {
		return nil, false, privacyReadError(PrivacyReadIO)
	}
	defer func() {
		if closeErr := f.Close(); closeErr != nil {
			data = nil
			missing = false
			if err == nil {
				err = privacyReadError(PrivacyReadClose)
			}
		}
	}()
	opened, e := f.Stat()
	if e != nil || !samePrivacySettings(before, opened) {
		return nil, false, privacyReadError(PrivacyReadChanged)
	}
	// Read only the captured admitted extent plus one byte; do not chase a file
	// that grows while it is read. This is a serialized-input allocation bound.
	data, e = io.ReadAll(io.LimitReader(f, opened.Size()+1))
	if e != nil {
		return nil, false, privacyReadError(PrivacyReadIO)
	}
	if int64(len(data)) != opened.Size() {
		return nil, false, privacyReadError(PrivacyReadChanged)
	}
	readInfo, e := f.Stat()
	if e != nil || !samePrivacySettings(opened, readInfo) {
		return nil, false, privacyReadError(PrivacyReadChanged)
	}
	after, e := ops.lstat(path)
	if e != nil || !samePrivacySettings(opened, after) {
		return nil, false, privacyReadError(PrivacyReadChanged)
	}
	return data, false, nil
}

func decodePrivacyProjectOverride(data []byte, name, root string) (ProjectPrivacyOverride, error) {
	var settings map[string]any
	if _, err := toml.Decode(string(data), &settings); err != nil {
		return ProjectPrivacyOverride{}, privacyReadError(PrivacyReadParse)
	}
	if version, present := settings["schema_version"]; present {
		n, ok := version.(int64)
		if !ok || n < 0 || n > int64(CurrentPrefsSchemaVersion) {
			return ProjectPrivacyOverride{}, privacyReadError(PrivacyReadSchema)
		}
	}
	// Wrongly cased authorization table/version names are not alternate keys.
	for k := range settings {
		if (strings.EqualFold(k, "privacy") && k != "privacy") || (strings.EqualFold(k, "schema_version") && k != "schema_version") {
			return ProjectPrivacyOverride{}, privacyReadError(PrivacyReadUnknownKey)
		}
	}
	raw, present := settings["privacy"]
	if !present {
		return ProjectPrivacyOverride{}, nil
	}
	table, ok := raw.(map[string]any)
	if !ok {
		return ProjectPrivacyOverride{}, privacyReadError(PrivacyReadSchema)
	}
	for k := range table {
		if k != "project_override_schema" && k != "project_overrides" {
			return ProjectPrivacyOverride{}, privacyReadError(PrivacyReadUnknownKey)
		}
	}
	version, versionPresent := table["project_override_schema"]
	if versionPresent {
		n, ok := version.(int64)
		if !ok || n != 1 {
			return ProjectPrivacyOverride{}, privacyReadError(PrivacyReadSchema)
		}
	}
	rawRows, rowsPresent := table["project_overrides"]
	if !rowsPresent {
		return ProjectPrivacyOverride{}, nil
	}
	if !versionPresent {
		return ProjectPrivacyOverride{}, privacyReadError(PrivacyReadSchema)
	}
	var rows []map[string]any
	switch list := rawRows.(type) {
	case []map[string]any:
		rows = list
	case []any:
		if len(list) > privacyOverrideRecordLimit {
			return ProjectPrivacyOverride{}, privacyReadError(PrivacyReadCount)
		}
		for _, row := range list {
			r, ok := row.(map[string]any)
			if !ok {
				return ProjectPrivacyOverride{}, privacyReadError(PrivacyReadRecord)
			}
			rows = append(rows, r)
		}
	default:
		return ProjectPrivacyOverride{}, privacyReadError(PrivacyReadRecord)
	}
	if len(rows) > privacyOverrideRecordLimit {
		return ProjectPrivacyOverride{}, privacyReadError(PrivacyReadCount)
	}
	type identity struct{ name, root string }
	seen := map[identity]bool{}
	var result ProjectPrivacyOverride
	for _, row := range rows {
		for k := range row {
			if k != "project_name" && k != "canonical_root" && k != "allow_sensitive_review" && k != "allow_classified_posture" {
				return ProjectPrivacyOverride{}, privacyReadError(PrivacyReadUnknownKey)
			}
		}
		rowName, okName := row["project_name"].(string)
		rowRoot, okRoot := row["canonical_root"].(string)
		if !okName || !okRoot || !validPrivacyProjectIdentity(rowName, rowRoot) {
			return ProjectPrivacyOverride{}, privacyReadError(PrivacyReadRecord)
		}
		key := identity{rowName, rowRoot}
		if seen[key] {
			return ProjectPrivacyOverride{}, privacyReadError(PrivacyReadDuplicate)
		}
		seen[key] = true
		sensitive, classified := false, false
		for k, target := range map[string]*bool{"allow_sensitive_review": &sensitive, "allow_classified_posture": &classified} {
			if value, present := row[k]; present {
				b, ok := value.(bool)
				if !ok {
					return ProjectPrivacyOverride{}, privacyReadError(PrivacyReadRecord)
				}
				*target = b
			}
		}
		if rowName == name && rowRoot == root {
			result = ProjectPrivacyOverride{sensitive, classified, PrivacyOverrideExact}
		} else if result.Binding != PrivacyOverrideExact && (rowName == name || rowRoot == root) {
			result.Binding = PrivacyOverrideStale
		}
	}
	// Selection is returned only after validating every record. An earlier match
	// cannot mask a later malformed/duplicate authorization entry.
	return result, nil
}
