package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/privacy"
)

func TestWebCollaborationCatalogAuthMethodsAndNoWrites(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	s := newTestWebServer(t, func(c *webConfig) { c.BinPath = filepath.Join(home, "nonexistent-subprocess-tripwire") })
	before := webCollaborationTree(t, home)
	for _, token := range []string{"", "incorrect-fixture-token"} {
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			w := webReq(t, s, method, "/api/collaboration", token, `{"apply":"not-a-real-operation"}`)
			if w.Code != http.StatusUnauthorized || w.Header().Get("WWW-Authenticate") == "" {
				t.Fatalf("unauthorized %s status=%d", method, w.Code)
			}
		}
	}
	for _, method := range []string{http.MethodPost, http.MethodDelete, http.MethodPatch} {
		w := webReq(t, s, method, "/api/collaboration", "test-web-token", `{"apply":"not-a-real-operation"}`)
		if w.Code != http.StatusNotFound {
			t.Fatalf("unsupported authenticated %s status=%d, want404", method, w.Code)
		}
	}
	w := webReq(t, s, http.MethodGet, "/api/collaboration?apply-binding-removal=-&project_id=other", "test-web-token", "")
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" ||
		w.Header().Get("X-Content-Type-Options") != "nosniff" || w.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatalf("authenticated read status=%d headers=%v", w.Code, w.Header())
	}
	webCollaborationAssertTree(t, home, before)
}

func TestWebCollaborationCatalogPairedBearerReadsSameEnvelope(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	paired, _, err := mintDeviceToken("synthetic fixture device")
	if err != nil {
		t.Fatal(err)
	}
	s := newTestWebServer(t)
	before := webCollaborationTree(t, home)
	static := webReq(t, s, http.MethodGet, "/api/collaboration", "test-web-token", "")
	device := webReq(t, s, http.MethodGet, "/api/collaboration", paired, "")
	if static.Code != http.StatusOK || device.Code != http.StatusOK || static.Body.String() != device.Body.String() {
		t.Fatalf("static=%d paired=%d envelope parity differs", static.Code, device.Code)
	}
	webCollaborationAssertTreeAllowingLastSeen(t, home, before)
}

func TestWebCollaborationCatalogCorruptDeviceAuthIsInheritedQuarantine(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	webCollaborationFixture(t, collabsync.DirectionBoth, false)
	// The existing authentication boundary loads devices before the catalog
	// handler. Its malformed-device recovery renames that file; this is not an
	// unconditional whole-ServeHTTP no-write claim. Collaboration state and
	// watcher metadata must still remain untouched on the refused request.
	if err := os.WriteFile(filepath.Join(home, "collaboration-watch-health.json"), []byte("{PRIVATE-WATCHER-AUTH-CANARY"), 0o600); err != nil {
		t.Fatal(err)
	}
	brokenAuth := []byte(`{"schema_version":1,"devices":[{"PRIVATE-AUTH-PARSER-CANARY":`)
	if err := os.WriteFile(devicesPath(), brokenAuth, 0o600); err != nil {
		t.Fatal(err)
	}
	s := newTestWebServer(t)
	before := webCollaborationTree(t, home)
	w := webReq(t, s, http.MethodGet, "/api/collaboration", "unregistered-fixture-device", "")
	if w.Code != http.StatusUnauthorized || w.Header().Get("WWW-Authenticate") == "" ||
		strings.Contains(w.Body.String(), "CANARY") || strings.Contains(w.Body.String(), home) {
		t.Fatalf("malformed-device auth=%d body=%q", w.Code, w.Body.String())
	}
	if _, err := os.Stat(devicesPath()); !os.IsNotExist(err) {
		t.Fatalf("existing auth quarantine did not retire malformed file: %v", err)
	}
	quarantined, err := os.ReadFile(devicesPath() + ".corrupt")
	if err != nil || string(quarantined) != string(brokenAuth) {
		t.Fatalf("existing auth quarantine did not preserve bytes: %v", err)
	}
	after := webCollaborationTree(t, home)
	// Permit only the observed inherited auth rename and its parent-directory
	// metadata change. All collaboration/watch/neighbor bytes and metadata,
	// including the existing collaboration lock, must remain exact.
	before["devices.json.corrupt"] = before["devices.json"]
	delete(before, "devices.json")
	before["."] = after["."]
	if !reflect.DeepEqual(after, before) {
		t.Fatalf("refused auth changed state beyond inherited quarantine: before=%v after=%v", before, after)
	}
}

func TestWebCollaborationCatalogExistingLimiterPrecedesLoader(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	s := newTestWebServer(t, func(c *webConfig) { c.Rate = 1 })
	if w := webReq(t, s, http.MethodGet, "/api/collaboration", "test-web-token", ""); w.Code != http.StatusOK {
		t.Fatalf("initial read=%d", w.Code)
	}
	// A second request must hit the existing limiter rather than disclose the
	// independently introduced corrupt-store error or touch its bytes.
	path := collabsync.DefaultOperationsStore().Path()
	if err := os.WriteFile(path, []byte("{limiter-loader-canary"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := webCollaborationTree(t, home)
	w := webReq(t, s, http.MethodGet, "/api/collaboration", "test-web-token", "")
	if w.Code != http.StatusTooManyRequests || strings.Contains(w.Body.String(), "collaboration catalog") {
		t.Fatalf("rate gate=%d body=%q", w.Code, w.Body.String())
	}
	webCollaborationAssertTree(t, home, before)
}

func TestWebCollaborationCatalogMissingDoesNotCreateSupportState(t *testing.T) {
	parent := t.TempDir()
	home := filepath.Join(parent, "missing-support")
	t.Setenv("COMMANDEM_HOME", home)
	s := newTestWebServer(t)
	before := webCollaborationTree(t, parent)
	w := webReq(t, s, http.MethodGet, "/api/collaboration", "test-web-token", "")
	if w.Code != http.StatusOK {
		t.Fatalf("missing read=%d body=%s", w.Code, w.Body.String())
	}
	var response collaborationSyncResponse
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.SchemaVersion != 1 || response.Action != collabsync.SurfaceContract || response.CollaborationSync == nil ||
		len(response.CollaborationSync.Bindings) != 0 || len(response.CollaborationSync.Operations) != 0 {
		t.Fatalf("missing catalog invented runtime state: %+v", response)
	}
	if err := collabsync.ValidateCollaborationSurface(*response.CollaborationSync); err != nil {
		t.Fatal(err)
	}
	webCollaborationAssertTree(t, parent, before)
	if _, err := os.Stat(home); !os.IsNotExist(err) {
		t.Fatalf("missing read created support parent: %v", err)
	}
	t.Logf("empty_endpoint=%s", strings.TrimSpace(w.Body.String()))
}

func TestWebCollaborationCatalogPopulatedParityAndContentFree(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	queued := webCollaborationFixture(t, collabsync.DirectionPush, true)
	s := newTestWebServer(t, func(c *webConfig) { c.BinPath = filepath.Join(home, "nonexistent-subprocess-tripwire") })
	before := webCollaborationTree(t, home)
	want, err := collabsync.LoadCollaborationSurfaceWithWatchHealth(
		collabsync.DefaultOperationsStore(), collabsync.DefaultLocalMarkdownWatchHealthStore(), time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if err := collabsync.ValidateCollaborationSurface(want); err != nil {
		t.Fatal(err)
	}
	w := webReq(t, s, http.MethodGet, "/api/collaboration", "test-web-token", "")
	if w.Code != http.StatusOK {
		t.Fatalf("populated read=%d body=%s", w.Code, w.Body.String())
	}
	var response collaborationSyncResponse
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.SchemaVersion != 1 || response.Action != collabsync.SurfaceContract || response.CollaborationSync == nil ||
		!reflect.DeepEqual(*response.CollaborationSync, want) {
		t.Fatalf("endpoint differs from existing loader envelope: %+v", response)
	}
	if len(want.Bindings) != 1 || len(want.Operations) != 1 || want.Operations[0].ID != queued.ID ||
		want.Operations[0].Source.ID != "fixture-note" || want.Operations[0].Source.Revision != "fixture-revision" ||
		!want.Bindings[0].CredentialConfigured || want.Bindings[0].ContractDigest == "" {
		t.Fatalf("required captured configuration/source evidence absent: %+v", want)
	}
	for _, secret := range []string{"MOBILE-CONTENT-CANARY", "MOBILE-TITLE-CANARY", "MOBILE-FILENAME-CANARY", "MOBILE-DISPLAY-PATH-CANARY", "FIXTURE_CREDENTIAL_REFERENCE", queued.IdempotencyKey} {
		if strings.Contains(w.Body.String(), secret) {
			t.Fatalf("catalog leaked forbidden %q", secret)
		}
	}
	webCollaborationAssertTree(t, home, before)
	t.Logf("populated_endpoint=%s", strings.TrimSpace(w.Body.String()))
}

func TestWebCollaborationCatalogCurrentLegacyCorruptFuturePreserveBytes(t *testing.T) {
	for _, fixture := range []struct {
		name, raw string
		status    int
	}{
		{"current", `{"schema_version":6,"private_body":"HIDDEN-BODY-CANARY"}`, http.StatusOK},
		{"legacy", `{"schema_version":1,"bindings":[],"private_body":"HIDDEN-BODY-CANARY"}`, http.StatusOK},
		{"corrupt", `{"schema_version":6,"private_body":"PRIVATE-PARSER-CANARY",`, http.StatusInternalServerError},
		{"future", `{"schema_version":999,"private_body":"HIDDEN-FUTURE-CANARY"}`, http.StatusInternalServerError},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("COMMANDEM_HOME", home)
			if err := os.WriteFile(collabsync.DefaultOperationsStore().Path(), []byte(fixture.raw), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(home, "untouched-canary"), []byte("private fixture neighbor"), 0o640); err != nil {
				t.Fatal(err)
			}
			s := newTestWebServer(t)
			before := webCollaborationTree(t, home)
			w := webReq(t, s, http.MethodGet, "/api/collaboration", "test-web-token", "")
			if w.Code != fixture.status || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("%s=%d headers=%v body=%s", fixture.name, w.Code, w.Header(), w.Body.String())
			}
			if fixture.status != http.StatusOK && strings.TrimSpace(w.Body.String()) != `{"error":"collaboration catalog unavailable"}` {
				t.Fatalf("unfixed or partial error response: %s", w.Body.String())
			}
			if strings.Contains(w.Body.String(), "CANARY") || strings.Contains(w.Body.String(), home) {
				t.Fatalf("private fixture details exposed: %s", w.Body.String())
			}
			webCollaborationAssertTree(t, home, before)
		})
	}
}

func TestWebCollaborationCatalogCorruptWatcherKeepsDegradedCatalog(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	webCollaborationFixture(t, collabsync.DirectionBoth, false)
	if err := os.WriteFile(filepath.Join(home, "collaboration-watch-health.json"), []byte("{PRIVATE-WATCHER-PARSER-CANARY"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := newTestWebServer(t)
	before := webCollaborationTree(t, home)
	w := webReq(t, s, http.MethodGet, "/api/collaboration", "test-web-token", "")
	var response collaborationSyncResponse
	if w.Code != http.StatusOK {
		t.Fatalf("degraded catalog=%d body=%s", w.Code, w.Body.String())
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.CollaborationSync == nil || len(response.CollaborationSync.Bindings) != 1 || len(response.CollaborationSync.Health) != 1 ||
		response.CollaborationSync.Health[0].WatcherFailureCode != "watcher_health_unavailable" ||
		response.CollaborationSync.Health[0].WatcherState != "degraded" || response.CollaborationSync.Health[0].State != "degraded" {
		t.Fatalf("existing degraded health evidence lost: %+v", response)
	}
	if strings.Contains(w.Body.String(), "PRIVATE-WATCHER") {
		t.Fatal("watcher parser details exposed")
	}
	webCollaborationAssertTree(t, home, before)
}

func webCollaborationFixture(t *testing.T, direction collabsync.Direction, content bool) collabsync.OutboxOperation {
	t.Helper()
	store := collabsync.NewOperationsStore(collabsync.DefaultOperationsStore().Path(), collabsync.ClockFunc(func() time.Time {
		return time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC)
	}))
	binding := collabsync.Binding{ID: "fixture-destination", Connection: collabsync.ConnectionRef{Provider: collabsync.LocalMarkdownProvider,
		Account: "fixture-account", Profile: "fixture-profile"}, LocalProjectID: "fixture-project", RemoteContainer: "/fixture/saved-destination",
		Direction: direction, Authority: collabsync.AuthorityLocalPrimary, Mapping: collabsync.LocalMarkdownMapping()}
	caps := collabsync.LocalMarkdownCapabilities()
	if err := store.SaveBinding(binding, collabsync.CredentialReference{Profile: binding.Connection.Profile, Reference: "FIXTURE_CREDENTIAL_REFERENCE"}, caps.EvidenceRevision); err != nil {
		t.Fatal(err)
	}
	if !content {
		return collabsync.OutboxOperation{}
	}
	source := collabsync.Source{Kind: collabsync.ArtifactNote, ID: "fixture-note", Revision: "fixture-revision",
		Target: collabsync.TargetRef{Kind: collabsync.TargetProject, ProjectID: binding.LocalProjectID, ObjectID: binding.LocalProjectID, DisplayPath: "MOBILE-DISPLAY-PATH-CANARY"},
		Title:  "MOBILE-TITLE-CANARY", Body: "MOBILE-CONTENT-CANARY", Visibility: collabsync.VisibilityProject,
		Attachments: []collabsync.AttachmentRef{{ID: "fixture-attachment", Name: "MOBILE-FILENAME-CANARY", Digest: "sha256:fixture-attachment"}},
		Provenance:  collabsync.Provenance{Origin: collabsync.OriginLocal}}
	preview, err := store.Preview(source, binding.ID, caps, collabsync.OperationCreate)
	if err != nil {
		t.Fatal(err)
	}
	review, err := collabsync.ReviewOutbound(preview, caps.EvidenceRevision, collabsync.PrivacyReviewInput{
		SyncPosture: collabsync.SyncPostureBound, PrivacyMode: privacy.ModeStandard,
		ProjectPolicy: privacy.ProjectPolicy{Classification: privacy.ClassificationInternal}, ProviderPosture: privacy.StatusUnknown,
		DestinationVisibility: source.Visibility, ProviderRetention: collabsync.RetentionLocalFilesystem,
		PrivateResources: collabsync.Capability{Support: collabsync.SupportSupported}, Acknowledged: true, PrivateSyncEnabled: true})
	if err != nil {
		t.Fatal(err)
	}
	queued, _, err := store.EnqueueReviewed(preview, caps.EvidenceRevision, review, review.Digest)
	if err != nil {
		t.Fatal(err)
	}
	return queued
}

type webCollaborationTreeEntry struct {
	Mode     fs.FileMode
	Size     int64
	Modified int64
	Proof    string
}

func webCollaborationTree(t *testing.T, root string) map[string]webCollaborationTreeEntry {
	t.Helper()
	witness := map[string]webCollaborationTreeEntry{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		proof := ""
		if info.Mode().IsRegular() {
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			proof = fmt.Sprintf("%x", sha256.Sum256(raw))
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		witness[relative] = webCollaborationTreeEntry{info.Mode(), info.Size(), info.ModTime().UnixNano(), proof}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return witness
}
func webCollaborationAssertTree(t *testing.T, root string, expected map[string]webCollaborationTreeEntry) {
	t.Helper()
	if actual := webCollaborationTree(t, root); !reflect.DeepEqual(actual, expected) {
		t.Fatalf("read changed fixture bytes/mode/mtime/tree: before=%v after=%v", expected, actual)
	}
}

// webCollaborationAssertTreeAllowingLastSeen is webCollaborationAssertTree,
// but additionally tolerates device_lastseen.json (and its .lck) appearing
// or changing. A device-bearer-authenticated request now triggers an
// out-of-band, throttled last-seen flush (devices.go, 2026-10-13) that is
// unrelated to collaboration-catalog state -- this lets the paired-bearer
// parity tests keep asserting that the COLLABORATION data itself is
// untouched, without also asserting against a side effect that belongs to
// device auth generally, not to this endpoint. It first waits for any flush
// the test's own request triggered, so the comparison can't race the
// background write.
func webCollaborationAssertTreeAllowingLastSeen(t *testing.T, root string, expected map[string]webCollaborationTreeEntry) {
	t.Helper()
	waitForLastSeenFlushes()
	actual := webCollaborationTree(t, root)
	filtered := map[string]webCollaborationTreeEntry{}
	for k, v := range actual {
		if k == "device_lastseen.json" || k == "device_lastseen.json.lck" {
			continue
		}
		filtered[k] = v
	}
	// The home directory's own size/mtime legitimately changed when the
	// sibling device_lastseen.json(.lck) files were created -- that is the
	// allowed side effect, not evidence of an unwanted write, so (like the
	// corrupt-device-auth quarantine test above) don't compare the "."
	// entry's own metadata.
	want := map[string]webCollaborationTreeEntry{}
	for k, v := range expected {
		want[k] = v
	}
	want["."] = filtered["."]
	if !reflect.DeepEqual(filtered, want) {
		t.Fatalf("read changed fixture bytes/mode/mtime/tree (excluding the expected device_lastseen.json side effect): before=%v after=%v", want, filtered)
	}
}
