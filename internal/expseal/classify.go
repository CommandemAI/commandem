package expseal

import (
	"path/filepath"
	"strings"
)

// IsCredentialShaped reports whether a base name looks like a credential or
// a browser profile database. Such paths are never opened, hashed or copied:
// the seal records path and size only. The match is by name on purpose, so
// it can run without reading anything.
func IsCredentialShaped(name string) bool {
	l := strings.ToLower(name)
	switch l {
	case "auth.json", "web-dispatch-token", "personal.toml", ".env", ".netrc", "cookies", "id_rsa", "id_ed25519":
		return true
	}
	for _, p := range []string{"login data", "trust tokens", "account web data", ".env.", "id_rsa.", "id_ed25519."} {
		if strings.HasPrefix(l, p) {
			return true
		}
	}
	for _, s := range []string{".tok", ".pem", ".key", ".p12", ".pfx"} {
		if strings.HasSuffix(l, s) {
			return true
		}
	}
	return strings.Contains(l, "credential") || strings.Contains(l, "keychain") || strings.Contains(l, "secret") || strings.Contains(l, "salt")
}

// alwaysDropDir is the by-name cache list. A match is regenerable by
// construction; it is listed in DROPPED.jsonl, never silently skipped.
func alwaysDropDir(name string) bool {
	switch name {
	case "go-cache", "gocache", "linux-gocache", "go-path", ".venv", "__pycache__",
		"node_modules", ".build", "DerivedData", "derived-data", "SourcePackages", "PreboundSourcePackages":
		return true
	}
	return strings.HasSuffix(name, ".app")
}

func alwaysDropFile(name string) bool {
	if name == ".DS_Store" {
		return true
	}
	for _, s := range []string{".lck", ".lock", ".pid"} {
		if strings.HasSuffix(name, s) {
			return true
		}
	}
	return false
}

var knownExt = map[string]bool{
	".json": true, ".jsonl": true, ".md": true, ".log": true, ".txt": true, ".csv": true,
	".toml": true, ".yaml": true, ".yml": true, ".sha256": true, ".patch": true, ".diff": true,
	".out": true, ".err": true, ".py": true, ".sh": true, ".go": true, ".tsv": true, ".snapshot": true,
}

// category buckets a kept file for the dry-run summary.
func category(rel string, inCheckout bool) string {
	base := filepath.Base(rel)
	switch {
	case inCheckout:
		return "checkout"
	case strings.HasPrefix(base, "session") && strings.HasSuffix(base, ".jsonl"):
		return "transcript"
	}
	switch filepath.Ext(base) {
	case ".py", ".sh", ".go":
		return "source"
	}
	if knownExt[filepath.Ext(base)] {
		return "record"
	}
	return "other"
}

func classified(rel string) bool {
	return knownExt[filepath.Ext(filepath.Base(rel))]
}

// unitFileKinds are the per-unit files the bijection check tracks.
func isUnitEvidenceKind(name string) bool {
	if name == "request.json" || name == "started.json" || name == "response.json" {
		return true
	}
	return strings.HasPrefix(name, "result") && strings.HasSuffix(name, ".json")
}
