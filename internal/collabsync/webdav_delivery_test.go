package collabsync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/privacy"
)

type webDAVDeliveryFixture struct {
	server  *webDAVFixtureServer
	store   *OperationsStore
	clock   *fakeClock
	request WebDAVDeliveryRequest
	options WebDAVDeliveryOptions
	lookups int
}

func newWebDAVDeliveryFixture(t *testing.T) *webDAVDeliveryFixture {
	t.Helper()
	f := &webDAVDeliveryFixture{server: newWebDAVFixtureServer(t), clock: &fakeClock{now: time.Date(2026, 10, 8, 12, 0, 0, 0, time.UTC)}}
	f.store = NewOperationsStore(filepath.Join(t.TempDir(), "state", "operations.json"), f.clock)
	f.request = WebDAVDeliveryRequest{SchemaVersion: 1, BindingID: "webdav-product", Account: "fixture-account", Profile: "fixture-profile", Collection: f.server.server.URL + "/managed/", CredentialReference: "WEBDAV_DELIVERY_TEST_KEY", Source: testCommentSource(), Operation: OperationCreate, PrivacyMode: privacy.ModeStandard, Acknowledged: true}
	f.options = WebDAVDeliveryOptions{Client: f.server.server.Client(), ResolveCredential: func(_ context.Context, ref CredentialReference) (WebDAVCredential, error) {
		f.lookups++
		if ref != (CredentialReference{Profile: f.request.Profile, Reference: f.request.CredentialReference}) {
			return WebDAVCredential{}, errors.New("wrong scoped reference")
		}
		return WebDAVCredential{Username: "fixture-user", Password: "fixture-password"}, nil
	}}
	return f
}

func (f *webDAVDeliveryFixture) prepare(t *testing.T) WebDAVDeliveryPlan {
	t.Helper()
	plan, err := PrepareWebDAVDelivery(context.Background(), f.request)
	if err != nil || !plan.Review.Allowed {
		t.Fatalf("plan allowed=%v denials=%v err=%v", plan.Review.Allowed, plan.Review.Denials, err)
	}
	return plan
}

func (f *webDAVDeliveryFixture) counts() (int, int) {
	f.server.mu.Lock()
	defer f.server.mu.Unlock()
	return f.server.requests, f.server.mutations
}

func TestWebDAVDeliveryPreviewPureAndExact(t *testing.T) {
	f := newWebDAVDeliveryFixture(t)
	plan := f.prepare(t)
	if plan.Binding.Credential.Reference != f.request.CredentialReference || plan.Binding.RemoteContainer != f.request.Collection || plan.Binding.Direction != string(DirectionBoth) || plan.Binding.Authority != string(AuthorityLocalPrimary) || plan.Binding.CapabilityRevision != WebDAVManagedFilesEvidenceRevision || plan.Review.Retention.Provider != RetentionUnknown {
		t.Fatalf("unexpected plan destination/evidence: %+v", plan.Binding)
	}
	if _, err := os.Stat(filepath.Dir(f.store.Path())); !os.IsNotExist(err) {
		t.Fatalf("preview wrote operations state: %v", err)
	}
	if requests, mutations := f.counts(); requests != 0 || mutations != 0 || f.lookups != 0 {
		t.Fatalf("pure preview performed transport: %d %d %d", requests, mutations, f.lookups)
	}
	unsigned := plan
	unsigned.Digest = ""
	if plan.Digest != digestBytes(mustJSON(unsigned)) {
		t.Fatal("plan does not bind typed exact bytes")
	}
	changed := f.request
	changed.Source.Body += "changed"
	other, err := PrepareWebDAVDelivery(context.Background(), changed)
	if err != nil || other.Digest == plan.Digest {
		t.Fatalf("changed reviewed bytes reused digest: %v", err)
	}
}

func TestWebDAVDeliveryPrettyJSONPreservesTypedPlanAndIntegerPrecision(t *testing.T) {
	f := newWebDAVDeliveryFixture(t)
	f.request.Source.Attachments = []AttachmentRef{{ID: "large-reference", Name: "reference.bin", SizeBytes: 9007199254740993, Digest: "sha256:fixture-large"}}
	plan := f.prepare(t)
	pretty, err := json.MarshalIndent(plan, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	var transported WebDAVDeliveryPlan
	if err := decodeBindingRemovalJSON(pretty, &transported); err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(transported.Binding.Contract, plan.Binding.Contract) {
		t.Fatal("pretty-print control did not change embedded contract formatting")
	}
	result, err := ApplyWebDAVDelivery(context.Background(), f.store, transported, plan.Digest, f.options)
	if err != nil || result.State != DeliveryDone {
		t.Fatalf("unchanged typed JSON plan refused: %+v %v", result, err)
	}
	state, _, _ := InspectOperationsState(f.store)
	if bytes.Equal(state.CapabilityOutbox[0].Payload, mustJSON(webDAVDeliveryPayload{Preview: plan.Preview, WebDAVBindingDigest: webDAVBindingDigest(plan.Binding)})) {
		t.Fatal("shared store control did not indent retained payload")
	}
	replay, err := ApplyWebDAVDelivery(context.Background(), f.store, transported, plan.Digest, WebDAVDeliveryOptions{})
	if err != nil || replay.OperationID != result.OperationID || replay.State != DeliveryDone {
		t.Fatalf("persisted typed replay refused: %+v %v", replay, err)
	}
	transported.Request.Source.Attachments[0].SizeBytes--
	if _, err := ApplyWebDAVDelivery(context.Background(), f.store, transported, plan.Digest, f.options); err == nil {
		t.Fatal("adjacent integer beyond float64 precision reused approval")
	}
}

func TestWebDAVDeliveryRefusalsBeforeStateOrTransport(t *testing.T) {
	for _, test := range []struct {
		name string
		edit func(*WebDAVDeliveryPlan)
	}{
		{"body", func(p *WebDAVDeliveryPlan) { p.Request.Source.Body += "tampered" }},
		{"collection", func(p *WebDAVDeliveryPlan) { p.Request.Collection = "https://other.invalid/managed/" }},
		{"Profile", func(p *WebDAVDeliveryPlan) { p.Request.Profile = "other-profile" }},
		{"credential", func(p *WebDAVDeliveryPlan) { p.Request.CredentialReference = "OTHER_KEY" }},
		{"preview", func(p *WebDAVDeliveryPlan) { p.Preview.Writes[0].Value += "tampered" }},
		{"review", func(p *WebDAVDeliveryPlan) { p.Review.PrivateResources = Capability{Support: SupportSupported} }},
		{"direction", func(p *WebDAVDeliveryPlan) { p.Binding.PullEnabled = false }},
		{"future schema", func(p *WebDAVDeliveryPlan) { p.SchemaVersion++ }},
		{"invalid unicode", func(p *WebDAVDeliveryPlan) { p.Request.Source.Body += string([]byte{0xff}) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newWebDAVDeliveryFixture(t)
			plan := f.prepare(t)
			test.edit(&plan)
			if _, err := ApplyWebDAVDelivery(context.Background(), f.store, plan, plan.Digest, f.options); err == nil {
				t.Fatal("modified plan was accepted")
			}
			if _, err := os.Stat(filepath.Dir(f.store.Path())); !os.IsNotExist(err) {
				t.Fatalf("refusal created state: %v", err)
			}
			if requests, mutations := f.counts(); requests != 0 || mutations != 0 || f.lookups != 0 {
				t.Fatalf("refusal reached transport: %d %d %d", requests, mutations, f.lookups)
			}
		})
	}
	t.Run("wrong approval", func(t *testing.T) {
		f := newWebDAVDeliveryFixture(t)
		plan := f.prepare(t)
		if _, err := ApplyWebDAVDelivery(context.Background(), f.store, plan, "sha256:"+strings.Repeat("0", 64), f.options); err == nil {
			t.Fatal("wrong approval accepted")
		}
		if _, err := os.Stat(filepath.Dir(f.store.Path())); !os.IsNotExist(err) {
			t.Fatal("wrong approval created persistent state")
		}
	})
	for _, mode := range []privacy.Mode{privacy.ModeStandard, privacy.ModeStrict} {
		t.Run("private "+string(mode), func(t *testing.T) {
			f := newWebDAVDeliveryFixture(t)
			f.request.Source.Visibility, f.request.PrivateSyncEnabled, f.request.PrivacyMode = VisibilityPrivate, true, mode
			plan, err := PrepareWebDAVDelivery(context.Background(), f.request)
			if err != nil || plan.Review.Allowed {
				t.Fatalf("private resources incorrectly certified: %v %+v", err, plan.Review)
			}
			if _, err := ApplyWebDAVDelivery(context.Background(), f.store, plan, plan.Digest, f.options); err == nil {
				t.Fatal("denied private plan applied")
			}
			if requests, _ := f.counts(); requests != 0 || f.lookups != 0 {
				t.Fatal("private refusal reached transport")
			}
		})
	}
	for _, test := range []struct {
		name string
		edit func(*WebDAVDeliveryRequest)
	}{
		{"Incognito", func(r *WebDAVDeliveryRequest) { r.PrivacyMode = privacy.ModeIncognito }},
		{"http", func(r *WebDAVDeliveryRequest) { r.Collection = "http://fixture.invalid/managed/" }},
		{"encoded path", func(r *WebDAVDeliveryRequest) { r.Collection = "https://fixture.invalid/dav/%61/" }},
		{"query", func(r *WebDAVDeliveryRequest) { r.Collection += "?token=invalid" }},
		{"literal credential", func(r *WebDAVDeliveryRequest) { r.CredentialReference = "secret=value" }},
		{"padded identity", func(r *WebDAVDeliveryRequest) { r.Profile += " " }},
		{"future request", func(r *WebDAVDeliveryRequest) { r.SchemaVersion++ }},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newWebDAVDeliveryFixture(t)
			test.edit(&f.request)
			if _, err := PrepareWebDAVDelivery(context.Background(), f.request); err == nil {
				t.Fatal("invalid request accepted")
			}
			if requests, _ := f.counts(); requests != 0 || f.lookups != 0 {
				t.Fatal("invalid preview reached transport")
			}
		})
	}
}

func TestWebDAVDeliveryTLSApplyReplayPullAndReceipt(t *testing.T) {
	f := newWebDAVDeliveryFixture(t)
	f.request.Source.Body = "exact Markdown\r\n雪\n---\r\nwithout final newline"
	f.request.Source.Mentions = []MentionRef{{ID: "m1", Author: AuthorRef{Kind: AuthorHuman, ID: "fixture-member"}}}
	f.request.Source.Attachments = []AttachmentRef{{ID: "a1", Name: "reference.txt", Digest: "sha256:fixture-attachment"}}
	plan := f.prepare(t)
	result, err := ApplyWebDAVDelivery(context.Background(), f.store, plan, plan.Digest, f.options)
	if err != nil || result.State != DeliveryDone || !result.Created || result.ReviewDigest != plan.Digest {
		t.Fatalf("delivery=%+v err=%v", result, err)
	}
	requests, mutations := f.counts()
	if requests != 2 || mutations != 1 || f.lookups != requests {
		t.Fatalf("actual requests/PUTs/credentials=%d/%d/%d", requests, mutations, f.lookups)
	}
	f.server.mu.Lock()
	file := f.server.files[result.RemoteID+".md"]
	f.server.mu.Unlock()
	document, err := parseWebDAVDocument(file.body, plan.Binding)
	if err != nil || document.Body != f.request.Source.Body || !reflect.DeepEqual(document.Metadata.Mentions, f.request.Source.Mentions) || !reflect.DeepEqual(document.Metadata.Attachments, f.request.Source.Attachments) {
		t.Fatalf("portable bytes lost: %+v %v", document, err)
	}
	before, err := os.ReadFile(f.store.Path())
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"apply", "retry"} {
		var replay WebDAVDeliveryResult
		if action == "apply" {
			replay, err = ApplyWebDAVDelivery(context.Background(), f.store, plan, plan.Digest, WebDAVDeliveryOptions{})
		} else {
			replay, err = RetryWebDAVDelivery(context.Background(), f.store, result.OperationID, WebDAVDeliveryOptions{})
		}
		if err != nil || replay.State != DeliveryDone || replay.OperationID != result.OperationID || replay.RemoteRevision != result.RemoteRevision || replay.Created {
			t.Fatalf("completed %s=%+v err=%v", action, replay, err)
		}
	}
	after, _ := os.ReadFile(f.store.Path())
	if !bytes.Equal(before, after) {
		t.Fatal("completed replay rewrote persistent state")
	}
	if current, puts := f.counts(); current != requests || puts != 1 || f.lookups != requests {
		t.Fatal("completed replay used credentials or transport")
	}
	events, err := PullWebDAVDelivery(context.Background(), f.store, result.BindingID, 100, f.options)
	if err != nil || len(events) != 1 || events[0].State != InboxPending || events[0].Change.Source.Body != f.request.Source.Body {
		t.Fatalf("typed Pull=%+v err=%v", events, err)
	}
	events, err = PullWebDAVDelivery(context.Background(), f.store, result.BindingID, 100, f.options)
	if err != nil || len(events) != 0 {
		t.Fatalf("repeat Pull was not deduplicated: %v %v", events, err)
	}
	state, _, err := InspectOperationsState(f.store)
	if err != nil || len(state.CapabilityOutbox) != 1 || len(state.CapabilityInbox) != 1 || len(state.CapabilityReceipts) != 1 || state.CapabilityReceipts[0].Status != string(DeliveryDone) {
		t.Fatalf("shared evidence %+v err=%v", state, err)
	}
	receiptBytes := mustJSON(state.CapabilityReceipts)
	if bytes.Contains(receiptBytes, []byte(f.request.Source.Body)) || bytes.Contains(receiptBytes, []byte("fixture-password")) || bytes.Contains(receiptBytes, []byte("fixture-user")) {
		t.Fatal("receipt contains content or credential values")
	}
	if bytes.Contains(after, []byte("fixture-password")) || bytes.Contains(after, []byte("fixture-user")) {
		t.Fatal("saved operations contain credential values")
	}
	info, err := os.Stat(f.store.Path())
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("operations state is not private: %v %v", info, err)
	}
}

func TestWebDAVDeliveryLostResponseReopenAndExactRetry(t *testing.T) {
	for _, lost := range []bool{false, true} {
		t.Run(map[bool]string{false: "offline before HTTP", true: "accepted lost response"}[lost], func(t *testing.T) {
			f := newWebDAVDeliveryFixture(t)
			plan := f.prepare(t)
			failedOptions := f.options
			if lost {
				f.server.loseResponse = true
			} else {
				failedOptions.Client = &http.Client{Transport: webDAVDeliveryFailTransport{}}
			}
			failed, err := ApplyWebDAVDelivery(context.Background(), f.store, plan, plan.Digest, failedOptions)
			if err == nil || failed.State != DeliveryRetry || !failed.Created {
				t.Fatalf("failure not retained: %+v %v", failed, err)
			}
			requests, mutations := f.counts()
			if lost && mutations != 1 || !lost && mutations != 0 {
				t.Fatalf("failure treatment not delivered: requests=%d mutations=%d", requests, mutations)
			}
			before, _ := os.ReadFile(f.store.Path())
			reopened := NewOperationsStore(f.store.Path(), f.clock)
			if _, err := RetryWebDAVDelivery(context.Background(), reopened, failed.OperationID, f.options); err == nil {
				t.Fatal("retry bypassed durable deadline")
			}
			after, _ := os.ReadFile(f.store.Path())
			if !bytes.Equal(before, after) {
				t.Fatal("not-due retry changed state")
			}
			f.clock.Advance(time.Hour)
			retried, err := RetryWebDAVDelivery(context.Background(), reopened, failed.OperationID, f.options)
			if err != nil || retried.State != DeliveryDone || retried.OperationID != failed.OperationID || retried.Created {
				t.Fatalf("exact durable retry=%+v err=%v", retried, err)
			}
			if _, mutations := f.counts(); mutations != 1 {
				t.Fatalf("accepted operation mutated more than once: %d", mutations)
			}
			state, _, _ := InspectOperationsState(reopened)
			if len(state.CapabilityOutbox) != 1 || state.CapabilityOutbox[0].Attempts != 2 || state.CapabilityOutbox[0].IdempotencyKey != stableID("idem", failed.OperationID) {
				t.Fatal("retry created another operation or idempotency key")
			}
		})
	}
}

type webDAVDeliveryFailTransport struct{}

func (webDAVDeliveryFailTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("fixture offline")
}

func TestWebDAVDeliveryCredentialSubstitutionRefusesBeforeRetry(t *testing.T) {
	f := newWebDAVDeliveryFixture(t)
	plan := f.prepare(t)
	options := f.options
	options.Client = &http.Client{Transport: webDAVDeliveryFailTransport{}}
	failed, err := ApplyWebDAVDelivery(context.Background(), f.store, plan, plan.Digest, options)
	if err == nil || failed.State != DeliveryRetry {
		t.Fatalf("queued offline delivery absent: %+v %v", failed, err)
	}
	state, _, _ := InspectOperationsState(f.store)
	binding := state.CapabilityBindings[0]
	oldContractDigest := binding.ContractDigest
	binding.Credential.Reference = "SUBSTITUTED_CREDENTIAL"
	if err := f.store.SaveCapabilityBinding(binding); err != nil {
		t.Fatal(err)
	}
	state, _, _ = InspectOperationsState(f.store)
	if state.CapabilityBindings[0].ContractDigest != oldContractDigest {
		t.Fatal("control did not deliver reference-only change with the same ordinary digest")
	}
	f.clock.Advance(time.Hour)
	before, _ := os.ReadFile(f.store.Path())
	lookups := f.lookups
	if _, err := RetryWebDAVDelivery(context.Background(), f.store, failed.OperationID, f.options); err == nil {
		t.Fatal("retry silently adopted a different credential reference")
	}
	after, _ := os.ReadFile(f.store.Path())
	if !bytes.Equal(before, after) || f.lookups != lookups {
		t.Fatal("scope refusal modified state or resolved credentials")
	}
	if requests, _ := f.counts(); requests != 0 {
		t.Fatal("scope refusal reached HTTP")
	}
}

func TestWebDAVDeliveryTimestampRefreshPreservesLostResponseRecovery(t *testing.T) {
	f := newWebDAVDeliveryFixture(t)
	plan := f.prepare(t)
	f.server.loseResponse = true
	failed, err := ApplyWebDAVDelivery(context.Background(), f.store, plan, plan.Digest, f.options)
	if err == nil || failed.State != DeliveryRetry {
		t.Fatal("lost response was not delivered")
	}
	state, _, _ := InspectOperationsState(f.store)
	f.clock.Advance(time.Hour)
	if err := f.store.SaveCapabilityBinding(state.CapabilityBindings[0]); err != nil {
		t.Fatal(err)
	}
	refreshed, _, _ := InspectOperationsState(f.store)
	if refreshed.CapabilityBindings[0].UpdatedAt.Equal(state.CapabilityBindings[0].UpdatedAt) {
		t.Fatal("timestamp update control did not reach saved binding")
	}
	result, err := RetryWebDAVDelivery(context.Background(), f.store, failed.OperationID, f.options)
	if err != nil || result.State != DeliveryDone {
		t.Fatalf("bookkeeping refresh broke acceptance recovery: %+v %v", result, err)
	}
	if _, mutations := f.counts(); mutations != 1 {
		t.Fatal("lost-response recovery repeated accepted PUT")
	}
}
