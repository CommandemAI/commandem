package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/registry"
)

func TestWebLocalCommentsReadProjectionIsBoundedAndOmitsRevisionBodies(t *testing.T) {
	view := collabsync.ThreadView{Exists: true, Comments: make([]collabsync.CommentEntry, webLocalCommentReadLimit+3), Revisions: []collabsync.CommentRevision{{ID: "private-history", Body: "old body"}}}
	for i := range view.Comments {
		view.Comments[i].ID = fmt.Sprintf("comment-%03d", i)
	}
	w := httptest.NewRecorder()
	writeWebLocalComments(w, http.StatusOK, view, nil)
	var response webLocalCommentsResponse
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Total != webLocalCommentReadLimit+3 || !response.Truncated || len(response.LocalComments.Comments) != webLocalCommentReadLimit || response.LocalComments.Comments[0].ID != "comment-003" {
		t.Fatalf("bounded response = %+v", response)
	}
	if response.LocalComments.Revisions != nil || strings.Contains(w.Body.String(), "private-history") || strings.Contains(w.Body.String(), "old body") {
		t.Fatalf("revision history leaked into mobile projection: %s", w.Body.String())
	}
}

func TestWebLocalCommentsPairedWriteAndAuthenticatedRead(t *testing.T) {
	project := setupWebCommentProject(t)
	s := newTestWebServer(t)
	paired, _, err := mintDeviceToken("field phone")
	if err != nil {
		t.Fatal(err)
	}
	body := `{"kind":"mission","project_id":"Demo","object_id":"m-deadbeef","body":"field note"}`
	if got := webReq(t, s, http.MethodPost, "/api/comments", "test-web-token", body); got.Code != http.StatusForbidden {
		t.Fatalf("static-token write = %d, want 403: %s", got.Code, got.Body.String())
	}
	posted := webReq(t, s, http.MethodPost, "/api/comments", paired, body)
	if posted.Code != http.StatusCreated {
		t.Fatalf("paired write = %d: %s", posted.Code, posted.Body.String())
	}
	var response webLocalCommentsResponse
	if err := json.Unmarshal(posted.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.ConversationKind != string(collabsync.ConversationLocalComment) || response.Source != "local_store" {
		t.Fatalf("taxonomy = %+v", response)
	}
	if response.Posted == nil || response.Posted.Body != "field note" || response.Posted.Author.Kind != collabsync.AuthorHuman ||
		!strings.HasPrefix(response.Posted.Author.ID, "paired-device-") || response.Posted.Provenance.Origin != collabsync.OriginLocal {
		t.Fatalf("posted author/provenance = %+v", response.Posted)
	}
	if response.Total != 1 || response.Truncated || response.LocalComments.Revisions != nil {
		t.Fatalf("bounded current-entry projection = %+v", response)
	}
	if strings.Contains(posted.Body.String(), "field phone") {
		t.Fatal("personal device label leaked into durable thread response")
	}

	read := webReq(t, s, http.MethodGet,
		"/api/comments?kind=mission&project_id=Demo&object_id=m-deadbeef", "test-web-token", "")
	if read.Code != http.StatusOK || !strings.Contains(read.Body.String(), "field note") {
		t.Fatalf("authenticated read = %d: %s", read.Code, read.Body.String())
	}
	if info, err := os.Stat(filepath.Join(os.Getenv("COMMANDEM_HOME"), "collaboration.json")); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("local store mode = %v err=%v project=%s", info, err, project)
	}
}

func TestWebLocalCommentsRejectsOrphanedAndOversizeTargetsWithoutMutation(t *testing.T) {
	setupWebCommentProject(t)
	s := newTestWebServer(t)
	paired, _, err := mintDeviceToken("field phone")
	if err != nil {
		t.Fatal(err)
	}
	missing := webReq(t, s, http.MethodPost, "/api/comments", paired,
		`{"kind":"mission","project_id":"Demo","object_id":"m-11111111","body":"no"}`)
	if missing.Code != http.StatusBadRequest || !strings.Contains(missing.Body.String(), "target not found") {
		t.Fatalf("missing target = %d: %s", missing.Code, missing.Body.String())
	}
	tooLargeBody, _ := json.Marshal(webAddLocalCommentRequest{
		Kind: collabsync.TargetMission, ProjectID: "Demo", ObjectID: "m-deadbeef",
		Body: strings.Repeat("x", webLocalCommentBodyLimit+1),
	})
	tooLarge := webReq(t, s, http.MethodPost, "/api/comments", paired, string(tooLargeBody))
	if tooLarge.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize = %d: %s", tooLarge.Code, tooLarge.Body.String())
	}
	view, err := collabsync.DefaultNativeStore().ReadThread(collabsync.TargetRef{
		Kind: collabsync.TargetMission, ProjectID: "Demo", ObjectID: "m-deadbeef",
	})
	if err != nil || view.Exists || len(view.Comments) != 0 {
		t.Fatalf("rejected requests mutated store: view=%+v err=%v", view, err)
	}
}

func TestResolveWebCommentTargetCoversOnlyDurablePlanningObjects(t *testing.T) {
	setupWebCommentProject(t)
	for _, tc := range []struct {
		kind     collabsync.TargetKind
		objectID string
	}{
		{collabsync.TargetProject, "Demo"},
		{collabsync.TargetCampaign, "c-cafebabe"},
		{collabsync.TargetMission, "m-deadbeef"},
	} {
		target, err := resolveWebCommentTarget(tc.kind, "Demo", tc.objectID)
		if err != nil || target.Kind != tc.kind || target.ObjectID != tc.objectID || target.DisplayPath == "" {
			t.Errorf("resolve %s/%s = %+v err=%v", tc.kind, tc.objectID, target, err)
		}
	}
	for _, tc := range []struct {
		kind     collabsync.TargetKind
		objectID string
	}{
		{collabsync.TargetProject, "other"},
		{collabsync.TargetCampaign, "1"},
		{collabsync.TargetMission, "1"},
		{collabsync.TargetKind("agent_chat"), "m-deadbeef"},
	} {
		if _, err := resolveWebCommentTarget(tc.kind, "Demo", tc.objectID); err == nil {
			t.Errorf("unstable/non-comment target %s/%s resolved", tc.kind, tc.objectID)
		}
	}
}

func TestWebRoadmapAddsDurableCampaignTargetsWithoutBreakingMissionShape(t *testing.T) {
	setupWebCommentProject(t)
	w := webReq(t, newTestWebServer(t), http.MethodGet, "/api/roadmap", "test-web-token", "")
	if w.Code != http.StatusOK {
		t.Fatalf("roadmap = %d: %s", w.Code, w.Body.String())
	}
	var payload struct {
		Missions  []map[string]any `json:"missions"`
		Campaigns []map[string]any `json:"campaigns"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Missions) != 1 || payload.Missions[0]["id"] != "m-deadbeef" ||
		len(payload.Campaigns) != 1 || payload.Campaigns[0]["id"] != "c-cafebabe" {
		t.Fatalf("durable roadmap targets = %+v", payload)
	}
}

func setupWebCommentProject(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	project := filepath.Join(t.TempDir(), "project")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := "name = \"Demo\"\nworking_dir = \"" + project + "\"\n"
	if err := os.WriteFile(filepath.Join(project, registry.ManifestName), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	road := registry.Roadmap{
		Campaigns: []registry.Campaign{{Id: "c-cafebabe", Title: "Mobile", Status: "now"}},
		Missions:  []registry.Mission{{Id: "m-deadbeef", Title: "Comment parity", Status: "now", Campaign: "Mobile"}},
	}
	if err := registry.WriteRoadmap(project, road); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "Demo", WorkingDir: project}); err != nil {
		t.Fatal(err)
	}
	return project
}
