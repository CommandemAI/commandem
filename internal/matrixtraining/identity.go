package matrixtraining

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

func identityText(value string) bool {
	return strings.TrimSpace(value) == value && value != "" && len(value) <= 256 && utf8.ValidString(value) && !strings.ContainsFunc(value, unicode.IsControl)
}

func sessionKey(s Session) string { return s.Provider + "\x00" + s.Account + "\x00" + s.NativeID }

// PairKey identifies an already resolved unordered pair, never an artifact or run ID.
func PairKey(p Pair) string { return sessionKey(p.A) + "\x01" + sessionKey(p.B) }

func frozenInventory(inventory []Session) ([]Session, error) {
	if len(inventory) == 0 || len(inventory) > 10000 {
		return nil, errors.New("inventory requires 1..10000 explicit sessions")
	}
	result := make([]Session, 0, len(inventory))
	seen := map[string]bool{}
	for _, s := range inventory {
		if !identityText(s.Provider) || (s.Account != "" && !identityText(s.Account)) || !identityText(s.NativeID) || !identityText(s.Project) {
			return nil, errors.New("inventory has an incomplete session identity")
		}
		if seen[sessionKey(s)] {
			return nil, errors.New("inventory repeats a canonical session identity")
		}
		seen[sessionKey(s)] = true
		s.Aliases = append([]string(nil), s.Aliases...)
		if s.MatrixID != "" {
			s.Aliases = append(s.Aliases, s.MatrixID)
		}
		sort.Strings(s.Aliases)
		aliases := make([]string, 0, len(s.Aliases))
		for _, alias := range s.Aliases {
			if !identityText(alias) {
				return nil, errors.New("inventory has an invalid Matrix alias")
			}
			if len(aliases) == 0 || aliases[len(aliases)-1] != alias {
				aliases = append(aliases, alias)
			}
		}
		s.Aliases = aliases
		s.StartedAt = s.StartedAt.UTC()
		result = append(result, s)
	}
	sort.Slice(result, func(i, j int) bool { return sessionKey(result[i]) < sessionKey(result[j]) })
	return result, nil
}

func resolveSession(ref SessionRef, inventory []Session) (Session, error) {
	if ref.NativeID == "" && ref.MatrixID == "" {
		return Session{}, errors.New("session reference has no native ID or Matrix alias")
	}
	if ref.NativeID != "" && ref.Provider == "" {
		return Session{}, errors.New("native session identity requires an explicit provider")
	}
	for _, value := range []string{ref.Provider, ref.Account, ref.NativeID, ref.MatrixID} {
		if value != "" && !identityText(value) {
			return Session{}, errors.New("session reference contains an invalid identity")
		}
	}
	var matches []Session
	for _, session := range inventory {
		if ref.Provider != "" && ref.Provider != session.Provider || ref.NativeID != "" && (ref.Account != session.Account || ref.NativeID != session.NativeID) || ref.NativeID == "" && ref.Account != "" && ref.Account != session.Account {
			continue
		}
		if ref.MatrixID != "" {
			found := false
			for _, alias := range session.Aliases {
				found = found || alias == ref.MatrixID
			}
			if !found {
				continue
			}
		}
		matches = append(matches, session)
	}
	if len(matches) != 1 {
		return Session{}, errors.New("session reference is unknown or ambiguous in frozen inventory")
	}
	return matches[0], nil
}

func ResolveSession(ref SessionRef, inventory []Session) (Session, error) {
	frozen, err := frozenInventory(inventory)
	if err != nil {
		return Session{}, err
	}
	return resolveSession(ref, frozen)
}

func resolvePair(left, right SessionRef, inventory []Session) (Pair, error) {
	a, err := resolveSession(left, inventory)
	if err != nil {
		return Pair{}, err
	}
	b, err := resolveSession(right, inventory)
	if err != nil {
		return Pair{}, err
	}
	if sessionKey(a) == sessionKey(b) {
		return Pair{}, errors.New("self-pair labels are refused")
	}
	if sessionKey(a) > sessionKey(b) {
		a, b = b, a
	}
	return Pair{A: a, B: b}, nil
}

func ResolvePair(left, right SessionRef, inventory []Session) (Pair, error) {
	frozen, err := frozenInventory(inventory)
	if err != nil {
		return Pair{}, err
	}
	return resolvePair(left, right, frozen)
}

// Digest hashes canonical Go JSON metadata; map keys are sorted by encoding/json.
func Digest(value any) (string, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return BytesDigest(data), nil
}

func BytesDigest(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// FeatureDigest excludes the digest slot itself to avoid a circular binding.
func FeatureDigest(features FeatureSnapshot) (string, error) {
	return Digest(struct {
		Revision string             `json:"revision"`
		Values   map[string]float64 `json:"values"`
	}{features.Revision, features.Values})
}

// stableJSON compares explicit metadata without reading any files.
func stableJSON(value any) string { data, _ := json.Marshal(value); return string(data) }
