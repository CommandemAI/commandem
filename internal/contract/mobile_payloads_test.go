package contract

import (
	"encoding/json"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// These are the named projections of existing handler payloads, not new HTTP
// behavior. Missing registrations on the old tree are feature-absence controls.
func TestCanonicalMobilePayloadContracts(t *testing.T) {
	registry := map[string]PayloadSpec{}
	for _, spec := range Payloads() {
		if _, duplicate := registry[spec.ID]; duplicate {
			t.Fatalf("duplicate payload ID %s", spec.ID)
		}
		registry[spec.ID] = spec
	}
	for _, tc := range []struct {
		id, name, required, sample string
	}{
		{"approval_decision_request", "ApprovalDecisionRequest", "decision,id", `{"id":"fixture","decision":"allow","reason":"fixture","scope":"session","source":"mobile"}`},
		{"approval_decision_response", "ApprovalDecisionResponse", "decision,id,ok", `{"ok":true,"id":"fixture","decision":"allow"}`},
		{"chat_decision_request", "ChatDecisionRequest", "confirm_id,decision,key", `{"key":"fixture-turn","confirm_id":"fixture-confirm","decision":"allow","reason":"fixture","scope":"session","pattern":"legacy","source":"mobile"}`},
		{"chat_options", "ChatOptionsResponse", "providers", `{"providers":[{"id":"local","label":"Local","models":["default"],"efforts":["default"],"default_model":"default","default_effort":"default"}]}`},
		{"chat_turn_request", "ChatTurnRequest", "agent,effort,idempotency_key,message,mode,model,project,resume", `{"project":"fixture","agent":"local","resume":"","message":"fixture","mode":"default","model":"default","effort":"default","idempotency_key":"fixture-turn","approve":true,"steering":true,"privacy_ack":true,"incognito":true,"privacy_mode":"incognito"}`},
		{"dispatch_request", "DispatchRequest", "action,project", `{"action":"enqueue","project":"fixture","flags":{"task":"fixture"}}`},
		{"pair_response", "PairResponse", "allow_dispatch,name,scope,token", `{"token":"synthetic-token","name":"fixture-device","scope":"read","allow_dispatch":true}`},
	} {
		t.Run(tc.id, func(t *testing.T) {
			spec, present := registry[tc.id]
			if !present || spec.Type.Name() != tc.name {
				t.Fatalf("missing canonical %s type registration for %s", tc.name, tc.id)
			}
			raw, err := GenerateSchema(spec)
			if err != nil {
				t.Fatal(err)
			}
			var schema map[string]any
			if err := json.Unmarshal(raw, &schema); err != nil {
				t.Fatal(err)
			}
			var required []string
			for _, value := range schema["required"].([]any) {
				required = append(required, value.(string))
			}
			sort.Strings(required)
			if strings.Join(required, ",") != tc.required {
				t.Fatalf("required wire fields changed: got %v, expected %s", required, tc.required)
			}
			var instance map[string]any
			if err := json.Unmarshal([]byte(tc.sample), &instance); err != nil {
				t.Fatal(err)
			}
			if err := validateJSONSchema(instance, schema); err != nil {
				t.Fatalf("handler-shaped payload failed schema: %v", err)
			}
			// The new Go type must retain all existing optional request data,
			// including privacy and steering fields absent from older clients.
			value := reflect.New(spec.Type)
			if err := json.Unmarshal([]byte(tc.sample), value.Interface()); err != nil {
				t.Fatal(err)
			}
			encoded, err := json.Marshal(value.Interface())
			if err != nil {
				t.Fatal(err)
			}
			var roundTrip map[string]any
			if err := json.Unmarshal(encoded, &roundTrip); err != nil || !reflect.DeepEqual(instance, roundTrip) {
				t.Fatal("named payload lost an existing handler wire field")
			}
			first := required[0]
			original := instance[first]
			delete(instance, first)
			if err := validateJSONSchema(instance, schema); err == nil {
				t.Fatal("missing required field passed schema")
			}
			instance[first] = map[string]any{"wrong": original}
			if err := validateJSONSchema(instance, schema); err == nil {
				t.Fatal("wrongly typed required field passed schema")
			}
		})
	}
	for id, name := range map[string]string{"dispatch": "DispatchResponse", "chat_sessions": "SessionsResponse", "chat_session_messages": "SessionMessagesResponse", "pair_devices": "PairDevicesResponse", "roadmap": "RoadmapResponse"} {
		if spec, ok := registry[id]; !ok || spec.Type.Name() != name {
			t.Fatalf("canonical shared ID/type replaced: %s/%s", id, name)
		}
	}
	for _, forkedID := range []string{"sessions", "session", "dispatch_response"} {
		if _, exists := registry[forkedID]; exists {
			t.Fatalf("forked Android contract ID replaced canonical registry: %s", forkedID)
		}
	}
}
