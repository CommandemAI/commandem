package collabsync

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"unicode/utf8"
)

// webDAVDelivery is remote acceptance evidence, stored in the same conditional
// PUT as the artifact. The semantic revision deliberately excludes this ledger:
// a retry must return the revision originally accepted for its reviewed bytes.
type webDAVDelivery struct {
	RequestDigest string               `json:"request_digest"`
	Result        CapabilityPushResult `json:"result"`
}

type webDAVDocument struct {
	Metadata   localMarkdownFrontmatter
	Deliveries map[string]webDAVDelivery
	Body       string
}

type webDAVEnvelope struct {
	SchemaVersion int                       `json:"schema_version"`
	Metadata      localMarkdownFrontmatter  `json:"metadata"`
	Deliveries    map[string]webDAVDelivery `json:"deliveries"`
}

func renderWebDAVDocument(document webDAVDocument) ([]byte, error) {
	metadata := document.Metadata
	binding := CapabilityBinding{
		ID: metadata.BindingID, Provider: WebDAVManagedFilesProvider,
		Account: metadata.Account, LocalProject: metadata.Target.ProjectID,
	}
	if err := validateWebDAVDocument(document, binding); err != nil {
		return nil, err
	}
	frontmatter, err := json.Marshal(webDAVEnvelope{
		SchemaVersion: 1, Metadata: metadata, Deliveries: document.Deliveries,
	})
	if err != nil {
		return nil, errors.New("cannot encode managed WebDAV metadata")
	}
	if len(frontmatter)+len(document.Body)+9 > webDAVMaxFileBytes {
		return nil, errors.New("managed WebDAV document exceeds the bounded file size")
	}
	raw := make([]byte, 0, len(frontmatter)+len(document.Body)+9)
	raw = append(raw, "---\n"...)
	raw = append(raw, frontmatter...)
	raw = append(raw, "\n---\n"...)
	raw = append(raw, document.Body...)
	return raw, nil
}

func parseWebDAVDocument(raw []byte, binding CapabilityBinding) (webDAVDocument, error) {
	if len(raw) > webDAVMaxFileBytes {
		return webDAVDocument{}, errors.New("managed WebDAV document exceeds the bounded file size")
	}
	opening, start, ok := localMarkdownLine(raw, 0)
	if !ok || !bytes.Equal(opening, []byte("---")) {
		return webDAVDocument{}, errors.New("managed WebDAV document framing is invalid")
	}
	end, bodyStart := -1, 0
	for offset := start; offset < len(raw); {
		line, next, complete := localMarkdownLine(raw, offset)
		if !complete {
			break
		}
		if bytes.Equal(line, []byte("---")) {
			end, bodyStart = offset, next
			break
		}
		offset = next
	}
	if end < 0 {
		return webDAVDocument{}, errors.New("managed WebDAV document framing is invalid")
	}
	frontmatter := bytes.TrimSpace(raw[start:end])
	if len(frontmatter) == 0 || frontmatter[0] != '{' || !utf8.Valid(frontmatter) {
		return webDAVDocument{}, errors.New("managed WebDAV metadata is invalid or unsupported")
	}
	var envelope webDAVEnvelope
	if err := decodeOwnedMarkdownJSON(frontmatter, &envelope); err != nil || envelope.SchemaVersion != 1 {
		return webDAVDocument{}, errors.New("managed WebDAV metadata is invalid or unsupported")
	}
	if err := webDAVExactJSONKeys(frontmatter, reflect.TypeOf(envelope)); err != nil {
		return webDAVDocument{}, errors.New("managed WebDAV metadata is invalid or unsupported")
	}
	document := webDAVDocument{Metadata: envelope.Metadata, Deliveries: envelope.Deliveries, Body: string(raw[bodyStart:])}
	if err := validateWebDAVDocument(document, binding); err != nil {
		return webDAVDocument{}, err
	}
	return document, nil
}

// DisallowUnknownFields still accepts differently cased aliases of Go JSON
// tags. This owned schema accepts exact names, so distinct raw member names
// cannot overwrite the same typed field or disappear on reserialization.
func webDAVExactJSONKeys(raw []byte, model reflect.Type) error {
	switch model.Kind() {
	case reflect.Struct:
		var object map[string]json.RawMessage
		if json.Unmarshal(raw, &object) != nil || object == nil {
			return errors.New("managed WebDAV JSON object is invalid")
		}
		fields := make(map[string]reflect.Type, model.NumField())
		for index := 0; index < model.NumField(); index++ {
			field := model.Field(index)
			name := strings.Split(field.Tag.Get("json"), ",")[0]
			if name == "" {
				name = field.Name
			}
			fields[name] = field.Type
		}
		for name, value := range object {
			field, known := fields[name]
			if !known || webDAVExactJSONKeys(value, field) != nil {
				return errors.New("managed WebDAV JSON member is invalid")
			}
		}
	case reflect.Map:
		var object map[string]json.RawMessage
		if json.Unmarshal(raw, &object) != nil {
			return errors.New("managed WebDAV JSON map is invalid")
		}
		for _, value := range object {
			if err := webDAVExactJSONKeys(value, model.Elem()); err != nil {
				return err
			}
		}
	case reflect.Slice:
		var values []json.RawMessage
		if json.Unmarshal(raw, &values) != nil {
			return errors.New("managed WebDAV JSON list is invalid")
		}
		for _, value := range values {
			if err := webDAVExactJSONKeys(value, model.Elem()); err != nil {
				return err
			}
		}
	}
	return nil
}

// Portable writes carry JSON inside a string. Validating the surrounding
// Preview cannot detect duplicate or unsupported members inside that string;
// permissive typed decoding would silently erase them before remote render.
// Decode the three owned list schemas strictly before any state or HTTP work.
// Both [] and null retain their existing empty-list/clear semantics.
func validateWebDAVWriteJSON(write FieldWrite) error {
	var mentions []MentionRef
	var attachments []AttachmentRef
	var reactions []ReactionRef
	var target any
	var model reflect.Type
	switch write.LocalField {
	case FieldMentions:
		target, model = &mentions, reflect.TypeOf(mentions)
	case FieldAttachments:
		target, model = &attachments, reflect.TypeOf(attachments)
	case FieldReactions:
		target, model = &reactions, reflect.TypeOf(reactions)
	default:
		return nil
	}
	raw := []byte(write.Value)
	if !utf8.ValidString(write.Value) || decodeOwnedMarkdownJSON(raw, target) != nil ||
		webDAVExactJSONKeys(raw, model) != nil || validatePortableRefs(mentions, attachments, reactions) != nil {
		return webDAVFailure(FailurePermanent, "webdav_invalid_payload")
	}
	return nil
}

func validateWebDAVDocument(document webDAVDocument, binding CapabilityBinding) error {
	metadata := document.Metadata
	if binding.ID == "" || binding.Provider != WebDAVManagedFilesProvider || binding.Account == "" || binding.LocalProject == "" ||
		metadata.SchemaVersion != 1 || metadata.BindingID != binding.ID || metadata.Provider != binding.Provider ||
		metadata.Account != binding.Account || metadata.Target.ProjectID != binding.LocalProject ||
		metadata.RemoteID != webDAVRemoteID(binding.ID, metadata.Kind, metadata.SourceID) {
		return errors.New("managed WebDAV metadata does not match its binding")
	}
	if !webDAVMetadataUTF8(metadata) || !utf8.ValidString(document.Body) {
		return errors.New("managed WebDAV document requires valid UTF-8")
	}
	if err := validateSource(Source{
		Kind: metadata.Kind, ID: metadata.SourceID, Target: metadata.Target,
		Revision: metadata.SourceRevision, Title: metadata.Title, Body: document.Body,
		Visibility: metadata.Visibility, ParentID: metadata.ParentID,
		Mentions: metadata.Mentions, Attachments: metadata.Attachments,
		Reactions: metadata.Reactions, Resolved: metadata.Resolved, Tombstone: metadata.Tombstone,
		Provenance: Provenance{Origin: OriginProvider, Provider: metadata.Provider, Account: metadata.Account, RemoteID: metadata.RemoteID},
	}); err != nil {
		return errors.New("managed WebDAV artifact metadata is invalid")
	}
	if metadata.Tombstone && (document.Body != "" || metadata.Title != "" || metadata.ParentID != "" ||
		metadata.Target.DisplayPath != "" || len(metadata.Mentions) != 0 || len(metadata.Attachments) != 0 ||
		len(metadata.Reactions) != 0 || metadata.Resolved) {
		return errors.New("managed WebDAV tombstone contains retained content")
	}
	if len(document.Deliveries) == 0 || len(document.Deliveries) > webDAVMaxDeliveries {
		return errors.New("managed WebDAV delivery evidence is missing or exceeds the bounded history")
	}
	for key, delivery := range document.Deliveries {
		if !webDAVValidRawDigest(key) || !validProofDigest(delivery.RequestDigest) ||
			delivery.Result.RemoteID != metadata.RemoteID || !webDAVValidSemanticRevision(delivery.Result.RemoteRevision) ||
			delivery.Result.NextCursor != "" {
			return errors.New("managed WebDAV delivery evidence is invalid")
		}
	}
	return nil
}

func webDAVValidRawDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, character := range value {
		if character < '0' || character > '9' {
			if character < 'a' || character > 'f' {
				return false
			}
		}
	}
	return true
}

func webDAVValidSemanticRevision(value string) bool {
	return strings.HasPrefix(value, "wdrev-") && webDAVValidRawDigest(strings.TrimPrefix(value, "wdrev-"))
}

func webDAVRemoteID(bindingID string, kind ArtifactKind, sourceID string) string {
	return "webdav-" + strings.TrimPrefix(digestBytes([]byte(bindingID+"\x00"+kind.String()+"\x00"+sourceID)), "sha256:")
}

func webDAVSemanticRevision(document webDAVDocument) string {
	semantic := struct {
		Metadata localMarkdownFrontmatter `json:"metadata"`
		Body     string                   `json:"body"`
	}{Metadata: document.Metadata, Body: document.Body}
	return "wdrev-" + strings.TrimPrefix(digestBytes(mustJSON(semantic)), "sha256:")
}

func webDAVEvent(document webDAVDocument, binding CapabilityBinding) (CapabilityRemoteEvent, error) {
	if err := validateWebDAVDocument(document, binding); err != nil {
		return CapabilityRemoteEvent{}, err
	}
	revision := webDAVSemanticRevision(document)
	metadata := document.Metadata
	source := Source{
		Kind: metadata.Kind, ID: metadata.SourceID, Target: metadata.Target,
		Revision: revision, Title: metadata.Title, Body: document.Body,
		Visibility: metadata.Visibility, ParentID: metadata.ParentID,
		Mentions: cloneMentions(metadata.Mentions), Attachments: cloneAttachments(metadata.Attachments),
		Reactions: cloneReactions(metadata.Reactions), Resolved: metadata.Resolved, Tombstone: metadata.Tombstone,
		Provenance: Provenance{Origin: OriginProvider, Provider: binding.Provider, Account: binding.Account, RemoteID: metadata.RemoteID},
	}
	eventID := "wdevt-" + strings.TrimPrefix(digestBytes([]byte(metadata.RemoteID+"\x00"+revision+"\x00"+strconv.FormatBool(metadata.Tombstone))), "sha256:")
	change := RemoteChange{EventID: eventID, RemoteID: metadata.RemoteID, RemoteRevision: revision, Source: source}
	payload, err := json.Marshal(change)
	if err != nil {
		return CapabilityRemoteEvent{}, errors.New("cannot encode managed WebDAV event")
	}
	var deletion *CapabilityDeletion
	if source.Tombstone {
		deletion = &CapabilityDeletion{ObjectKind: source.Kind.String(), ObjectID: source.ID, Revision: revision}
	}
	return CapabilityRemoteEvent{EventID: eventID, RemoteID: metadata.RemoteID, RemoteRevision: revision, Payload: payload, Deletion: deletion}, nil
}

// JSON projection replaces invalid UTF-8. Refuse such input before render or
// event projection so the remote Markdown and canonical payload cannot disagree.
func webDAVMetadataUTF8(metadata localMarkdownFrontmatter) bool {
	valid := func(values ...string) bool {
		for _, value := range values {
			if !utf8.ValidString(value) {
				return false
			}
		}
		return true
	}
	authorValid := func(author AuthorRef) bool {
		return valid(string(author.Kind), author.ID, author.DisplayName, author.Provider, author.Account)
	}
	if !valid(metadata.BindingID, metadata.Provider, metadata.Account, metadata.RemoteID, string(metadata.Kind),
		metadata.SourceID, metadata.SourceRevision, string(metadata.Target.Kind), metadata.Target.ProjectID,
		metadata.Target.ObjectID, metadata.Target.DisplayPath, string(metadata.Visibility), metadata.Title, metadata.ParentID) {
		return false
	}
	for _, mention := range metadata.Mentions {
		if !valid(mention.ID, mention.Label) || !authorValid(mention.Author) {
			return false
		}
	}
	for _, attachment := range metadata.Attachments {
		if !valid(attachment.ID, attachment.Name, attachment.MediaType, attachment.Digest) {
			return false
		}
	}
	for _, reaction := range metadata.Reactions {
		if !valid(reaction.Key) || !authorValid(reaction.Actor) {
			return false
		}
	}
	return true
}
