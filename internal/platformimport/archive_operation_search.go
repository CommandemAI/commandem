package platformimport

import (
	"context"
	"strings"
	"unicode/utf8"
)

// MaxArchiveSearchQueryBytes bounds one literal UTF-8 query. Queries are never
// reflected in search results, diagnostics or durable archive state.
const MaxArchiveSearchQueryBytes = 512

// ArchiveOperationSearch contains private locators from one stable selected
// operation. A match discloses text presence, even though no snippets are output.
type ArchiveOperationSearch struct {
	OperationID string               `json:"operation_id"`
	Matches     []ArchiveSearchMatch `json:"matches"`
	Summary     ArchiveSearchSummary `json:"summary"`
}

type ArchiveSearchSummary struct {
	TotalItems        int `json:"total_items"`
	SearchedItems     int `json:"searched_items"`
	SkippedAbsent     int `json:"skipped_absent"`
	SkippedUnverified int `json:"skipped_unverified"`
	MatchedItems      int `json:"matched_items"`
}

// ArchiveSearchMatch identifies an exact readable external item. Platform,
// parser and fidelity are retained declarations, not export certification.
// Source paths, account labels, titles, bodies and references are not returned.
type ArchiveSearchMatch struct {
	Index                int             `json:"index"`
	ArchiveID            string          `json:"archive_id"`
	OwnershipOperationID string          `json:"ownership_operation_id"`
	Platform             string          `json:"platform"`
	Parser               Parser          `json:"parser"`
	Kind                 string          `json:"kind"`
	Representation       string          `json:"representation,omitempty"`
	Fidelity             []FieldFidelity `json:"fidelity"`
}

// ValidArchiveSearchQuery is pure admission shared with the CLI. Matching uses
// the exact UTF-8 bytes: no normalization, folding or cross-field joining.
func ValidArchiveSearchQuery(query string) bool {
	return len(query) > 0 && len(query) <= MaxArchiveSearchQueryBytes && utf8.ValidString(query)
}

// SearchOperation searches only currently proof-owned strict external records
// from an explicitly selected operation. The existing lock and two-pass reader
// certify the observation interval, not freshness or authority after return.
// Every error returns a zero object, including corruption on a nonmatching row.
func (s *ArchiveStore) SearchOperation(ctx context.Context, operationID, query string) (ArchiveOperationSearch, error) {
	return s.searchOperation(ctx, operationID, query, archiveInspectionHooks{})
}

func (s *ArchiveStore) searchOperation(ctx context.Context, operationID, query string, hooks archiveInspectionHooks) (ArchiveOperationSearch, error) {
	var zero ArchiveOperationSearch
	if !ValidArchiveSearchQuery(query) {
		return zero, storageError("query")
	}
	pass, err := s.stableArchiveOperation(ctx, operationID, archiveRetainAllPayloads, hooks)
	if err != nil {
		return zero, err
	}
	result := ArchiveOperationSearch{OperationID: operationID, Matches: make([]ArchiveSearchMatch, 0),
		Summary: ArchiveSearchSummary{TotalItems: len(pass.result.Items)}}
	intent := pass.intents[operationID]
	type decodedSearchRecord struct {
		record   ExternalArchiveRecord
		contains bool
	}
	// Aliases retain their selected indices but cannot multiply strict decoding
	// or text scans of the same bounded generated payload.
	decoded := make(map[string]decodedSearchRecord)
	for _, item := range pass.result.Items {
		if ctx.Err() != nil {
			return zero, storageError("cancelled")
		}
		// S2 ownership-filter omission target: search an unverified present
		// payload only in a compiled control; the replaced-inode hit must fail.
		switch item.State {
		case "absent":
			result.Summary.SkippedAbsent++
			continue
		case "unverified_present":
			result.Summary.SkippedUnverified++
			continue
		case "owned_matching":
		default:
			return zero, storageError("ownership")
		}
		destination := intent.Items[item.Index].Destination
		cached, known := decoded[destination]
		if !known {
			record, err := decodeExternalArchiveRecord(pass.files[destination].data, item.ArchiveID)
			if err != nil {
				return zero, err
			}
			cached = decodedSearchRecord{record: record, contains: archiveRecordContains(record, query)}
			decoded[destination] = cached
		}
		result.Summary.SearchedItems++
		if !cached.contains {
			continue
		}
		record := cached.record
		match := ArchiveSearchMatch{Index: item.Index, ArchiveID: item.ArchiveID,
			OwnershipOperationID: item.OwnershipOperationID, Platform: record.Origin.Platform,
			Parser: record.Parser, Kind: record.Kind}
		if record.Conversation != nil {
			match.Representation, match.Fidelity = record.Conversation.Representation, detachedSearchFidelity(record.Conversation.Fidelity)
		} else {
			match.Fidelity = detachedSearchFidelity(record.Rule.Fidelity)
		}
		result.Matches = append(result.Matches, match)
	}
	if ctx.Err() != nil {
		return zero, storageError("cancelled")
	}
	result.Summary.MatchedItems = len(result.Matches)
	return result, nil
}

func detachedSearchFidelity(source []FieldFidelity) []FieldFidelity {
	result := make([]FieldFidelity, len(source))
	for index, field := range source {
		result[index] = field
		result[index].Losses = append([]string{}, field.Losses...)
	}
	return result
}

func archiveRecordContains(record ExternalArchiveRecord, query string) bool {
	if record.Conversation != nil {
		if record.Conversation.Representation == "document" {
			return strings.Contains(record.Conversation.Document, query)
		}
		for _, turn := range record.Conversation.Turns {
			if strings.Contains(turn.Text, query) {
				return true
			}
		}
		return false
	}
	return record.Rule != nil && strings.Contains(record.Rule.Content, query)
}
