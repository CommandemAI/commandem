package platformimport

import "context"

// ExternalArchiveRecord is private imported content, not a publishable receipt
// or a native provider session. Origin, parser, source and fidelity metadata
// are retained declarations; reading does not qualify a vendor's export,
// activate a rule, execute transcript text or fetch attachment references.
// The fields mirror the existing immutable on-disk archive record.
type ExternalArchiveRecord struct {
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

// ArchiveItemRead contains one selected inert record and the operation whose
// proof currently matches it. OwnershipOperationID may precede OperationID for
// an already-present or duplicate item. This observation is not authorization
// for recovery, rollback or any later mutation.
type ArchiveItemRead struct {
	OperationID          string                `json:"operation_id"`
	Index                int                   `json:"index"`
	OwnershipOperationID string                `json:"ownership_operation_id"`
	Record               ExternalArchiveRecord `json:"record"`
}

// ReadOperationItem reads one generated destination selected by its strict
// operation intent. The existing importer lock and two-pass identity/hash
// checks precede decoding. Every refusal returns a zero result. Successful
// content is private data and remains distinct from native chat/resume.
func (s *ArchiveStore) ReadOperationItem(ctx context.Context, operationID string, index int) (ArchiveItemRead, error) {
	return s.readOperationItem(ctx, operationID, index, archiveInspectionHooks{})
}

func (s *ArchiveStore) readOperationItem(ctx context.Context, operationID string, index int, hooks archiveInspectionHooks) (ArchiveItemRead, error) {
	var zero ArchiveItemRead
	if index < 0 || index >= MaxEntries {
		return zero, storageError("index")
	}
	pass, err := s.stableArchiveOperation(ctx, operationID, index, hooks)
	if err != nil {
		return zero, err
	}
	selected := pass.result.Items[index]
	// R2 ownership omission target: removing only this predicate must let a
	// genuine physically changed or unproved target reach the read boundary.
	if selected.State != "owned_matching" {
		return zero, storageError("ownership")
	}
	payload := pass.files[pass.retainDestination].data
	record, err := decodeExternalArchiveRecord(payload, selected.ArchiveID)
	if err != nil {
		return zero, err
	}
	if ctx.Err() != nil {
		return zero, storageError("cancelled")
	}
	return ArchiveItemRead{OperationID: operationID, Index: index,
		OwnershipOperationID: selected.OwnershipOperationID, Record: record}, nil
}

func decodeExternalArchiveRecord(data []byte, expectedID string) (ExternalArchiveRecord, error) {
	var record ExternalArchiveRecord
	// R3 stored-schema omission target: skip this strict decoder and semantic
	// validator only in a compiled control, never in the production reader.
	if len(data) > MaxTotalBytes || decodeStorage(data, &record) != nil ||
		record.Format != "commandem.external-archive" || record.SchemaVersion != PreviewSchemaVersion ||
		record.Owner != ArchiveOwner || !hash.MatchString(expectedID) || record.ID != expectedID {
		return ExternalArchiveRecord{}, storageError("record")
	}
	artifact := Artifact{Format: Format, SchemaVersion: SchemaVersion,
		Origin: record.Origin, Parser: record.Parser,
		Conversations: []Conversation{}, Rules: []Rule{}}
	switch record.Kind {
	case "conversation":
		if record.Conversation == nil || record.Rule != nil || record.Conversation.ID != expectedID {
			return ExternalArchiveRecord{}, storageError("record")
		}
		artifact.Conversations = append(artifact.Conversations, *record.Conversation)
	case "rule":
		if record.Rule == nil || record.Conversation != nil || record.Rule.ID != expectedID {
			return ExternalArchiveRecord{}, storageError("record")
		}
		artifact.Rules = append(artifact.Rules, *record.Rule)
	default:
		return ExternalArchiveRecord{}, storageError("record")
	}
	if Validate(artifact) != nil {
		return ExternalArchiveRecord{}, storageError("record")
	}
	return record, nil
}
