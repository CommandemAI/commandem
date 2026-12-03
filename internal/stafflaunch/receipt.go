// Package stafflaunch reads private receipts produced by an app chat launch.
package stafflaunch

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/chatlanes"
)

const maxReceiptBytes = 8192

// ExpectedLaunch comes from the existing trusted launch intent. No values
// supplied by the receipt may stand in for that intent's scope or authority.
type ExpectedLaunch struct {
	IntentID           string
	Project            string
	LaneKey            string
	Role               string
	AuthorizingLaneKey string
}

type Receipt struct {
	SchemaVersion      int    `json:"schema_version"`
	IntentID           string `json:"intent_id"`
	LaneKey            string `json:"lane_key"`
	Role               string `json:"role"`
	AuthorizingLaneKey string `json:"authorizing_lane_key"`
	PID                int32  `json:"pid"`
	ProcessBirth       string `json:"process_birth"`
}

// ReadReceipt reads only the named receipt in the canonical support subdir and
// validates it against an independently observed live chat process. The caller
// remains responsible for checking expiry and consuming the intent under lock.
func ReadReceipt(supportDir string, expected ExpectedLaunch, observed chatlanes.Snapshot, live func(int, string) bool) (Receipt, error) {
	if !intentID.MatchString(expected.IntentID) || expected.Project == "" || expected.LaneKey == "" || expected.Role == "" || expected.AuthorizingLaneKey == "" {
		return Receipt{}, fmt.Errorf("invalid expected staff launch")
	}
	raw, err := readPrivateReceipt(supportDir, expected.IntentID+".json")
	if err != nil {
		return Receipt{}, err
	}
	receipt, err := decodeReceipt(raw)
	if err != nil {
		return Receipt{}, err
	}
	if receipt.IntentID != expected.IntentID || receipt.LaneKey != expected.LaneKey ||
		receipt.Role != expected.Role || receipt.AuthorizingLaneKey != expected.AuthorizingLaneKey {
		return Receipt{}, fmt.Errorf("staff launch receipt does not match the intent")
	}
	if observed.SourceStatus != chatlanes.SourceAvailable || len(observed.Warnings) != 0 || live == nil {
		return Receipt{}, fmt.Errorf("staff launch ledger evidence is unavailable")
	}
	var exact *chatlanes.Entry
	for i := range observed.Lanes {
		entry := &observed.Lanes[i]
		if entry.Project == nil || *entry.Project != expected.Project || entry.PreferenceKey == nil || *entry.PreferenceKey != expected.LaneKey {
			continue
		}
		if exact != nil {
			return Receipt{}, fmt.Errorf("staff launch ledger evidence is ambiguous")
		}
		exact = entry
	}
	if exact == nil || exact.PID == nil || *exact.PID != int64(receipt.PID) ||
		exact.Lstart == nil || normalizedBirth(*exact.Lstart) != normalizedBirth(receipt.ProcessBirth) ||
		!live(int(receipt.PID), normalizedBirth(receipt.ProcessBirth)) {
		return Receipt{}, fmt.Errorf("staff launch receipt does not match a live chat proxy")
	}
	return receipt, nil
}

func normalizedBirth(value string) string {
	return strings.Join(strings.Fields(value), " ")
}

func decodeReceipt(raw []byte) (Receipt, error) {
	var receipt Receipt
	invalid := fmt.Errorf("invalid staff launch receipt")
	if !utf8.Valid(raw) {
		return receipt, invalid
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	token, err := dec.Token()
	if err != nil || token != json.Delim('{') {
		return receipt, invalid
	}
	fields := map[string]any{
		"schema_version":       &receipt.SchemaVersion,
		"intent_id":            &receipt.IntentID,
		"lane_key":             &receipt.LaneKey,
		"role":                 &receipt.Role,
		"authorizing_lane_key": &receipt.AuthorizingLaneKey,
		"pid":                  &receipt.PID,
		"process_birth":        &receipt.ProcessBirth,
	}
	seen := make(map[string]bool)
	for dec.More() {
		key, err := dec.Token()
		name, ok := key.(string)
		if err != nil || !ok || seen[name] {
			return receipt, invalid
		}
		seen[name] = true
		if target := fields[name]; target != nil {
			if dec.Decode(target) != nil {
				return receipt, invalid
			}
			delete(fields, name)
		} else {
			var ignored json.RawMessage
			if dec.Decode(&ignored) != nil {
				return receipt, invalid
			}
		}
	}
	if token, err := dec.Token(); err != nil || token != json.Delim('}') {
		return receipt, invalid
	}
	if _, err := dec.Token(); err != io.EOF || len(fields) != 0 ||
		receipt.SchemaVersion != SchemaVersion || !intentID.MatchString(receipt.IntentID) ||
		receipt.LaneKey == "" || receipt.Role == "" || receipt.PID <= 0 || normalizedBirth(receipt.ProcessBirth) == "" {
		return receipt, invalid
	}
	return receipt, nil
}
