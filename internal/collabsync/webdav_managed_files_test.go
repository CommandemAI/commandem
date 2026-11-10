package collabsync

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

type webDAVFixtureFile struct {
	body []byte
	etag string
}
type webDAVFixtureServer struct {
	mu                            sync.Mutex
	server                        *httptest.Server
	files                         map[string]webDAVFixtureFile
	sequence, mutations, requests int
	beforePut                     func(*webDAVFixtureServer, string)
	afterPut                      func()
	loseResponse                  bool
	deny                          bool
	listingOverride               string
}

func newWebDAVFixtureServer(t *testing.T) *webDAVFixtureServer {
	t.Helper()
	f := &webDAVFixtureServer{files: map[string]webDAVFixtureFile{}}
	f.server = httptest.NewTLSServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.server.Close)
	return f
}

func (f *webDAVFixtureServer) putLocked(name string, raw []byte) {
	f.sequence++
	f.files[name] = webDAVFixtureFile{body: append([]byte(nil), raw...), etag: fmt.Sprintf("\"revision-%d\"", f.sequence)}
}

func (f *webDAVFixtureServer) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests++
	user, password, ok := r.BasicAuth()
	if !ok || user != "fixture-user" || password != "fixture-password" || f.deny {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if !strings.HasPrefix(r.URL.Path, "/managed/") {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/managed/")
	switch r.Method {
	case "PROPFIND":
		if name != "" || r.Header.Get("Depth") != "1" {
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(207)
		if f.listingOverride != "" {
			_, _ = io.WriteString(w, f.listingOverride)
			return
		}
		_, _ = io.WriteString(w, `<d:multistatus xmlns:d="DAV:"><d:response><d:href>/managed/</d:href><d:propstat><d:prop><d:resourcetype><d:collection/></d:resourcetype></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`)
		names := make([]string, 0, len(f.files))
		for name := range f.files {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			_, _ = io.WriteString(w, "<d:response><d:href>/managed/"+name+"</d:href><d:propstat><d:prop><d:getetag>")
			_ = xml.EscapeText(w, []byte(f.files[name].etag))
			_, _ = io.WriteString(w, `</d:getetag><d:resourcetype/></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`)
		}
		_, _ = io.WriteString(w, "</d:multistatus>")
	case "GET":
		file, exists := f.files[name]
		if !exists {
			w.WriteHeader(404)
			return
		}
		w.Header().Set("ETag", file.etag)
		_, _ = w.Write(file.body)
	case "PUT":
		if f.beforePut != nil {
			hook := f.beforePut
			f.beforePut = nil
			hook(f, name)
		}
		file, exists := f.files[name]
		if r.Header.Get("If-None-Match") == "*" && exists || r.Header.Get("If-Match") != "" && (!exists || r.Header.Get("If-Match") != file.etag) {
			w.WriteHeader(412)
			return
		}
		raw, err := io.ReadAll(io.LimitReader(r.Body, webDAVMaxFileBytes+1))
		if err != nil || len(raw) > webDAVMaxFileBytes {
			w.WriteHeader(413)
			return
		}
		f.putLocked(name, raw)
		f.mutations++
		if f.afterPut != nil {
			hook := f.afterPut
			f.afterPut = nil
			hook()
		}
		if f.loseResponse {
			f.loseResponse = false
			conn, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				_ = conn.Close()
			}
			return
		}
		w.Header().Set("ETag", f.files[name].etag)
		w.WriteHeader(201)
	default:
		w.WriteHeader(405)
	}
}

type webDAVRuntimeFixture struct {
	server     *webDAVFixtureServer
	adapter    *WebDAVManagedFilesAdapter
	config     WebDAVManagedFilesConfig
	store      *OperationsStore
	binding    Binding
	capBinding CapabilityBinding
	caps       Capabilities
	clock      *fakeClock
}

func newWebDAVRuntimeFixture(t *testing.T) *webDAVRuntimeFixture {
	t.Helper()
	f := &webDAVRuntimeFixture{server: newWebDAVFixtureServer(t), caps: WebDAVManagedFilesCapabilities(), clock: &fakeClock{now: time.Date(2026, 10, 8, 0, 0, 0, 0, time.UTC)}}
	collection := f.server.server.URL + "/managed/"
	credential := CredentialReference{Profile: "fixture-profile", Reference: "WEBDAV_FIXTURE_KEY"}
	f.config = WebDAVManagedFilesConfig{Connection: ConnectionRef{Provider: WebDAVManagedFilesProvider, Account: "fixture-account", Profile: credential.Profile, Endpoint: collection}, Collection: collection, StateDirectory: t.TempDir(), Credential: credential, Client: f.server.server.Client(), ResolveCredential: func(_ context.Context, ref CredentialReference) (WebDAVCredential, error) {
		if ref != credential {
			return WebDAVCredential{}, errors.New("wrong credential scope")
		}
		return WebDAVCredential{Username: "fixture-user", Password: "fixture-password"}, nil
	}}
	var err error
	if err := os.Chmod(f.config.StateDirectory, 0o700); err != nil {
		t.Fatal(err)
	}
	f.adapter, err = NewWebDAVManagedFilesAdapter(f.config)
	if err != nil {
		t.Fatal(err)
	}
	f.binding = Binding{ID: "webdav-fixture-binding", Connection: f.config.Connection, LocalProjectID: "project-commandem", RemoteContainer: collection, Direction: DirectionBoth, Authority: AuthorityLocalPrimary, Mapping: WebDAVManagedFilesMapping()}
	f.store = NewOperationsStore(filepath.Join(t.TempDir(), "operations.json"), f.clock)
	if err := f.store.SaveBinding(f.binding, credential, f.caps.EvidenceRevision); err != nil {
		t.Fatal(err)
	}
	state, _, err := f.store.Load()
	if err != nil {
		t.Fatal(err)
	}
	runtime, ok := runtimeBinding(state, f.binding.ID)
	if !ok {
		t.Fatal("binding missing")
	}
	f.capBinding, err = capabilityBindingFromRuntime(runtime)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *webDAVRuntimeFixture) request(t *testing.T, source Source, operation Operation, key string) CapabilityPushRequest {
	t.Helper()
	preview, err := f.store.Preview(source, f.binding.ID, f.caps, operation)
	if err != nil {
		t.Fatal(err)
	}
	review, err := ReviewOutbound(preview, f.caps.EvidenceRevision, conformancePrivacyInput(source.Visibility, conformancePrivateCapability(f.caps, source.Kind)))
	if err != nil || !review.Allowed {
		t.Fatalf("review allowed=%v err=%v denials=%v", review.Allowed, err, review.Denials)
	}
	return CapabilityPushRequest{Binding: f.capBinding, Payload: mustJSON(preview), PreviewDigest: preview.Digest, ReviewDigest: review.Digest, IdempotencyKey: key}
}

func webDAVExpectFailure(t *testing.T, err error, code string) {
	t.Helper()
	var delivery *DeliveryError
	if !errors.As(err, &delivery) || delivery.Code != code {
		t.Fatalf("failure=%v, want %s", err, code)
	}
}

func TestWebDAVManagedFilesRunsReviewedOutboxAndTypedPull(t *testing.T) {
	f := newWebDAVRuntimeFixture(t)
	source := testCommentSource()
	source.Body = "exact Markdown\r\n---\nbody\n"
	source.Mentions = []MentionRef{{ID: "m1", Author: AuthorRef{Kind: AuthorHuman, ID: "member"}}}
	source.Attachments = []AttachmentRef{{ID: "a1", Name: "artifact.txt", Digest: "sha256:fixture"}}
	preview, err := f.store.Preview(source, f.binding.ID, f.caps, OperationCreate)
	if err != nil {
		t.Fatal(err)
	}
	review, err := ReviewOutbound(preview, f.caps.EvidenceRevision, conformancePrivacyInput(source.Visibility, conformancePrivateCapability(f.caps, source.Kind)))
	if err != nil || !review.Allowed {
		t.Fatalf("review=%+v err=%v", review, err)
	}
	queued, created, err := f.store.EnqueueReviewed(preview, f.caps.EvidenceRevision, review, review.Digest)
	if err != nil || !created {
		t.Fatalf("enqueue %v %v", created, err)
	}
	delivered, found, err := f.store.RunNextCapabilityPush(context.Background(), CollaborationCapability, f.adapter, RetryPolicy{})
	if err != nil || !found || delivered.ID != queued.ID {
		t.Fatalf("delivery=%+v found=%v err=%v", delivered, found, err)
	}
	added, err := f.store.RunCollaborationPullPage(context.Background(), f.binding.ID, 10, f.adapter)
	if err != nil || len(added) != 1 || added[0].Change.Source.Body != source.Body || !reflect.DeepEqual(added[0].Change.Source.Attachments, source.Attachments) || added[0].Change.Source.Provenance.RemoteID == "" {
		t.Fatalf("pull=%+v err=%v", added, err)
	}
	replay, err := f.store.RunCollaborationPullPage(context.Background(), f.binding.ID, 10, f.adapter)
	if err != nil || len(replay) != 0 {
		t.Fatalf("pull replay=%+v err=%v", replay, err)
	}
	state, _, err := f.store.Load()
	if err != nil || len(state.CapabilityReceipts) != 1 {
		t.Fatalf("receipts=%+v err=%v", state.CapabilityReceipts, err)
	}
	for _, path := range []string{f.adapter.statePath} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, canary := range []string{source.Body, "artifact.txt", "fixture-password"} {
			if strings.Contains(string(raw), canary) {
				t.Fatalf("content entered revision evidence: %s", canary)
			}
		}
		info, _ := os.Stat(path)
		if info.Mode().Perm() != 0o600 {
			t.Fatal("revision sidecar is not private")
		}
	}
	raw := string(mustJSON(state.CapabilityReceipts[0]))
	if strings.Contains(raw, source.Body) || strings.Contains(raw, "artifact.txt") || strings.Contains(raw, "fixture-password") {
		t.Fatal("receipt contains content")
	}
}

func TestWebDAVManagedFilesPortableOperationsAndTombstone(t *testing.T) {
	f := newWebDAVRuntimeFixture(t)
	source := testCommentSource()
	source.ParentID = "parent-comment"
	source.Body = "reply"
	for i, op := range []Operation{OperationReply, OperationEdit, OperationReact, OperationResolve, OperationDelete} {
		source.Revision = fmt.Sprintf("revision-%d", i)
		if op == OperationEdit {
			source.Body = "edited"
		}
		if op == OperationReact {
			source.Reactions = []ReactionRef{{Key: "+1", Actor: AuthorRef{Kind: AuthorHuman, ID: "member"}}}
		}
		if op == OperationResolve {
			source.Resolved = true
		}
		request := f.request(t, source, op, fmt.Sprintf("delivery-%d", i))
		if _, err := f.adapter.PushCapability(context.Background(), request); err != nil {
			t.Fatalf("%s: %v", op, err)
		}
	}
	page, err := f.adapter.PullCapability(context.Background(), CapabilityPullRequest{Binding: f.capBinding, Limit: 10})
	if err != nil || len(page.Events) != 1 || page.Events[0].Deletion == nil {
		t.Fatalf("tombstone=%+v err=%v", page, err)
	}
	var change RemoteChange
	if json.Unmarshal(page.Events[0].Payload, &change) != nil || !change.Source.Tombstone || change.Source.Body != "" || change.Source.ParentID != "" || len(change.Source.Reactions) != 0 || change.Source.Resolved {
		t.Fatalf("unscrubbed deletion=%+v", change.Source)
	}
}

func TestWebDAVManagedFilesPreexistingEditAndPullCannotAdvanceBaseline(t *testing.T) {
	f := newWebDAVRuntimeFixture(t)
	source := testCommentSource()
	first := f.request(t, source, OperationCreate, "create")
	accepted, err := f.adapter.PushCapability(context.Background(), first)
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(f.adapter.statePath)
	if err != nil {
		t.Fatal(err)
	}
	f.server.mu.Lock()
	name := accepted.RemoteID + ".md"
	file := f.server.files[name]
	f.server.putLocked(name, append(file.body, []byte("\nexternal winner")...))
	winner := f.server.files[name]
	f.server.mu.Unlock()
	page, err := f.adapter.PullCapability(context.Background(), CapabilityPullRequest{Binding: f.capBinding, Limit: 10})
	if err != nil || len(page.Events) != 1 {
		t.Fatalf("external pull=%+v err=%v", page, err)
	}
	after, _ := os.ReadFile(f.adapter.statePath)
	if string(before) != string(after) {
		t.Fatal("pull advanced write evidence")
	}
	source.Body = "losing edit"
	source.Revision = "local-r2"
	_, err = f.adapter.PushCapability(context.Background(), f.request(t, source, OperationEdit, "edit"))
	webDAVExpectFailure(t, err, "webdav_precondition_failed")
	f.server.mu.Lock()
	defer f.server.mu.Unlock()
	if !reflect.DeepEqual(f.server.files[name], winner) || f.server.mutations != 1 {
		t.Fatal("external edit overwritten")
	}
}

type webDAVStripCondition struct{ base http.RoundTripper }

func (s webDAVStripCondition) RoundTrip(request *http.Request) (*http.Response, error) {
	copy := request.Clone(request.Context())
	copy.Header = request.Header.Clone()
	if copy.Method == "PUT" {
		copy.Header.Del("If-Match")
	}
	return s.base.RoundTrip(copy)
}

func TestWebDAVManagedFilesRaceInstrumentDiscriminatesOmittedPrecondition(t *testing.T) {
	for _, unsafe := range []bool{false, true} {
		t.Run(fmt.Sprintf("omission_%v", unsafe), func(t *testing.T) {
			f := newWebDAVRuntimeFixture(t)
			source := testCommentSource()
			accepted, err := f.adapter.PushCapability(context.Background(), f.request(t, source, OperationCreate, "create"))
			if err != nil {
				t.Fatal(err)
			}
			if unsafe {
				config := f.config
				client := *config.Client
				client.Transport = webDAVStripCondition{base: client.Transport}
				config.Client = &client
				f.adapter, err = NewWebDAVManagedFilesAdapter(config)
				if err != nil {
					t.Fatal(err)
				}
			}
			name := accepted.RemoteID + ".md"
			var winner webDAVFixtureFile
			f.server.mu.Lock()
			f.server.beforePut = func(s *webDAVFixtureServer, name string) {
				s.putLocked(name, append(s.files[name].body, []byte("\nconcurrent winner")...))
				winner = s.files[name]
			}
			f.server.mu.Unlock()
			source.Body = "local replacement"
			source.Revision = "race-r2"
			_, err = f.adapter.PushCapability(context.Background(), f.request(t, source, OperationEdit, "edit"))
			f.server.mu.Lock()
			preserved := reflect.DeepEqual(f.server.files[name], winner)
			mutations := f.server.mutations
			f.server.mu.Unlock()
			if unsafe {
				if err != nil || preserved || mutations != 2 {
					t.Fatalf("bad control not convicted: preserved=%v mutations=%d err=%v", preserved, mutations, err)
				}
			} else {
				webDAVExpectFailure(t, err, "webdav_precondition_failed")
				if !preserved || mutations != 1 {
					t.Fatal("real conditional write did not preserve concurrent winner")
				}
			}
		})
	}
}

func TestWebDAVManagedFilesRecoveryAfterLostResponseAndStateWrite(t *testing.T) {
	for _, failure := range []string{"lost_response", "state_write"} {
		t.Run(failure, func(t *testing.T) {
			f := newWebDAVRuntimeFixture(t)
			request := f.request(t, testCommentSource(), OperationCreate, "accepted-before-failure")
			f.server.mu.Lock()
			if failure == "lost_response" {
				f.server.loseResponse = true
			} else {
				f.server.afterPut = func() {
					// WriteAtomic uses private per-writer temporary names (274c32764),
					// so a fixed ".tmp" obstacle no longer fails the write. A
					// directory at the destination makes the final rename fail.
					if err := os.RemoveAll(f.adapter.statePath); err != nil {
						t.Error(err)
					}
					if err := os.Mkdir(f.adapter.statePath, 0o700); err != nil {
						t.Error(err)
					}
				}
			}
			f.server.mu.Unlock()
			if _, err := f.adapter.PushCapability(context.Background(), request); err == nil {
				t.Fatal("failure not delivered")
			}
			if failure == "state_write" {
				if err := os.Remove(f.adapter.statePath); err != nil {
					t.Fatal(err)
				}
			}
			adapter, err := NewWebDAVManagedFilesAdapter(f.config)
			if err != nil {
				t.Fatal(err)
			}
			accepted, err := adapter.PushCapability(context.Background(), request)
			if err != nil || accepted.RemoteID == "" {
				t.Fatalf("recovery=%+v %v", accepted, err)
			}
			replay, err := adapter.PushCapability(context.Background(), request)
			if err != nil || replay != accepted {
				t.Fatalf("replay=%+v %v", replay, err)
			}
			f.server.mu.Lock()
			mutations := f.server.mutations
			f.server.mu.Unlock()
			if mutations != 1 {
				t.Fatalf("logical write replayed %d times", mutations)
			}
		})
	}
}

func TestWebDAVManagedFilesSeparateStateAndIdempotencyCollision(t *testing.T) {
	f := newWebDAVRuntimeFixture(t)
	source := testCommentSource()
	request := f.request(t, source, OperationCreate, "shared-key")
	if _, err := f.adapter.PushCapability(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	source.Body = "different reviewed bytes"
	source.Revision = "revision2"
	_, err := f.adapter.PushCapability(context.Background(), f.request(t, source, OperationEdit, "shared-key"))
	webDAVExpectFailure(t, err, "webdav_idempotency_collision")
	source.ID = "different-source"
	_, err = f.adapter.PushCapability(context.Background(), f.request(t, source, OperationCreate, "shared-key"))
	webDAVExpectFailure(t, err, "webdav_idempotency_collision")
	config := f.config
	config.StateDirectory = t.TempDir()
	if err := os.Chmod(config.StateDirectory, 0o700); err != nil {
		t.Fatal(err)
	}
	other, err := NewWebDAVManagedFilesAdapter(config)
	if err != nil {
		t.Fatal(err)
	}
	source = testCommentSource()
	source.Revision = "foreign-r2"
	source.Body = "foreign replacement"
	_, err = other.PushCapability(context.Background(), f.request(t, source, OperationEdit, "different-key"))
	webDAVExpectFailure(t, err, "webdav_unknown_baseline")
	f.server.mu.Lock()
	defer f.server.mu.Unlock()
	if f.server.mutations != 1 {
		t.Fatal("collision or unknown-baseline write mutated remote")
	}
}

func TestWebDAVManagedFilesSeparateStateReplayDoesNotGrantWriteBaseline(t *testing.T) {
	for _, treatment := range []string{"fresh_replay", "refused_get_reopen"} {
		t.Run(treatment, func(t *testing.T) {
			f := newWebDAVRuntimeFixture(t)
			source := testCommentSource()
			request := f.request(t, source, OperationCreate, "accepted-in-other-state")
			accepted, err := f.adapter.PushCapability(context.Background(), request)
			if err != nil {
				t.Fatal(err)
			}
			name := accepted.RemoteID + ".md"
			f.server.mu.Lock()
			original := f.server.files[name]
			initialMutations := f.server.mutations
			f.server.mu.Unlock()
			if initialMutations != 1 {
				t.Fatalf("original acceptance produced %d mutations, want 1", initialMutations)
			}
			config := f.config
			config.StateDirectory = t.TempDir()
			if err := os.Chmod(config.StateDirectory, 0o700); err != nil {
				t.Fatal(err)
			}
			other, err := NewWebDAVManagedFilesAdapter(config)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(other.statePath); !os.IsNotExist(err) {
				t.Fatalf("separate state unexpectedly has prior delivery evidence: %v", err)
			}
			if treatment == "refused_get_reopen" {
				f.server.mu.Lock()
				beforeRequests := f.server.requests
				f.server.deny = true
				f.server.mu.Unlock()
				_, err := other.PushCapability(context.Background(), request)
				webDAVExpectFailure(t, err, "webdav_authentication_failed")
				f.server.mu.Lock()
				requests := f.server.requests
				f.server.deny = false
				f.server.mu.Unlock()
				if requests != beforeRequests+1 {
					t.Fatalf("refused GET treatment observed %d requests, want 1", requests-beforeRequests)
				}
				other, err = NewWebDAVManagedFilesAdapter(config)
				if err != nil {
					t.Fatal(err)
				}
			}
			for replayIndex := 0; replayIndex < 3; replayIndex++ {
				replay, err := other.PushCapability(context.Background(), request)
				if err != nil || replay != accepted {
					t.Fatalf("historical replay %d=%+v err=%v, want %+v", replayIndex, replay, err, accepted)
				}
				raw, err := os.ReadFile(other.statePath)
				if err != nil {
					t.Fatal(err)
				}
				var state webDAVRevisionState
				if err := json.Unmarshal(raw, &state); err != nil {
					t.Fatal(err)
				}
				if len(state.Acknowledged) != 0 || len(state.Accepted) != 1 || len(state.Reserved) != 0 {
					t.Errorf("separate-state replay %d installed write evidence: acknowledged=%d accepted=%d reserved=%d", replayIndex, len(state.Acknowledged), len(state.Accepted), len(state.Reserved))
				}
				other, err = NewWebDAVManagedFilesAdapter(config)
				if err != nil {
					t.Fatal(err)
				}
			}
			source.Body, source.Revision = "replacement from unacknowledged state", "separate-state-edit"
			_, err = other.PushCapability(context.Background(), f.request(t, source, OperationEdit, "new-key-from-other-state"))
			if err == nil {
				t.Error("separate-state historical replay authorized a new-key edit")
			} else {
				webDAVExpectFailure(t, err, "webdav_unknown_baseline")
			}
			f.server.mu.Lock()
			defer f.server.mu.Unlock()
			if !reflect.DeepEqual(f.server.files[name], original) || len(f.server.files) != 1 || f.server.mutations != 1 {
				t.Errorf("separate-state replay changed remote: preserved=%v files=%d mutations=%d", reflect.DeepEqual(f.server.files[name], original), len(f.server.files), f.server.mutations)
			}
		})
	}
}

func TestWebDAVManagedFilesPriorReservationRecoveryGrantsWriteBaseline(t *testing.T) {
	f := newWebDAVRuntimeFixture(t)
	source := testCommentSource()
	request := f.request(t, source, OperationCreate, "accepted-before-lost-response")
	f.server.mu.Lock()
	f.server.loseResponse = true
	f.server.mu.Unlock()
	if _, err := f.adapter.PushCapability(context.Background(), request); err == nil {
		t.Fatal("lost-response treatment absent")
	}
	remoteID := webDAVRemoteID(f.binding.ID, source.Kind, source.ID)
	name := remoteID + ".md"
	f.server.mu.Lock()
	original := f.server.files[name]
	mutations := f.server.mutations
	f.server.mu.Unlock()
	if mutations != 1 {
		t.Fatalf("lost response followed %d accepted mutations, want 1", mutations)
	}
	document, err := parseWebDAVDocument(original.body, f.capBinding)
	if err != nil {
		t.Fatal(err)
	}
	acceptedKey := digestBytes([]byte(f.binding.ID + "\x00" + strings.TrimPrefix(digestBytes([]byte(request.IdempotencyKey)), "sha256:")))
	raw, err := os.ReadFile(f.adapter.statePath)
	if err != nil {
		t.Fatal(err)
	}
	var state webDAVRevisionState
	if err := json.Unmarshal(raw, &state); err != nil {
		t.Fatal(err)
	}
	if len(state.Acknowledged) != 0 || len(state.Accepted) != 0 || len(state.Reserved) != 1 || state.Reserved[acceptedKey] != digestBytes(mustJSON(request)) {
		t.Fatalf("lost response did not retain only the pre-invocation reservation: %+v", state)
	}
	adapter, err := NewWebDAVManagedFilesAdapter(f.config)
	if err != nil {
		t.Fatal(err)
	}
	recovered, err := adapter.PushCapability(context.Background(), request)
	if err != nil || recovered.RemoteID != remoteID || recovered.RemoteRevision != webDAVSemanticRevision(document) {
		t.Fatalf("same-state recovery=%+v err=%v", recovered, err)
	}
	raw, err = os.ReadFile(adapter.statePath)
	if err != nil {
		t.Fatal(err)
	}
	state = webDAVRevisionState{}
	if err := json.Unmarshal(raw, &state); err != nil {
		t.Fatal(err)
	}
	baseline, known := state.Acknowledged[webDAVStateKey(f.binding.ID, remoteID)]
	if !known || baseline.ETag != original.etag || baseline.Revision != recovered.RemoteRevision || len(state.Accepted) != 1 || len(state.Reserved) != 0 {
		t.Fatalf("prior reservation did not recover exact accepted write evidence: %+v", state)
	}
	source.Body, source.Revision = "edit after authentic recovery", "recovered-edit"
	edited, err := adapter.PushCapability(context.Background(), f.request(t, source, OperationEdit, "new-key-after-recovery"))
	if err != nil || edited.RemoteID != remoteID || edited.RemoteRevision == recovered.RemoteRevision {
		t.Fatalf("edit after recovery=%+v err=%v", edited, err)
	}
	f.server.mu.Lock()
	updated := f.server.files[name]
	mutations, files := f.server.mutations, len(f.server.files)
	f.server.mu.Unlock()
	document, err = parseWebDAVDocument(updated.body, f.capBinding)
	if err != nil || document.Body != source.Body || document.Metadata.SourceRevision != source.Revision || edited.RemoteRevision != webDAVSemanticRevision(document) || reflect.DeepEqual(updated, original) || mutations != 2 || files != 1 {
		t.Fatalf("recovery/edit effect: body=%q revision=%q files=%d mutations=%d err=%v", document.Body, document.Metadata.SourceRevision, files, mutations, err)
	}
}

func TestWebDAVManagedFilesLostResponseThenExternalEditPreservesHistoricalAcceptance(t *testing.T) {
	f := newWebDAVRuntimeFixture(t)
	source := testCommentSource()
	request := f.request(t, source, OperationCreate, "lost-then-external")
	f.server.mu.Lock()
	f.server.loseResponse = true
	f.server.mu.Unlock()
	if _, err := f.adapter.PushCapability(context.Background(), request); err == nil {
		t.Fatal("lost-response treatment absent")
	}
	remoteID := webDAVRemoteID(f.binding.ID, source.Kind, source.ID)
	name := remoteID + ".md"
	f.server.mu.Lock()
	original := f.server.files[name]
	document, err := parseWebDAVDocument(original.body, f.capBinding)
	if err != nil {
		f.server.mu.Unlock()
		t.Fatal(err)
	}
	acceptedRevision := webDAVSemanticRevision(document)
	f.server.putLocked(name, append(original.body, []byte("\nexternal winner")...))
	winner := f.server.files[name]
	f.server.mu.Unlock()
	adapter, err := NewWebDAVManagedFilesAdapter(f.config)
	if err != nil {
		t.Fatal(err)
	}
	result, err := adapter.PushCapability(context.Background(), request)
	if err != nil || result.RemoteID != remoteID || result.RemoteRevision != acceptedRevision {
		t.Fatalf("historical acceptance=%+v err=%v", result, err)
	}
	raw, err := os.ReadFile(adapter.statePath)
	if err != nil {
		t.Fatal(err)
	}
	var state webDAVRevisionState
	if json.Unmarshal(raw, &state) != nil || len(state.Acknowledged) != 0 || len(state.Accepted) != 1 {
		t.Fatalf("external ETag adopted: %+v", state)
	}
	source.Body, source.Revision = "stale replacement", "later"
	_, err = adapter.PushCapability(context.Background(), f.request(t, source, OperationEdit, "replacement"))
	webDAVExpectFailure(t, err, "webdav_unknown_baseline")
	f.server.mu.Lock()
	defer f.server.mu.Unlock()
	if !reflect.DeepEqual(f.server.files[name], winner) || f.server.mutations != 1 {
		t.Fatal("historical replay authorized replacement")
	}
}

func TestWebDAVManagedFilesPaginationAndMalformedPageAreCursorAtomic(t *testing.T) {
	f := newWebDAVRuntimeFixture(t)
	for _, id := range []string{"one", "two"} {
		source := testCommentSource()
		source.ID = id
		if _, err := f.adapter.PushCapability(context.Background(), f.request(t, source, OperationCreate, id)); err != nil {
			t.Fatal(err)
		}
	}
	first, err := f.adapter.PullCapability(context.Background(), CapabilityPullRequest{Binding: f.capBinding, Limit: 1})
	if err != nil || first.Complete || len(first.Events) != 1 || first.NextCursor == "" {
		t.Fatalf("first=%+v %v", first, err)
	}
	second, err := f.adapter.PullCapability(context.Background(), CapabilityPullRequest{Binding: f.capBinding, Limit: 1, Cursor: first.NextCursor})
	if err != nil || !second.Complete || len(second.Events) != 1 || second.Events[0].RemoteID == first.Events[0].RemoteID {
		t.Fatalf("second=%+v %v", second, err)
	}
	f.server.mu.Lock()
	for name, file := range f.server.files {
		f.server.putLocked(name, append(file.body, 'x'))
		break
	}
	f.server.mu.Unlock()
	rescanned, err := f.adapter.PullCapability(context.Background(), CapabilityPullRequest{Binding: f.capBinding, Limit: 1, Cursor: first.NextCursor})
	if err != nil || len(rescanned.Events) != 1 || rescanned.NextCursor == first.NextCursor {
		t.Fatalf("rescan=%+v %v", rescanned, err)
	}
	before, _, err := f.store.Load()
	if err != nil {
		t.Fatal(err)
	}
	f.server.mu.Lock()
	for name := range f.server.files {
		f.server.putLocked(name, []byte("malformed managed document"))
	}
	f.server.mu.Unlock()
	if _, err := f.store.RunCollaborationPullPage(context.Background(), f.binding.ID, 10, f.adapter); err == nil {
		t.Fatal("malformed page accepted")
	}
	after, _, err := f.store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, after) {
		t.Fatal("malformed pull changed durable operations state")
	}
}

func TestWebDAVManagedFilesInvalidBindingsMakeNoCredentialLookupOrHTTP(t *testing.T) {
	f := newWebDAVRuntimeFixture(t)
	request := f.request(t, testCommentSource(), OperationCreate, "valid")
	lookups := 0
	config := f.config
	config.ResolveCredential = func(context.Context, CredentialReference) (WebDAVCredential, error) {
		lookups++
		return WebDAVCredential{}, errors.New("private canary credential error")
	}
	adapter, err := NewWebDAVManagedFilesAdapter(config)
	if err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(*CapabilityPushRequest){func(r *CapabilityPushRequest) { r.Binding.Profile = "other" }, func(r *CapabilityPushRequest) { r.Binding.Credential.Reference = "OTHER_KEY" }, func(r *CapabilityPushRequest) { r.Binding.RemoteContainer += "outside/" }, func(r *CapabilityPushRequest) { r.Binding.Contract = []byte(`{}`) }, func(r *CapabilityPushRequest) { r.Binding.PushEnabled = false }, func(r *CapabilityPushRequest) { r.Binding.CapabilityRevision = "future" }, func(r *CapabilityPushRequest) { r.Binding.LocalProject = "foreign" }, func(r *CapabilityPushRequest) { r.PreviewDigest = "bad" }} {
		copy := request
		mutate(&copy)
		if _, err := adapter.PushCapability(context.Background(), copy); err == nil {
			t.Fatal("invalid binding/envelope accepted")
		}
	}
	if lookups != 0 {
		t.Fatal("invalid identity resolved credentials")
	}
	f.server.mu.Lock()
	requests := f.server.requests
	f.server.mu.Unlock()
	if requests != 0 {
		t.Fatal("invalid identity reached HTTP")
	}
	_, err = adapter.PushCapability(context.Background(), request)
	if err == nil || strings.Contains(err.Error(), "canary") {
		t.Fatalf("credential error leaked: %v", err)
	}
}

func TestWebDAVManagedFilesCorruptOrSymlinkStateRefusesBeforeHTTP(t *testing.T) {
	for _, kind := range []string{"future", "symlink"} {
		t.Run(kind, func(t *testing.T) {
			f := newWebDAVRuntimeFixture(t)
			if kind == "future" {
				if err := os.WriteFile(f.adapter.statePath, []byte(`{"schema_version":2}`), 0o600); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := os.Symlink(filepath.Join(t.TempDir(), "target"), f.adapter.statePath); err != nil {
					t.Fatal(err)
				}
			}
			_, err := f.adapter.PushCapability(context.Background(), f.request(t, testCommentSource(), OperationCreate, "state"))
			webDAVExpectFailure(t, err, "webdav_invalid_state")
			f.server.mu.Lock()
			defer f.server.mu.Unlock()
			if f.server.requests != 0 {
				t.Fatal("invalid state reached HTTP")
			}
		})
	}
}

func TestWebDAVManagedFilesPublicTemporarySidecarRefusesBeforeHTTP(t *testing.T) {
	f := newWebDAVRuntimeFixture(t)
	path := f.adapter.statePath + ".tmp"
	canary := []byte("preserve public temporary evidence")
	if err := os.WriteFile(path, canary, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := f.adapter.PushCapability(context.Background(), f.request(t, testCommentSource(), OperationCreate, "public-temp"))
	webDAVExpectFailure(t, err, "webdav_invalid_state")
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(canary) {
		t.Fatal("refusal changed temporary bytes")
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o644 {
		t.Fatal("refusal changed temporary mode")
	}
	f.server.mu.Lock()
	defer f.server.mu.Unlock()
	if f.server.requests != 0 || f.server.mutations != 0 {
		t.Fatal("public temporary state reached provider")
	}
}

func TestWebDAVManagedFilesLostResponseReservationRefusesCrossSourceReuse(t *testing.T) {
	f := newWebDAVRuntimeFixture(t)
	source := testCommentSource()
	first := f.request(t, source, OperationCreate, "reserved-key")
	f.server.mu.Lock()
	f.server.loseResponse = true
	f.server.mu.Unlock()
	if _, err := f.adapter.PushCapability(context.Background(), first); err == nil {
		t.Fatal("lost response not delivered")
	}
	adapter, err := NewWebDAVManagedFilesAdapter(f.config)
	if err != nil {
		t.Fatal(err)
	}
	f.server.mu.Lock()
	beforeRequests := f.server.requests
	f.server.mu.Unlock()
	second := source
	second.ID = "another-source"
	second.Revision = "other-revision"
	_, err = adapter.PushCapability(context.Background(), f.request(t, second, OperationCreate, "reserved-key"))
	webDAVExpectFailure(t, err, "webdav_idempotency_collision")
	f.server.mu.Lock()
	afterRequests := f.server.requests
	files := len(f.server.files)
	mutations := f.server.mutations
	f.server.mu.Unlock()
	if beforeRequests != afterRequests || files != 1 || mutations != 1 {
		t.Fatal("cross-source lost-response key reached HTTP or created another artifact")
	}
	if _, err := adapter.PushCapability(context.Background(), first); err != nil {
		t.Fatalf("same reviewed envelope could not recover: %v", err)
	}
	f.server.mu.Lock()
	defer f.server.mu.Unlock()
	if len(f.server.files) != 1 || f.server.mutations != 1 {
		t.Fatal("recovery replayed accepted mutation")
	}
}
