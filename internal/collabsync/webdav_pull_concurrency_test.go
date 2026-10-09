package collabsync

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Pause after a real local TLS GET has returned its exact bytes. The second
// Pull can still reach the same server while the first response is withheld.
func webDAVPullGETBarrier(t *testing.T, client *http.Client) (*http.Client, <-chan string, func()) {
	t.Helper()
	arrived, release := make(chan string, 1), make(chan struct{})
	var claimed, resumed atomic.Bool
	resume := func() {
		if resumed.CompareAndSwap(false, true) {
			close(release)
		}
	}
	t.Cleanup(resume)
	copy := *client
	copy.Transport = webDAVHTTPTestRoundTripper(func(request *http.Request) (*http.Response, error) {
		response, err := client.Transport.RoundTrip(request)
		if err != nil || request.Method != "GET" || !claimed.CompareAndSwap(false, true) {
			return response, err
		}
		raw, err := io.ReadAll(response.Body)
		_ = response.Body.Close()
		if err != nil {
			return nil, err
		}
		response.Body = io.NopCloser(bytes.NewReader(raw))
		arrived <- strings.TrimPrefix(request.URL.Path, "/managed/")
		select {
		case <-release:
			return response, nil
		case <-request.Context().Done():
			_ = response.Body.Close()
			return nil, request.Context().Err()
		}
	})
	return &copy, arrived, resume
}

func webDAVPullDocument(binding CapabilityBinding, id string) webDAVDocument {
	_, document := webDAVCodecFixture(ArtifactComment)
	document.Metadata.BindingID, document.Metadata.Account = binding.ID, binding.Account
	document.Metadata.SourceID = id
	document.Metadata.Target.ProjectID = binding.LocalProject
	document.Metadata.Target.DisplayPath = ""
	document.Metadata.RemoteID = webDAVRemoteID(binding.ID, ArtifactComment, id)
	document.Metadata.Visibility = VisibilityShared
	document.Metadata.Tombstone = true
	document.Metadata.ParentID, document.Body = "", ""
	document.Metadata.Mentions, document.Metadata.Attachments, document.Metadata.Reactions = nil, nil, nil
	document.Metadata.Resolved = false
	for key, delivery := range document.Deliveries {
		delivery.Result.RemoteID, delivery.Result.RemoteRevision = document.Metadata.RemoteID, webDAVSemanticRevision(document)
		document.Deliveries[key] = delivery
	}
	return document
}

func webDAVPullConcurrencyFixture(t *testing.T) (*webDAVDeliveryFixture, CapabilityBinding) {
	t.Helper()
	f := newWebDAVDeliveryFixture(t)
	plan := f.prepare(t)
	if err := f.store.SaveCapabilityBinding(plan.Binding); err != nil {
		t.Fatal(err)
	}
	state, _, err := f.store.Load()
	if err != nil {
		t.Fatal(err)
	}
	binding, _ := capabilityBinding(state, CollaborationCapability, plan.Binding.ID)
	for _, id := range []string{"first", "second"} {
		document := webDAVPullDocument(binding, id)
		raw, err := renderWebDAVDocument(document)
		if err != nil {
			t.Fatal(err)
		}
		f.server.putLocked(document.Metadata.RemoteID+".md", raw)
	}
	// Retained events/tombstones and an unrelated capability must survive a
	// refusal byte-for-byte, not merely retain the winning cursor.
	existing, err := webDAVEvent(webDAVPullDocument(binding, "existing"), binding)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.ApplyCapabilityPullPage(CollaborationCapability, binding.ID, CapabilityPullPage{Events: []CapabilityRemoteEvent{existing}, Complete: true}); err != nil {
		t.Fatal(err)
	}
	_, _, unrelated, _ := newCapabilityFixture(t, true, true)
	if err := f.store.SaveCapabilityBinding(unrelated); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.ApplyCapabilityPullPage(unrelated.Capability, unrelated.ID, CapabilityPullPage{Events: []CapabilityRemoteEvent{pullDeletionEvent("unrelated")}, NextCursor: "unrelated-cursor", Complete: true}); err != nil {
		t.Fatal(err)
	}
	return f, binding
}

func TestSavedWebDAVPullCapturedScopeAndCursor(t *testing.T) {
	for _, treatment := range []string{"retarget", "second real Pull", "healthy"} {
		t.Run(treatment, func(t *testing.T) {
			f, binding := webDAVPullConcurrencyFixture(t)
			client, arrived, resume := webDAVPullGETBarrier(t, f.options.Client)
			options := f.options
			options.Client = client
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			outcome := make(chan capabilityPullOutcome, 1)
			go func() {
				events, err := PullWebDAVDelivery(ctx, f.store, binding.ID, 1, options)
				outcome <- capabilityPullOutcome{events: make([]CapabilityInboxEvent, len(events)), err: err}
			}()
			var name string
			select {
			case name = <-arrived:
				t.Logf("saved typed Pull delivered local HTTPS PROPFIND and GET %s; initial cursor empty", name)
			case <-ctx.Done():
				t.Fatal("saved typed Pull never reached real HTTPS GET barrier")
			}
			switch treatment {
			case "retarget":
				runtime, err := runtimeBindingFromCapability(binding)
				if err != nil {
					t.Fatal(err)
				}
				runtime.Binding.RemoteContainer += "other/"
				runtime.Binding.Connection.Endpoint = runtime.Binding.RemoteContainer
				if err := f.store.SaveBinding(runtime.Binding, runtime.Credential, runtime.CapabilityRevision); err != nil {
					t.Fatal(err)
				}
				t.Log("retarget saved while the original HTTPS response is paused")
			case "second real Pull":
				f.server.mu.Lock()
				file := f.server.files[name]
				document, err := parseWebDAVDocument(file.body, binding)
				if err == nil {
					document.Metadata.SourceRevision = "external-winner"
					var raw []byte
					raw, err = renderWebDAVDocument(document)
					if err == nil {
						f.server.putLocked(name, raw)
					}
				}
				f.server.mu.Unlock()
				if err != nil {
					t.Fatal(err)
				}
				winner, err := PullWebDAVDelivery(ctx, f.store, binding.ID, 1, f.options)
				if err != nil || len(winner) != 1 {
					t.Fatalf("second real HTTPS Pull failed: events=%d err=%v", len(winner), err)
				}
				state, _, err := f.store.Load()
				if err != nil || checkpointFor(state, capabilityCheckpointID(CollaborationCapability, binding.ID)).PullCursor == "" {
					t.Fatalf("second real HTTPS Pull did not advance empty cursor: %v", err)
				}
				t.Log("second real HTTPS Pull committed changed-revision winner inbox/tombstone and nonempty page cursor")
			}
			before := operationsBytes(t, f.store)
			resume()
			result := awaitCapabilityPull(t, outcome)
			if treatment != "healthy" {
				requireStalePullPreserved(t, f.store, before, result)
				return
			}
			if result.err != nil || len(result.events) != 1 {
				t.Fatalf("healthy HTTPS Pull refused: %v", result.err)
			}
			if events, err := PullWebDAVDelivery(ctx, f.store, binding.ID, 1, f.options); err != nil || len(events) != 1 {
				t.Fatalf("healthy HTTPS next page failed: events=%d err=%v", len(events), err)
			}
			if replay, err := PullWebDAVDelivery(ctx, f.store, binding.ID, 100, f.options); err != nil || len(replay) != 0 {
				t.Fatalf("healthy HTTPS replay failed: events=%d err=%v", len(replay), err)
			}
			t.Log("healthy HTTPS pages accepted and exact replay deduplicated")
		})
	}
}

// Keep the canonical typed controls on the same real Run boundary. Invalid
// payloads/envelopes must fail before any shared event or cursor commit.
func TestCollaborationPullCanonicalValidationPreserved(t *testing.T) {
	for _, invalid := range []string{"JSON", "envelope", "deletion", "provenance"} {
		t.Run(invalid, func(t *testing.T) {
			f, binding := webDAVPullConcurrencyFixture(t)
			pageEvent, err := webDAVEvent(webDAVPullDocument(binding, "bad"), binding)
			if err != nil {
				t.Fatal(err)
			}
			switch invalid {
			case "JSON":
				pageEvent.Payload = json.RawMessage(`{"broken"`)
			case "envelope":
				pageEvent.RemoteID = "wrong-remote"
			case "deletion":
				pageEvent.Deletion = nil
			case "provenance":
				var change RemoteChange
				if err := json.Unmarshal(pageEvent.Payload, &change); err != nil {
					t.Fatal(err)
				}
				change.Source.Provenance.Account = "wrong-account"
				pageEvent.Payload = mustJSON(change)
			}
			before := operationsBytes(t, f.store)
			events, err := f.store.RunCollaborationPullPage(context.Background(), binding.ID, 10, &fakeCapabilityAdapter{page: CapabilityPullPage{Events: []CapabilityRemoteEvent{pageEvent}, NextCursor: "invalid-cursor", Complete: true}})
			if err == nil || len(events) != 0 || !bytes.Equal(before, operationsBytes(t, f.store)) {
				t.Fatalf("invalid %s mutated typed state: events=%d err=%v", invalid, len(events), err)
			}
		})
	}
}
