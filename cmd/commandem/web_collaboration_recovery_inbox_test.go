package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/support"
)

const webRecoveryInboxPath = "/api/collaboration/recovery-inbox"

// Run this control against the unmodified route first. It must fail on the
// absent endpoint, not merely pass because an unrelated server route exists.
func TestWebCollaborationRecoveryInboxRouteExists(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	s := newTestWebServer(t, func(c *webConfig) {
		c.AllowDispatch = false
		c.BinPath = filepath.Join(home, "nonexistent-subprocess-tripwire")
	})
	before := webCollaborationTree(t, home)
	w := webReq(t, s, http.MethodGet, webRecoveryInboxPath, "test-web-token", "")
	if w.Code != http.StatusOK {
		t.Fatalf("recovery-inbox route absent or refused: status=%d body=%q, want authenticated GET 200", w.Code, w.Body.String())
	}
	var got collaborationRecoveryInboxResponse
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.SchemaVersion != 1 || got.RecoveryInbox.SchemaVersion != 1 || got.RecoveryInbox.Retries == nil || got.RecoveryInbox.Conflicts == nil || len(got.RecoveryInbox.Retries) != 0 || len(got.RecoveryInbox.Conflicts) != 0 {
		t.Fatalf("empty read contract=%+v err=%v", got, err)
	}
	webRecoveryInboxHeaders(t, w.Header())
	webCollaborationAssertTree(t, home, before)
}

func TestWebCollaborationRecoveryInboxAuthMethodsAndNoWrites(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	s := newTestWebServer(t, func(c *webConfig) {
		c.AllowDispatch = false
		c.BinPath = filepath.Join(home, "nonexistent-subprocess-tripwire")
	})
	// A malformed store makes auth/method admission distinguishable from an
	// accidental loader call. Neither rejected request can expose its failure.
	webRecoveryInboxWrite(t, filepath.Join(home, "collaboration-operations.json"), "{PRIVATE-RECOVERY-AUTH-CANARY")
	before := webCollaborationTree(t, home)
	for _, token := range []string{"", "incorrect-fixture-token"} {
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			w := webReq(t, s, method, webRecoveryInboxPath, token, `{"retry":"not-a-real-operation"}`)
			if w.Code != http.StatusUnauthorized || w.Header().Get("WWW-Authenticate") == "" {
				t.Fatalf("unauthorized %s status=%d", method, w.Code)
			}
			if strings.Contains(w.Body.String(), "CANARY") || strings.Contains(w.Body.String(), home) {
				t.Fatal("auth refusal exposed state details")
			}
		}
	}
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch, http.MethodHead} {
		w := webReq(t, s, method, webRecoveryInboxPath, "test-web-token", `{"retry":"not-a-real-operation"}`)
		if w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), "recovery inbox unavailable") {
			t.Fatalf("unsupported authenticated %s=%d body=%q", method, w.Code, w.Body.String())
		}
	}
	webCollaborationAssertTree(t, home, before)
}

func TestWebCollaborationRecoveryInboxPairedBearerParity(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	webRecoveryInboxFixture(t)
	paired, _, err := mintDeviceToken("synthetic recovery device")
	if err != nil {
		t.Fatal(err)
	}
	s := newTestWebServer(t, func(c *webConfig) { c.AllowDispatch = false })
	before := webCollaborationTree(t, home)
	static := webReq(t, s, http.MethodGet, webRecoveryInboxPath, "test-web-token", "")
	device := webReq(t, s, http.MethodGet, webRecoveryInboxPath, paired, "")
	if static.Code != http.StatusOK || device.Code != http.StatusOK || static.Body.String() != device.Body.String() {
		t.Fatalf("static=%d paired=%d envelope parity differs", static.Code, device.Code)
	}
	webRecoveryInboxHeaders(t, static.Header())
	webRecoveryInboxHeaders(t, device.Header())
	webCollaborationAssertTreeAllowingLastSeen(t, home, before)
}

func TestWebCollaborationRecoveryInboxPopulatedExactContractAndContentFree(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	opID, conflictID := webRecoveryInboxFixture(t)
	s := newTestWebServer(t, func(c *webConfig) {
		c.AllowDispatch = false
		c.BinPath = filepath.Join(home, "nonexistent-subprocess-tripwire")
	})
	before := webCollaborationTree(t, home)
	want, err := collabsync.InspectRecoveryInbox(collabsync.NewOperationsStore(support.InspectionPath("collaboration-operations.json"), nil))
	if err != nil {
		t.Fatal(err)
	}
	w := webReq(t, s, http.MethodGet, webRecoveryInboxPath+"?project=unrelated&apply-delivery-retry=-&approve-digest=ignored", "test-web-token", "")
	if w.Code != http.StatusOK {
		t.Fatalf("populated read=%d body=%q", w.Code, w.Body.String())
	}
	var got collaborationRecoveryInboxResponse
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.SchemaVersion != 1 || !reflect.DeepEqual(got.RecoveryInbox, want) {
		t.Fatalf("endpoint differs from existing inspector: %+v err=%v", got, err)
	}
	if len(got.RecoveryInbox.Retries) != 1 || len(got.RecoveryInbox.Conflicts) != 1 {
		t.Fatalf("retained retry/conflict absent: %+v", got.RecoveryInbox)
	}
	retry, conflict := got.RecoveryInbox.Retries[0], got.RecoveryInbox.Conflicts[0]
	if retry.ID != opID || retry.SourceKind != collabsync.ArtifactNote || retry.SourceID != "fixture-note" || retry.LocalRevision != "fixture-revision" || retry.Attempts == nil || *retry.Attempts != 1 || retry.NextAttemptAt == "" || retry.FailureCode != "fixture_offline" || retry.Trigger != "delivery_retry_scheduled" || retry.Mechanism != "durable_delivery_retry_schedule" {
		t.Fatalf("retry evidence differs: %+v", retry)
	}
	if conflict.ID != conflictID || conflict.LocalRevision != "fixture-revision" || conflict.RemoteRevision != "remote-exact" || conflict.RemoteID != "remote-exact-id" || conflict.Trigger != "conflict_detected" || conflict.Mechanism != "retained_revision_conflict" || !slices.Contains(conflict.Unknown, "source_kind") || !slices.Contains(conflict.Unknown, "base_revision") {
		t.Fatalf("conflict evidence differs or unknowns invented: %+v", conflict)
	}
	for _, forbidden := range []string{"MOBILE-CONTENT-CANARY", "MOBILE-TITLE-CANARY", "MOBILE-FILENAME-CANARY", "MOBILE-DISPLAY-PATH-CANARY", "REMOTE-BODY-CANARY", "REMOTE-TITLE-CANARY", "REMOTE-DISPLAY-CANARY", "FIXTURE_CREDENTIAL_REFERENCE", "idempotency_key", "remote_container", "display_path"} {
		if strings.Contains(w.Body.String(), forbidden) {
			t.Fatalf("recovery inbox leaked forbidden %q", forbidden)
		}
	}
	webRecoveryInboxHeaders(t, w.Header())
	webCollaborationAssertTree(t, home, before)
	// Retry-load is only another observation. It must retain the same stored
	// schedule and attempts, with no implicit delivery or conflict resolution.
	repeated := webReq(t, s, http.MethodGet, webRecoveryInboxPath, "test-web-token", "")
	if repeated.Code != http.StatusOK || repeated.Body.String() != w.Body.String() {
		t.Fatal("repeated read changed retained evidence")
	}
	webCollaborationAssertTree(t, home, before)
}

func TestWebCollaborationRecoveryInboxMissingAndInvalidPreserveTree(t *testing.T) {
	for _, fixture := range []struct {
		name, raw string
		status    int
	}{
		{"missing", "", http.StatusOK},
		{"current_empty", `{"schema_version":6,"private_body":"HIDDEN-CURRENT-CANARY"}`, http.StatusOK},
		{"legacy_schema", `{"schema_version":1,"bindings":[],"private_body":"HIDDEN-LEGACY-CANARY"}`, http.StatusOK},
		{"corrupt", `{"schema_version":6,"private_body":"PRIVATE-PARSER-CANARY",`, http.StatusInternalServerError},
		{"invalid_state", `{"schema_version":6,"capability_outbox":[{"id":"PRIVATE-INVALID-CANARY"}]}`, http.StatusInternalServerError},
		{"future", `{"schema_version":999,"private_body":"HIDDEN-FUTURE-CANARY"}`, http.StatusInternalServerError},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			parent := t.TempDir()
			home := filepath.Join(parent, "support")
			t.Setenv("COMMANDEM_HOME", home)
			if fixture.raw != "" {
				if err := os.Mkdir(home, 0o700); err != nil {
					t.Fatal(err)
				}
				webRecoveryInboxWrite(t, filepath.Join(home, "collaboration-operations.json"), fixture.raw)
				webRecoveryInboxWrite(t, filepath.Join(home, "untouched-neighbor"), "PRIVATE-NEIGHBOR-CANARY")
			}
			s := newTestWebServer(t)
			before := webCollaborationTree(t, parent)
			w := webReq(t, s, http.MethodGet, webRecoveryInboxPath, "test-web-token", "")
			if w.Code != fixture.status || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("%s=%d headers=%v body=%q", fixture.name, w.Code, w.Header(), w.Body.String())
			}
			if fixture.status == http.StatusOK {
				var got collaborationRecoveryInboxResponse
				if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.SchemaVersion != 1 || got.RecoveryInbox.SchemaVersion != 1 || got.RecoveryInbox.Retries == nil || got.RecoveryInbox.Conflicts == nil || len(got.RecoveryInbox.Retries) != 0 || len(got.RecoveryInbox.Conflicts) != 0 {
					t.Fatalf("empty fixture returned invented state: %+v err=%v", got, err)
				}
			} else if strings.TrimSpace(w.Body.String()) != `{"error":"recovery inbox unavailable"}` {
				t.Fatalf("error body is not fixed/content-free: %q", w.Body.String())
			}
			if strings.Contains(w.Body.String(), "CANARY") || strings.Contains(w.Body.String(), home) {
				t.Fatalf("private fixture exposed: %q", w.Body.String())
			}
			webCollaborationAssertTree(t, parent, before)
		})
	}
}

func TestWebCollaborationRecoveryInboxLegacySupportDoesNotMigrate(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("legacy support migration is macOS-only")
	}
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("POLARIS_HOME", "")
	legacy := filepath.Join(root, "Library", "Application Support", "polaris")
	if err := os.MkdirAll(legacy, 0o700); err != nil {
		t.Fatal(err)
	}
	// Author a nonempty fixture with an explicit override, then remove the
	// override for the read. Even if another test has consumed support.Dir's
	// process-wide migration Once, reading a wrong new-directory path would
	// return empty and fail these retained-identity checks.
	t.Setenv("COMMANDEM_HOME", legacy)
	opID, conflictID := webRecoveryInboxFixture(t)
	// Server construction already loads push subscriptions through stateDir
	// and support.Dir, whose legacy migration is an inherited startup effect.
	// Construct with the explicit legacy base, then test the actual GET with
	// that override absent. The first constructor-migration negative is retained.
	s := newTestWebServer(t, func(c *webConfig) { c.AllowDispatch = false })
	t.Setenv("COMMANDEM_HOME", "")
	webRecoveryInboxWrite(t, filepath.Join(legacy, "untouched-neighbor"), "legacy neighbor")
	before := webCollaborationTree(t, root)
	w := webReq(t, s, http.MethodGet, webRecoveryInboxPath, "test-web-token", "")
	var got collaborationRecoveryInboxResponse
	err := json.Unmarshal(w.Body.Bytes(), &got)
	if w.Code != http.StatusOK || err != nil || len(got.RecoveryInbox.Retries) != 1 || len(got.RecoveryInbox.Conflicts) != 1 || got.RecoveryInbox.Retries[0].ID != opID || got.RecoveryInbox.Conflicts[0].ID != conflictID || strings.Contains(w.Body.String(), "CANARY") {
		t.Fatalf("legacy in-place read=%d body=%q", w.Code, w.Body.String())
	}
	webCollaborationAssertTree(t, root, before)
	if _, err := os.Stat(filepath.Join(root, "Library", "Application Support", "commandem")); !os.IsNotExist(err) {
		t.Fatalf("read created or migrated current support directory: %v", err)
	}
}

func TestWebCollaborationRecoveryInboxLimiterPrecedesInspection(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	s := newTestWebServer(t, func(c *webConfig) { c.Rate = 1 })
	if w := webReq(t, s, http.MethodGet, webRecoveryInboxPath, "test-web-token", ""); w.Code != http.StatusOK {
		t.Fatalf("initial read=%d", w.Code)
	}
	webRecoveryInboxWrite(t, filepath.Join(home, "collaboration-operations.json"), "{LIMITER-INSPECTION-CANARY")
	before := webCollaborationTree(t, home)
	w := webReq(t, s, http.MethodGet, webRecoveryInboxPath, "test-web-token", "")
	if w.Code != http.StatusTooManyRequests || strings.Contains(w.Body.String(), "recovery inbox") || strings.Contains(w.Body.String(), "CANARY") {
		t.Fatalf("rate admission=%d body=%q", w.Code, w.Body.String())
	}
	webCollaborationAssertTree(t, home, before)
}

func TestWebCollaborationRecoveryInboxCorruptPairedAuthRetainsInheritedQuarantine(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	webRecoveryInboxFixture(t)
	broken := `{"schema_version":1,"devices":[{"PRIVATE-AUTH-CANARY":`
	webRecoveryInboxWrite(t, devicesPath(), broken)
	s := newTestWebServer(t)
	before := webCollaborationTree(t, home)
	w := webReq(t, s, http.MethodGet, webRecoveryInboxPath, "unregistered-fixture-device", "")
	if w.Code != http.StatusUnauthorized || w.Header().Get("WWW-Authenticate") == "" || strings.Contains(w.Body.String(), "CANARY") || strings.Contains(w.Body.String(), home) {
		t.Fatalf("inherited auth refusal=%d body=%q", w.Code, w.Body.String())
	}
	if _, err := os.Stat(devicesPath()); !os.IsNotExist(err) {
		t.Fatalf("inherited corrupt auth quarantine absent: %v", err)
	}
	raw, err := os.ReadFile(devicesPath() + ".corrupt")
	if err != nil || string(raw) != broken {
		t.Fatalf("inherited auth quarantine lost bytes: %v", err)
	}
	// This existing auth rename is the explicit exception, not a general
	// whole-server no-write claim. Recovery state and all neighbors stay exact.
	after := webCollaborationTree(t, home)
	before["devices.json.corrupt"] = before["devices.json"]
	delete(before, "devices.json")
	before["."] = after["."]
	if !reflect.DeepEqual(after, before) {
		t.Fatalf("refused auth changed state beyond inherited quarantine: before=%v after=%v", before, after)
	}
}

func webRecoveryInboxHeaders(t *testing.T, headers http.Header) {
	t.Helper()
	if headers.Get("Cache-Control") != "no-store" || headers.Get("Content-Type") != "application/json" || headers.Get("X-Content-Type-Options") != "nosniff" || headers.Get("X-Frame-Options") != "DENY" {
		t.Fatalf("recovery-inbox response headers=%v", headers)
	}
}

func webRecoveryInboxWrite(t *testing.T, path, raw string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Seed through the same reviewed outbox/inbox owners as the shipped CLI, not
// by inventing a recovery object that bypasses its state validator.
func webRecoveryInboxFixture(t *testing.T) (string, string) {
	t.Helper()
	queued := webCollaborationFixture(t, collabsync.DirectionBoth, true)
	store := collabsync.DefaultOperationsStore()
	claimed, found, err := store.ClaimCapabilityOperation(collabsync.CollaborationCapability, queued.ID, collabsync.RetryPolicy{})
	if err != nil || !found {
		t.Fatalf("claim retry fixture: found=%t err=%v", found, err)
	}
	if err := store.FailCapabilityPush(queued.ID, claimed.LeaseID, &collabsync.DeliveryError{Kind: collabsync.FailureTransient, Code: "fixture_offline"}, collabsync.RetryPolicy{}); err != nil {
		t.Fatal(err)
	}
	source := collabsync.Source{Kind: collabsync.ArtifactNote, ID: "fixture-note", Revision: "remote-exact",
		Target: collabsync.TargetRef{Kind: collabsync.TargetProject, ProjectID: "fixture-project", ObjectID: "fixture-project", DisplayPath: "REMOTE-DISPLAY-CANARY"},
		Title:  "REMOTE-TITLE-CANARY", Body: "REMOTE-BODY-CANARY", Visibility: collabsync.VisibilityProject,
		Provenance: collabsync.Provenance{Origin: collabsync.OriginProvider, Provider: collabsync.LocalMarkdownProvider, Account: "fixture-account", RemoteID: "remote-exact-id"}}
	events, err := store.ApplyPullPage("fixture-destination", collabsync.PullPage{Changes: []collabsync.RemoteChange{{EventID: "event-exact", RemoteID: "remote-exact-id", RemoteRevision: "remote-exact", Source: source}}, Complete: true})
	if err != nil || len(events) != 1 {
		t.Fatalf("retained remote fixture: count=%d err=%v", len(events), err)
	}
	conflict, _, err := store.RecordCapabilityConflict(collabsync.CapabilityConflict{Capability: collabsync.CollaborationCapability, BindingID: "fixture-destination", InboxEventID: events[0].ID, ObjectID: "fixture-note", LocalRevision: "fixture-revision", RemoteRevision: "remote-exact"})
	if err != nil {
		t.Fatal(err)
	}
	// An accidental mutating Load would recreate this lock on a subsequent
	// request. Fixture authoring is complete before the preservation census.
	if err := os.Remove(store.Path() + ".lck"); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return queued.ID, conflict.ID
}
