// Package laneref resolves the reference a deep link or a person types for one
// chat lane (an @name, a provider@UUID address or a lane key) to the project
// and tab preference key the app selects. It reads only the name registry and
// the chat lane ledger; it never routes or authorizes anything.
package laneref

import (
	"errors"
	"strings"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/laneid"
)

// Kinds of reference, in the order they are tried.
const (
	KindName    = "name"
	KindAddress = "address"
	KindKey     = "key"
)

// ErrNotFound means no known lane matches the reference.
var ErrNotFound = errors.New("lane not found")

// Lane is the tab a reference names.
type Lane struct {
	Kind          string `json:"kind"`
	Project       string `json:"project"`
	PreferenceKey string `json:"preference_key"`
	Name          string `json:"name,omitempty"`
	Address       string `json:"address,omitempty"`
}

// Resolve maps ref to one lane. A name (leading @, current or retired alias)
// is looked up in bindings, an address (provider@UUID, case-folded like
// `announce --to`) in the ledger, and anything else is taken as a lane key
// matched against the ledger and the name registry. A reference that matches
// no lane, or only ambiguous ones, is ErrNotFound.
func Resolve(ref string, bindings []announce.NameBinding, lanes []chatlanes.Entry) (Lane, error) {
	ref = strings.TrimSpace(ref)
	switch {
	case ref == "":
		return Lane{}, ErrNotFound
	case strings.HasPrefix(ref, "@"):
		name := strings.ToLower(strings.TrimPrefix(ref, "@"))
		for _, b := range bindings {
			if b.Name == name && b.Project != "" && b.PreferenceKey != "" {
				return Lane{Kind: KindName, Project: b.Project, PreferenceKey: b.PreferenceKey,
					Name: currentName(bindings, b)}, nil
			}
		}
		return Lane{}, ErrNotFound
	}
	if addr := normalizeAddress(ref); announce.ValidLaneAddress(addr) {
		var found *chatlanes.Entry
		for i := range lanes {
			l := &lanes[i]
			if l.Address == nil || *l.Address != addr || l.Project == nil || l.PreferenceKey == nil {
				continue
			}
			if found != nil {
				return Lane{}, ErrNotFound
			}
			found = l
		}
		if found == nil {
			return Lane{}, ErrNotFound
		}
		return Lane{Kind: KindAddress, Project: *found.Project, PreferenceKey: *found.PreferenceKey,
			Address: addr, Name: nameForKey(bindings, *found.PreferenceKey)}, nil
	}
	key := laneid.NormalizeKey(ref)
	for _, l := range lanes {
		if l.Project != nil && l.PreferenceKey != nil && laneid.NormalizeKey(*l.PreferenceKey) == key {
			out := Lane{Kind: KindKey, Project: *l.Project, PreferenceKey: *l.PreferenceKey,
				Name: nameForKey(bindings, *l.PreferenceKey)}
			if l.Address != nil {
				out.Address = *l.Address
			}
			return out, nil
		}
	}
	for _, b := range bindings {
		if b.Project != "" && laneid.NormalizeKey(b.PreferenceKey) == key {
			return Lane{Kind: KindKey, Project: b.Project, PreferenceKey: b.PreferenceKey,
				Name: nameForKey(bindings, b.PreferenceKey)}, nil
		}
	}
	return Lane{}, ErrNotFound
}

func currentName(bindings []announce.NameBinding, b announce.NameBinding) string {
	if b.AliasFor == "" {
		return b.Name
	}
	if n := nameForKey(bindings, b.PreferenceKey); n != "" {
		return n
	}
	return b.AliasFor
}

// nameForKey is the alphabetically first current (non-alias) name on a tab,
// the same rule as announce.NameForPreferenceKey but over a given list.
func nameForKey(bindings []announce.NameBinding, key string) string {
	best := ""
	for _, b := range bindings {
		if b.AliasFor == "" && b.PreferenceKey == key && (best == "" || b.Name < best) {
			best = b.Name
		}
	}
	return best
}

// normalizeAddress folds an address the way `announce --to` does: provider
// lowercased (an api: profile name keeps its case) and the UUID lowercased.
func normalizeAddress(value string) string {
	value = strings.TrimSpace(value)
	parts := strings.SplitN(value, "@", 2)
	identity := strings.ToLower(parts[0])
	if strings.HasPrefix(identity, "api:") {
		identity = "api:" + parts[0][len("api:"):]
	}
	if len(parts) == 2 {
		return identity + "@" + strings.ToLower(parts[1])
	}
	return identity
}
