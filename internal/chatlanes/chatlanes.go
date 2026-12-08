// Package chatlanes reads the desktop chat-process ledger as stored evidence.
// It does not inspect processes, infer liveness, route messages or write state.
package chatlanes

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/announce"
)

const (
	SchemaVersion   = 1
	MaxFileBytes    = 4 << 20
	MaxRows         = 4096
	MaxPreviewRunes = 240
	SourceAvailable = "available"
	SourceMissing   = "missing"
	SourceInvalid   = "invalid"
)

// Observed lane states shared with the Swift writer. These constants are
// pinned against contract/vocab.json; missing metadata remains unknown.
const (
	StateBusy             = "busy"
	StateIdle             = "idle"
	StateAwaitingApproval = "awaiting-approval"
)

type Snapshot struct {
	SchemaVersion int       `json:"schema_version"`
	SourceStatus  string    `json:"source_status"`
	Lanes         []Entry   `json:"lanes"`
	Warnings      []Warning `json:"warnings"`
	Limits        []string  `json:"limits"`
}

// Entry retains the legacy key spellings. Pointers distinguish an unknown
// value from an observed empty string or zero; no missing field is inferred.
type Entry struct {
	PID           *int64  `json:"pid"`
	Lstart        *string `json:"lstart"`
	Project       *string `json:"project"`
	Agent         *string `json:"agent"`
	OwnerPID      *int64  `json:"ownerPid"`
	OwnerLstart   *string `json:"ownerLstart"`
	PreferenceKey *string `json:"preferenceKey"`
	Address       *string `json:"address"`
	SessionID     *string `json:"session_id"`
	State         string  `json:"state"`
	LastTurnEnd   *string `json:"last_turn_end"`
	Preview       *string `json:"preview"`
	// Account is the provider account the chat was started on, as the app
	// recorded it. A ledger written before the field existed leaves it null:
	// unknown is never read as the default account.
	Account      *string `json:"account"`
	Mode         *string `json:"mode,omitempty"`
	Autonomy     *string `json:"autonomy,omitempty"`
	Preset       *string `json:"preset,omitempty"`
	PresetEdited *bool   `json:"preset_edited,omitempty"`
	YOLO         *bool   `json:"yolo,omitempty"`
	// Names is projected by the CLI from its separate trusted name registry.
	// Read never accepts an input ledger's names field as authority.
	Names []string `json:"names,omitempty"`
	// LaneName is the lane's current (non-alias) name; Names also lists the
	// retired aliases that still route. Workbench and WorkbenchSlot say the
	// lane runs in a registered workbench (`@<project>-wb-<slot>`). All three
	// are projected by the CLI and added without changing any older field.
	LaneName      string `json:"lane_name,omitempty"`
	Workbench     bool   `json:"workbench,omitempty"`
	WorkbenchSlot string `json:"workbench_slot,omitempty"`
	// Live is projected by the CLI at display time from a pid plus start
	// time check; Read never sets it, and the stored ledger is never edited.
	// Absent means not checked (no recorded pid).
	Live *bool `json:"live,omitempty"`
}

// Warning contains only a zero-based source index and fixed field/code names.
// Neither raw input values, unknown keys nor filesystem paths are diagnostics.
type Warning struct {
	Index *int   `json:"index"`
	Field string `json:"field"`
	Code  string `json:"code"`
}

func emptySnapshot() Snapshot {
	return Snapshot{
		SchemaVersion: SchemaVersion, SourceStatus: SourceInvalid,
		Lanes: []Entry{}, Warnings: []Warning{},
		Limits: []string{
			"Ledger snapshot only; process liveness and delivery reachability are not verified.",
			"Missing metadata is unknown; busy or idle state is never inferred.",
			"Addresses may expire; ledger entries do not authorize routing, adoption or cleanup.",
		},
	}
}

// Read reads only the supplied path. Missing is a distinct, non-error source
// status. Read/shape/limit failures are invalid with sanitized fixed errors;
// wrong-typed rows or known fields retain valid siblings and return warnings.
func Read(path string) (Snapshot, error) {
	result := emptySnapshot()
	if path == "" {
		return result, errors.New("chat lane ledger path is unavailable")
	}
	// Refuse ordinary existing special files before Open, which could otherwise
	// block on a FIFO. Descriptor Stat and the read limit also check the file
	// actually opened. This is not an OS-level open deadline or race guarantee.
	info, err := os.Stat(path)
	if os.IsNotExist(err) {
		result.SourceStatus = SourceMissing
		return result, nil
	}
	if err != nil {
		return result, errors.New("chat lane ledger cannot be inspected")
	}
	if !info.Mode().IsRegular() {
		return result, errors.New("chat lane ledger is not a regular file")
	}
	if info.Size() > MaxFileBytes {
		return result, errors.New("chat lane ledger exceeds the 4 MiB read limit")
	}
	file, err := os.Open(path)
	if os.IsNotExist(err) {
		result.SourceStatus = SourceMissing
		return result, nil
	}
	if err != nil {
		return result, errors.New("chat lane ledger cannot be read")
	}
	defer file.Close()
	info, err = file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return result, errors.New("chat lane ledger is not a readable regular file")
	}
	if info.Size() > MaxFileBytes {
		return result, errors.New("chat lane ledger exceeds the 4 MiB read limit")
	}
	data, err := io.ReadAll(io.LimitReader(file, MaxFileBytes+1))
	if err != nil {
		return result, errors.New("chat lane ledger cannot be read")
	}
	if len(data) > MaxFileBytes {
		return result, errors.New("chat lane ledger exceeds the 4 MiB read limit")
	}
	rows, err := decodeRows(data)
	if err != nil {
		return result, err
	}
	result.SourceStatus = SourceAvailable
	for index, raw := range rows {
		raw = bytes.TrimSpace(raw)
		var fields map[string]json.RawMessage
		if len(raw) == 0 || raw[0] != '{' || json.Unmarshal(raw, &fields) != nil || fields == nil {
			result.warn(index, "", "invalid_row")
			continue
		}
		entry := Entry{State: "unknown"}
		entry.PID = result.integer(fields, index, "pid")
		entry.Lstart = result.text(fields, index, "lstart")
		entry.Project = result.text(fields, index, "project")
		entry.Agent = result.text(fields, index, "agent")
		entry.OwnerPID = result.integer(fields, index, "ownerPid")
		entry.OwnerLstart = result.text(fields, index, "ownerLstart")
		entry.PreferenceKey = result.text(fields, index, "preferenceKey")
		entry.Address = result.text(fields, index, "address")
		if entry.Address != nil && !announce.ValidLaneAddress(*entry.Address) {
			result.warn(index, "address", "invalid_value")
			entry.Address = nil
		}
		entry.SessionID = result.text(fields, index, "session_id")
		entry.Mode = result.text(fields, index, "mode")
		entry.Autonomy = result.text(fields, index, "autonomy")
		entry.Preset = result.text(fields, index, "preset")
		entry.PresetEdited = result.boolean(fields, index, "preset_edited")
		entry.YOLO = result.boolean(fields, index, "yolo")

		if state := result.text(fields, index, "state"); state != nil {
			switch *state {
			case StateBusy, StateIdle, StateAwaitingApproval:
				entry.State = *state
			default:
				result.warn(index, "state", "invalid_value")
			}
		}
		entry.LastTurnEnd = result.text(fields, index, "last_turn_end")
		if entry.LastTurnEnd != nil {
			if _, err := time.Parse(time.RFC3339, *entry.LastTurnEnd); err != nil {
				result.warn(index, "last_turn_end", "invalid_value")
				entry.LastTurnEnd = nil
			}
		}
		entry.Preview = result.text(fields, index, "preview")
		if entry.Preview != nil {
			value := strings.TrimSpace(strings.Map(func(r rune) rune {
				if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.IsSpace(r) {
					return ' '
				}
				return r
			}, *entry.Preview))
			if value != *entry.Preview {
				result.warn(index, "preview", "sanitized")
			}
			if runes := []rune(value); len(runes) > MaxPreviewRunes {
				value = string(runes[:MaxPreviewRunes])
				result.warn(index, "preview", "truncated")
			}
			entry.Preview = &value
		}
		entry.Account = result.text(fields, index, "account")
		if entry.Account != nil && !openText(*entry.Account, 128, false) {
			result.warn(index, "account", "invalid_value")
			entry.Account = nil
		}
		result.Lanes = append(result.Lanes, entry)
	}
	return result, nil
}

func decodeRows(data []byte) ([]json.RawMessage, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	start, err := decoder.Token()
	if err != nil || start != json.Delim('[') {
		return nil, errors.New("chat lane ledger must be a JSON array")
	}
	rows := make([]json.RawMessage, 0)
	for decoder.More() {
		if len(rows) == MaxRows {
			return nil, errors.New("chat lane ledger exceeds the 4096 row limit")
		}
		var row json.RawMessage
		if err := decoder.Decode(&row); err != nil {
			return nil, errors.New("chat lane ledger contains invalid JSON")
		}
		rows = append(rows, row)
	}
	if end, err := decoder.Token(); err != nil || end != json.Delim(']') {
		return nil, errors.New("chat lane ledger contains invalid JSON")
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); err != io.EOF {
		return nil, errors.New("chat lane ledger contains trailing or invalid JSON")
	}
	return rows, nil
}

func (s *Snapshot) warn(index int, field, code string) {
	s.Warnings = append(s.Warnings, Warning{Index: &index, Field: field, Code: code})
}

func rawValue(fields map[string]json.RawMessage, field string) (json.RawMessage, bool) {
	raw, present := fields[field]
	raw = bytes.TrimSpace(raw)
	return raw, present && !bytes.Equal(raw, []byte("null"))
}

func (s *Snapshot) text(fields map[string]json.RawMessage, index int, field string) *string {
	raw, present := rawValue(fields, field)
	if !present {
		return nil
	}
	if len(raw) == 0 || raw[0] != '"' {
		s.warn(index, field, "invalid_type")
		return nil
	}
	var value string
	if !utf8.Valid(raw) || json.Unmarshal(raw, &value) != nil {
		s.warn(index, field, "invalid_value")
		return nil
	}
	return &value
}

func (s *Snapshot) integer(fields map[string]json.RawMessage, index int, field string) *int64 {
	raw, present := rawValue(fields, field)
	if !present {
		return nil
	}
	if len(raw) == 0 || (raw[0] != '-' && (raw[0] < '0' || raw[0] > '9')) {
		s.warn(index, field, "invalid_type")
		return nil
	}
	var value int64
	if json.Unmarshal(raw, &value) != nil {
		s.warn(index, field, "invalid_value")
		return nil
	}
	return &value
}

func (s *Snapshot) boolean(fields map[string]json.RawMessage, index int, field string) *bool {
	raw, ok := rawValue(fields, field)
	if !ok {
		return nil
	}
	var value *bool
	if err := json.Unmarshal(raw, &value); err != nil {
		s.warn(index, field, "invalid_type")
		return nil
	}
	return value
}
