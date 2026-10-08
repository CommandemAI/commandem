package collabsync

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
)

func webDAVCodecFixture(kind ArtifactKind) (CapabilityBinding, webDAVDocument) {
	binding := CapabilityBinding{
		ID: "codec-binding", Capability: CollaborationCapability,
		Provider: WebDAVManagedFilesProvider, Account: "fixture-account", Profile: "fixture-profile",
		LocalProject: "fixture-project", RemoteContainer: "https://fixture.invalid/dav/managed/",
		Credential: CredentialReference{Profile: "fixture-profile", Reference: "WEBDAV_FIXTURE_CREDENTIAL"},
	}
	document := webDAVDocument{
		Metadata: localMarkdownFrontmatter{
			SchemaVersion: 1, BindingID: binding.ID, Provider: binding.Provider, Account: binding.Account,
			Kind: kind, SourceID: "codec-source", SourceRevision: "local:revision-1",
			Target:      TargetRef{Kind: TargetMission, ProjectID: binding.LocalProject, ObjectID: "fixture-mission", DisplayPath: "Fixture / Mission"},
			Visibility:  VisibilityPrivate,
			Mentions:    []MentionRef{{ID: "mention-1", Label: "Fixture", Author: AuthorRef{Kind: AuthorHuman, ID: "fixture-author"}}},
			Attachments: []AttachmentRef{{ID: "attachment-1", Name: "fixture.txt", MediaType: "text/plain", SizeBytes: 7, Digest: "sha256:fixture-attachment"}},
		},
		Body: "# Portable fixture\r\n雪\n---\nbody delimiter\r\nno final newline",
	}
	if kind == ArtifactNote {
		document.Metadata.Title = "Fixture note"
	} else {
		document.Metadata.ParentID = "parent-comment"
		document.Metadata.Reactions = []ReactionRef{{Key: "+1", Actor: AuthorRef{Kind: AuthorHuman, ID: "fixture-author"}}}
		document.Metadata.Resolved = true
	}
	document.Metadata.RemoteID = webDAVRemoteID(binding.ID, kind, document.Metadata.SourceID)
	document.Deliveries = map[string]webDAVDelivery{
		strings.Repeat("a", 64): {
			RequestDigest: "sha256:" + strings.Repeat("b", 64),
			Result:        CapabilityPushResult{RemoteID: document.Metadata.RemoteID, RemoteRevision: webDAVSemanticRevision(document)},
		},
	}
	return binding, document
}

func cloneWebDAVCodecDocument(document webDAVDocument) webDAVDocument {
	document.Metadata.Mentions = cloneMentions(document.Metadata.Mentions)
	document.Metadata.Attachments = cloneAttachments(document.Metadata.Attachments)
	document.Metadata.Reactions = cloneReactions(document.Metadata.Reactions)
	ledger := make(map[string]webDAVDelivery, len(document.Deliveries))
	for key, delivery := range document.Deliveries {
		ledger[key] = delivery
	}
	document.Deliveries = ledger
	return document
}

func webDAVCodecRaw(document webDAVDocument, ending string) []byte {
	envelope := webDAVEnvelope{SchemaVersion: 1, Metadata: document.Metadata, Deliveries: document.Deliveries}
	return []byte("---" + ending + string(mustJSON(envelope)) + ending + "---" + ending + document.Body)
}

func TestWebDAVManagedFilesCodecRoundTripAndFraming(t *testing.T) {
	for _, kind := range []ArtifactKind{ArtifactNote, ArtifactComment} {
		t.Run(kind.String(), func(t *testing.T) {
			binding, document := webDAVCodecFixture(kind)
			rendered, err := renderWebDAVDocument(document)
			if err != nil {
				t.Fatal(err)
			}
			for _, raw := range [][]byte{rendered, webDAVCodecRaw(document, "\r\n")} {
				original := append([]byte(nil), raw...)
				parsed, err := parseWebDAVDocument(raw, binding)
				if err != nil || !reflect.DeepEqual(parsed, document) || !bytes.Equal(raw, original) {
					t.Fatalf("managed file changed across parsing: err=%v", err)
				}
				event, err := webDAVEvent(parsed, binding)
				if err != nil {
					t.Fatal(err)
				}
				var change RemoteChange
				if err := json.Unmarshal(event.Payload, &change); err != nil {
					t.Fatal(err)
				}
				if change.EventID != event.EventID || change.RemoteID != document.Metadata.RemoteID || change.RemoteRevision != webDAVSemanticRevision(document) ||
					change.Source.Revision != event.RemoteRevision || change.Source.Body != document.Body || change.Source.ID != document.Metadata.SourceID ||
					change.Source.Target != document.Metadata.Target || change.Source.ParentID != document.Metadata.ParentID ||
					!reflect.DeepEqual(change.Source.Attachments, document.Metadata.Attachments) || !reflect.DeepEqual(change.Source.Mentions, document.Metadata.Mentions) ||
					!reflect.DeepEqual(change.Source.Reactions, document.Metadata.Reactions) || change.Source.Resolved != document.Metadata.Resolved || event.Deletion != nil {
					t.Fatal("event changed portable content or source identities")
				}
				if change.Source.Provenance != (Provenance{Origin: OriginProvider, Provider: binding.Provider, Account: binding.Account, RemoteID: event.RemoteID}) {
					t.Fatal("event lost exact provider provenance")
				}
				if !strings.HasPrefix(event.EventID, "wdevt-") || !webDAVValidRawDigest(strings.TrimPrefix(event.EventID, "wdevt-")) {
					t.Fatal("event identity is not a bounded stable digest")
				}
			}
		})
	}
}

func TestWebDAVManagedFilesCodecRefusesMalformedOrAmbiguousEnvelope(t *testing.T) {
	binding, document := webDAVCodecFixture(ArtifactComment)
	envelope := string(mustJSON(webDAVEnvelope{SchemaVersion: 1, Metadata: document.Metadata, Deliveries: document.Deliveries}))
	cases := map[string][]byte{
		"plain Markdown":                    []byte(document.Body),
		"missing closing delimiter":         []byte("---\n" + envelope),
		"closing delimiter without newline": []byte("---\n" + envelope + "\n---"),
		"empty metadata":                    []byte("---\n\n---\n"),
		"nonobject metadata":                []byte("---\n[]\n---\n"),
		"malformed JSON":                    []byte("---\n{\"secret-body-marker\":\n---\n"),
		"second JSON object":                []byte("---\n" + envelope + "{}\n---\n"),
		"unknown root":                      []byte("---\n" + strings.Replace(envelope, "{", `{"unsupported":"secret-body-marker",`, 1) + "\n---\n"),
		"duplicate schema":                  []byte("---\n" + strings.Replace(envelope, "{", `{"schema_version":1,`, 1) + "\n---\n"),
		"escaped duplicate schema":          []byte("---\n" + strings.Replace(envelope, "{", `{"schema_\u0076ersion":1,`, 1) + "\n---\n"),
		"case alias root":                   []byte("---\n" + strings.Replace(envelope, "{", `{"Schema_Version":1,`, 1) + "\n---\n"),
		"future envelope":                   []byte("---\n" + strings.Replace(envelope, `"schema_version":1`, `"schema_version":2`, 1) + "\n---\n"),
		"zero envelope":                     []byte("---\n" + strings.Replace(envelope, `"schema_version":1`, `"schema_version":0`, 1) + "\n---\n"),
		"unknown metadata":                  []byte("---\n" + strings.Replace(envelope, `"metadata":{`, `"metadata":{"unsupported":"secret-body-marker",`, 1) + "\n---\n"),
		"case alias metadata":               []byte("---\n" + strings.Replace(envelope, `"metadata":{`, `"metadata":{"Binding_ID":"secret-body-marker",`, 1) + "\n---\n"),
		"duplicate metadata":                []byte("---\n" + strings.Replace(envelope, `"metadata":{`, `"metadata":{"binding_id":"codec-binding",`, 1) + "\n---\n"),
		"unknown target":                    []byte("---\n" + strings.Replace(envelope, `"target":{`, `"target":{"unsupported":"secret-body-marker",`, 1) + "\n---\n"),
		"duplicate target":                  []byte("---\n" + strings.Replace(envelope, `"target":{`, `"target":{"project_id":"fixture-project",`, 1) + "\n---\n"),
		"unknown author":                    []byte("---\n" + strings.Replace(envelope, `"author":{`, `"author":{"unsupported":"secret-body-marker",`, 1) + "\n---\n"),
		"case alias attachment":             []byte("---\n" + strings.Replace(envelope, `"attachments":[{`, `"attachments":[{"Name":"secret-body-marker",`, 1) + "\n---\n"),
		"duplicate ledger key":              []byte("---\n" + strings.Replace(envelope, `"deliveries":{`, `"deliveries":{"`+strings.Repeat("a", 64)+`":null,`, 1) + "\n---\n"),
		"unknown ledger value":              []byte("---\n" + strings.Replace(envelope, `"request_digest":`, `"unsupported":"secret-body-marker","request_digest":`, 1) + "\n---\n"),
		"duplicate request digest":          []byte("---\n" + strings.Replace(envelope, `"request_digest":`, `"request_digest":"sha256:`+strings.Repeat("c", 64)+`","request_digest":`, 1) + "\n---\n"),
		"case alias result":                 []byte("---\n" + strings.Replace(envelope, `"result":{`, `"result":{"Remote_ID":"secret-body-marker",`, 1) + "\n---\n"),
		"unknown result":                    []byte("---\n" + strings.Replace(envelope, `"result":{`, `"result":{"etag":"secret-body-marker",`, 1) + "\n---\n"),
		"duplicate result":                  []byte("---\n" + strings.Replace(envelope, `"result":{`, `"result":{"remote_id":"secret-body-marker",`, 1) + "\n---\n"),
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			before := append([]byte(nil), raw...)
			parsed, err := parseWebDAVDocument(raw, binding)
			if err == nil || !reflect.DeepEqual(parsed, webDAVDocument{}) || !bytes.Equal(before, raw) {
				t.Fatal("unsafe envelope was accepted or parsing altered supplied bytes")
			}
			if strings.Contains(err.Error(), "secret-body-marker") || strings.Contains(err.Error(), binding.RemoteContainer) {
				t.Fatal("codec error exposed untrusted content")
			}
		})
	}
}

func TestWebDAVManagedFilesCodecRefusesForeignIdentityAndInvalidSemantics(t *testing.T) {
	binding, original := webDAVCodecFixture(ArtifactComment)
	cases := map[string]func(*webDAVDocument){
		"future metadata":    func(d *webDAVDocument) { d.Metadata.SchemaVersion = 2 },
		"zero metadata":      func(d *webDAVDocument) { d.Metadata.SchemaVersion = 0 },
		"foreign binding":    func(d *webDAVDocument) { d.Metadata.BindingID = "other-binding" },
		"foreign provider":   func(d *webDAVDocument) { d.Metadata.Provider = "other-provider" },
		"foreign account":    func(d *webDAVDocument) { d.Metadata.Account = "other-account" },
		"foreign remote id":  func(d *webDAVDocument) { d.Metadata.RemoteID = "other-remote" },
		"foreign source":     func(d *webDAVDocument) { d.Metadata.SourceID = "other-source" },
		"foreign project":    func(d *webDAVDocument) { d.Metadata.Target.ProjectID = "other-project" },
		"empty source":       func(d *webDAVDocument) { d.Metadata.SourceID = "" },
		"empty revision":     func(d *webDAVDocument) { d.Metadata.SourceRevision = "" },
		"unknown artifact":   func(d *webDAVDocument) { d.Metadata.Kind = "agent_chat" },
		"unknown target":     func(d *webDAVDocument) { d.Metadata.Target.Kind = "calendar" },
		"empty target":       func(d *webDAVDocument) { d.Metadata.Target.ObjectID = "" },
		"invalid visibility": func(d *webDAVDocument) { d.Metadata.Visibility = "public-implicitly" },
		"comment title":      func(d *webDAVDocument) { d.Metadata.Title = "unexpected title" },
		"invalid attachment": func(d *webDAVDocument) { d.Metadata.Attachments[0].SizeBytes = -1 },
		"invalid author":     func(d *webDAVDocument) { d.Metadata.Mentions[0].Author.Kind = "unknown-kind" },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			document := cloneWebDAVCodecDocument(original)
			change(&document)
			if _, err := parseWebDAVDocument(webDAVCodecRaw(document, "\n"), binding); err == nil {
				t.Fatal("foreign identity or invalid artifact was accepted")
			}
		})
	}
	for name, change := range map[string]func(*CapabilityBinding){
		"binding id": func(b *CapabilityBinding) { b.ID = "other-binding" },
		"provider":   func(b *CapabilityBinding) { b.Provider = "other-provider" },
		"account":    func(b *CapabilityBinding) { b.Account = "other-account" },
		"project":    func(b *CapabilityBinding) { b.LocalProject = "other-project" },
	} {
		t.Run("binding "+name, func(t *testing.T) {
			changed := binding
			change(&changed)
			if _, err := parseWebDAVDocument(webDAVCodecRaw(original, "\n"), changed); err == nil {
				t.Fatal("different binding accepted original managed bytes")
			}
		})
	}
}

func TestWebDAVManagedFilesCodecDeliveryLedgerIsBoundedAndIdentityBound(t *testing.T) {
	binding, original := webDAVCodecFixture(ArtifactNote)
	key := strings.Repeat("a", 64)
	cases := map[string]func(*webDAVDocument){
		"missing ledger": func(d *webDAVDocument) { d.Deliveries = nil },
		"empty ledger":   func(d *webDAVDocument) { d.Deliveries = map[string]webDAVDelivery{} },
		"unhashed key": func(d *webDAVDocument) {
			d.Deliveries = map[string]webDAVDelivery{"private-key-marker": d.Deliveries[key]}
		},
		"prefixed key": func(d *webDAVDocument) {
			d.Deliveries = map[string]webDAVDelivery{"sha256:" + key: d.Deliveries[key]}
		},
		"uppercase key": func(d *webDAVDocument) {
			d.Deliveries = map[string]webDAVDelivery{strings.ToUpper(key): d.Deliveries[key]}
		},
		"unhashed request": func(d *webDAVDocument) {
			entry := d.Deliveries[key]
			entry.RequestDigest = "private-key-marker"
			d.Deliveries[key] = entry
		},
		"raw request digest": func(d *webDAVDocument) {
			entry := d.Deliveries[key]
			entry.RequestDigest = key
			d.Deliveries[key] = entry
		},
		"foreign result": func(d *webDAVDocument) {
			entry := d.Deliveries[key]
			entry.Result.RemoteID = "foreign-remote"
			d.Deliveries[key] = entry
		},
		"ETag as semantic revision": func(d *webDAVDocument) {
			entry := d.Deliveries[key]
			entry.Result.RemoteRevision = `"etag:private-key-marker"`
			d.Deliveries[key] = entry
		},
		"nonhex revision": func(d *webDAVDocument) {
			entry := d.Deliveries[key]
			entry.Result.RemoteRevision = "wdrev-" + strings.Repeat("z", 64)
			d.Deliveries[key] = entry
		},
		"short revision": func(d *webDAVDocument) {
			entry := d.Deliveries[key]
			entry.Result.RemoteRevision = "wdrev-1234"
			d.Deliveries[key] = entry
		},
		"result cursor": func(d *webDAVDocument) {
			entry := d.Deliveries[key]
			entry.Result.NextCursor = "private-key-marker"
			d.Deliveries[key] = entry
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			document := cloneWebDAVCodecDocument(original)
			change(&document)
			_, err := parseWebDAVDocument(webDAVCodecRaw(document, "\n"), binding)
			if err == nil || strings.Contains(err.Error(), "private-key-marker") {
				t.Fatal("unsafe ledger accepted or untrusted delivery data entered diagnostics")
			}
			if _, err := renderWebDAVDocument(document); err == nil {
				t.Fatal("unsafe ledger was rendered")
			}
		})
	}
	document := cloneWebDAVCodecDocument(original)
	for index := 1; index < webDAVMaxDeliveries; index++ {
		hash := sha256.Sum256([]byte{byte(index)})
		document.Deliveries[hex.EncodeToString(hash[:])] = document.Deliveries[key]
	}
	if len(document.Deliveries) != webDAVMaxDeliveries {
		t.Fatal("boundary fixture did not produce the declared history count")
	}
	if _, err := parseWebDAVDocument(webDAVCodecRaw(document, "\n"), binding); err != nil {
		t.Fatalf("exact history boundary was refused: %v", err)
	}
	document.Deliveries[strings.Repeat("f", 64)] = document.Deliveries[key]
	if _, err := parseWebDAVDocument(webDAVCodecRaw(document, "\n"), binding); err == nil {
		t.Fatal("overflowing history was accepted")
	}
}

func TestWebDAVManagedFilesCodecSemanticRevisionExcludesReplayLedger(t *testing.T) {
	binding, original := webDAVCodecFixture(ArtifactNote)
	sum := sha256.Sum256([]byte(binding.ID + "\x00" + original.Metadata.Kind.String() + "\x00" + original.Metadata.SourceID))
	if original.Metadata.RemoteID != "webdav-"+hex.EncodeToString(sum[:]) {
		t.Fatal("remote identity does not bind the full canonical identity tuple")
	}
	semantic := struct {
		Metadata localMarkdownFrontmatter `json:"metadata"`
		Body     string                   `json:"body"`
	}{original.Metadata, original.Body}
	raw, err := json.Marshal(semantic)
	if err != nil {
		t.Fatal(err)
	}
	sum = sha256.Sum256(raw)
	revision := "wdrev-" + hex.EncodeToString(sum[:])
	if webDAVSemanticRevision(original) != revision {
		t.Fatal("semantic revision is not the declared full metadata/body digest")
	}
	document := cloneWebDAVCodecDocument(original)
	historical := CapabilityPushResult{RemoteID: document.Metadata.RemoteID, RemoteRevision: "wdrev-" + strings.Repeat("c", 64)}
	document.Deliveries[strings.Repeat("d", 64)] = webDAVDelivery{RequestDigest: "sha256:" + strings.Repeat("e", 64), Result: historical}
	parsed, err := parseWebDAVDocument(webDAVCodecRaw(document, "\n"), binding)
	if err != nil || webDAVSemanticRevision(parsed) != revision || parsed.Deliveries[strings.Repeat("d", 64)].Result != historical {
		t.Fatalf("historical acceptance was rewritten or changed the semantic revision: %v", err)
	}
	before, err := webDAVEvent(original, binding)
	if err != nil {
		t.Fatal(err)
	}
	after, err := webDAVEvent(parsed, binding)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("delivery-only evidence altered event identity or content: %v", err)
	}
	document.Body += " changed"
	if webDAVSemanticRevision(document) == revision {
		t.Fatal("body edit did not change the semantic revision")
	}
	document = cloneWebDAVCodecDocument(original)
	document.Metadata.SourceRevision += ":changed"
	if webDAVSemanticRevision(document) == revision {
		t.Fatal("source revision edit did not change the semantic revision")
	}
}

func TestWebDAVManagedFilesCodecByteLimitAndUTF8Refusal(t *testing.T) {
	binding, original := webDAVCodecFixture(ArtifactNote)
	document := cloneWebDAVCodecDocument(original)
	document.Body = ""
	raw, err := renderWebDAVDocument(document)
	if err != nil {
		t.Fatal(err)
	}
	document.Body = strings.Repeat("x", webDAVMaxFileBytes-len(raw))
	raw, err = renderWebDAVDocument(document)
	if err != nil || len(raw) != webDAVMaxFileBytes {
		t.Fatalf("exact file boundary failed: size=%d err=%v", len(raw), err)
	}
	parsed, err := parseWebDAVDocument(raw, binding)
	if err != nil || parsed.Body != document.Body {
		t.Fatalf("exact file boundary did not preserve body: %v", err)
	}
	document.Body += "x"
	if _, err := renderWebDAVDocument(document); err == nil {
		t.Fatal("oversized document was rendered")
	}
	if _, err := parseWebDAVDocument(append(raw, 'x'), binding); err == nil {
		t.Fatal("oversized document was parsed")
	}
	for name, change := range map[string]func(*webDAVDocument){
		"body":       func(d *webDAVDocument) { d.Body = string([]byte{0xff}) },
		"title":      func(d *webDAVDocument) { d.Metadata.Title = string([]byte{0xff}) },
		"mention":    func(d *webDAVDocument) { d.Metadata.Mentions[0].Label = string([]byte{0xff}) },
		"attachment": func(d *webDAVDocument) { d.Metadata.Attachments[0].Name = string([]byte{0xff}) },
	} {
		t.Run("invalid UTF8 "+name, func(t *testing.T) {
			candidate := cloneWebDAVCodecDocument(original)
			change(&candidate)
			if _, err := renderWebDAVDocument(candidate); err == nil {
				t.Fatal("render silently normalized invalid UTF-8")
			}
			if _, err := webDAVEvent(candidate, binding); err == nil {
				t.Fatal("event silently normalized invalid UTF-8")
			}
		})
	}
	raw = webDAVCodecRaw(original, "\n")
	raw = append(raw, 0xff)
	if _, err := parseWebDAVDocument(raw, binding); err == nil {
		t.Fatal("parser accepted body bytes that JSON projection cannot preserve")
	}
}

func TestWebDAVManagedFilesCodecTombstoneScrubsContentAndRetainsIdentity(t *testing.T) {
	binding, original := webDAVCodecFixture(ArtifactComment)
	document := cloneWebDAVCodecDocument(original)
	document.Metadata = localMarkdownTombstoneMetadata(document.Metadata)
	document.Body = ""
	raw, err := renderWebDAVDocument(document)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := parseWebDAVDocument(raw, binding)
	if err != nil {
		t.Fatal(err)
	}
	event, err := webDAVEvent(parsed, binding)
	if err != nil || event.Deletion == nil || event.Deletion.ObjectKind != ArtifactComment.String() || event.Deletion.ObjectID != original.Metadata.SourceID || event.Deletion.Revision != webDAVSemanticRevision(document) {
		t.Fatalf("tombstone identity was lost: %v", err)
	}
	var change RemoteChange
	if err := json.Unmarshal(event.Payload, &change); err != nil {
		t.Fatal(err)
	}
	if !change.Source.Tombstone || change.Source.Body != "" || change.Source.Title != "" || change.Source.ParentID != "" || change.Source.Target.DisplayPath != "" ||
		len(change.Source.Mentions) != 0 || len(change.Source.Attachments) != 0 || len(change.Source.Reactions) != 0 || change.Source.Resolved ||
		change.Source.Target.ObjectID != original.Metadata.Target.ObjectID || change.Source.Target.ProjectID != binding.LocalProject || change.RemoteID != original.Metadata.RemoteID {
		t.Fatal("tombstone retained content or lost durable object identity")
	}
	for name, change := range map[string]func(*webDAVDocument){
		"body":         func(d *webDAVDocument) { d.Body = "retained-content" },
		"title":        func(d *webDAVDocument) { d.Metadata.Title = "retained-content" },
		"parent":       func(d *webDAVDocument) { d.Metadata.ParentID = "retained-content" },
		"display path": func(d *webDAVDocument) { d.Metadata.Target.DisplayPath = "retained-content" },
		"mentions":     func(d *webDAVDocument) { d.Metadata.Mentions = original.Metadata.Mentions },
		"attachments":  func(d *webDAVDocument) { d.Metadata.Attachments = original.Metadata.Attachments },
		"reactions":    func(d *webDAVDocument) { d.Metadata.Reactions = original.Metadata.Reactions },
		"resolved":     func(d *webDAVDocument) { d.Metadata.Resolved = true },
	} {
		t.Run(name, func(t *testing.T) {
			candidate := cloneWebDAVCodecDocument(document)
			change(&candidate)
			if _, err := parseWebDAVDocument(webDAVCodecRaw(candidate, "\n"), binding); err == nil {
				t.Fatal("tombstone with retained content was accepted")
			}
			if _, err := renderWebDAVDocument(candidate); err == nil {
				t.Fatal("tombstone with retained content was rendered")
			}
		})
	}
}

func webDAVRevisionEvidenceFixture(adapter *WebDAVManagedFilesAdapter) webDAVRevisionState {
	return webDAVRevisionState{
		SchemaVersion: 1, Scope: adapter.scope,
		Acknowledged: map[string]webDAVAcknowledgedRevision{
			"sha256:" + strings.Repeat("a", 64): {ETag: `"fixture-version"`, Revision: "wdrev-" + strings.Repeat("b", 64)},
		},
		Accepted: map[string]webDAVDelivery{
			"sha256:" + strings.Repeat("c", 64): {
				RequestDigest: "sha256:" + strings.Repeat("d", 64),
				Result:        CapabilityPushResult{RemoteID: "webdav-" + strings.Repeat("e", 64), RemoteRevision: "wdrev-" + strings.Repeat("f", 64)},
			},
		},
		Reserved: map[string]string{},
	}
}

func TestWebDAVManagedFilesRevisionStateRejectsMalformedEvidenceWithoutRewrite(t *testing.T) {
	for _, name := range []string{
		"future", "unknown", "duplicate", "case alias", "scope", "missing acknowledgements", "missing acceptances", "missing reservations",
		"omitted schema_version", "omitted scope", "omitted acknowledged", "omitted accepted", "omitted reserved", "empty object",
		"weak ETag", "unhashed acknowledged key", "nonhex acknowledged revision", "raw accepted revision", "ETag accepted revision",
		"foreign result shape", "accepted cursor", "unknown acknowledged member", "duplicate result", "oversized",
		"unhashed reserved key", "unhashed reserved digest", "raw reserved digest", "accepted reserved overlap", "reserved array", "duplicate reserved key",
	} {
		t.Run(name, func(t *testing.T) {
			f := newWebDAVRuntimeFixture(t)
			state := webDAVRevisionEvidenceFixture(f.adapter)
			ackKey, acceptedKey := "sha256:"+strings.Repeat("a", 64), "sha256:"+strings.Repeat("c", 64)
			switch name {
			case "future":
				state.SchemaVersion = 2
			case "scope":
				state.Scope = "sha256:" + strings.Repeat("0", 64)
			case "missing acknowledgements":
				state.Acknowledged = nil
			case "missing acceptances":
				state.Accepted = nil
			case "missing reservations":
				state.Reserved = nil
			case "unhashed reserved key":
				state.Reserved["private-state-canary"] = "sha256:" + strings.Repeat("a", 64)
			case "unhashed reserved digest":
				state.Reserved["sha256:"+strings.Repeat("0", 64)] = "private-state-canary"
			case "raw reserved digest":
				state.Reserved["sha256:"+strings.Repeat("0", 64)] = strings.Repeat("a", 64)
			case "accepted reserved overlap":
				state.Reserved[acceptedKey] = state.Accepted[acceptedKey].RequestDigest
			case "weak ETag":
				ack := state.Acknowledged[ackKey]
				ack.ETag = `W/"fixture-version"`
				state.Acknowledged[ackKey] = ack
			case "unhashed acknowledged key":
				state.Acknowledged["private-state-canary"] = state.Acknowledged[ackKey]
				delete(state.Acknowledged, ackKey)
			case "nonhex acknowledged revision":
				ack := state.Acknowledged[ackKey]
				ack.Revision = "wdrev-" + strings.Repeat("z", 64)
				state.Acknowledged[ackKey] = ack
			case "raw accepted revision", "ETag accepted revision", "foreign result shape", "accepted cursor":
				accepted := state.Accepted[acceptedKey]
				switch name {
				case "raw accepted revision":
					accepted.Result.RemoteRevision = strings.Repeat("a", 64)
				case "ETag accepted revision":
					accepted.Result.RemoteRevision = `"fixture-version"`
				case "foreign result shape":
					accepted.Result.RemoteID = "foreign-remote"
				case "accepted cursor":
					accepted.Result.NextCursor = "private-state-canary"
				}
				state.Accepted[acceptedKey] = accepted
			}
			raw := append(mustJSON(state), '\n')
			switch name {
			case "unknown":
				raw = []byte(strings.Replace(string(raw), "{", `{"unknown":"private-state-canary",`, 1))
			case "duplicate":
				raw = []byte(strings.Replace(string(raw), "{", `{"schema_version":1,`, 1))
			case "case alias":
				raw = []byte(strings.Replace(string(raw), "{", `{"Schema_Version":1,`, 1))
			case "unknown acknowledged member":
				raw = []byte(strings.Replace(string(raw), `"etag":`, `"unknown":"private-state-canary","etag":`, 1))
			case "duplicate result":
				raw = []byte(strings.Replace(string(raw), `"result":{`, `"result":{"remote_revision":"private-state-canary",`, 1))
			case "omitted schema_version", "omitted scope", "omitted acknowledged", "omitted accepted", "omitted reserved":
				var members map[string]json.RawMessage
				if err := json.Unmarshal(raw, &members); err != nil {
					t.Fatal(err)
				}
				delete(members, strings.TrimPrefix(name, "omitted "))
				raw = append(mustJSON(members), '\n')
			case "empty object":
				raw = []byte("{}\n")
			case "reserved array":
				raw = []byte(strings.Replace(string(raw), `"reserved":{}`, `"reserved":[]`, 1))
			case "duplicate reserved key":
				raw = []byte(strings.Replace(string(raw), `"reserved":{}`, `"reserved":{"sha256:`+strings.Repeat("0", 64)+`":"sha256:`+strings.Repeat("a", 64)+`","sha256:`+strings.Repeat("0", 64)+`":"sha256:`+strings.Repeat("b", 64)+`"}`, 1))
			case "oversized":
				raw = append(raw, bytes.Repeat([]byte{' '}, webDAVMaxFileBytes)...)
			}
			if err := os.WriteFile(f.adapter.statePath, raw, 0o600); err != nil {
				t.Fatal(err)
			}
			called := false
			err := f.adapter.withState(context.Background(), func(*webDAVRevisionState) error { called = true; return nil })
			webDAVExpectFailure(t, err, "webdav_invalid_state")
			if called {
				t.Fatal("invalid sidecar reached the state mutation callback")
			}
			after, readErr := os.ReadFile(f.adapter.statePath)
			if readErr != nil || !bytes.Equal(raw, after) {
				t.Fatalf("invalid evidence was rewritten: %v", readErr)
			}
			if strings.Contains(err.Error(), "private-state-canary") {
				t.Fatal("state failure exposed untrusted evidence")
			}
			f.server.mu.Lock()
			requests := f.server.requests
			f.server.mu.Unlock()
			if requests != 0 {
				t.Fatal("invalid state reached HTTP")
			}
		})
	}
}

func TestWebDAVManagedFilesRevisionStatePrivateModeAndCapacity(t *testing.T) {
	t.Run("healthy evidence survives reopen", func(t *testing.T) {
		f := newWebDAVRuntimeFixture(t)
		state := webDAVRevisionEvidenceFixture(f.adapter)
		raw := append(mustJSON(state), '\n')
		if err := os.WriteFile(f.adapter.statePath, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		adapter, err := NewWebDAVManagedFilesAdapter(f.config)
		if err != nil {
			t.Fatal(err)
		}
		if err := adapter.withState(context.Background(), func(actual *webDAVRevisionState) error {
			if !reflect.DeepEqual(*actual, state) {
				t.Fatal("reopen changed acknowledged or accepted evidence")
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		after, err := os.ReadFile(adapter.statePath)
		if err != nil || !bytes.Equal(raw, after) {
			t.Fatalf("healthy content-free evidence changed during no-op reopen: %v", err)
		}
	})
	t.Run("readable sidecar refuses rewrite", func(t *testing.T) {
		f := newWebDAVRuntimeFixture(t)
		raw := append(mustJSON(webDAVRevisionEvidenceFixture(f.adapter)), '\n')
		if err := os.WriteFile(f.adapter.statePath, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(f.adapter.statePath, 0o644); err != nil {
			t.Fatal(err)
		}
		called := false
		err := f.adapter.withState(context.Background(), func(*webDAVRevisionState) error { called = true; return nil })
		webDAVExpectFailure(t, err, "webdav_invalid_state")
		if called {
			t.Fatal("readable sidecar reached mutation callback")
		}
		after, err := os.ReadFile(f.adapter.statePath)
		if err != nil || !bytes.Equal(raw, after) {
			t.Fatal("readable sidecar was silently repaired or rewritten")
		}
		info, err := os.Stat(f.adapter.statePath)
		if err != nil || info.Mode().Perm() != 0o644 {
			t.Fatal("refusal silently changed observed permissions")
		}
	})
	for _, family := range []string{"acknowledged", "accepted", "reserved"} {
		t.Run(family+" capacity", func(t *testing.T) {
			f := newWebDAVRuntimeFixture(t)
			state := webDAVRevisionEvidenceFixture(f.adapter)
			limit := webDAVMaxResources
			if family != "acknowledged" {
				limit = webDAVMaxAccepted
			}
			for index := 0; index <= limit; index++ {
				sum := sha256.Sum256([]byte{byte(index), byte(index >> 8)})
				key := "sha256:" + hex.EncodeToString(sum[:])
				if family == "acknowledged" {
					state.Acknowledged[key] = webDAVAcknowledgedRevision{ETag: `"fixture-version"`, Revision: "wdrev-" + strings.Repeat("a", 64)}
				} else if family == "accepted" {
					state.Accepted[key] = webDAVDelivery{RequestDigest: "sha256:" + strings.Repeat("a", 64), Result: CapabilityPushResult{RemoteID: "webdav-" + strings.Repeat("b", 64), RemoteRevision: "wdrev-" + strings.Repeat("c", 64)}}
				} else {
					state.Reserved[key] = "sha256:" + strings.Repeat("a", 64)
				}
			}
			raw := append(mustJSON(state), '\n')
			if err := os.WriteFile(f.adapter.statePath, raw, 0o600); err != nil {
				t.Fatal(err)
			}
			called := false
			err := f.adapter.withState(context.Background(), func(*webDAVRevisionState) error { called = true; return nil })
			webDAVExpectFailure(t, err, "webdav_invalid_state")
			if called {
				t.Fatal("overflowing evidence reached callback")
			}
			after, err := os.ReadFile(f.adapter.statePath)
			if err != nil || !bytes.Equal(raw, after) {
				t.Fatal("overflowing evidence was truncated or rewritten")
			}
		})
	}
}

func TestWebDAVManagedFilesRevisionStateReservationSurvivesAtCombinedCapacity(t *testing.T) {
	f := newWebDAVRuntimeFixture(t)
	state := webDAVRevisionEvidenceFixture(f.adapter)
	for index := 0; index < webDAVMaxAccepted-len(state.Accepted); index++ {
		sum := sha256.Sum256([]byte{byte(index), byte(index >> 8)})
		state.Reserved["sha256:"+hex.EncodeToString(sum[:])] = "sha256:" + strings.Repeat("a", 64)
	}
	if len(state.Accepted)+len(state.Reserved) != webDAVMaxAccepted {
		t.Fatal("reservation fixture did not reach the exact combined capacity")
	}
	raw := append(mustJSON(state), '\n')
	if err := os.WriteFile(f.adapter.statePath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	adapter, err := NewWebDAVManagedFilesAdapter(f.config)
	if err != nil {
		t.Fatal(err)
	}
	if err := adapter.withState(context.Background(), func(actual *webDAVRevisionState) error {
		if !reflect.DeepEqual(*actual, state) {
			t.Fatal("reopen altered a pending key reservation or accepted identity")
		}
		return nil
	}); err != nil {
		t.Fatalf("exact combined capacity was refused: %v", err)
	}
	after, err := os.ReadFile(adapter.statePath)
	if err != nil || !bytes.Equal(raw, after) {
		t.Fatal("no-op reopen rewrote or dropped reservation evidence")
	}
}

func TestWebDAVManagedFilesInvalidReviewedSemanticsRefuseBeforeCredentialOrState(t *testing.T) {
	mutations := map[string]func(*Preview){
		"read operation":    func(p *Preview) { p.Operation = OperationRead },
		"unknown operation": func(p *Preview) { p.Operation = "private-operation-canary" },
		"Note reply": func(p *Preview) {
			p.SourceKind, p.Egress.ArtifactKind, p.RemoteKind, p.Operation = ArtifactNote, ArtifactNote, "webdav_note", OperationReply
		},
		"target kind":         func(p *Preview) { p.Target.Kind = "calendar" },
		"egress provider":     func(p *Preview) { p.Egress.Provider = "foreign" },
		"egress account":      func(p *Preview) { p.Egress.Account = "foreign" },
		"egress Profile":      func(p *Preview) { p.Egress.Profile = "foreign" },
		"egress project":      func(p *Preview) { p.Egress.ProjectID = "foreign" },
		"egress kind":         func(p *Preview) { p.Egress.ArtifactKind = ArtifactNote },
		"unknown visibility":  func(p *Preview) { p.Egress.Visibility = "private-visibility-canary" },
		"uncertified private": func(p *Preview) { p.Egress.Visibility = VisibilityPrivate },
		"private field under project egress": func(p *Preview) {
			for index := range p.Writes {
				if p.Writes[index].LocalField == FieldVisibility {
					p.Writes[index].Value = string(VisibilityPrivate)
				}
			}
		},
		"remote field":    func(p *Preview) { p.Writes[0].RemoteField = "private-field-canary" },
		"duplicate field": func(p *Preview) { p.Writes = append(p.Writes, p.Writes[0]) },
		"unknown field": func(p *Preview) {
			p.Writes = append(p.Writes, FieldWrite{LocalField: "unsupported", RemoteField: "unsupported", Value: "private-field-canary"})
		},
		"delete with content":  func(p *Preview) { p.Operation = OperationDelete },
		"reaction with body":   func(p *Preview) { p.Operation = OperationReact },
		"resolution with body": func(p *Preview) { p.Operation = OperationResolve },
		"create with parent": func(p *Preview) {
			p.Writes = append(p.Writes, FieldWrite{LocalField: FieldParent, RemoteField: "parent", Value: "parent-comment"})
		},
		"create missing body": func(p *Preview) {
			var kept []FieldWrite
			for _, write := range p.Writes {
				if write.LocalField != FieldBody {
					kept = append(kept, write)
				}
			}
			p.Writes = kept
		},
		"create missing visibility": func(p *Preview) {
			var kept []FieldWrite
			for _, write := range p.Writes {
				if write.LocalField != FieldVisibility {
					kept = append(kept, write)
				}
			}
			p.Writes = kept
		},
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			f := newWebDAVRuntimeFixture(t)
			request := f.request(t, testCommentSource(), OperationCreate, "predicate-control")
			var preview Preview
			if err := json.Unmarshal(request.Payload, &preview); err != nil {
				t.Fatal(err)
			}
			mutate(&preview)
			var err error
			preview.Digest, err = previewDigest(preview)
			if err != nil || ValidatePreviewForPush(preview) != nil {
				t.Fatal("predicate control did not retain a self-consistent preview digest")
			}
			request.Payload, request.PreviewDigest = mustJSON(preview), preview.Digest
			lookups := 0
			config := f.config
			resolver := config.ResolveCredential
			config.ResolveCredential = func(ctx context.Context, ref CredentialReference) (WebDAVCredential, error) {
				lookups++
				return resolver(ctx, ref)
			}
			adapter, err := NewWebDAVManagedFilesAdapter(config)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = adapter.PushCapability(context.Background(), request); err == nil {
				t.Fatal("invalid operation or audience semantics reached delivery")
			}
			if lookups != 0 {
				t.Fatal("invalid reviewed semantics resolved credentials")
			}
			for _, path := range []string{adapter.statePath, adapter.statePath + ".lck", adapter.statePath + ".tmp"} {
				if _, err := os.Lstat(path); !os.IsNotExist(err) {
					t.Fatal("invalid reviewed semantics created adapter state")
				}
			}
			f.server.mu.Lock()
			requests, mutations := f.server.requests, f.server.mutations
			f.server.mu.Unlock()
			if requests != 0 || mutations != 0 {
				t.Fatal("invalid reviewed semantics reached HTTP")
			}
			if strings.Contains(err.Error(), "canary") {
				t.Fatal("invalid reviewed values entered diagnostics")
			}
		})
	}
}

func webDAVPortableMetadataSource() Source {
	source := testCommentSource()
	author := AuthorRef{Kind: AuthorProviderUser, ID: "portable-author", DisplayName: "Portable actor", Provider: "fixture-identity-provider", Account: "fixture-identity-account"}
	source.Mentions = []MentionRef{{ID: "portable-mention", Label: "Portable mention", Author: author}}
	source.Attachments = []AttachmentRef{{ID: "portable-attachment", Name: "portable.txt", MediaType: "text/plain", SizeBytes: 7, Digest: "sha256:portable-reference"}}
	source.Reactions = []ReactionRef{{Key: "+1", Actor: author}}
	return source
}

func webDAVPortableMetadataRequest(t *testing.T, f *webDAVRuntimeFixture, field Field, value string) CapabilityPushRequest {
	t.Helper()
	source := webDAVPortableMetadataSource()
	operation := OperationCreate
	if field == FieldReactions {
		operation = OperationReact
	} else {
		source.Reactions = nil
	}
	request := f.request(t, source, operation, "portable-write-control")
	var preview Preview
	if err := json.Unmarshal(request.Payload, &preview); err != nil {
		t.Fatal(err)
	}
	found := false
	for index := range preview.Writes {
		if preview.Writes[index].LocalField == field {
			preview.Writes[index].Value = value
			found = true
		}
	}
	if !found {
		t.Fatal("portable control did not replace a real projected metadata write")
	}
	var err error
	preview.Digest, err = previewDigest(preview)
	if err != nil || ValidatePreviewForPush(preview) != nil {
		t.Fatal("portable control did not retain a self-consistent preview")
	}
	review, err := ReviewOutbound(preview, f.caps.EvidenceRevision, conformancePrivacyInput(source.Visibility, conformancePrivateCapability(f.caps, source.Kind)))
	if err != nil || !review.Allowed {
		t.Fatal("portable control did not receive an exact allowed review")
	}
	request.Payload, request.PreviewDigest, request.ReviewDigest = mustJSON(preview), preview.Digest, review.Digest
	return request
}

func TestWebDAVManagedFilesNestedPortableWriteJSONRefusesBeforeStateCredentialHTTP(t *testing.T) {
	source := webDAVPortableMetadataSource()
	fields := []struct {
		field                  Field
		raw                    string
		member, escaped, alias string
		nested                 string
	}{
		{FieldMentions, string(mustJSON(source.Mentions)), `"id":"portable-mention"`, `"\u0069d":"portable-mention"`, `"ID":"portable-mention"`, `"author":{`},
		{FieldAttachments, string(mustJSON(source.Attachments)), `"name":"portable.txt"`, `"na\u006de":"portable.txt"`, `"Name":"portable.txt"`, ""},
		{FieldReactions, string(mustJSON(source.Reactions)), `"key":"+1"`, `"ke\u0079":"+1"`, `"Key":"+1"`, `"actor":{`},
	}
	for _, field := range fields {
		cases := map[string]string{
			"duplicate item member":         strings.Replace(field.raw, field.member, field.member+","+field.member, 1),
			"escaped duplicate item member": strings.Replace(field.raw, field.member, field.member+","+field.escaped, 1),
			"unknown item member":           strings.Replace(field.raw, "{", `{"unsupported":"portable-json-canary",`, 1),
			"case alias item member":        strings.Replace(field.raw, field.member, field.alias, 1),
		}
		if field.nested != "" {
			const authorMember = `"id":"portable-author"`
			cases["duplicate author member"] = strings.Replace(field.raw, authorMember, authorMember+","+authorMember, 1)
			cases["escaped duplicate author member"] = strings.Replace(field.raw, authorMember, authorMember+`,"\u0069d":"portable-author"`, 1)
			cases["unknown author member"] = strings.Replace(field.raw, field.nested, field.nested+`"unsupported":"portable-json-canary",`, 1)
			cases["case alias author member"] = strings.Replace(field.raw, authorMember, `"ID":"portable-author"`, 1)
		}
		for name, raw := range cases {
			t.Run(string(field.field)+"/"+name, func(t *testing.T) {
				if raw == field.raw || !json.Valid([]byte(raw)) {
					t.Fatal("nested ambiguity control did not deliver valid changed JSON")
				}
				f := newWebDAVRuntimeFixture(t)
				request := webDAVPortableMetadataRequest(t, f, field.field, raw)
				config := f.config
				resolver := config.ResolveCredential
				lookups := 0
				config.ResolveCredential = func(ctx context.Context, reference CredentialReference) (WebDAVCredential, error) {
					lookups++
					return resolver(ctx, reference)
				}
				adapter, err := NewWebDAVManagedFilesAdapter(config)
				if err != nil {
					t.Fatal(err)
				}
				_, err = adapter.PushCapability(context.Background(), request)
				var delivery *DeliveryError
				if !errors.As(err, &delivery) || delivery.Kind != FailurePermanent || delivery.Code != "webdav_invalid_payload" {
					t.Error("nested portable JSON was not refused as invalid_payload")
				}
				if lookups != 0 {
					t.Error("nested portable JSON resolved credentials before refusal")
				}
				for _, path := range []string{adapter.statePath, adapter.statePath + ".lck", adapter.statePath + ".tmp"} {
					if _, statErr := os.Lstat(path); !os.IsNotExist(statErr) {
						t.Error("nested portable JSON created adapter state before refusal")
					}
				}
				f.server.mu.Lock()
				requests, mutations := f.server.requests, f.server.mutations
				f.server.mu.Unlock()
				if requests != 0 || mutations != 0 {
					t.Error("nested portable JSON reached HTTP before refusal")
				}
				if err != nil && strings.Contains(err.Error(), "portable-json-canary") {
					t.Error("nested portable JSON entered diagnostics")
				}
			})
		}
	}
}

func TestWebDAVManagedFilesCompletePortableWriteJSONRoundTrips(t *testing.T) {
	f := newWebDAVRuntimeFixture(t)
	source := webDAVPortableMetadataSource()
	expectedReactions := source.Reactions
	source.Reactions = nil
	accepted, err := f.adapter.PushCapability(context.Background(), f.request(t, source, OperationCreate, "complete-portable-create"))
	if err != nil {
		t.Fatal("complete portable mentions and attachments did not reach real HTTPS delivery")
	}
	source.Reactions = expectedReactions
	source.Revision = "complete-portable-react"
	if _, err := f.adapter.PushCapability(context.Background(), f.request(t, source, OperationReact, "complete-portable-react")); err != nil {
		t.Fatal("complete portable reaction did not reach real HTTPS delivery")
	}
	page, err := f.adapter.PullCapability(context.Background(), CapabilityPullRequest{Binding: f.capBinding, Limit: 10})
	if err != nil || len(page.Events) != 1 {
		t.Fatal("complete portable metadata did not traverse the real DAV pull")
	}
	var change RemoteChange
	if json.Unmarshal(page.Events[0].Payload, &change) != nil || change.RemoteID != accepted.RemoteID ||
		!reflect.DeepEqual(change.Source.Mentions, source.Mentions) || !reflect.DeepEqual(change.Source.Attachments, source.Attachments) ||
		!reflect.DeepEqual(change.Source.Reactions, source.Reactions) {
		t.Fatal("complete portable metadata changed during HTTP push and pull")
	}
	f.server.mu.Lock()
	defer f.server.mu.Unlock()
	if f.server.mutations != 2 {
		t.Fatal("complete portable control did not deliver exactly create and reaction mutations")
	}
}
