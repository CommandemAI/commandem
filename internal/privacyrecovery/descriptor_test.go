package privacyrecovery

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

var descriptorFixtureTime = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

func fixtureDescriptor(t *testing.T, mode string, token byte) Descriptor {
	t.Helper()
	d, err := newDescriptor(Context{Project: "Recovery fixture", Scope: Steer, PrivacyMode: mode},
		ReviewRequired, false, descriptorFixtureTime, bytes.NewReader(bytes.Repeat([]byte{token}, 12)))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestPrivateSignalsNeverSelectPersistentRetention(t *testing.T) {
	for _, tc := range []struct {
		name, mode string
		incognito  bool
		want       Retention
	}{
		{"empty compatibility", "", false, Standard},
		{"explicit standard", "standard", false, Standard},
		{"normalized standard", " STANDARD ", false, Standard},
		{"incognito mode", "incognito", false, Ephemeral},
		{"strict mode", "strict", false, Ephemeral},
		{"separate private signal", "standard", true, Ephemeral},
		{"private empty mode", "", true, Ephemeral},
		{"unknown mode", "unknown-mode-canary", false, Ephemeral},
		{"unknown private mode", "unknown-mode-canary", true, Ephemeral},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ResolveRetention(tc.incognito, tc.mode); got != tc.want {
				t.Fatalf("retention = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestDescriptorIdentityAndCapturedRetention(t *testing.T) {
	c := Context{Project: "Recovery fixture", Scope: Mixed, PrivacyMode: "strict"}
	d, err := newDescriptor(c, ReviewRequired, true, descriptorFixtureTime,
		bytes.NewReader(bytes.Repeat([]byte{0x11}, 12)))
	if err != nil {
		t.Fatal(err)
	}
	c.PrivacyMode, c.Incognito, c.Project, c.Scope = "standard", false, "replacement", Turn
	if d.Retention != Ephemeral || d.Project != "Recovery fixture" || d.Scope != Mixed || !d.AuditFailed {
		t.Fatal("later caller state changed the captured descriptor")
	}
	other, err := newDescriptor(Context{Project: "Recovery fixture", Scope: Mixed, PrivacyMode: "strict"},
		ReviewRequired, true, descriptorFixtureTime, bytes.NewReader(bytes.Repeat([]byte{0x22}, 12)))
	if err != nil {
		t.Fatal(err)
	}
	if d.ID == other.ID || !validID(d.ID) || !validID(other.ID) {
		t.Fatal("separate entropy must produce distinct opaque identities")
	}
	production, err := NewDescriptor(Context{Project: "Recovery fixture", Scope: Startup}, Blocked, false)
	if err != nil || production.Validate() != nil {
		t.Fatal("production entropy constructor must produce a valid descriptor")
	}
	encoded, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(encoded, &fields) != nil || len(fields) != 8 {
		t.Fatal("descriptor fields changed without a reviewed schema")
	}
	for _, absent := range []string{"prompt", "session_id", "working_dir", "account", "privacy_mode", "approval_id"} {
		if _, exists := fields[absent]; exists {
			t.Fatalf("descriptor unexpectedly retains %s", absent)
		}
	}
	contextBytes, err := json.Marshal(c)
	if err != nil || string(contextBytes) != "{}" {
		t.Fatal("raw caller context must not serialize")
	}
}

func TestDescriptorEntropyFailureHasNoFallbackIdentity(t *testing.T) {
	for _, source := range []*bytes.Reader{bytes.NewReader(nil), bytes.NewReader([]byte{1, 2})} {
		d, err := newDescriptor(Context{Project: "Fixture", Scope: Startup}, Blocked, false,
			descriptorFixtureTime, source)
		if !errors.Is(err, ErrIdentity) || d != (Descriptor{}) {
			t.Fatal("missing entropy must not invent an identity or leak a partial descriptor")
		}
	}
	d, err := newDescriptor(Context{Project: "Fixture", Scope: Startup}, Blocked, false,
		descriptorFixtureTime, nil)
	if !errors.Is(err, ErrIdentity) || d != (Descriptor{}) {
		t.Fatal("nil entropy source must fail without a timestamp fallback")
	}
}

func TestDescriptorRefusesUnsafeOrUnboundedContext(t *testing.T) {
	for _, project := range []string{"", " Fixture", "Fixture ", "/private/project", "relative/project", `C:\project`,
		"line\nbreak", "control\x01value", "separator\u2028value", string([]byte{0xff}), strings.Repeat("x", MaxProjectBytes+1)} {
		d, err := newDescriptor(Context{Project: project, Scope: Startup}, Blocked, false,
			descriptorFixtureTime, bytes.NewReader(bytes.Repeat([]byte{1}, 12)))
		if !errors.Is(err, ErrDescriptor) || d != (Descriptor{}) {
			t.Fatal("unsafe context was admitted or partially returned")
		}
	}
	// Bound bytes rather than runes; a legal non-ASCII display name still fits.
	d, err := newDescriptor(Context{Project: strings.Repeat("界", 85), Scope: Startup}, CheckFailed, false,
		descriptorFixtureTime, bytes.NewReader(bytes.Repeat([]byte{1}, 12)))
	if err != nil || d.Validate() != nil {
		t.Fatal("a valid bounded Unicode project label was refused")
	}
}

func TestDescriptorRejectsUnknownSchemaAndForgedIdentity(t *testing.T) {
	base := fixtureDescriptor(t, "standard", 0x11)
	for name, mutate := range map[string]func(*Descriptor){
		"schema":    func(d *Descriptor) { d.SchemaVersion++ },
		"id":        func(d *Descriptor) { d.ID = "approval-fixture" },
		"upper id":  func(d *Descriptor) { d.ID = "pvr-AAAAAAAAAAAAAAAAAAAAAAAA" },
		"scope":     func(d *Descriptor) { d.Scope = "scope-canary" },
		"kind":      func(d *Descriptor) { d.Kind = "error-canary" },
		"retention": func(d *Descriptor) { d.Retention = "mode-canary" },
		"zero time": func(d *Descriptor) { d.CreatedAt = time.Time{} },
		"offset":    func(d *Descriptor) { d.CreatedAt = d.CreatedAt.In(time.FixedZone("fixture-offset", 3600)) },
	} {
		t.Run(name, func(t *testing.T) {
			d := base
			mutate(&d)
			if !errors.Is(d.Validate(), ErrDescriptor) {
				t.Fatal("invalid descriptor was admitted")
			}
			if SameDescriptor(base, d) {
				t.Fatal("changed immutable body was not distinguished")
			}
		})
	}
}

func TestPublicationChangesDoNotRedefineIdentity(t *testing.T) {
	d := fixtureDescriptor(t, "standard", 0x11)
	unknown, err := NewEpisode(d, PersistenceUnknown, Deadline)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := NewEpisode(d, Saved, NoReason)
	if err != nil || !SameDescriptor(unknown.Descriptor, saved.Descriptor) {
		t.Fatal("separate publication outcomes cannot change immutable identity")
	}
	if unknown.Publication != PersistenceUnknown || unknown.ReviewState != Unreviewed {
		t.Fatal("constructing another outcome silently resolved an unknown episode")
	}
	for _, tc := range []struct {
		d Descriptor
		p Publication
		r Reason
	}{
		{d, Saved, IOFailed}, {d, InMemory, NoReason}, {d, Unavailable, NoReason},
		{d, PersistenceUnknown, "raw-error-canary"}, {d, "outcome-canary", NoReason},
		{fixtureDescriptor(t, "strict", 0x22), Saved, NoReason},
	} {
		if _, err := NewEpisode(tc.d, tc.p, tc.r); !errors.Is(err, ErrDescriptor) {
			t.Fatal("inconsistent storage or arbitrary outcome was admitted")
		}
	}
}

func TestEphemeralReviewedIsScopedAndIdempotent(t *testing.T) {
	d := fixtureDescriptor(t, "strict", 0x11)
	e, err := NewEpisode(d, InMemory, NoReason)
	if err != nil {
		t.Fatal(err)
	}
	other, err := NewEpisode(fixtureDescriptor(t, "strict", 0x22), InMemory, NoReason)
	if err != nil {
		t.Fatal(err)
	}
	originalOther := other
	reviewed, err := ReviewEphemeral(e, d.ID, descriptorFixtureTime.Add(time.Minute))
	if err != nil || reviewed.Validate() != nil || reviewed.ReviewState != Reviewed || reviewed.ReviewedAt == nil ||
		!SameDescriptor(e.Descriptor, reviewed.Descriptor) || reviewed.Publication != InMemory || reviewed.Reason != NoReason {
		t.Fatal("review must change only the selected episode's acknowledgement")
	}
	if e.ReviewState != Unreviewed || e.ReviewedAt != nil || !reflect.DeepEqual(other, originalOther) {
		t.Fatal("pure review mutated input or a separate episode")
	}
	again, err := ReviewEphemeral(reviewed, d.ID, descriptorFixtureTime.Add(2*time.Minute))
	if err != nil || !reflect.DeepEqual(again, reviewed) {
		t.Fatal("a repeated Reviewed click must preserve the first transition")
	}
}

func TestPureReviewCannotAcknowledgePersistentOrMismatchedWork(t *testing.T) {
	e, err := NewEpisode(fixtureDescriptor(t, "strict", 0x11), InMemory, NoReason)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		episode Episode
		id      string
		now     time.Time
	}{
		{e, "pvr-222222222222222222222222", descriptorFixtureTime.Add(time.Minute)},
		{e, e.Descriptor.ID, time.Time{}},
		{e, e.Descriptor.ID, descriptorFixtureTime.Add(-time.Second)},
		{e, e.Descriptor.ID, time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)},
	} {
		if _, err := ReviewEphemeral(tc.episode, tc.id, tc.now); !errors.Is(err, ErrTransition) {
			t.Fatal("mismatched or invalid transition was accepted")
		}
	}
	for _, publication := range []Publication{Saved, Unavailable, PersistenceUnknown} {
		reason := NoReason
		if publication != Saved {
			reason = WorkerUnresolved
		}
		standard, err := NewEpisode(fixtureDescriptor(t, "standard", 0x33), publication, reason)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ReviewEphemeral(standard, standard.Descriptor.ID, descriptorFixtureTime.Add(time.Minute)); !errors.Is(err, ErrTransition) {
			t.Fatal("pure in-memory reducer cannot confirm a persistent review")
		}
	}
}
