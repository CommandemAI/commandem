// Package agentcapabilities validates exact, evidence-scoped declarations for
// future external-agent adapters. It does not launch agents or replace the
// shipped providerparity catalog. Caller-supplied evidence is provenance, not
// an authenticated attestation; the integration owner must review it.
package agentcapabilities

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/providerparity"
)

const SchemaVersion = 1

type Capability string

const (
	Launch              Capability = "launch"
	Streaming           Capability = "streaming"
	Approvals           Capability = "approvals"
	Cancellation        Capability = "cancellation"
	ActiveSteering      Capability = "active_steering"
	HistoryList         Capability = "history_list"
	HistoryView         Capability = "history_view"
	ExternalArchiveView Capability = "external_archive_view"
	NativeResume        Capability = "native_resume"
	NamedProfiles       Capability = "named_profiles"
	Images              Capability = "images"
	Trace               Capability = "trace"
	Replay              Capability = "replay"
	Incognito           Capability = "incognito"
	StrictPrivacy       Capability = "strict_privacy"
	UsageReport         Capability = "usage_report"
)

// Capabilities returns a copy so callers cannot mutate the admission vocabulary.
func Capabilities() []Capability {
	return []Capability{
		Launch, Streaming, Approvals, Cancellation, ActiveSteering, HistoryList,
		HistoryView, ExternalArchiveView, NativeResume, NamedProfiles, Images,
		Trace, Replay, Incognito, StrictPrivacy, UsageReport,
	}
}

// Scope identifies one reviewed adapter/build/Profile/platform combination.
// It is exact, not a version range. "default" is an explicit Profile, never a
// substitute for an omitted Profile or another provider's saved state.
type Scope struct {
	Engine          string `json:"engine"`
	VendorVersion   string `json:"vendor_version"`
	Transport       string `json:"transport"`
	ProtocolVersion string `json:"protocol_version"`
	AdapterRevision string `json:"adapter_revision"`
	Profile         string `json:"profile"`
	Platform        string `json:"platform"`
}

var (
	ErrInvalidScope         = errors.New("invalid agent capability scope")
	ErrInvalidDeclaration   = errors.New("invalid agent capability declaration")
	ErrScopeMismatch        = errors.New("agent capability scope does not match")
	ErrCapabilityUndeclared = errors.New("agent capability is undeclared")
	ErrNotQualified         = errors.New("agent capability is not qualified")
)

func (s Scope) Validate() error {
	fields := []struct {
		name, value string
		version     bool
	}{
		{"engine", s.Engine, false}, {"vendor_version", s.VendorVersion, true},
		{"transport", s.Transport, false}, {"protocol_version", s.ProtocolVersion, true},
		{"adapter_revision", s.AdapterRevision, true}, {"Profile", s.Profile, false},
		{"platform", s.Platform, false},
	}
	for _, field := range fields {
		if !exactToken(field.value) || (field.version && unpinnedVersion(field.value)) {
			return fmt.Errorf("%w: %s requires an explicit bounded identity", ErrInvalidScope, field.name)
		}
	}
	return nil
}

type EvidenceBasis string

const (
	Documentation EvidenceBasis = "documentation"
	Fixture       EvidenceBasis = "fixture"
	Live          EvidenceBasis = "live"
)

// Evidence preserves a reviewed reference and digest. Delivered states that
// the referenced run exercised the capability; it is not inferred from a
// schema handshake or output shape. Validate does not open or authenticate it.
type Evidence struct {
	Basis          EvidenceBasis `json:"basis"`
	Reference      string        `json:"reference"`
	ArtifactSHA256 string        `json:"artifact_sha256"`
	Delivered      bool          `json:"delivered"`
}

type Claim struct {
	Capability Capability           `json:"capability"`
	Level      providerparity.Level `json:"level"`
	Detail     string               `json:"detail"`
	Evidence   Evidence             `json:"evidence"`
}

type Declaration struct {
	SchemaVersion int     `json:"schema_version"`
	Scope         Scope   `json:"scope"`
	Claims        []Claim `json:"claims"`
}

// Validate rejects the whole declaration on an ambiguous or malformed claim.
// No partial resolution can enable a healthy-looking prefix of invalid data.
func (d Declaration) Validate() error {
	if d.SchemaVersion != SchemaVersion {
		return fmt.Errorf("%w: unsupported schema", ErrInvalidDeclaration)
	}
	if err := d.Scope.Validate(); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidDeclaration, err)
	}
	if len(d.Claims) > len(Capabilities()) {
		return fmt.Errorf("%w: excessive claim count", ErrInvalidDeclaration)
	}
	seen := make(map[Capability]bool, len(d.Claims))
	for _, claim := range d.Claims {
		if !knownCapability(claim.Capability) || seen[claim.Capability] {
			return fmt.Errorf("%w: unknown or duplicate capability", ErrInvalidDeclaration)
		}
		seen[claim.Capability] = true
		if !knownLevel(claim.Level) || !boundedText(claim.Detail, 1024) {
			return fmt.Errorf("%w: invalid support grade or detail", ErrInvalidDeclaration)
		}
		if err := claim.Evidence.validate(); err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidDeclaration, err)
		}
		if claim.Level == providerparity.Supported || claim.Level == providerparity.Degraded {
			if !claim.Evidence.qualified() {
				return fmt.Errorf("%w: positive support requires delivered fixture or live evidence", ErrInvalidDeclaration)
			}
		}
	}
	return nil
}

// Resolve never falls back to another engine, version, Profile or platform.
// An omitted capability returns an explicit unknown claim plus an error.
func (d Declaration) Resolve(scope Scope, capability Capability) (Claim, error) {
	if err := d.Validate(); err != nil {
		return Claim{}, err
	}
	if err := scope.Validate(); err != nil {
		return Claim{}, err
	}
	if scope != d.Scope {
		return Claim{}, ErrScopeMismatch
	}
	if !knownCapability(capability) {
		return Claim{}, fmt.Errorf("%w: unknown capability", ErrInvalidDeclaration)
	}
	for _, claim := range d.Claims {
		if claim.Capability == capability {
			return claim, nil
		}
	}
	return Claim{Capability: capability, Level: providerparity.Unknown,
		Detail: "No capability claim was declared for this exact scope."}, ErrCapabilityUndeclared
}

type Qualification string

const (
	FixtureQualification Qualification = "fixture"
	LiveQualification    Qualification = "live"
)

// Require checks metadata admission only, not operation authorization. Fixture
// use accepts delivered fixture or live evidence; live use requires delivered
// live evidence for this exact scope. Neither documentation nor a degraded
// claim silently enables an operation. No capability implies another one.
func (d Declaration) Require(scope Scope, capability Capability, qualification Qualification) (Claim, error) {
	if qualification != FixtureQualification && qualification != LiveQualification {
		return Claim{}, fmt.Errorf("%w: qualification must be explicit", ErrNotQualified)
	}
	claim, err := d.Resolve(scope, capability)
	if err != nil {
		return claim, err
	}
	if claim.Level != providerparity.Supported || !claim.Evidence.qualified() {
		return claim, ErrNotQualified
	}
	if qualification == LiveQualification && claim.Evidence.Basis != Live {
		return claim, ErrNotQualified
	}
	return claim, nil
}

func (e Evidence) validate() error {
	if e == (Evidence{}) {
		return nil
	}
	if !boundedText(e.Reference, 2048) {
		return errors.New("evidence requires a bounded reference")
	}
	switch e.Basis {
	case Documentation:
		if e.Delivered || (e.ArtifactSHA256 != "" && !digest(e.ArtifactSHA256)) {
			return errors.New("documentation is not delivered qualification")
		}
	case Fixture, Live:
		if !digest(e.ArtifactSHA256) {
			return errors.New("run evidence requires an exact SHA256 digest")
		}
	default:
		return errors.New("unknown evidence basis")
	}
	return nil
}

func (e Evidence) qualified() bool {
	return e.Delivered && (e.Basis == Fixture || e.Basis == Live)
}

func knownLevel(level providerparity.Level) bool {
	return level == providerparity.Supported || level == providerparity.Degraded ||
		level == providerparity.Unavailable || level == providerparity.Unknown
}

func knownCapability(capability Capability) bool {
	for _, known := range Capabilities() {
		if capability == known {
			return true
		}
	}
	return false
}

func exactToken(value string) bool {
	if value == "" || len(value) > 128 {
		return false
	}
	for _, c := range value {
		if !(c >= 'a' && c <= 'z') && !(c >= 'A' && c <= 'Z') &&
			!(c >= '0' && c <= '9') && c != '.' && c != '-' && c != '_' && c != '+' && c != ':' {
			return false
		}
	}
	return true
}

func unpinnedVersion(value string) bool {
	switch strings.ToLower(value) {
	case "latest", "unknown", "unqualified", "main", "master", "default":
		return true
	}
	return false
}

func boundedText(value string, limit int) bool {
	if !utf8.ValidString(value) || strings.TrimSpace(value) == "" || len(value) > limit {
		return false
	}
	for _, c := range value {
		if c < ' ' || c == 127 {
			return false
		}
	}
	return true
}

func digest(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, c := range value {
		if !(c >= '0' && c <= '9') && !(c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
