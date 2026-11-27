package contract

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/teamboard"
)

func TestTeamBoardVocabularyAndSecretScanner(t *testing.T) {
	var vocab struct {
		Levels []teamboard.Level `json:"team_board_share_levels"`
	}
	raw, err := os.ReadFile("../../contract/vocab.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &vocab); err != nil {
		t.Fatal(err)
	}
	if want := []teamboard.Level{teamboard.States, teamboard.Titles, teamboard.Refs}; !reflect.DeepEqual(vocab.Levels, want) {
		t.Fatalf("share-level vocabulary = %v, want %v", vocab.Levels, want)
	}

	// Split the fixture so it cannot be mistaken for a committed token.
	token := "ghp_" + strings.Repeat("a", 36)
	board, omitted, err := teamboard.Project(teamboard.Input{Missions: []teamboard.MissionInput{{
		ID: "m-fixture", Status: "now", Title: strings.Repeat("A", 120) + " " + token,
	}}}, teamboard.Options{Redact: secrets.Redact})
	if err != nil || len(board.Missions) != 1 || len(omitted) != 1 || board.Missions[0].Title != "" {
		t.Fatalf("expected scanner to drop the whole title and report the field, got %d omissions, %v", len(omitted), err)
	}
}
