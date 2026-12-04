package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/safeerr"
)

const webLocalCommentBodyLimit = 4096
const webLocalCommentReadLimit = 100

// webLocalCommentsResponse names this conversation explicitly. Local Comments
// are durable Project/Campaign/Mission threads; they are not Board Messages or
// Agent Chat and never invoke a provider.
type webLocalCommentsResponse struct {
	ConversationKind string                   `json:"conversation_kind"`
	Source           string                   `json:"source"`
	LocalComments    collabsync.ThreadView    `json:"local_comments"`
	Posted           *collabsync.CommentEntry `json:"posted,omitempty"`
	Total            int                      `json:"total"`
	Truncated        bool                     `json:"truncated,omitempty"`
}

type webAddLocalCommentRequest struct {
	Kind      collabsync.TargetKind `json:"kind"`
	ProjectID string                `json:"project_id"`
	ObjectID  string                `json:"object_id"`
	Body      string                `json:"body"`
	ParentID  string                `json:"parent_id,omitempty"`
}

func (s *webServer) handleLocalComments(w http.ResponseWriter, r *http.Request) {
	target, err := resolveWebCommentTarget(
		collabsync.TargetKind(strings.TrimSpace(r.URL.Query().Get("kind"))),
		strings.TrimSpace(r.URL.Query().Get("project_id")),
		strings.TrimSpace(r.URL.Query().Get("object_id")),
	)
	if err != nil {
		webJSON(w, http.StatusBadRequest, map[string]string{"error": safeerr.Clean(err.Error(), "invalid comment target")})
		return
	}
	view, err := collabsync.DefaultNativeStore().ReadThread(target)
	if err != nil {
		webReadFailure(w, http.StatusInternalServerError, "read local comments", err)
		return
	}
	writeWebLocalComments(w, http.StatusOK, view, nil)
}

func (s *webServer) handleAddLocalComment(w http.ResponseWriter, r *http.Request) {
	// Local comment mutation is a paired-device capability. The legacy static
	// dashboard token remains read-compatible but cannot impersonate a mobile
	// author or write to collaboration state.
	token := bearerToken(r)
	if !s.devices.authenticate(token) {
		webJSON(w, http.StatusForbidden, map[string]string{"error": "paired device token required"})
		return
	}
	var req webAddLocalCommentRequest
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		webJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid local comment request"})
		return
	}
	req.Body = strings.TrimSpace(req.Body)
	if req.Body == "" {
		webJSON(w, http.StatusBadRequest, map[string]string{"error": "comment body is required"})
		return
	}
	if len([]byte(req.Body)) > webLocalCommentBodyLimit {
		webJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": fmt.Sprintf("comment body exceeds %d bytes", webLocalCommentBodyLimit)})
		return
	}
	target, err := resolveWebCommentTarget(req.Kind, strings.TrimSpace(req.ProjectID), strings.TrimSpace(req.ObjectID))
	if err != nil {
		webJSON(w, http.StatusBadRequest, map[string]string{"error": safeerr.Clean(err.Error(), "invalid comment target")})
		return
	}
	authorID := hashToken(token)
	if len(authorID) > 16 {
		authorID = authorID[:16]
	}
	posted, err := collabsync.DefaultNativeStore().AddComment(target, collabsync.CommentMutation{
		Body: req.Body, ParentID: strings.TrimSpace(req.ParentID),
		Author: collabsync.AuthorRef{
			Kind: collabsync.AuthorHuman, ID: "paired-device-" + authorID,
			DisplayName: "Paired device",
		},
		Visibility: collabsync.VisibilityProject,
	})
	if err != nil {
		message := "Could not save the comment. Reload the thread and try again."
		if errors.Is(err, collabsync.ErrInvalidReplyParent) {
			message = safeerr.Clean(collabsync.ErrInvalidReplyParent.Error(), "invalid reply parent")
		} else {
			logWebReadFailure("save local comment", err)
		}
		webJSON(w, http.StatusBadRequest, map[string]string{"error": message})
		return
	}
	view, err := collabsync.DefaultNativeStore().ReadThread(target)
	if err != nil {
		logWebReadFailure("reload local comments after saving", err)
		webJSON(w, http.StatusInternalServerError, map[string]string{"error": "The comment was saved. Reload the thread to see it."})
		return
	}
	writeWebLocalComments(w, http.StatusCreated, view, &posted)
}

func writeWebLocalComments(w http.ResponseWriter, status int, view collabsync.ThreadView, posted *collabsync.CommentEntry) {
	total := len(view.Comments)
	truncated := total > webLocalCommentReadLimit
	if truncated {
		view.Comments = append([]collabsync.CommentEntry(nil), view.Comments[total-webLocalCommentReadLimit:]...)
	}
	if view.Comments == nil {
		view.Comments = []collabsync.CommentEntry{}
	}
	// The mobile read model needs only current entries. Immutable revision bodies
	// stay in the local store rather than doubling private content on the wire.
	view.Revisions = nil
	webJSON(w, status, webLocalCommentsResponse{
		ConversationKind: string(collabsync.ConversationLocalComment),
		Source:           "local_store", LocalComments: view, Posted: posted,
		Total: total, Truncated: truncated,
	})
}

// resolveWebCommentTarget accepts durable identities only and re-resolves them
// against the current registry/manifest. A phone cannot create an orphaned or
// title/position-keyed thread by guessing a syntactically valid id.
func resolveWebCommentTarget(kind collabsync.TargetKind, projectID, objectID string) (collabsync.TargetRef, error) {
	if projectID == "" || objectID == "" {
		return collabsync.TargetRef{}, fmt.Errorf("kind, project_id, and object_id are required")
	}
	configs, err := registry.Load()
	if err != nil {
		return collabsync.TargetRef{}, fmt.Errorf("project registry unavailable")
	}
	var cfg *registry.ProjectConfig
	for i := range configs {
		if configs[i].Name == projectID {
			cfg = &configs[i]
			break
		}
	}
	if cfg == nil {
		return collabsync.TargetRef{}, fmt.Errorf("project target not found")
	}
	target := collabsync.TargetRef{Kind: kind, ProjectID: cfg.Name, ObjectID: objectID}
	switch kind {
	case collabsync.TargetProject:
		if objectID != cfg.Name {
			return collabsync.TargetRef{}, fmt.Errorf("project target object_id must equal project_id")
		}
		target.DisplayPath = cfg.Name
	case collabsync.TargetCampaign, collabsync.TargetMission:
		manifest, loadErr := registry.LoadManifest(cfg.WorkingDir)
		if loadErr != nil {
			return collabsync.TargetRef{}, fmt.Errorf("target roadmap unavailable")
		}
		found := false
		if kind == collabsync.TargetCampaign {
			for _, campaign := range manifest.Campaigns {
				if campaign.Id == objectID {
					target.DisplayPath, found = cfg.Name+" / "+campaign.Title, true
					break
				}
			}
		} else {
			for _, mission := range manifest.Missions {
				if mission.Id == objectID {
					target.DisplayPath, found = cfg.Name+" / "+mission.Title, true
					break
				}
			}
		}
		if !found {
			return collabsync.TargetRef{}, fmt.Errorf("durable %s target not found", kind)
		}
	default:
		return collabsync.TargetRef{}, fmt.Errorf("invalid target kind; Local Comments attach only to projects, Campaigns, or Missions")
	}
	if err := collabsync.ValidateStableTargetIdentity(target); err != nil {
		return collabsync.TargetRef{}, err
	}
	return target, nil
}
