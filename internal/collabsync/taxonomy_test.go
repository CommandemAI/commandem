package collabsync

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestConversationTaxonomySeparatesDeliveryPaths(t *testing.T) {
	definitions := ConversationTaxonomy()
	if len(definitions) != 5 {
		t.Fatalf("definitions=%d, want 5", len(definitions))
	}

	seen := make(map[ConversationKind]bool, len(definitions))
	for _, definition := range definitions {
		if definition.SchemaVersion != ConversationSchemaVersion {
			t.Fatalf("%s schema=%d", definition.Kind, definition.SchemaVersion)
		}
		if seen[definition.Kind] {
			t.Fatalf("duplicate kind %q", definition.Kind)
		}
		seen[definition.Kind] = true
		if definition.Label == "" || definition.Audience == "" || definition.Persistence == "" || definition.Notifications == "" || definition.Failure == "" {
			t.Fatalf("incomplete definition: %+v", definition)
		}
	}

	chat, ok := ConversationDefinitionFor(ConversationAgentChat)
	if !ok || !chat.StartsAgent || !chat.ConsumesQuota || chat.ExternalWrite {
		t.Fatalf("chat semantics changed: %+v", chat)
	}
	comment, ok := ConversationDefinitionFor(ConversationLocalComment)
	if !ok || comment.StartsAgent || comment.ConsumesQuota || comment.ExternalWrite {
		t.Fatalf("local comment must not start or spend an agent turn: %+v", comment)
	}
	external, ok := ConversationDefinitionFor(ConversationExternalTrackerComment)
	if !ok || !external.ExternalWrite || external.Persistence == comment.Persistence {
		t.Fatalf("external comment must retain its distinct reviewed write path: %+v", external)
	}
	board, ok := ConversationDefinitionFor(ConversationBoardMessage)
	if !ok || !reflect.DeepEqual(board.TargetKinds, []TargetKind{TargetProject}) || board.Notifications != NotifyUnreadRecipient {
		t.Fatalf("board semantics changed: %+v", board)
	}
}

func TestConversationTaxonomyIsStableJSONAndCopied(t *testing.T) {
	first := ConversationTaxonomy()
	wantJSON, err := json.Marshal(first)
	if err != nil {
		t.Fatal(err)
	}
	var roundTrip []ConversationDefinition
	if err := json.Unmarshal(wantJSON, &roundTrip); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(roundTrip, first) {
		t.Fatalf("round trip changed taxonomy\n got: %#v\nwant: %#v", roundTrip, first)
	}

	first[0].TargetKinds[0] = TargetMission
	second := ConversationTaxonomy()
	if second[0].TargetKinds[0] != TargetProject {
		t.Fatal("caller mutated the canonical taxonomy")
	}
	if _, ok := ConversationDefinitionFor("unknown"); ok {
		t.Fatal("unknown kind unexpectedly resolved")
	}
}
