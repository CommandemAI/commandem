package agentcapabilities

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/providerparity"
)

func fixtureDeclaration() Declaration {
	// This digest binds the exact synthetic data delivered to the API below;
	// it is not a receipt from a vendor transport or authentication attempt.
	artifact := sha256.Sum256([]byte("synthetic delivered capability fixture v1"))
	return Declaration{
		SchemaVersion: SchemaVersion,
		Scope: Scope{Engine: "fixture-engine", VendorVersion: "fixture-1.2.3",
			Transport: "fixture-stdio", ProtocolVersion: "1", AdapterRevision: "fixture-revision-1",
			Profile: "default", Platform: "darwin-arm64"},
		Claims: []Claim{{Capability: Streaming, Level: providerparity.Supported,
			Detail: "Only the synthetic streaming declaration is qualified.",
			Evidence: Evidence{Basis: Fixture, Reference: "fixture:synthetic-delivered-v1",
				ArtifactSHA256: hex.EncodeToString(artifact[:]), Delivered: true}}},
	}
}

func TestRequireExactScope(t *testing.T) {
	d := fixtureDeclaration()
	if _, err := d.Require(d.Scope, Streaming, FixtureQualification); err != nil {
		t.Fatalf("healthy exact fixture scope refused: %v", err)
	}
	t.Logf("delivered exact fixture scope=%+v basis=%s", d.Scope, d.Claims[0].Evidence.Basis)
	changes := []struct {
		name   string
		change func(*Scope)
	}{
		{"engine", func(s *Scope) { s.Engine = "other-engine" }},
		{"vendor_version", func(s *Scope) { s.VendorVersion = "fixture-1.2.4" }},
		{"transport", func(s *Scope) { s.Transport = "other-stdio" }},
		{"protocol_version", func(s *Scope) { s.ProtocolVersion = "2" }},
		{"adapter_revision", func(s *Scope) { s.AdapterRevision = "fixture-revision-2" }},
		{"Profile", func(s *Scope) { s.Profile = "named-fixture" }},
		{"platform", func(s *Scope) { s.Platform = "linux-amd64" }},
	}
	for _, change := range changes {
		t.Run(change.name, func(t *testing.T) {
			requested := d.Scope
			change.change(&requested)
			_, err := d.Require(requested, Streaming, FixtureQualification)
			if !errors.Is(err, ErrScopeMismatch) {
				t.Fatalf("foreign %s must refuse, got %v", change.name, err)
			}
			t.Logf("delivered mismatch field=%s refused=%v", change.name, err)
		})
	}
}

func TestFixtureEvidenceCannotBecomeLive(t *testing.T) {
	d := fixtureDeclaration()
	_, err := d.Require(d.Scope, Streaming, LiveQualification)
	if !errors.Is(err, ErrNotQualified) {
		t.Fatalf("fixture evidence must not admit live use, got %v", err)
	}
	t.Logf("delivered basis=%s required=%s refused=%v", d.Claims[0].Evidence.Basis, LiveQualification, err)
	// A synthetic live declaration tests the metadata distinction only. This
	// is deliberately not a claim that a real vendor run occurred.
	d.Claims[0].Evidence.Basis = Live
	if _, err := d.Require(d.Scope, Streaming, LiveQualification); err != nil {
		t.Fatalf("explicit synthetic live metadata refused: %v", err)
	}
}

func TestNoUnqualifiedEvidenceAdmission(t *testing.T) {
	cases := []struct {
		name   string
		change func(*Claim)
	}{
		{"missing", func(c *Claim) { c.Evidence = Evidence{} }},
		{"documentation", func(c *Claim) {
			c.Evidence = Evidence{Basis: Documentation, Reference: "https://example.invalid/fixture-docs"}
		}},
		{"undelivered_fixture", func(c *Claim) { c.Evidence.Delivered = false }},
		{"undelivered_live", func(c *Claim) { c.Evidence.Basis = Live; c.Evidence.Delivered = false }},
		{"missing_digest", func(c *Claim) { c.Evidence.ArtifactSHA256 = "" }},
		{"missing_reference", func(c *Claim) { c.Evidence.Reference = "" }},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			d := fixtureDeclaration()
			item.change(&d.Claims[0])
			if _, err := d.Require(d.Scope, Streaming, FixtureQualification); !errors.Is(err, ErrInvalidDeclaration) {
				t.Fatalf("unqualified %s must refuse the declaration, got %v", item.name, err)
			}
			t.Logf("delivered unqualified case=%s basis=%s delivered=%t", item.name,
				d.Claims[0].Evidence.Basis, d.Claims[0].Evidence.Delivered)
		})
	}
}

func TestEveryCapabilityIsExplicitAndIndependent(t *testing.T) {
	for _, capability := range Capabilities() {
		t.Run(string(capability), func(t *testing.T) {
			d := fixtureDeclaration()
			d.Claims = nil
			claim, err := d.Require(d.Scope, capability, FixtureQualification)
			if !errors.Is(err, ErrCapabilityUndeclared) || claim.Level != providerparity.Unknown {
				t.Fatalf("absent %s must be unknown/refused, claim=%+v err=%v", capability, claim, err)
			}
			d = fixtureDeclaration()
			d.Claims[0].Capability = capability
			if _, err := d.Require(d.Scope, capability, FixtureQualification); err != nil {
				t.Fatalf("explicit healthy %s refused: %v", capability, err)
			}
			for _, level := range []providerparity.Level{providerparity.Unknown, providerparity.Unavailable, providerparity.Degraded} {
				d.Claims[0].Level = level
				if _, err := d.Require(d.Scope, capability, FixtureQualification); !errors.Is(err, ErrNotQualified) {
					t.Fatalf("%s level=%s silently admitted, err=%v", capability, level, err)
				}
			}
			t.Logf("delivered capability=%s absent/unknown/unavailable/degraded all refused", capability)
		})
	}
}

func TestArchiveSupportDoesNotGrantNativeResumeOrPrivacy(t *testing.T) {
	d := fixtureDeclaration()
	d.Claims[0].Capability = ExternalArchiveView
	if _, err := d.Require(d.Scope, ExternalArchiveView, FixtureQualification); err != nil {
		t.Fatal(err)
	}
	for _, capability := range []Capability{NativeResume, HistoryList, HistoryView, Incognito, StrictPrivacy, UsageReport} {
		if _, err := d.Require(d.Scope, capability, FixtureQualification); !errors.Is(err, ErrCapabilityUndeclared) {
			t.Fatalf("archive claim must not imply %s: %v", capability, err)
		}
	}
}

func TestUnknownDocumentationIsPreservedButNeverQualified(t *testing.T) {
	d := fixtureDeclaration()
	d.Claims[0].Level = providerparity.Unknown
	d.Claims[0].Evidence = Evidence{Basis: Documentation, Reference: "https://example.invalid/fixture-docs"}
	claim, err := d.Resolve(d.Scope, Streaming)
	if err != nil || claim.Evidence != d.Claims[0].Evidence || claim.Level != providerparity.Unknown {
		t.Fatalf("unknown documentation was discarded: claim=%+v err=%v", claim, err)
	}
	if _, err := d.Require(d.Scope, Streaming, FixtureQualification); !errors.Is(err, ErrNotQualified) {
		t.Fatalf("unknown documented capability admitted: %v", err)
	}
}

func TestMalformedDeclarationsRefuseWholeRecord(t *testing.T) {
	cases := []struct {
		name   string
		change func(*Declaration)
	}{
		{"schema_zero", func(d *Declaration) { d.SchemaVersion = 0 }},
		{"schema_future", func(d *Declaration) { d.SchemaVersion++ }},
		{"duplicate_claim", func(d *Declaration) { d.Claims = append(d.Claims, d.Claims[0]) }},
		{"foreign_capability", func(d *Declaration) { d.Claims = append(d.Claims, Claim{Capability: "execute_everything"}) }},
		{"unknown_grade", func(d *Declaration) { d.Claims[0].Level = "yes" }},
		{"empty_detail", func(d *Declaration) { d.Claims[0].Detail = " " }},
		{"oversized_detail", func(d *Declaration) { d.Claims[0].Detail = strings.Repeat("x", 1025) }},
		{"control_detail", func(d *Declaration) { d.Claims[0].Detail = "line\nline" }},
		{"invalid_utf8_detail", func(d *Declaration) { d.Claims[0].Detail = "detail\xff" }},
		{"unknown_basis", func(d *Declaration) { d.Claims[0].Evidence.Basis = "certified" }},
		{"documentation_delivered", func(d *Declaration) {
			d.Claims[0].Evidence.Basis = Documentation
			d.Claims[0].Level = providerparity.Unknown
		}},
		{"bad_digest", func(d *Declaration) { d.Claims[0].Evidence.ArtifactSHA256 = strings.Repeat("z", 64) }},
		{"uppercase_digest", func(d *Declaration) {
			d.Claims[0].Evidence.ArtifactSHA256 = strings.ToUpper(d.Claims[0].Evidence.ArtifactSHA256)
		}},
		{"partial_evidence", func(d *Declaration) {
			d.Claims[0].Level = providerparity.Unknown
			d.Claims[0].Evidence = Evidence{Reference: "fixture:partial"}
		}},
		{"oversized_reference", func(d *Declaration) { d.Claims[0].Evidence.Reference = strings.Repeat("r", 2049) }},
		{"control_reference", func(d *Declaration) { d.Claims[0].Evidence.Reference = "fixture:one\x00two" }},
		{"invalid_utf8_reference", func(d *Declaration) { d.Claims[0].Evidence.Reference = "fixture:reference\xff" }},
		{"excessive_claims", func(d *Declaration) {
			for range len(Capabilities()) {
				d.Claims = append(d.Claims, d.Claims[0])
			}
		}},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			d := fixtureDeclaration()
			item.change(&d)
			if _, err := d.Require(d.Scope, Streaming, FixtureQualification); !errors.Is(err, ErrInvalidDeclaration) {
				t.Fatalf("malformed %s must refuse before enabling any prefix claim, got %v", item.name, err)
			}
		})
	}
}

func TestScopeRejectsMissingWildcardAndUnpinnedVersions(t *testing.T) {
	for _, field := range []string{"engine", "vendor_version", "transport", "protocol_version", "adapter_revision", "Profile", "platform"} {
		for _, value := range []string{"", "*", "1.*", "^1.2", ">=1.2", "identity with spaces", strings.Repeat("x", 129)} {
			t.Run(field+"/"+value, func(t *testing.T) {
				d := fixtureDeclaration()
				setScopeField(&d.Scope, field, value)
				if !errors.Is(d.Validate(), ErrInvalidScope) {
					t.Fatalf("invalid scope field=%s accepted", field)
				}
			})
		}
	}
	for _, field := range []string{"vendor_version", "protocol_version", "adapter_revision"} {
		for _, value := range []string{"latest", "unknown", "unqualified", "main", "master", "default", "LATEST"} {
			t.Run(field+"/"+value, func(t *testing.T) {
				d := fixtureDeclaration()
				setScopeField(&d.Scope, field, value)
				if !errors.Is(d.Validate(), ErrInvalidScope) {
					t.Fatalf("unpinned %s=%s accepted", field, value)
				}
			})
		}
	}
}

func setScopeField(scope *Scope, field, value string) {
	switch field {
	case "engine":
		scope.Engine = value
	case "vendor_version":
		scope.VendorVersion = value
	case "transport":
		scope.Transport = value
	case "protocol_version":
		scope.ProtocolVersion = value
	case "adapter_revision":
		scope.AdapterRevision = value
	case "Profile":
		scope.Profile = value
	case "platform":
		scope.Platform = value
	}
}

func TestReturnedClaimsAndVocabularyDoNotAlias(t *testing.T) {
	d := fixtureDeclaration()
	claim, err := d.Resolve(d.Scope, Streaming)
	if err != nil {
		t.Fatal(err)
	}
	claim.Evidence.Delivered = false
	claim.Level = providerparity.Unavailable
	claim.Detail = "Changed by caller."
	if _, err := d.Require(d.Scope, Streaming, FixtureQualification); err != nil {
		t.Fatalf("returned claim mutated declaration: %v", err)
	}
	capabilities := Capabilities()
	capabilities[0] = "foreign"
	if Capabilities()[0] != Launch {
		t.Fatal("caller changed vocabulary")
	}
}

func TestRequireRejectsImplicitQualificationAndMalformedRequest(t *testing.T) {
	d := fixtureDeclaration()
	for _, qualification := range []Qualification{"", "auto", "documentation"} {
		if _, err := d.Require(d.Scope, Streaming, qualification); !errors.Is(err, ErrNotQualified) {
			t.Fatalf("implicit qualification admitted: %v", err)
		}
	}
	if _, err := d.Require(Scope{}, Streaming, FixtureQualification); !errors.Is(err, ErrInvalidScope) {
		t.Fatalf("missing request scope admitted: %v", err)
	}
	if _, err := d.Require(d.Scope, "foreign", FixtureQualification); !errors.Is(err, ErrInvalidDeclaration) {
		t.Fatalf("unknown request capability admitted: %v", err)
	}
}

func TestReuseShippedGradesWithoutChangingCatalog(t *testing.T) {
	if err := providerparity.Baseline().Validate(); err != nil {
		t.Fatalf("existing fixed catalog is invalid: %v", err)
	}
	d := fixtureDeclaration()
	for _, level := range []providerparity.Level{providerparity.Supported, providerparity.Degraded, providerparity.Unavailable, providerparity.Unknown} {
		d.Claims[0].Level = level
		if err := d.Validate(); err != nil {
			t.Fatalf("existing grade %s not reusable: %v", level, err)
		}
	}
}
