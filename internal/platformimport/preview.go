package platformimport

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
)

const (
	PreviewSchemaVersion = 1
	// PrivateArchiveNamespace is a logical relative key beneath a future
	// private store, not a path to an existing directory or permission proof.
	PrivateArchiveNamespace = "imports/external-archive/v1"
	ArchiveOwner            = "commandem.platformimport.v1"
)

// SourceSnapshot contains caller-selected bytes. Path is the exact logical
// SourceRef path; no filesystem path is opened. BuildPreview retains no Data.
type SourceSnapshot struct {
	Path string
	Data []byte
}

// ProjectMapping explicitly selects a destination project for one Artifact ID.
// ProjectID is an opaque local label, not a directory or inferred default.
type ProjectMapping struct {
	ItemID    string
	ProjectID string
}

type Selection struct {
	Origin   Origin
	Mappings []ProjectMapping
}

// DestinationState is the caller's assertion about the generated destination
// for ItemID. Present=false requires empty ownership/identity/content fields.
// Present=true requires a content hash; foreign occupancy may have no archive
// ID. ArchiveOwner plus the exact ID/hash are required for an owned no-op.
// These declarations are not authenticated storage or filesystem observations.
type DestinationState struct {
	ItemID        string
	Present       bool
	Owner         string
	ArchiveID     string
	ContentSHA256 string
}

// DestinationSnapshot covers exactly the selected items, including absent
// targets. Revision is an explicit opaque caller-side observation revision.
type DestinationSnapshot struct {
	Revision string
	Entries  []DestinationState
}

type PreviewInput struct {
	Artifact     Artifact
	Selection    Selection
	Sources      []SourceSnapshot
	Destinations DestinationSnapshot
}

// LossCount carries only the contract's categorical fidelity vocabulary.
type LossCount struct {
	Field string `json:"field"`
	Grade string `json:"grade"`
	Code  string `json:"code"`
	Count int    `json:"count"`
}

// PreviewItem contains generated identifiers and categories, never source
// filenames, titles, body text, original IDs, owner labels or project labels.
// Index refers to conversations followed by rules in the supplied Artifact.
type PreviewItem struct {
	Index         int         `json:"index"`
	Kind          string      `json:"kind"`
	ArchiveID     string      `json:"archive_id"`
	Destination   string      `json:"destination"`
	ContentSHA256 string      `json:"content_sha256"`
	Disposition   string      `json:"disposition"`
	Conflict      string      `json:"conflict,omitempty"`
	Losses        []LossCount `json:"losses"`
}

// PreviewTarget is a declaration-only lookup key. It is not a byte-verified
// preview or reviewed plan. A caller can use these keys to collect explicit
// destination assertions before calling BuildPreview with actual source bytes.
type PreviewTarget struct {
	Index       int
	Kind        string
	ArchiveID   string
	Destination string
}

type PreviewSummary struct {
	Items          int         `json:"items"`
	Creates        int         `json:"creates"`
	AlreadyPresent int         `json:"already_present"`
	Duplicates     int         `json:"duplicates"`
	Conflicts      int         `json:"conflicts"`
	Sources        int         `json:"sources"`
	SourceBytes    int64       `json:"source_bytes"`
	Losses         []LossCount `json:"losses"`
}

// Preview and Plan have no exported mutable state or persistence format.
// Their getters return defensive copies. Callers must not mutate input slices
// concurrently with a call; copying cannot make a concurrent data race safe.
type Preview struct{ state *previewState }
type Plan struct{ state *previewState }

// PlannedArchive contains private content for a future storage caller. Entries
// with Disposition=create carry Bytes. Already-present and duplicate entries
// carry no write payload. This is a proposed action, not an applied receipt.
type PlannedArchive struct {
	ItemID        string
	ArchiveID     string
	Destination   string
	ContentSHA256 string
	Disposition   string
	Bytes         []byte
}

type previewState struct {
	digest  string
	items   []PreviewItem
	summary PreviewSummary
	entries []PlannedArchive
}

type checkedSource struct {
	Path   string
	SHA256 string
	Bytes  int64
}

type archiveCandidate struct {
	id        string
	item      PreviewItem
	payload   []byte
	projectID string
}

// ProposedTargets validates attribution and derives exactly the same logical
// keys as BuildPreview. It does not verify source bytes or destination state.
func ProposedTargets(a Artifact, selection Selection) ([]PreviewTarget, error) {
	if err := Validate(a); err != nil {
		return nil, err
	}
	if selection.Origin != a.Origin {
		return nil, invalid("selection_origin", "/selection/origin")
	}
	if len(selection.Mappings) > MaxEntries {
		return nil, invalid("preview_count", "/preview")
	}
	ids, _ := previewReferences(a)
	mappings, err := previewMappings(selection.Mappings, ids)
	if err != nil {
		return nil, err
	}
	result := make([]PreviewTarget, 0, len(ids))
	projects := make(map[string]string, len(ids))
	add := func(id, kind string, source SourceRef) error {
		target := previewTarget(a.Origin, kind, id, source, mappings[id], len(result))
		if project, ok := projects[target.ArchiveID]; ok && project != mappings[id] {
			return invalid("mapping_conflict", "/selection/mappings")
		}
		projects[target.ArchiveID] = mappings[id]
		result = append(result, target)
		return nil
	}
	for _, c := range a.Conversations {
		if err := add(c.ID, "conversation", c.Source); err != nil {
			return nil, err
		}
	}
	for _, r := range a.Rules {
		if err := add(r.ID, "rule", r.Source); err != nil {
			return nil, err
		}
	}
	return result, nil
}

// archiveRecord is an inert private storage proposal. The generated archive ID
// replaces the parser-local Artifact ID; OriginalID, if supplied, is retained.
type archiveRecord struct {
	Format        string        `json:"format"`
	SchemaVersion int           `json:"schema_version"`
	Owner         string        `json:"owner"`
	ID            string        `json:"id"`
	Origin        Origin        `json:"origin"`
	Parser        Parser        `json:"parser"`
	Kind          string        `json:"kind"`
	Conversation  *Conversation `json:"conversation,omitempty"`
	Rule          *Rule         `json:"rule,omitempty"`
}

// BuildPreview verifies actual supplied source bytes and constructs a bounded,
// zero-write proposal. It validates the accepted Artifact contract, requires
// exact Origin and complete explicit mappings/states, and never resolves a
// directory, credential, provider, attachment URL or process executable.
func BuildPreview(input PreviewInput) (Preview, error) {
	if err := Validate(input.Artifact); err != nil {
		return Preview{}, err
	}
	n := len(input.Artifact.Conversations) + len(input.Artifact.Rules)
	if len(input.Selection.Mappings) > MaxEntries || len(input.Destinations.Entries) > MaxEntries || len(input.Sources) > MaxEntries {
		return Preview{}, invalid("preview_count", "/preview")
	}
	if input.Selection.Origin != input.Artifact.Origin {
		return Preview{}, invalid("selection_origin", "/selection/origin")
	}
	if err := previewLabel(input.Destinations.Revision, "/destinations/revision"); err != nil {
		return Preview{}, err
	}
	// Encode/decode both bounds direct in-memory callers and transfers ownership
	// of every nested Artifact slice. Strings themselves are immutable Go values.
	artifactBytes, err := json.Marshal(input.Artifact)
	if err != nil || len(artifactBytes) > MaxTotalBytes {
		return Preview{}, invalid("total_bytes", "/artifact")
	}
	a, err := Decode(artifactBytes)
	if err != nil {
		return Preview{}, err
	}
	ids, refs := previewReferences(a)
	mappings, err := previewMappings(input.Selection.Mappings, ids)
	if err != nil {
		return Preview{}, err
	}
	states, err := previewDestinations(input.Destinations.Entries, ids)
	if err != nil {
		return Preview{}, err
	}
	sources, sourceTotal, err := previewSources(input.Sources, refs)
	if err != nil {
		return Preview{}, err
	}
	candidates := make([]archiveCandidate, 0, n)
	var payloadTotal int64
	add := func(id, kind string, source SourceRef, fidelity []FieldFidelity, record archiveRecord) error {
		projectID := mappings[id]
		target := previewTarget(a.Origin, kind, id, source, projectID, len(candidates))
		archiveID := target.ArchiveID
		record.ID = archiveID
		if record.Conversation != nil {
			record.Conversation.ID = archiveID
		} else {
			record.Rule.ID = archiveID
		}
		payload, err := json.Marshal(record)
		if err != nil {
			return invalid("archive_encoding", "/preview")
		}
		payloadTotal += int64(len(payload))
		if payloadTotal > MaxTotalBytes {
			return invalid("total_bytes", "/preview/payloads")
		}
		candidates = append(candidates, archiveCandidate{
			id: id, projectID: projectID, payload: payload,
			item: PreviewItem{Index: target.Index, Kind: target.Kind, ArchiveID: archiveID,
				Destination: target.Destination, ContentSHA256: previewHash(payload), Losses: previewLosses(fidelity)},
		})
		return nil
	}
	for _, c := range a.Conversations {
		record := archiveRecord{Format: "commandem.external-archive", SchemaVersion: PreviewSchemaVersion,
			Owner: ArchiveOwner, Origin: a.Origin, Parser: a.Parser, Kind: "conversation", Conversation: &c}
		if err := add(c.ID, "conversation", c.Source, c.Fidelity, record); err != nil {
			return Preview{}, err
		}
	}
	for _, r := range a.Rules {
		record := archiveRecord{Format: "commandem.external-archive", SchemaVersion: PreviewSchemaVersion,
			Owner: ArchiveOwner, Origin: a.Origin, Parser: a.Parser, Kind: "rule", Rule: &r}
		if err := add(r.ID, "rule", r.Source, r.Fidelity, record); err != nil {
			return Preview{}, err
		}
	}
	seen := make(map[string]int, n)
	for i := range candidates {
		candidate := &candidates[i]
		state := states[candidate.id]
		if j, ok := seen[candidate.item.ArchiveID]; ok {
			previous := &candidates[j]
			if previous.projectID != candidate.projectID {
				return Preview{}, invalid("mapping_conflict", "/selection/mappings")
			}
			if !sameDestinationAssertion(states[previous.id], state) {
				return Preview{}, invalid("destination_conflict", "/destinations/entries")
			}
			if previous.item.ContentSHA256 != candidate.item.ContentSHA256 {
				previous.item.Disposition, previous.item.Conflict = "conflict", "identity_content"
				candidate.item.Disposition, candidate.item.Conflict = "conflict", "identity_content"
			} else if previous.item.Disposition == "conflict" {
				candidate.item.Disposition, candidate.item.Conflict = "conflict", previous.item.Conflict
			} else {
				candidate.item.Disposition = "duplicate"
			}
			continue
		}
		seen[candidate.item.ArchiveID] = i
		switch {
		case !state.Present:
			candidate.item.Disposition = "create"
		case state.Owner != ArchiveOwner || state.ArchiveID != candidate.item.ArchiveID:
			candidate.item.Disposition, candidate.item.Conflict = "conflict", "foreign_destination"
		case state.ContentSHA256 != candidate.item.ContentSHA256:
			candidate.item.Disposition, candidate.item.Conflict = "conflict", "identity_content"
		default:
			candidate.item.Disposition = "already_present"
		}
	}
	// A later disagreement also invalidates earlier identical aliases. No item
	// for one conflicting identity should be advertised as an actionable create.
	for i := range candidates {
		first := candidates[seen[candidates[i].item.ArchiveID]].item
		if first.Disposition == "conflict" {
			candidates[i].item.Disposition, candidates[i].item.Conflict = "conflict", first.Conflict
		}
	}
	state := &previewState{items: make([]PreviewItem, 0, n), entries: make([]PlannedArchive, 0, n),
		summary: PreviewSummary{Items: n, Sources: len(sources), SourceBytes: sourceTotal}}
	for _, candidate := range candidates {
		state.items = append(state.items, candidate.item)
		entry := PlannedArchive{ItemID: candidate.id, ArchiveID: candidate.item.ArchiveID,
			Destination: candidate.item.Destination, ContentSHA256: candidate.item.ContentSHA256,
			Disposition: candidate.item.Disposition}
		switch candidate.item.Disposition {
		case "create":
			state.summary.Creates++
			entry.Bytes = candidate.payload
		case "already_present":
			state.summary.AlreadyPresent++
		case "duplicate":
			state.summary.Duplicates++
		case "conflict":
			state.summary.Conflicts++
		}
		state.entries = append(state.entries, entry)
		state.summary.Losses = append(state.summary.Losses, candidate.item.Losses...)
	}
	state.summary.Losses = combinePreviewLosses(state.summary.Losses)
	// Canonicalize only unordered caller assertion lists. Artifact order and
	// every byte of its normalized encoding remain bound, conservatively.
	canonicalMappings := append([]ProjectMapping(nil), input.Selection.Mappings...)
	sort.Slice(canonicalMappings, func(i, j int) bool { return canonicalMappings[i].ItemID < canonicalMappings[j].ItemID })
	canonicalStates := append([]DestinationState(nil), input.Destinations.Entries...)
	sort.Slice(canonicalStates, func(i, j int) bool { return canonicalStates[i].ItemID < canonicalStates[j].ItemID })
	binding := struct {
		Version       int
		ArtifactHash  string
		Origin        Origin
		Mappings      []ProjectMapping
		Sources       []checkedSource
		Revision      string
		Destinations  []DestinationState
		ProposedItems []PreviewItem
	}{PreviewSchemaVersion, previewHash(artifactBytes), input.Selection.Origin, canonicalMappings,
		sources, input.Destinations.Revision, canonicalStates, state.items}
	encoded, err := json.Marshal(binding)
	if err != nil {
		return Preview{}, invalid("preview_encoding", "/preview")
	}
	state.digest = previewHash(encoded)
	return Preview{state: state}, nil
}

// AdmitPlan is a pure review-token check, not authenticated human consent.
// It rebuilds from fresh caller-supplied input and requires the exact reviewed
// digest plus no conflicts. No action is performed. A future writer must call
// Recheck under its own descriptor/locking boundary immediately before apply.
func AdmitPlan(preview Preview, reviewedDigest string, freshInput PreviewInput) (Plan, error) {
	if preview.state == nil {
		return Plan{}, invalid("preview", "/preview")
	}
	if !hash.MatchString(reviewedDigest) || reviewedDigest != preview.state.digest {
		return Plan{}, invalid("review_digest", "/preview/digest")
	}
	fresh, err := BuildPreview(freshInput)
	if err != nil || fresh.state.digest != preview.state.digest {
		return Plan{}, invalid("preview_changed", "/preview")
	}
	if fresh.state.summary.Conflicts != 0 {
		return Plan{}, invalid("preview_conflicts", "/preview")
	}
	return Plan{state: fresh.state}, nil
}

func (p Preview) Digest() string {
	if p.state == nil {
		return ""
	}
	return p.state.digest
}

func (p Preview) Items() []PreviewItem {
	if p.state == nil {
		return nil
	}
	result := append([]PreviewItem(nil), p.state.items...)
	for i := range result {
		result[i].Losses = append([]LossCount(nil), result[i].Losses...)
	}
	return result
}

func (p Preview) Summary() PreviewSummary {
	if p.state == nil {
		return PreviewSummary{}
	}
	result := p.state.summary
	result.Losses = append([]LossCount(nil), result.Losses...)
	return result
}

func (p Plan) Digest() string          { return Preview{state: p.state}.Digest() }
func (p Plan) Summary() PreviewSummary { return Preview{state: p.state}.Summary() }

func (p Plan) Entries() []PlannedArchive {
	if p.state == nil {
		return nil
	}
	result := append([]PlannedArchive(nil), p.state.entries...)
	for i := range result {
		result[i].Bytes = append([]byte(nil), result[i].Bytes...)
	}
	return result
}

func (p Plan) Recheck(freshInput PreviewInput) error {
	if p.state == nil {
		return invalid("plan", "/plan")
	}
	_, err := AdmitPlan(Preview{state: p.state}, p.state.digest, freshInput)
	return err
}

func previewLabel(value, pointer string) error {
	if err := checkText(value, pointer, 256); err != nil {
		return err
	}
	if !identifier.MatchString(value) {
		return invalid("identity", pointer)
	}
	return nil
}

func previewReferences(a Artifact) (map[string]bool, map[string]SourceRef) {
	ids := make(map[string]bool, len(a.Conversations)+len(a.Rules))
	refs := make(map[string]SourceRef)
	for _, c := range a.Conversations {
		ids[c.ID], refs[c.Source.Path] = true, c.Source
	}
	for _, r := range a.Rules {
		ids[r.ID], refs[r.Source.Path] = true, r.Source
	}
	return ids, refs
}

func previewMappings(values []ProjectMapping, ids map[string]bool) (map[string]string, error) {
	result := make(map[string]string, len(values))
	for _, value := range values {
		if len(value.ItemID) > 256 {
			return nil, invalid("preview_label_bytes", "/selection/mappings/item_id")
		}
		if !ids[value.ItemID] {
			return nil, invalid("mapping_surplus", "/selection/mappings")
		}
		if _, ok := result[value.ItemID]; ok {
			return nil, invalid("mapping_ambiguous", "/selection/mappings")
		}
		if err := previewLabel(value.ProjectID, "/selection/mappings/project_id"); err != nil {
			return nil, err
		}
		result[value.ItemID] = value.ProjectID
	}
	if len(result) != len(ids) {
		return nil, invalid("mapping_missing", "/selection/mappings")
	}
	return result, nil
}

func previewDestinations(values []DestinationState, ids map[string]bool) (map[string]DestinationState, error) {
	result := make(map[string]DestinationState, len(values))
	for _, value := range values {
		if len(value.ItemID) > 256 {
			return nil, invalid("preview_label_bytes", "/destinations/entries/item_id")
		}
		if !ids[value.ItemID] {
			return nil, invalid("destination_surplus", "/destinations/entries")
		}
		if _, ok := result[value.ItemID]; ok {
			return nil, invalid("destination_ambiguous", "/destinations/entries")
		}
		if !value.Present {
			if value.Owner != "" || value.ArchiveID != "" || value.ContentSHA256 != "" {
				return nil, invalid("destination_state", "/destinations/entries")
			}
		} else {
			if !hash.MatchString(value.ContentSHA256) || value.ArchiveID != "" && !hash.MatchString(value.ArchiveID) {
				return nil, invalid("destination_state", "/destinations/entries")
			}
			if value.Owner != "" {
				if err := previewLabel(value.Owner, "/destinations/entries/owner"); err != nil {
					return nil, err
				}
			}
			if value.Owner == ArchiveOwner && value.ArchiveID == "" {
				return nil, invalid("destination_state", "/destinations/entries")
			}
		}
		result[value.ItemID] = value
	}
	if len(result) != len(ids) {
		return nil, invalid("destination_missing", "/destinations/entries")
	}
	return result, nil
}

func previewSources(values []SourceSnapshot, refs map[string]SourceRef) ([]checkedSource, int64, error) {
	result := make([]checkedSource, 0, len(values))
	seen := make(map[string]bool, len(values))
	var total int64
	// Check every count/length before hashing any source. No oversized source
	// is copied or scanned; the accepted contract bounds the matching refs.
	for _, value := range values {
		if len(value.Path) > 4096 {
			return nil, 0, invalid("preview_label_bytes", "/sources/path")
		}
		ref, ok := refs[value.Path]
		if !ok {
			return nil, 0, invalid("snapshot_surplus", "/sources")
		}
		if seen[value.Path] {
			return nil, 0, invalid("snapshot_ambiguous", "/sources")
		}
		seen[value.Path] = true
		if int64(len(value.Data)) != ref.Bytes {
			return nil, 0, invalid("snapshot_bytes", "/sources")
		}
		total += int64(len(value.Data))
		if total > MaxTotalBytes {
			return nil, 0, invalid("total_bytes", "/sources")
		}
	}
	if len(seen) != len(refs) {
		return nil, 0, invalid("snapshot_missing", "/sources")
	}
	for _, value := range values {
		actual := previewHash(value.Data)
		if actual != refs[value.Path].SHA256 {
			return nil, 0, invalid("snapshot_hash", "/sources")
		}
		result = append(result, checkedSource{Path: value.Path, SHA256: actual, Bytes: int64(len(value.Data))})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Path < result[j].Path })
	return result, total, nil
}

func previewIdentity(origin Origin, kind, itemID string, source SourceRef) string {
	identity := struct {
		Version    int
		Origin     Origin
		Kind       string
		OriginalID string
		SourcePath string
		ItemID     string
	}{Version: PreviewSchemaVersion, Origin: origin, Kind: kind, OriginalID: source.OriginalID}
	if source.OriginalID == "" {
		identity.SourcePath, identity.ItemID = source.Path, itemID
	}
	data, _ := json.Marshal(identity) // fixed struct of bounded scalars cannot fail
	return previewHash(data)
}

func previewTarget(origin Origin, kind, itemID string, source SourceRef, projectID string, index int) PreviewTarget {
	id := previewIdentity(origin, kind, itemID, source)
	return PreviewTarget{Index: index, Kind: kind, ArchiveID: id,
		Destination: PrivateArchiveNamespace + "/" + previewProject(projectID) + "/" + id + ".json"}
}

func previewProject(projectID string) string {
	data, _ := json.Marshal(struct {
		Version int
		Project string
	}{PreviewSchemaVersion, projectID})
	return previewHash(data)
}

func previewHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func sameDestinationAssertion(a, b DestinationState) bool {
	a.ItemID, b.ItemID = "", ""
	return a == b
}

func previewLosses(fields []FieldFidelity) []LossCount {
	result := make([]LossCount, 0)
	for _, field := range fields {
		for _, code := range field.Losses {
			result = append(result, LossCount{Field: field.Field, Grade: field.Grade, Code: code, Count: 1})
		}
	}
	return combinePreviewLosses(result)
}

func combinePreviewLosses(values []LossCount) []LossCount {
	type key struct{ field, grade, code string }
	counts := make(map[key]int, len(values))
	for _, value := range values {
		counts[key{value.Field, value.Grade, value.Code}] += value.Count
	}
	result := make([]LossCount, 0, len(counts))
	for key, count := range counts {
		result = append(result, LossCount{Field: key.field, Grade: key.grade, Code: key.code, Count: count})
	}
	sort.Slice(result, func(i, j int) bool {
		a, b := result[i], result[j]
		if a.Field != b.Field {
			return a.Field < b.Field
		}
		if a.Grade != b.Grade {
			return a.Grade < b.Grade
		}
		return a.Code < b.Code
	})
	return result
}
