package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
)

// The poll request selects an account, project, binding set and budget. Typed
// Unmarshal alone lets later duplicate/case-aliased members replace that choice.
// Keep this fixed envelope admission local; other Planning Sync inputs and the
// preview owner's semantic validation retain their existing contracts.
func decodeMissionPollInput(path string) (missionPollRequest, error) {
	invalid := errors.New("invalid Mission polling request")
	var reader io.Reader = os.Stdin
	if path != "-" {
		file, err := os.Open(path)
		if err != nil {
			return missionPollRequest{}, invalid
		}
		defer file.Close()
		reader = file
	}
	raw, err := io.ReadAll(io.LimitReader(reader, planningSyncInputLimit+1))
	if err != nil || len(raw) > planningSyncInputLimit {
		return missionPollRequest{}, invalid
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	start, err := decoder.Token()
	if err != nil || start != json.Delim('{') {
		return missionPollRequest{}, invalid
	}
	allowed := map[string]bool{
		"schema_version": true, "local_project": true, "binding_ids": true,
		"expected_github_login": true, "limit": true,
	}
	seen := make(map[string]bool, len(allowed))
	for decoder.More() {
		token, err := decoder.Token()
		member, ok := token.(string)
		if err != nil || !ok || !allowed[member] || seen[member] {
			return missionPollRequest{}, invalid
		}
		seen[member] = true
		var value json.RawMessage
		if decoder.Decode(&value) != nil || bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return missionPollRequest{}, invalid
		}
		if member == "binding_ids" {
			var entries []json.RawMessage
			if json.Unmarshal(value, &entries) != nil {
				return missionPollRequest{}, invalid
			}
			// Validate the complete array's types, not just the selected prefix.
			// Unmarshal otherwise turns a null string entry into an empty ID.
			for _, entry := range entries {
				var id string
				if bytes.Equal(bytes.TrimSpace(entry), []byte("null")) || json.Unmarshal(entry, &id) != nil {
					return missionPollRequest{}, invalid
				}
			}
		}
	}
	end, err := decoder.Token()
	if err != nil || end != json.Delim('}') {
		return missionPollRequest{}, invalid
	}
	if _, err := decoder.Token(); err != io.EOF {
		return missionPollRequest{}, invalid
	}
	for _, member := range []string{"schema_version", "local_project", "binding_ids", "expected_github_login"} {
		if !seen[member] {
			return missionPollRequest{}, invalid
		}
	}
	var request missionPollRequest
	if json.Unmarshal(raw, &request) != nil {
		return missionPollRequest{}, invalid
	}
	return request, nil
}
