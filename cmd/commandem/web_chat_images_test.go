package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/contract"
)

// Images in remote chat (client feature matrix, row "Images in chat"). Finding
// 2026-12-04: POST /api/chat takes a text message only. contract.ChatTurnRequest
// has no image field, the handler decodes plain JSON, so an `images` key a
// remote client sends is accepted and silently dropped, and the turn runs on
// the text alone. (The `images` field in chat_transport_authorship_test.go is
// the agent runner's stdin turn format, not this route.)
//
// This pins that fact. If an image field is added to the request, this fails
// until docs/client-feature-matrix.md is updated for web, iOS and Android; that
// is the point of it.

func chatRequestImageFields() []string {
	var found []string
	t := reflect.TypeOf(contract.ChatTurnRequest{})
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		tag := strings.Split(f.Tag.Get("json"), ",")[0]
		for _, word := range []string{"image", "attachment", "photo", "media"} {
			if strings.Contains(strings.ToLower(f.Name), word) || strings.Contains(strings.ToLower(tag), word) {
				found = append(found, f.Name)
				break
			}
		}
	}
	return found
}

func TestWebChatRequestHasNoImageFieldUntilTheMatrixIsUpdated(t *testing.T) {
	if got := chatRequestImageFields(); len(got) > 0 {
		t.Fatalf("contract.ChatTurnRequest gained an image field %v. Remote chat now accepts images: update the "+
			"\"Images in chat\" row of docs/client-feature-matrix.md for web, iOS and Android (and the matrix test "+
			"expectations here) in the same change.", got)
	}
}

// An `images` key from a remote client is accepted and dropped, never carried
// into the turn: decoding into the request and re-encoding it loses the key.
func TestWebChatDropsAnImagesKeyFromARemoteClient(t *testing.T) {
	body := `{"project":"p","message":"look at this","images":["QUJD"],"attachments":["x"]}`
	var req webChatRequest
	if err := json.Unmarshal([]byte(body), &req); err != nil {
		t.Fatalf("an unknown images key must not make the body invalid: %v", err)
	}
	if req.Message != "look at this" {
		t.Fatalf("the message must still decode, got %q", req.Message)
	}
	again, _ := json.Marshal(req)
	if strings.Contains(string(again), "QUJD") || strings.Contains(string(again), "images") {
		t.Fatalf("image data must not survive into the turn request: %s", again)
	}
}

// When the matrix doc exists, its web cell for images must agree with the
// request type: missing while the request has no image field.
func TestClientFeatureMatrixImagesRowAgreesWithTheRequest(t *testing.T) {
	path := filepath.Join("..", "..", "docs", "client-feature-matrix.md")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Skip("docs/client-feature-matrix.md is not in the tree yet; the pin above still guards the request")
	}
	var row string
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "| Images in chat") {
			row = line
		}
	}
	if row == "" {
		t.Fatal("docs/client-feature-matrix.md has no \"Images in chat\" row")
	}
	cells := strings.Split(row, "|")
	web := strings.TrimSpace(cells[len(cells)-2])
	if len(chatRequestImageFields()) == 0 && !strings.HasPrefix(web, "missing") {
		t.Fatalf("the request has no image field, so the web cell must say missing, got %q", web)
	}
}
