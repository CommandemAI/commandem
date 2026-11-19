// Package chatarchivepolicy resolves an explicit host-owned exact-session
// Standard archive-browse grant. It is not a pane attestation, transport
// authenticator, public issuer or HTTP endpoint.
package chatarchivepolicy

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/privacy"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
)

const (
	policyFile    = "archive-browse-policy.json"
	policyBytes   = 64 << 10
	policyGrants  = 32
	policyDepth   = 8
	policyPurpose = "commandem.standard-archive-browse.v1"
	keyPurpose    = "chat-archive-host-policy-v2"
)

// Principal is supplied by an already-authenticated HOST adapter. Comparing
// digests selects a configured grant; it does not authenticate a transport.
type Principal [sha256.Size]byte

type Config struct {
	PolicyParent string
	StateParent  string
	Now          func() time.Time // trusted host clock; nil uses time.Now
}

// Selection is restrictive input, never authority. Roots are absent by design.
type Selection struct {
	GrantID, Project, Provider, Profile, SessionID, RequestedPrivacy string
}

type Failure struct{ Code string }

func (e *Failure) Error() string { return "archive browse policy: " + e.Code }
func refused(code string) error  { return &Failure{Code: code} }

type Resolver struct {
	policyParent, stateParent string
	policyRoot, stateRoot     os.FileInfo
	now                       func() time.Time
	observedRead              func(int) // package-private content-free test observation
}

type grant struct {
	id, purpose, principal, project, workingDir, provider, profile, profileHome, session string
	notBefore, expires                                                                   time.Time
	revoked                                                                              bool
}
type document struct {
	revision string
	grants   []grant
}
type binding struct {
	revision, digest, namespace string
	selection                   Selection
}

// Authorization has no exported mutable authority fields. Check must be called
// with the current authenticated principal on every use, including continuations.
type Authorization struct {
	resolver  *Resolver
	principal Principal
	bound     binding
}

func New(config Config) (*Resolver, error) {
	if !platformSupported() {
		return nil, refused("unsupported_platform")
	}
	policyRoot, err := inspectParent(config.PolicyParent, nil)
	if err != nil {
		return nil, err
	}
	stateRoot, err := inspectParent(config.StateParent, nil)
	if err != nil {
		return nil, err
	}
	clock := config.Now
	if clock == nil {
		clock = time.Now
	}
	return &Resolver{policyParent: config.PolicyParent, stateParent: config.StateParent,
		policyRoot: policyRoot, stateRoot: stateRoot, now: clock}, nil
}

func inspectParent(path string, expected os.FileInfo) (os.FileInfo, error) {
	if !validPath(path) || filepath.Clean(path) != path {
		return nil, refused("policy_unavailable")
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil || resolved != path {
		return nil, refused("policy_unavailable")
	}
	info, err := os.Lstat(path)
	if err != nil || !privateOwned(info, true) || (expected != nil && !os.SameFile(expected, info)) {
		return nil, refused("policy_unavailable")
	}
	return info, nil
}

func (r *Resolver) Resolve(ctx context.Context, principal Principal, selection Selection) (*Authorization, error) {
	current, err := r.resolve(ctx, principal, selection)
	if err != nil {
		return nil, err
	}
	return &Authorization{resolver: r, principal: principal, bound: current}, nil
}

// Check is an actual fresh host-file and identity resolution, not a cached
// Standard callback. HTTP authentication/revocation remains the host's duty.
func (a *Authorization) Check(ctx context.Context, principal Principal) (privacy.Mode, error) {
	if a == nil || a.resolver == nil || principal != a.principal {
		return "", refused("not_authorized")
	}
	current, err := a.resolver.resolve(ctx, principal, a.bound.selection)
	if err != nil {
		return "", err
	}
	if current.digest != a.bound.digest || current.revision != a.bound.revision || current.namespace != a.bound.namespace {
		return "", refused("not_authorized")
	}
	return privacy.ModeStandard, nil
}

// KeyNamespace is a host-derived path, not a grant. This package never creates
// it or a cursor key. The future adapter must Check before using it with the
// strict archive reader; a cursor cannot replace Check or HTTP authentication.
func (a *Authorization) KeyNamespace() string {
	if a == nil || a.resolver == nil {
		return ""
	}
	return a.bound.namespace
}

func (r *Resolver) resolve(ctx context.Context, principal Principal, selection Selection) (binding, error) {
	if r == nil || ctx == nil || ctx.Err() != nil || principal == (Principal{}) || !validSelection(selection) {
		return binding{}, refused("not_authorized")
	}
	if _, err := inspectParent(r.stateParent, r.stateRoot); err != nil {
		return binding{}, err
	}
	raw, err := r.readPolicy()
	if err != nil {
		return binding{}, err
	}
	doc, err := decodeDocument(raw)
	if err != nil {
		return binding{}, err
	}
	var selected *grant
	for i := range doc.grants {
		if doc.grants[i].id == selection.GrantID {
			selected = &doc.grants[i]
			break
		}
	}
	if selected == nil {
		return binding{}, refused("not_authorized")
	}
	g := *selected
	now := r.now()
	if g.revoked || now.Before(g.notBefore) || !now.Before(g.expires) ||
		g.principal != hex.EncodeToString(principal[:]) || g.project != selection.Project ||
		g.provider != selection.Provider || g.session != selection.SessionID {
		return binding{}, refused("not_authorized")
	}
	projects, invalid, err := registry.LoadFromCollect(support.InspectionPath("projects"))
	if err != nil || len(invalid) != 0 {
		return binding{}, refused("identity_unresolved")
	}
	matches, working := 0, ""
	for _, project := range projects {
		if project.Name == selection.Project {
			matches++
			working = project.WorkingDir
		}
	}
	if matches != 1 || !canonicalDirectoryMatches(working, g.workingDir) {
		return binding{}, refused("identity_unresolved")
	}
	profile, err := agentaccount.ResolveInspection("claude", selection.Profile)
	if err != nil || profile.Name != g.profile || !canonicalDirectoryMatches(profile.Home, g.profileHome) {
		return binding{}, refused("identity_unresolved")
	}
	if ctx.Err() != nil {
		return binding{}, refused("not_authorized")
	}
	if _, err := inspectParent(r.stateParent, r.stateRoot); err != nil {
		return binding{}, err
	}
	now = r.now()
	if now.Before(g.notBefore) || !now.Before(g.expires) {
		return binding{}, refused("not_authorized")
	}
	selection.Profile = profile.Name // preserve shared intentional name aliases
	return r.bind(doc.revision, g, selection), nil
}

func (r *Resolver) bind(revision string, g grant, selection Selection) binding {
	// Fixed positional encoding includes all authority-bearing semantic fields;
	// equivalent whitespace/key-order rewrites do not revoke an unchanged grant.
	raw, _ := json.Marshal([]any{keyPurpose, revision, g.id, g.purpose, g.principal, g.project,
		g.workingDir, g.provider, g.profile, g.profileHome, g.session,
		g.notBefore.Format(time.RFC3339Nano), g.expires.Format(time.RFC3339Nano), g.revoked})
	digest := sha256.Sum256(raw)
	identity := hex.EncodeToString(digest[:])
	return binding{revision: revision, digest: identity, selection: selection,
		namespace: filepath.Join(r.stateParent, keyPurpose+"-"+identity)}
}

func canonicalDirectoryMatches(actual, recorded string) bool {
	if !validPath(actual) || !validPath(recorded) || filepath.Clean(recorded) != recorded {
		return false
	}
	resolved, err := filepath.EvalSymlinks(actual)
	if err != nil || resolved != recorded {
		return false
	}
	recordedResolved, err := filepath.EvalSymlinks(recorded)
	info, statErr := os.Stat(recorded)
	return err == nil && recordedResolved == recorded && statErr == nil && info.IsDir()
}

func validSelection(s Selection) bool {
	return validID(s.GrantID) && validText(s.Project, 256) && s.Provider == "claude" &&
		validText(s.Profile, 256) && validSession(s.SessionID) && s.RequestedPrivacy == "standard"
}
func validText(s string, ceiling int) bool {
	return len(s) > 0 && len(s) <= ceiling && utf8.ValidString(s) && strings.TrimSpace(s) != "" && !strings.ContainsRune(s, 0)
}
func validID(s string) bool {
	if len(s) == 0 || len(s) > 64 {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}
func validSession(s string) bool {
	if len(s) == 0 || len(s) > 256 || strings.Contains(s, "..") {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-' || c == '.') {
			return false
		}
	}
	return true
}
func validPath(path string) bool { return validText(path, 4096) && filepath.IsAbs(path) }

func decodeDocument(raw []byte) (document, error) {
	bad := func() (document, error) { return document{}, refused("invalid_policy") }
	if len(raw) > policyBytes || !utf8.Valid(raw) || !uniqueDocument(raw) {
		return bad()
	}
	var top map[string]json.RawMessage
	if json.Unmarshal(raw, &top) != nil || !exactKeys(top, "schema_version", "revision", "grants") || !bytes.Equal(bytes.TrimSpace(top["schema_version"]), []byte("1")) {
		return bad()
	}
	revision, ok := jsonString(top["revision"])
	if !ok || !validID(revision) {
		return bad()
	}
	if len(bytes.TrimSpace(top["grants"])) == 0 || bytes.TrimSpace(top["grants"])[0] != '[' {
		return bad()
	}
	var rows []json.RawMessage
	if json.Unmarshal(top["grants"], &rows) != nil || len(rows) > policyGrants {
		return bad()
	}
	out := document{revision: revision}
	seen := map[string]bool{}
	for _, rawRow := range rows {
		var row map[string]json.RawMessage
		if json.Unmarshal(rawRow, &row) != nil {
			return bad()
		}
		if !exactKeys(row, "id", "purpose", "principal_sha256", "project", "working_dir", "provider", "profile", "profile_home", "session_id", "not_before", "expires_at", "revoked") {
			return bad()
		}
		values := map[string]string{}
		for key, value := range row {
			if key == "revoked" {
				continue
			}
			text, valid := jsonString(value)
			if !valid {
				return bad()
			}
			values[key] = text
		}
		g := grant{id: values["id"], purpose: values["purpose"], principal: values["principal_sha256"],
			project: values["project"], workingDir: values["working_dir"], provider: values["provider"],
			profile: values["profile"], profileHome: values["profile_home"], session: values["session_id"]}
		if !validID(g.id) || seen[g.id] || g.purpose != policyPurpose || !validDigest(g.principal) ||
			!validText(g.project, 256) || !validPath(g.workingDir) || filepath.Clean(g.workingDir) != g.workingDir || g.provider != "claude" ||
			!validText(g.profile, 256) || !validPath(g.profileHome) || filepath.Clean(g.profileHome) != g.profileHome || !validSession(g.session) {
			return bad()
		}
		seen[g.id] = true
		switch string(bytes.TrimSpace(row["revoked"])) {
		case "true":
			g.revoked = true
		case "false":
		default:
			return bad()
		}
		var valid bool
		g.notBefore, valid = policyTime(values["not_before"])
		if !valid {
			return bad()
		}
		g.expires, valid = policyTime(values["expires_at"])
		if !valid || !g.expires.After(g.notBefore) || g.expires.Sub(g.notBefore) > 24*time.Hour {
			return bad()
		}
		out.grants = append(out.grants, g)
	}
	return out, nil
}

func exactKeys(values map[string]json.RawMessage, keys ...string) bool {
	if len(values) != len(keys) {
		return false
	}
	for _, key := range keys {
		if _, ok := values[key]; !ok {
			return false
		}
	}
	return true
}
func jsonString(raw []byte) (string, bool) {
	raw = bytes.TrimSpace(raw)
	if !validStringEscapes(raw) {
		return "", false
	}
	var value string
	err := json.Unmarshal(raw, &value)
	return value, err == nil
}

// encoding/json replaces unpaired UTF16 escapes with RuneError. Authority
// selectors must not silently acquire that normalization alias.
func validStringEscapes(raw []byte) bool {
	if len(raw) < 2 || raw[0] != '"' || raw[len(raw)-1] != '"' {
		return false
	}
	for i := 1; i < len(raw)-1; i++ {
		if raw[i] != '\\' {
			continue
		}
		i++
		if i >= len(raw)-1 || raw[i] != 'u' {
			continue // ordinary escape syntax is checked by json.Unmarshal
		}
		if i+4 >= len(raw) {
			return false
		}
		value, err := strconv.ParseUint(string(raw[i+1:i+5]), 16, 16)
		if err != nil {
			return false
		}
		i += 4
		if value >= 0xD800 && value <= 0xDBFF {
			if i+7 >= len(raw) || raw[i+1] != '\\' || raw[i+2] != 'u' {
				return false
			}
			low, err := strconv.ParseUint(string(raw[i+3:i+7]), 16, 16)
			if err != nil || low < 0xDC00 || low > 0xDFFF {
				return false
			}
			i += 6
		} else if value >= 0xDC00 && value <= 0xDFFF {
			return false
		}
	}
	return true
}
func validDigest(value string) bool {
	if len(value) != 64 || strings.ToLower(value) != value {
		return false
	}
	raw, err := hex.DecodeString(value)
	return err == nil && !bytes.Equal(raw, make([]byte, sha256.Size))
}
func policyTime(value string) (time.Time, bool) {
	if len(value) == 0 || len(value) > 35 || !strings.HasSuffix(value, "Z") {
		return time.Time{}, false
	}
	ts, err := time.Parse(time.RFC3339Nano, value)
	return ts, err == nil && ts.UTC().Format(time.RFC3339Nano) == value
}

// Exact-key validation above refuses case/fold aliases, while this pass also
// catches identical duplicate keys before map decoding can collapse them.
func uniqueDocument(raw []byte) bool {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var visit func(int) bool
	visit = func(depth int) bool {
		if depth > policyDepth {
			return false
		}
		token, err := decoder.Token()
		if err != nil {
			return false
		}
		delim, compound := token.(json.Delim)
		if !compound {
			return true
		}
		switch delim {
		case '{':
			seen := map[string]bool{}
			for decoder.More() {
				token, err := decoder.Token()
				key, ok := token.(string)
				if err != nil || !ok || seen[key] {
					return false
				}
				seen[key] = true
				if !visit(depth + 1) {
					return false
				}
			}
			end, err := decoder.Token()
			return err == nil && end == json.Delim('}')
		case '[':
			for decoder.More() {
				if !visit(depth + 1) {
					return false
				}
			}
			end, err := decoder.Token()
			return err == nil && end == json.Delim(']')
		}
		return false
	}
	if !visit(0) {
		return false
	}
	_, err := decoder.Token()
	return errors.Is(err, io.EOF)
}
