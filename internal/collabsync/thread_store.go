package collabsync

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// ErrInvalidReplyParent identifies a reply target that is no longer usable.
var ErrInvalidReplyParent = errors.New("reply parent is missing, deleted, or belongs to another thread")

var durableRoadmapObjectID = regexp.MustCompile(`^[cm]-[0-9a-f]{8}$`)

// ThreadView is the complete local read model for one canonical target. A
// missing thread is an ordinary empty state; reading never creates state.
type ThreadView struct {
	Exists    bool              `json:"exists"`
	Thread    CommentThread     `json:"thread"`
	Comments  []CommentEntry    `json:"comments"`
	Revisions []CommentRevision `json:"revisions,omitempty"`
	Recovery  LoadReport        `json:"recovery,omitempty"`
}

// ThreadCount is the compact, content-free projection used by list and board
// surfaces. Counts exclude tombstones while retaining the target's durable
// identity, so a renamed or reordered roadmap item keeps the same badge.
type ThreadCount struct {
	Target TargetRef `json:"target"`
	Count  int       `json:"count"`
}

type CommentMutation struct {
	Body       string
	ParentID   string
	Author     AuthorRef
	Visibility Visibility
}

// StableThreadID binds a thread to identity fields only. DisplayPath remains
// mutable presentation metadata and cannot redirect a thread.
func StableThreadID(target TargetRef) (string, error) {
	if err := validateTarget(target); err != nil {
		return "", err
	}
	return stableID("thread", "native/"+string(target.Kind)+"/"+target.ProjectID+"/"+target.ObjectID), nil
}

// ValidateStableTargetIdentity applies the native product's stronger identity
// rule. Legacy migration may retain older derived IDs, but new writes cannot
// create another position- or title-keyed thread.
func ValidateStableTargetIdentity(target TargetRef) error {
	if err := validateTarget(target); err != nil {
		return err
	}
	switch target.Kind {
	case TargetProject:
		if target.ObjectID != target.ProjectID {
			return fmt.Errorf("project target object id must equal its stable project id")
		}
	case TargetCampaign, TargetMission:
		if !durableRoadmapObjectID.MatchString(target.ObjectID) ||
			(target.Kind == TargetCampaign && !strings.HasPrefix(target.ObjectID, "c-")) ||
			(target.Kind == TargetMission && !strings.HasPrefix(target.ObjectID, "m-")) {
			return fmt.Errorf("%s target requires its durable %s-xxxxxxxx id", target.Kind, string(target.Kind)[:1])
		}
	}
	return nil
}

func (s *NativeStore) ReadThread(target TargetRef) (ThreadView, error) {
	if err := ValidateStableTargetIdentity(target); err != nil {
		return ThreadView{}, err
	}
	threadID, _ := StableThreadID(target)
	state, recovery, err := s.Load()
	if err != nil {
		return ThreadView{}, err
	}
	view := ThreadView{Thread: CommentThread{ID: threadID, Target: target, Visibility: VisibilityProject}, Recovery: recovery}
	for _, thread := range state.Threads {
		if thread.ID == threadID {
			view.Exists = true
			view.Thread = thread
			break
		}
	}
	for _, comment := range state.Comments {
		if comment.ThreadID == threadID {
			view.Comments = append(view.Comments, comment)
		}
	}
	commentIDs := make(map[string]bool, len(view.Comments))
	for _, comment := range view.Comments {
		commentIDs[comment.ID] = true
	}
	for _, revision := range state.CommentRevisions {
		if commentIDs[revision.CommentID] {
			view.Revisions = append(view.Revisions, revision)
		}
	}
	return view, nil
}

// ThreadCounts returns every canonical Project/Campaign/Mission thread for one
// project in deterministic target order. It performs one store load for an
// entire Roadmap/Plan paint and never returns comment bodies.
func (s *NativeStore) ThreadCounts(projectID string) ([]ThreadCount, LoadReport, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, LoadReport{}, fmt.Errorf("project id is required")
	}
	all, recovery, err := s.ThreadCountsAll()
	if err != nil {
		return nil, recovery, err
	}
	result := all[:0]
	for _, count := range all {
		if count.Target.ProjectID == projectID {
			result = append(result, count)
		}
	}
	return result, recovery, nil
}

// ThreadCountsAll returns one content-free projection for the whole native
// collaboration store. Cross-project surfaces use it to avoid one store load
// per project while retaining the exact stable target identities.
func (s *NativeStore) ThreadCountsAll() ([]ThreadCount, LoadReport, error) {
	state, recovery, err := s.Load()
	if err != nil {
		return nil, recovery, err
	}
	counts := make(map[string]int)
	targets := make(map[string]TargetRef)
	for _, thread := range state.Threads {
		if err := ValidateStableTargetIdentity(thread.Target); err != nil {
			return nil, recovery, fmt.Errorf("thread %q: %w", thread.ID, err)
		}
		targets[thread.ID] = thread.Target
	}
	for _, comment := range state.Comments {
		if comment.Tombstone {
			continue
		}
		if _, ok := targets[comment.ThreadID]; ok {
			counts[comment.ThreadID]++
		}
	}
	result := make([]ThreadCount, 0, len(targets))
	for threadID, target := range targets {
		result = append(result, ThreadCount{Target: target, Count: counts[threadID]})
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Target.ProjectID != result[j].Target.ProjectID {
			return result[i].Target.ProjectID < result[j].Target.ProjectID
		}
		if result[i].Target.Kind != result[j].Target.Kind {
			return result[i].Target.Kind < result[j].Target.Kind
		}
		return result[i].Target.ObjectID < result[j].Target.ObjectID
	})
	return result, recovery, nil
}

// EnsureThread creates the canonical empty thread if absent. It never imports,
// deletes, or rewrites a legacy source.
func (s *NativeStore) EnsureThread(target TargetRef, visibility Visibility) (CommentThread, error) {
	if err := ValidateStableTargetIdentity(target); err != nil {
		return CommentThread{}, err
	}
	if visibility == "" {
		visibility = VisibilityProject
	}
	if !validVisibility(visibility) {
		return CommentThread{}, fmt.Errorf("invalid comment visibility %q", visibility)
	}
	threadID, _ := StableThreadID(target)
	result := CommentThread{ID: threadID, Target: target, Visibility: visibility}
	err := s.Update(func(state *NativeState) error {
		for i := range state.Threads {
			if state.Threads[i].ID != threadID {
				continue
			}
			if !sameTargetIdentity(state.Threads[i].Target, target) {
				return fmt.Errorf("canonical thread identity collision")
			}
			state.Threads[i].Target.DisplayPath = target.DisplayPath
			result = state.Threads[i]
			return nil
		}
		state.Threads = append(state.Threads, result)
		return nil
	})
	return result, err
}

func (s *NativeStore) AddComment(target TargetRef, mutation CommentMutation) (CommentEntry, error) {
	if err := validateLocalMutation(target, mutation, true); err != nil {
		return CommentEntry{}, err
	}
	threadID, _ := StableThreadID(target)
	commentID, err := randomLocalID("comment")
	if err != nil {
		return CommentEntry{}, err
	}
	revisionID, err := randomLocalID("comment-revision")
	if err != nil {
		return CommentEntry{}, err
	}
	now := s.now().UTC()
	entry := CommentEntry{ID: commentID, ThreadID: threadID, ParentID: strings.TrimSpace(mutation.ParentID), Revision: revisionID, Body: mutation.Body, Author: mutation.Author, CreatedAt: now, Provenance: Provenance{Origin: OriginLocal}}
	revision := CommentRevision{ID: revisionID, CommentID: commentID, Body: mutation.Body, Author: mutation.Author, CreatedAt: now}
	err = s.Update(func(state *NativeState) error {
		thread, err := ensureThreadInState(state, target, mutation.Visibility)
		if err != nil {
			return err
		}
		entry.ThreadID = thread.ID
		if entry.ParentID != "" {
			parent, ok := findComment(state.Comments, entry.ParentID)
			if !ok || parent.ThreadID != thread.ID || parent.Tombstone {
				return ErrInvalidReplyParent
			}
		}
		if _, ok := findComment(state.Comments, entry.ID); ok {
			return fmt.Errorf("generated comment identity collision; retry")
		}
		state.Comments = append(state.Comments, entry)
		state.CommentRevisions = append(state.CommentRevisions, revision)
		return nil
	})
	return entry, err
}

func (s *NativeStore) EditComment(target TargetRef, commentID, body string, author AuthorRef) (CommentEntry, error) {
	return s.reviseComment(target, commentID, body, author, false)
}

func (s *NativeStore) DeleteComment(target TargetRef, commentID string, author AuthorRef) (CommentEntry, error) {
	return s.reviseComment(target, commentID, "", author, true)
}

func (s *NativeStore) reviseComment(target TargetRef, commentID, body string, author AuthorRef, tombstone bool) (CommentEntry, error) {
	if err := ValidateStableTargetIdentity(target); err != nil {
		return CommentEntry{}, err
	}
	if strings.TrimSpace(commentID) == "" {
		return CommentEntry{}, fmt.Errorf("comment id is required")
	}
	if !tombstone && strings.TrimSpace(body) == "" {
		return CommentEntry{}, fmt.Errorf("comment body is required")
	}
	if err := validateAuthor(author); err != nil {
		return CommentEntry{}, err
	}
	revisionID, err := randomLocalID("comment-revision")
	if err != nil {
		return CommentEntry{}, err
	}
	threadID, _ := StableThreadID(target)
	now := s.now().UTC()
	var result CommentEntry
	err = s.Update(func(state *NativeState) error {
		index := -1
		for i := range state.Comments {
			if state.Comments[i].ID == commentID {
				index = i
				break
			}
		}
		if index < 0 || state.Comments[index].ThreadID != threadID {
			return fmt.Errorf("comment %q does not belong to the requested thread", commentID)
		}
		if state.Comments[index].Tombstone && !tombstone {
			return fmt.Errorf("comment %q is deleted and cannot be edited", commentID)
		}
		if tombstone && state.Comments[index].Tombstone {
			result = state.Comments[index]
			return nil
		}
		ensureCommentBaseline(state, state.Comments[index])
		parentRevision := state.Comments[index].Revision
		state.CommentRevisions = append(state.CommentRevisions, CommentRevision{ID: revisionID, CommentID: commentID, ParentRevision: parentRevision, Body: body, Author: author, CreatedAt: now, Tombstone: tombstone})
		state.Comments[index].Revision = revisionID
		state.Comments[index].Body = body
		state.Comments[index].EditedAt = &now
		state.Comments[index].Tombstone = tombstone
		result = state.Comments[index]
		return nil
	})
	return result, err
}

func validateLocalMutation(target TargetRef, mutation CommentMutation, bodyRequired bool) error {
	if err := ValidateStableTargetIdentity(target); err != nil {
		return err
	}
	if bodyRequired && strings.TrimSpace(mutation.Body) == "" {
		return fmt.Errorf("comment body is required")
	}
	if err := validateAuthor(mutation.Author); err != nil {
		return err
	}
	if mutation.Visibility != "" && !validVisibility(mutation.Visibility) {
		return fmt.Errorf("invalid comment visibility %q", mutation.Visibility)
	}
	return nil
}

func ensureThreadInState(state *NativeState, target TargetRef, visibility Visibility) (CommentThread, error) {
	if visibility == "" {
		visibility = VisibilityProject
	}
	threadID, _ := StableThreadID(target)
	for i := range state.Threads {
		if state.Threads[i].ID != threadID {
			continue
		}
		if !sameTargetIdentity(state.Threads[i].Target, target) {
			return CommentThread{}, fmt.Errorf("canonical thread identity collision")
		}
		state.Threads[i].Target.DisplayPath = target.DisplayPath
		return state.Threads[i], nil
	}
	thread := CommentThread{ID: threadID, Target: target, Visibility: visibility}
	state.Threads = append(state.Threads, thread)
	return thread, nil
}

func ensureCommentBaseline(state *NativeState, comment CommentEntry) {
	for _, revision := range state.CommentRevisions {
		if revision.CommentID == comment.ID && revision.ID == comment.Revision {
			return
		}
	}
	state.CommentRevisions = append(state.CommentRevisions, CommentRevision{ID: comment.Revision, CommentID: comment.ID, Body: comment.Body, Author: comment.Author, CreatedAt: comment.CreatedAt, Tombstone: comment.Tombstone})
}

func sameTargetIdentity(a, b TargetRef) bool {
	return a.Kind == b.Kind && a.ProjectID == b.ProjectID && a.ObjectID == b.ObjectID
}

func findComment(comments []CommentEntry, id string) (CommentEntry, bool) {
	for _, comment := range comments {
		if comment.ID == id {
			return comment, true
		}
	}
	return CommentEntry{}, false
}

func randomLocalID(prefix string) (string, error) {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("generate %s id: %w", prefix, err)
	}
	return prefix + "-" + hex.EncodeToString(raw[:]), nil
}
