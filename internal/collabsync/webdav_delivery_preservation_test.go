package collabsync

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWebDAVDeliveryObservedUnsafeSidecarRefusesWithoutReplacement(t *testing.T) {
	for _, test := range []string{"symlink root", "public root", "foreign directory", "foreign marker", "public marker", "foreign entry", "symlink revision"} {
		t.Run(test, func(t *testing.T) {
			f := newWebDAVDeliveryFixture(t)
			plan := f.prepare(t)
			if err := os.MkdirAll(filepath.Dir(f.store.Path()), 0o700); err != nil {
				t.Fatal(err)
			}
			store, _, err := webDAVDeliveryStore(f.store)
			if err != nil {
				t.Fatal(err)
			}
			directory, err := webDAVDeliveryStateDirectory(store, plan.Binding, false)
			if err != nil {
				t.Fatal(err)
			}
			root := filepath.Dir(directory)
			canary := []byte("foreign bytes must remain")
			var witness string
			switch test {
			case "symlink root":
				external := t.TempDir()
				witness = filepath.Join(external, "canary")
				if err := os.WriteFile(witness, canary, 0o600); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(external, root); err != nil {
					t.Fatal(err)
				}
			case "public root":
				if err := os.Mkdir(root, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.Chmod(root, 0o755); err != nil {
					t.Fatal(err)
				}
			default:
				if err := os.Mkdir(root, 0o700); err != nil {
					t.Fatal(err)
				}
				if test == "foreign directory" {
					if err := os.Mkdir(directory, 0o700); err != nil {
						t.Fatal(err)
					}
				} else if _, err := webDAVDeliveryStateDirectory(store, plan.Binding, true); err != nil {
					t.Fatal(err)
				}
				switch test {
				case "foreign marker":
					witness = filepath.Join(directory, "scope.json")
					if err := os.WriteFile(witness, canary, 0o600); err != nil {
						t.Fatal(err)
					}
				case "public marker":
					if err := os.Chmod(filepath.Join(directory, "scope.json"), 0o644); err != nil {
						t.Fatal(err)
					}
				case "foreign entry":
					witness = filepath.Join(directory, "foreign.json")
					if err := os.WriteFile(witness, canary, 0o600); err != nil {
						t.Fatal(err)
					}
				case "symlink revision":
					witness = filepath.Join(t.TempDir(), "canary.json")
					if err := os.WriteFile(witness, canary, 0o600); err != nil {
						t.Fatal(err)
					}
					if err := os.Symlink(witness, filepath.Join(directory, "webdav-revisions.json")); err != nil {
						t.Fatal(err)
					}
				}
			}
			if _, err := ApplyWebDAVDelivery(context.Background(), f.store, plan, plan.Digest, f.options); err == nil {
				t.Fatal("unsafe sidecar scope accepted")
			}
			if _, err := os.Stat(f.store.Path()); !os.IsNotExist(err) {
				t.Fatal("unsafe sidecar created operations state")
			}
			if requests, mutations := f.counts(); requests != 0 || mutations != 0 || f.lookups != 0 {
				t.Fatal("unsafe sidecar used credentials or transport")
			}
			if witness != "" {
				raw, err := os.ReadFile(witness)
				if err != nil || !bytes.Equal(raw, canary) {
					t.Fatalf("foreign bytes changed: %q %v", raw, err)
				}
			}
		})
	}
}

func TestWebDAVDeliveryMalformedSidecarRefusesSavedPullBeforeHTTP(t *testing.T) {
	f := newWebDAVDeliveryFixture(t)
	plan := f.prepare(t)
	if _, err := ApplyWebDAVDelivery(context.Background(), f.store, plan, plan.Digest, f.options); err != nil {
		t.Fatal(err)
	}
	store, _, _ := webDAVDeliveryStore(f.store)
	directory, err := webDAVDeliveryStateDirectory(store, plan.Binding, false)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, "webdav-revisions.json")
	canary := []byte(`{"schema_version":1,"foreign":true}`)
	if err := os.WriteFile(path, canary, 0o600); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(f.store.Path())
	requests, _ := f.counts()
	lookups := f.lookups
	if _, err := PullWebDAVDelivery(context.Background(), f.store, plan.Binding.ID, 100, f.options); err == nil {
		t.Fatal("Pull ignored malformed scoped sidecar")
	}
	if current, _ := f.counts(); current != requests || f.lookups != lookups {
		t.Fatal("malformed sidecar reached transport")
	}
	after, _ := os.ReadFile(f.store.Path())
	unchanged, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) || !bytes.Equal(canary, unchanged) {
		t.Fatal("malformed sidecar refusal rewrote owned or foreign state")
	}
}

func TestWebDAVDeliveryStrictPayloadExtension(t *testing.T) {
	f := newWebDAVDeliveryFixture(t)
	plan := f.prepare(t)
	payload := mustJSON(webDAVDeliveryPayload{Preview: plan.Preview, WebDAVBindingDigest: webDAVBindingDigest(plan.Binding)})
	proof := `"webdav_binding_digest":"` + webDAVBindingDigest(plan.Binding) + `"`
	for _, raw := range [][]byte{
		bytes.Replace(payload, []byte(proof), []byte(proof+","+proof), 1),
		bytes.Replace(payload, []byte(`"webdav_binding_digest"`), []byte(`"WEBDAV_BINDING_DIGEST"`), 1),
		bytes.Replace(payload, []byte(`"source_id"`), []byte(`"Source_ID"`), 1),
		append(append([]byte(nil), payload...), []byte(` {}`)...),
		append([]byte(`{"foreign":true,`), payload[1:]...),
		bytes.Replace(payload, []byte(`"source_id":`), []byte(`"source_id":"\ud800","unused_source_id":`), 1),
	} {
		if _, err := decodeWebDAVDeliveryPayload(raw); err == nil {
			t.Fatalf("malformed payload accepted: %s", raw)
		}
	}
	if _, err := decodeWebDAVDeliveryPayload(payload); err != nil {
		t.Fatalf("complete portable payload refused: %v", err)
	}
}

func TestWebDAVDeliverySavedContractRefusalsBeforeHTTP(t *testing.T) {
	for _, test := range []string{"provider", "future evidence", "endpoint", "unknown member", "case alias", "duplicate member", "direction", "credential profile"} {
		t.Run(test, func(t *testing.T) {
			f := newWebDAVDeliveryFixture(t)
			plan := f.prepare(t)
			binding := plan.Binding
			switch test {
			case "provider":
				binding.Provider = "unsupported-provider"
				var contract Binding
				_ = json.Unmarshal(binding.Contract, &contract)
				contract.Connection.Provider = binding.Provider
				binding.Contract = mustJSON(contract)
			case "future evidence":
				binding.CapabilityRevision += "/future"
			case "endpoint":
				var contract Binding
				_ = json.Unmarshal(binding.Contract, &contract)
				contract.Connection.Endpoint = "https://foreign.invalid/managed/"
				binding.Contract = mustJSON(contract)
			case "unknown member":
				binding.Contract = append([]byte(`{"foreign":true,`), binding.Contract[1:]...)
			case "case alias":
				binding.Contract = bytes.Replace(binding.Contract, []byte(`"id"`), []byte(`"ID"`), 1)
			case "duplicate member":
				binding.Contract = append([]byte(`{"id":"ignored",`), binding.Contract[1:]...)
			case "direction":
				binding.PullEnabled = false
			case "credential profile":
				binding.Credential.Profile = "foreign-profile"
			}
			binding.ContractDigest = rawDigest(binding.Contract)
			// Generic persistence intentionally treats provider contracts as
			// opaque. The product decoder must witness its stricter refusal.
			err := f.store.SaveCapabilityBinding(binding)
			if test == "credential profile" {
				if err == nil {
					t.Fatal("shared envelope did not reject mismatched credential Profile")
				}
				return
			}
			if err != nil {
				t.Fatalf("control did not reach opaque saved state: %v", err)
			}
			before, _ := os.ReadFile(f.store.Path())
			if _, err := PullWebDAVDelivery(context.Background(), f.store, binding.ID, 100, f.options); err == nil {
				t.Fatal("invalid saved provider contract was reconstructed")
			}
			after, _ := os.ReadFile(f.store.Path())
			if !bytes.Equal(before, after) || f.lookups != 0 {
				t.Fatal("saved contract refusal rewrote state or resolved credentials")
			}
			if requests, _ := f.counts(); requests != 0 {
				t.Fatal("saved contract refusal contacted HTTP")
			}
		})
	}
}

func TestWebDAVDeliveryAcknowledgedETagPreservesExternalWinner(t *testing.T) {
	f := newWebDAVDeliveryFixture(t)
	plan := f.prepare(t)
	initial, err := ApplyWebDAVDelivery(context.Background(), f.store, plan, plan.Digest, f.options)
	if err != nil {
		t.Fatal(err)
	}
	f.server.mu.Lock()
	document, err := parseWebDAVDocument(f.server.files[initial.RemoteID+".md"].body, plan.Binding)
	if err != nil {
		f.server.mu.Unlock()
		t.Fatal(err)
	}
	document.Body = "external winner remains"
	external, err := renderWebDAVDocument(document)
	if err != nil {
		f.server.mu.Unlock()
		t.Fatal(err)
	}
	f.server.putLocked(initial.RemoteID+".md", external)
	f.server.mu.Unlock()
	f.request.Source.Revision += "-edit"
	f.request.Source.Body = "stale local replacement"
	f.request.Operation = OperationEdit
	edit := f.prepare(t)
	failed, err := ApplyWebDAVDelivery(context.Background(), f.store, edit, edit.Digest, f.options)
	if err == nil || failed.State != DeliveryFailed {
		t.Fatalf("stale acknowledged write was not refused: %+v %v", failed, err)
	}
	f.server.mu.Lock()
	retained := append([]byte(nil), f.server.files[initial.RemoteID+".md"].body...)
	f.server.mu.Unlock()
	if !bytes.Equal(retained, external) {
		t.Fatal("external winner was overwritten")
	}
	state, _, _ := InspectOperationsState(f.store)
	failedCode := ""
	for _, op := range state.CapabilityOutbox {
		if op.ID == failed.OperationID {
			failedCode = op.LastFailureCode
		}
	}
	if failedCode != "webdav_precondition_failed" {
		t.Fatalf("unexpected stale-write cause: %s", failedCode)
	}
	if _, mutations := f.counts(); mutations != 1 {
		t.Fatal("refused stale write reached accepted PUT")
	}
}

func TestWebDAVDeliverySeparateStorePullAndReplayCannotGrantWriteBaseline(t *testing.T) {
	f := newWebDAVDeliveryFixture(t)
	plan := f.prepare(t)
	initial, err := ApplyWebDAVDelivery(context.Background(), f.store, plan, plan.Digest, f.options)
	if err != nil {
		t.Fatal(err)
	}
	separate := NewOperationsStore(filepath.Join(t.TempDir(), "operations.json"), f.clock)
	if _, err := separate.CreateCapabilityBinding(plan.Binding); err != nil {
		t.Fatal(err)
	}
	events, err := PullWebDAVDelivery(context.Background(), separate, initial.BindingID, 100, f.options)
	if err != nil || len(events) != 1 {
		t.Fatalf("separate store did not observe file: %v %v", events, err)
	}
	historical, err := ApplyWebDAVDelivery(context.Background(), separate, plan, plan.Digest, f.options)
	if err != nil || historical.State != DeliveryDone || historical.RemoteRevision != initial.RemoteRevision {
		t.Fatalf("historical acceptance replay failed: %+v %v", historical, err)
	}
	f.request.Source.Revision += "-foreign-edit"
	f.request.Source.Body = "separate state cannot replace acknowledged owner"
	f.request.Operation = OperationEdit
	edit := f.prepare(t)
	failed, err := ApplyWebDAVDelivery(context.Background(), separate, edit, edit.Digest, f.options)
	if err == nil || failed.State != DeliveryFailed {
		t.Fatalf("Pull/replay conferred write baseline: %+v %v", failed, err)
	}
	state, _, _ := InspectOperationsState(separate)
	failedCode := ""
	for _, op := range state.CapabilityOutbox {
		if op.ID == failed.OperationID {
			failedCode = op.LastFailureCode
		}
	}
	if failedCode != "webdav_unknown_baseline" {
		t.Fatalf("separate state failed for wrong cause: %s", failedCode)
	}
	if _, mutations := f.counts(); mutations != 1 {
		t.Fatal("separate-state treatment mutated remote")
	}
}

func TestWebDAVDeliveryChangedBindingWrapperRefusesBeforeCredentialLookup(t *testing.T) {
	f := newWebDAVDeliveryFixture(t)
	plan := f.prepare(t)
	if err := os.MkdirAll(filepath.Dir(f.store.Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	store, _, _ := webDAVDeliveryStore(f.store)
	adapter, err := newWebDAVDeliveryAdapter(store, plan.Binding, f.options)
	if err != nil {
		t.Fatal(err)
	}
	changed := cloneCapabilityBinding(plan.Binding)
	changed.Credential.Reference = "FOREIGN_CREDENTIAL_REFERENCE"
	_, err = adapter.PushCapability(context.Background(), CapabilityPushRequest{Binding: changed, Payload: mustJSON(webDAVDeliveryPayload{Preview: plan.Preview, WebDAVBindingDigest: webDAVBindingDigest(plan.Binding)}), PreviewDigest: plan.Preview.Digest, ReviewDigest: plan.Digest, IdempotencyKey: "fixture-key"})
	webDAVExpectFailure(t, err, "webdav_delivery_scope_changed")
	if f.lookups != 0 {
		t.Fatal("binding reload substitution reached credential lookup")
	}
	if requests, _ := f.counts(); requests != 0 {
		t.Fatal("binding reload substitution reached HTTP")
	}
	if strings.Contains(err.Error(), changed.Credential.Reference) {
		t.Fatal("scope error echoed imported credential reference")
	}
}
