package collabsync

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/registry"
	basestore "github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// NativeStoreSchemaVersion is independent of the adapter wire contract. A
// binary may read a future store for inspection, but every read-modify-write
// path refuses to rewrite it so unknown fields cannot be silently discarded.
const NativeStoreSchemaVersion = 2

const legacyFallbackEpoch = int64(946684800) // 2000-01-01T00:00:00Z

// NativeState is the local-first source of truth for Notes and Comments.
// Content-bearing state is always written mode 0600.
type NativeState struct {
	SchemaVersion    int               `json:"schema_version"`
	Notes            []NoteDocument    `json:"notes,omitempty"`
	NoteRevisions    []NoteRevision    `json:"note_revisions,omitempty"`
	Threads          []CommentThread   `json:"threads,omitempty"`
	Comments         []CommentEntry    `json:"comments,omitempty"`
	CommentRevisions []CommentRevision `json:"comment_revisions,omitempty"`
	Migrations       []MigrationRecord `json:"migrations,omitempty"`
}

// MigrationRecord is a reversible identity map, not a second copy of content.
// SourceKey and SourceDigest prove exactly which legacy record produced the
// native object; OriginalTimestamp retains malformed/legacy timestamp text.
type MigrationRecord struct {
	BatchID             string             `json:"batch_id"`
	SourceKind          string             `json:"source_kind"`
	SourceKey           string             `json:"source_key"`
	SourceDigest        string             `json:"source_digest"`
	DestinationKind     ArtifactKind       `json:"destination_kind"`
	DestinationID       string             `json:"destination_id"`
	DestinationRevision string             `json:"destination_revision,omitempty"`
	OriginalTimestamp   string             `json:"original_timestamp,omitempty"`
	MigratedAt          time.Time          `json:"migrated_at"`
	PriorVersions       []MigrationVersion `json:"prior_versions,omitempty"`
}

// MigrationVersion keeps a changed scratchpad's prior source-to-revision
// identity after the current mapping advances. Immutable comment sources never
// enter this list because changing one under the same identity is refused.
type MigrationVersion struct {
	SourceDigest        string    `json:"source_digest"`
	DestinationRevision string    `json:"destination_revision"`
	MigratedAt          time.Time `json:"migrated_at"`
}

// LoadReport makes recovery visible without turning a corrupt state file into
// a permanent app failure. The original bytes remain beside the store.
type LoadReport struct {
	Missing         bool   `json:"missing,omitempty"`
	QuarantinedPath string `json:"quarantined_path,omitempty"`
	Cause           string `json:"cause,omitempty"`
}

type NativeStore struct {
	path string
	now  func() time.Time
}

func DefaultNativeStore() *NativeStore {
	return NewNativeStore(support.Path("collaboration.json"))
}

func NewNativeStore(path string) *NativeStore {
	return &NativeStore{path: path, now: func() time.Time { return time.Now().UTC() }}
}

func (s *NativeStore) Path() string { return s.path }

func emptyNativeState() NativeState {
	return NativeState{SchemaVersion: NativeStoreSchemaVersion}
}

// Load tolerates a future schema for read-only inspection. Invalid current
// state is quarantined and an empty state is returned; a caller can surface the
// report while continuing to operate instead of blanking every product view.
func (s *NativeStore) Load() (NativeState, LoadReport, error) {
	if strings.TrimSpace(s.path) == "" {
		return NativeState{}, LoadReport{}, fmt.Errorf("collaboration store path is required")
	}
	return s.loadUnlocked()
}

func (s *NativeStore) loadUnlocked() (NativeState, LoadReport, error) {
	b, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return emptyNativeState(), LoadReport{Missing: true}, nil
	}
	if err != nil {
		return NativeState{}, LoadReport{}, fmt.Errorf("read collaboration store: %w", err)
	}
	var state NativeState
	if err := json.Unmarshal(b, &state); err != nil {
		return s.quarantine(err)
	}
	if state.SchemaVersion > NativeStoreSchemaVersion {
		return state, LoadReport{}, nil
	}
	if err := ValidateNativeState(state); err != nil {
		return s.quarantine(err)
	}
	return state, LoadReport{}, nil
}

func (s *NativeStore) quarantine(cause error) (NativeState, LoadReport, error) {
	q, err := basestore.QuarantineCorrupt(s.path)
	if err != nil {
		return NativeState{}, LoadReport{}, fmt.Errorf("invalid collaboration store (%v); quarantine: %w", cause, err)
	}
	log.Warnf("collabsync: quarantined invalid native state at %s: %v", q, cause)
	return emptyNativeState(), LoadReport{QuarantinedPath: q, Cause: cause.Error()}, nil
}

// Update serializes a complete read-modify-write and validates references
// before the atomic replacement. A future schema is readable but never
// writable by this binary.
func (s *NativeStore) Update(fn func(*NativeState) error) error {
	if fn == nil {
		return fmt.Errorf("collaboration store update function is required")
	}
	release, err := basestore.Lock(s.path)
	if err != nil {
		return err
	}
	defer release()
	state, _, err := s.loadUnlocked()
	if err != nil {
		return err
	}
	if state.SchemaVersion > NativeStoreSchemaVersion {
		return newerStoreError(state.SchemaVersion)
	}
	if err := fn(&state); err != nil {
		return err
	}
	state.SchemaVersion = NativeStoreSchemaVersion
	canonicalizeNativeState(&state)
	if err := ValidateNativeState(state); err != nil {
		return err
	}
	return s.writeUnlocked(state)
}

func (s *NativeStore) writeUnlocked(state NativeState) error {
	b, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("encode collaboration store: %w", err)
	}
	b = append(b, '\n')
	return basestore.WriteAtomic(s.path, b, 0o600)
}

func newerStoreError(version int) error {
	return fmt.Errorf("collaboration.json written by a newer commandem (v%d > v%d); refusing to rewrite (run `commandem update`)", version, NativeStoreSchemaVersion)
}

// RestoreMigrationBackup replaces the current state with a validated backup.
// It is intentionally explicit and never runs as part of migration failure.
func (s *NativeStore) RestoreMigrationBackup(path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read collaboration migration backup: %w", err)
	}
	var replacement NativeState
	if err := json.Unmarshal(b, &replacement); err != nil {
		return fmt.Errorf("decode collaboration migration backup: %w", err)
	}
	if replacement.SchemaVersion > NativeStoreSchemaVersion {
		return newerStoreError(replacement.SchemaVersion)
	}
	if err := ValidateNativeState(replacement); err != nil {
		return fmt.Errorf("invalid collaboration migration backup: %w", err)
	}
	release, err := basestore.Lock(s.path)
	if err != nil {
		return err
	}
	defer release()
	current, _, err := s.loadUnlocked()
	if err != nil {
		return err
	}
	if current.SchemaVersion > NativeStoreSchemaVersion {
		return newerStoreError(current.SchemaVersion)
	}
	canonicalizeNativeState(&replacement)
	return s.writeUnlocked(replacement)
}

// LegacyInput is a lossless, transport-free snapshot of the three legacy
// sources. CollectLegacy reads the real on-disk formats into this shape.
type LegacyInput struct {
	Projects         []LegacyProject         `json:"projects,omitempty"`
	ActivityComments []LegacyActivityComment `json:"activity_comments,omitempty"`
}

type LegacyProject struct {
	ProjectID   string            `json:"project_id"`
	ProjectName string            `json:"project_name"`
	Scratchpad  *LegacyScratchpad `json:"scratchpad,omitempty"`
	Campaigns   []LegacyCampaign  `json:"campaigns,omitempty"`
	Missions    []LegacyMission   `json:"missions,omitempty"`
}

type LegacyScratchpad struct {
	SourcePath string    `json:"source_path"`
	Body       string    `json:"body"`
	ModifiedAt time.Time `json:"modified_at"`
}

type LegacyCampaign struct {
	ObjectID    string          `json:"object_id"`
	DisplayPath string          `json:"display_path,omitempty"`
	Comments    []LegacyComment `json:"comments,omitempty"`
}

type LegacyMission struct {
	ObjectID    string          `json:"object_id"`
	DisplayPath string          `json:"display_path,omitempty"`
	Comments    []LegacyComment `json:"comments,omitempty"`
}

type LegacyComment struct {
	SourceID  string `json:"source_id"`
	Text      string `json:"text"`
	Timestamp string `json:"timestamp,omitempty"`
}

type LegacyActivityComment struct {
	ID        string    `json:"id"`
	EventID   string    `json:"event_id"`
	ProjectID string    `json:"project_id"`
	Text      string    `json:"text"`
	Timestamp time.Time `json:"timestamp"`
}

type LegacyPaths struct {
	NotesDir         string
	ActivityComments string
}

func DefaultLegacyPaths() LegacyPaths {
	return LegacyPaths{NotesDir: support.Path("notes"), ActivityComments: support.Path("comments.jsonl")}
}

// CollectLegacy reads the actual legacy stores without changing them. Unlike
// the compatibility readers, it refuses a corrupt activity line instead of
// skipping it and falsely claiming a lossless migration.
func CollectLegacy(configs []registry.ProjectConfig, paths LegacyPaths) (LegacyInput, error) {
	input := LegacyInput{}
	for _, config := range configs {
		projectID := strings.TrimSpace(config.Name)
		if projectID == "" {
			return LegacyInput{}, fmt.Errorf("legacy project with empty identity")
		}
		project := LegacyProject{ProjectID: projectID, ProjectName: config.Name}
		notePath := filepath.Join(paths.NotesDir, registry.Slug(config.Name)+".md")
		if b, err := os.ReadFile(notePath); err == nil {
			if len(b) > 0 {
				info, statErr := os.Stat(notePath)
				if statErr != nil {
					return LegacyInput{}, fmt.Errorf("stat legacy scratchpad %s: %w", notePath, statErr)
				}
				project.Scratchpad = &LegacyScratchpad{SourcePath: notePath, Body: string(b), ModifiedAt: info.ModTime().UTC()}
			}
		} else if !errors.Is(err, fs.ErrNotExist) {
			return LegacyInput{}, fmt.Errorf("read legacy scratchpad %s: %w", notePath, err)
		}
		for i, campaign := range config.Campaigns {
			objectID := strings.TrimSpace(campaign.Id)
			if objectID == "" {
				objectID = legacyObjectID("campaign", projectID, i, campaign.Title)
			}
			comments := make([]LegacyComment, 0, len(campaign.Comments))
			for j, comment := range campaign.Comments {
				comments = append(comments, LegacyComment{SourceID: legacyRoadmapCommentID("campaign", objectID, j, comment.At, comment.Text), Text: comment.Text, Timestamp: comment.At})
			}
			project.Campaigns = append(project.Campaigns, LegacyCampaign{ObjectID: objectID, DisplayPath: strings.TrimSpace(config.Name + " / " + campaign.Title), Comments: comments})
		}
		for i, mission := range config.Missions {
			objectID := strings.TrimSpace(mission.Id)
			if objectID == "" {
				objectID = legacyObjectID("mission", projectID, i, mission.Title)
			}
			comments := make([]LegacyComment, 0, len(mission.Comments))
			for j, comment := range mission.Comments {
				comments = append(comments, LegacyComment{SourceID: legacyRoadmapCommentID("mission", objectID, j, comment.At, comment.Text), Text: comment.Text, Timestamp: comment.At})
			}
			project.Missions = append(project.Missions, LegacyMission{ObjectID: objectID, DisplayPath: strings.TrimSpace(config.Name + " / " + mission.Title), Comments: comments})
		}
		input.Projects = append(input.Projects, project)
	}
	comments, err := readLegacyActivityComments(paths.ActivityComments)
	if err != nil {
		return LegacyInput{}, err
	}
	input.ActivityComments = comments
	return input, nil
}

type legacyActivityWire struct {
	ID      string    `json:"id"`
	EventID string    `json:"event_id"`
	Project string    `json:"project"`
	Text    string    `json:"text"`
	TS      time.Time `json:"ts"`
}

func readLegacyActivityComments(path string) ([]LegacyActivityComment, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read legacy activity comments: %w", err)
	}
	defer f.Close()
	var out []LegacyActivityComment
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	line := 0
	for scanner.Scan() {
		line++
		if len(strings.TrimSpace(scanner.Text())) == 0 {
			continue
		}
		var wire legacyActivityWire
		if err := json.Unmarshal(scanner.Bytes(), &wire); err != nil {
			return nil, fmt.Errorf("legacy activity comments line %d is corrupt: %w", line, err)
		}
		if strings.TrimSpace(wire.ID) == "" || strings.TrimSpace(wire.EventID) == "" || strings.TrimSpace(wire.Project) == "" || wire.TS.IsZero() {
			return nil, fmt.Errorf("legacy activity comments line %d is missing identity, project, or timestamp", line)
		}
		out = append(out, LegacyActivityComment{ID: wire.ID, EventID: wire.EventID, ProjectID: wire.Project, Text: wire.Text, Timestamp: wire.TS.UTC()})
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("scan legacy activity comments: %w", err)
	}
	return out, nil
}

type MigrationReport struct {
	BatchID         string `json:"batch_id"`
	BackupPath      string `json:"backup_path,omitempty"`
	NotesAdded      int    `json:"notes_added"`
	RevisionsAdded  int    `json:"revisions_added"`
	ThreadsAdded    int    `json:"threads_added"`
	CommentsAdded   int    `json:"comments_added"`
	AlreadyMigrated int    `json:"already_migrated"`
}

// PreviewLegacy validates the same migration plan as MigrateLegacy against a
// read-only snapshot of the native store. It never locks, quarantines, writes
// a backup, or persists the projected state. Counts describe the current
// sources and native state only; a later apply rechecks both independently.
func (s *NativeStore) PreviewLegacy(input LegacyInput) (MigrationReport, error) {
	if s == nil || strings.TrimSpace(s.path) == "" {
		return MigrationReport{}, fmt.Errorf("collaboration store path is required")
	}
	plan, batchID, err := buildLegacyPlan(input)
	if err != nil {
		return MigrationReport{}, err
	}
	report := MigrationReport{BatchID: batchID}
	var state NativeState
	b, err := os.ReadFile(s.path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return report, fmt.Errorf("read collaboration store: %w", err)
	}
	if err == nil {
		if err := json.Unmarshal(b, &state); err != nil {
			return report, fmt.Errorf("decode collaboration store: %w", err)
		}
	} else {
		state = emptyNativeState()
	}
	if state.SchemaVersion > NativeStoreSchemaVersion {
		return report, newerStoreError(state.SchemaVersion)
	}
	if err := ValidateNativeState(state); err != nil {
		return report, fmt.Errorf("invalid collaboration store: %w", err)
	}
	if err := applyLegacyPlan(&state, plan, batchID, s.now().UTC(), &report); err != nil {
		return report, err
	}
	state.SchemaVersion = NativeStoreSchemaVersion
	canonicalizeNativeState(&state)
	if err := ValidateNativeState(state); err != nil {
		return report, fmt.Errorf("validate migrated collaboration state: %w", err)
	}
	return report, nil
}

// MigrateLegacy copies legacy records into the native store. It never deletes
// or edits a source file. A pre-migration, mode-0600 backup is written before
// every changing batch, giving rollback an explicit validated path.
func (s *NativeStore) MigrateLegacy(input LegacyInput) (MigrationReport, error) {
	plan, batchID, err := buildLegacyPlan(input)
	if err != nil {
		return MigrationReport{}, err
	}
	report := MigrationReport{BatchID: batchID}
	release, err := basestore.Lock(s.path)
	if err != nil {
		return report, err
	}
	defer release()
	state, _, err := s.loadUnlocked()
	if err != nil {
		return report, err
	}
	if state.SchemaVersion > NativeStoreSchemaVersion {
		return report, newerStoreError(state.SchemaVersion)
	}
	before := cloneNativeState(state)
	if err := applyLegacyPlan(&state, plan, batchID, s.now().UTC(), &report); err != nil {
		return report, err
	}
	if report.NotesAdded+report.RevisionsAdded+report.ThreadsAdded+report.CommentsAdded == 0 {
		return report, nil
	}
	state.SchemaVersion = NativeStoreSchemaVersion
	canonicalizeNativeState(&state)
	if err := ValidateNativeState(state); err != nil {
		return report, fmt.Errorf("validate migrated collaboration state: %w", err)
	}
	backupPath := s.path + ".migration-" + batchID + ".bak"
	canonicalizeNativeState(&before)
	backup, err := json.MarshalIndent(before, "", "  ")
	if err != nil {
		return report, fmt.Errorf("encode collaboration migration backup: %w", err)
	}
	if err := basestore.WriteAtomic(backupPath, append(backup, '\n'), 0o600); err != nil {
		return report, fmt.Errorf("write collaboration migration backup: %w", err)
	}
	if err := s.writeUnlocked(state); err != nil {
		return report, err
	}
	report.BackupPath = backupPath
	return report, nil
}

type legacyPlanItem struct {
	sourceKind        string
	sourceKey         string
	digest            string
	originalTimestamp string
	document          *NoteDocument
	revision          *NoteRevision
	thread            *CommentThread
	comment           *CommentEntry
}

func buildLegacyPlan(input LegacyInput) ([]legacyPlanItem, string, error) {
	var plan []legacyPlanItem
	unknownAuthor := AuthorRef{Kind: AuthorUnknown, ID: "legacy-unattributed"}
	for pi, project := range input.Projects {
		project.ProjectID = strings.TrimSpace(project.ProjectID)
		if project.ProjectID == "" {
			return nil, "", fmt.Errorf("legacy project %d has no stable project id", pi+1)
		}
		if scratch := project.Scratchpad; scratch != nil && scratch.Body != "" {
			sourceKey := "scratchpad/" + project.ProjectID
			bodyDigest := digestString(scratch.Body)
			docID := stableID("note", sourceKey)
			revisionID := stableID("revision", sourceKey+"\x00"+bodyDigest)
			created := scratch.ModifiedAt.UTC()
			if created.IsZero() {
				created = fallbackTime(pi, 0)
			}
			target := TargetRef{Kind: TargetProject, ProjectID: project.ProjectID, ObjectID: project.ProjectID, DisplayPath: project.ProjectName}
			doc := NoteDocument{ID: docID, Target: target, Title: "Scratchpad", CurrentRevision: revisionID, Visibility: VisibilityPrivate, CreatedBy: unknownAuthor, CreatedAt: created}
			revision := NoteRevision{ID: revisionID, DocumentID: docID, Body: scratch.Body, BodyHash: bodyDigest, Author: unknownAuthor, CreatedAt: created, Provenance: Provenance{Origin: OriginLegacy, Provider: "commandem_scratchpad", RemoteID: scratch.SourcePath}}
			plan = append(plan, legacyPlanItem{sourceKind: "scratchpad", sourceKey: sourceKey, digest: bodyDigest, document: &doc, revision: &revision})
		}
		for ci, campaign := range project.Campaigns {
			target := TargetRef{Kind: TargetCampaign, ProjectID: project.ProjectID, ObjectID: campaign.ObjectID, DisplayPath: campaign.DisplayPath}
			items, err := roadmapCommentPlan("campaign_comment", target, campaign.Comments, pi, ci, unknownAuthor)
			if err != nil {
				return nil, "", err
			}
			plan = append(plan, items...)
		}
		for mi, mission := range project.Missions {
			target := TargetRef{Kind: TargetMission, ProjectID: project.ProjectID, ObjectID: mission.ObjectID, DisplayPath: mission.DisplayPath}
			items, err := roadmapCommentPlan("mission_comment", target, mission.Comments, pi, mi, unknownAuthor)
			if err != nil {
				return nil, "", err
			}
			plan = append(plan, items...)
		}
	}
	for i, legacy := range input.ActivityComments {
		if strings.TrimSpace(legacy.ID) == "" || strings.TrimSpace(legacy.EventID) == "" || strings.TrimSpace(legacy.ProjectID) == "" || legacy.Timestamp.IsZero() {
			return nil, "", fmt.Errorf("legacy activity comment %d is missing identity, target, or timestamp", i+1)
		}
		sourceKey := "activity/" + legacy.ProjectID + "/" + legacy.EventID + "/" + legacy.ID
		threadID := stableID("thread", "activity/"+legacy.ProjectID+"/"+legacy.EventID)
		entryID := stableID("comment", sourceKey)
		target := TargetRef{Kind: TargetProject, ProjectID: legacy.ProjectID, ObjectID: legacy.ProjectID, DisplayPath: legacy.ProjectID + " / Activity " + legacy.EventID}
		thread := CommentThread{ID: threadID, Target: target, Visibility: VisibilityPrivate}
		entry := CommentEntry{ID: entryID, ThreadID: threadID, Revision: stableID("comment-revision", sourceKey+"\x00"+digestString(legacy.Text)), Body: legacy.Text, Author: unknownAuthor, CreatedAt: legacy.Timestamp.UTC(), Provenance: Provenance{Origin: OriginLegacy, Provider: "commandem_activity", RemoteID: legacy.EventID + "/" + legacy.ID}}
		plan = append(plan, legacyPlanItem{sourceKind: "activity_comment", sourceKey: sourceKey, digest: digestString(legacy.Text), originalTimestamp: legacy.Timestamp.UTC().Format(time.RFC3339Nano), thread: &thread, comment: &entry})
	}
	sort.Slice(plan, func(i, j int) bool { return plan[i].sourceKey < plan[j].sourceKey })
	seen := map[string]bool{}
	for _, item := range plan {
		if item.sourceKey == "" || seen[item.sourceKey] {
			return nil, "", fmt.Errorf("legacy migration has duplicate source identity %q", item.sourceKey)
		}
		seen[item.sourceKey] = true
	}
	b, _ := json.Marshal(planIdentity(plan))
	return plan, shortDigest(b), nil
}

func roadmapCommentPlan(kind string, target TargetRef, comments []LegacyComment, outer, inner int, author AuthorRef) ([]legacyPlanItem, error) {
	if err := validateTarget(target); err != nil {
		return nil, fmt.Errorf("legacy %s target: %w", kind, err)
	}
	threadID, err := StableThreadID(target)
	if err != nil {
		return nil, fmt.Errorf("legacy %s target: %w", kind, err)
	}
	thread := CommentThread{ID: threadID, Target: target, Visibility: VisibilityPrivate}
	out := make([]legacyPlanItem, 0, len(comments))
	for i, legacy := range comments {
		sourceID := strings.TrimSpace(legacy.SourceID)
		if sourceID == "" {
			sourceID = legacyRoadmapCommentID(kind, target.ObjectID, i, legacy.Timestamp, legacy.Text)
		}
		sourceKey := kind + "/" + target.ProjectID + "/" + target.ObjectID + "/" + sourceID
		created, ok := parseLegacyTimestamp(legacy.Timestamp)
		if !ok {
			created = fallbackTime(outer*1000+inner, i)
		}
		entryID := stableID("comment", sourceKey)
		entry := CommentEntry{ID: entryID, ThreadID: threadID, Revision: stableID("comment-revision", sourceKey+"\x00"+digestString(legacy.Text)), Body: legacy.Text, Author: author, CreatedAt: created, Provenance: Provenance{Origin: OriginLegacy, Provider: "commandem_roadmap", RemoteID: sourceID}}
		threadCopy := thread
		out = append(out, legacyPlanItem{sourceKind: kind, sourceKey: sourceKey, digest: digestString(legacy.Text), originalTimestamp: legacy.Timestamp, thread: &threadCopy, comment: &entry})
	}
	return out, nil
}

func applyLegacyPlan(state *NativeState, plan []legacyPlanItem, batchID string, migratedAt time.Time, report *MigrationReport) error {
	existing := make(map[string]MigrationRecord, len(state.Migrations))
	for _, record := range state.Migrations {
		existing[record.SourceKey] = record
	}
	for _, item := range plan {
		prior, migrated := existing[item.sourceKey]
		if err := validateLegacyDestination(state, item, prior, migrated); err != nil {
			return err
		}
		if migrated {
			if prior.SourceDigest == item.digest {
				report.AlreadyMigrated++
				continue
			}
			if item.sourceKind != "scratchpad" {
				return fmt.Errorf("legacy source %q changed after migration; refusing to overwrite native history", item.sourceKey)
			}
			if err := appendScratchpadRevision(state, item, prior); err != nil {
				return err
			}
			report.RevisionsAdded++
			for i := range state.Migrations {
				if state.Migrations[i].SourceKey == item.sourceKey {
					state.Migrations[i].PriorVersions = append(state.Migrations[i].PriorVersions, MigrationVersion{
						SourceDigest: prior.SourceDigest, DestinationRevision: prior.DestinationRevision, MigratedAt: prior.MigratedAt,
					})
					state.Migrations[i].BatchID = batchID
					state.Migrations[i].SourceDigest = item.digest
					state.Migrations[i].DestinationRevision = item.revision.ID
					state.Migrations[i].MigratedAt = migratedAt
				}
			}
			continue
		}
		record := MigrationRecord{BatchID: batchID, SourceKind: item.sourceKind, SourceKey: item.sourceKey, SourceDigest: item.digest, OriginalTimestamp: item.originalTimestamp, MigratedAt: migratedAt}
		if item.document != nil {
			state.Notes = append(state.Notes, *item.document)
			state.NoteRevisions = append(state.NoteRevisions, *item.revision)
			record.DestinationKind = ArtifactNote
			record.DestinationID = item.document.ID
			record.DestinationRevision = item.revision.ID
			report.NotesAdded++
			report.RevisionsAdded++
		} else {
			if !threadExists(state.Threads, item.thread.ID) {
				state.Threads = append(state.Threads, *item.thread)
				report.ThreadsAdded++
			}
			state.Comments = append(state.Comments, *item.comment)
			state.CommentRevisions = append(state.CommentRevisions, CommentRevision{
				ID: item.comment.Revision, CommentID: item.comment.ID, Body: item.comment.Body,
				Author: item.comment.Author, CreatedAt: item.comment.CreatedAt, Tombstone: item.comment.Tombstone,
			})
			record.DestinationKind = ArtifactComment
			record.DestinationID = item.comment.ID
			record.DestinationRevision = item.comment.Revision
			report.CommentsAdded++
		}
		state.Migrations = append(state.Migrations, record)
	}
	return nil
}

// A generated destination ID and a source digest are not proof of an import.
// Reuse and ledger replay must preserve the source's target and private audience,
// including when a valid native file has been retargeted since the first import.
// Display metadata and later native edits remain independent of that identity.
func validateLegacyDestination(state *NativeState, item legacyPlanItem, prior MigrationRecord, migrated bool) error {
	if item.document != nil {
		for _, document := range state.Notes {
			if document.ID == item.document.ID && (!sameTargetIdentity(document.Target, item.document.Target) || document.Visibility != item.document.Visibility) {
				return fmt.Errorf("legacy destination note %q has incompatible target or visibility", document.ID)
			}
		}
	} else if !migrated {
		for _, thread := range state.Threads {
			if thread.ID == item.thread.ID && (!sameTargetIdentity(thread.Target, item.thread.Target) || thread.Visibility != item.thread.Visibility) {
				return fmt.Errorf("legacy destination thread %q has incompatible target or visibility", thread.ID)
			}
		}
	}
	if !migrated {
		return nil
	}
	expectedKind, expectedID := ArtifactComment, ""
	if item.document != nil {
		expectedKind, expectedID = ArtifactNote, item.document.ID
	} else {
		expectedID = item.comment.ID
	}
	if prior.SourceKind != item.sourceKind || prior.DestinationKind != expectedKind || prior.DestinationID != expectedID {
		return fmt.Errorf("legacy migration destination identity for %q does not match its source", item.sourceKey)
	}
	if item.document != nil {
		expectedRevision := stableID("revision", item.sourceKey+"\x00"+prior.SourceDigest)
		if prior.DestinationRevision != expectedRevision {
			return fmt.Errorf("legacy migration destination revision for %q does not match its source", item.sourceKey)
		}
		for _, revision := range state.NoteRevisions {
			if revision.ID == prior.DestinationRevision {
				if revision.DocumentID == expectedID && revision.BodyHash == prior.SourceDigest {
					return nil
				}
				break
			}
		}
		return fmt.Errorf("legacy migration destination revision for %q has missing or foreign source evidence", item.sourceKey)
	}
	comment, found := findComment(state.Comments, prior.DestinationID)
	matchingThreadID := comment.ThreadID == item.thread.ID
	if !matchingThreadID && (item.sourceKind == "campaign_comment" || item.sourceKind == "mission_comment") {
		// Schema-v1 roadmap imports used this source-derived thread ID. A later
		// unrelated native update can promote their schema without rebinding
		// their threads, so compatibility depends on identity, not schema.
		historicalID := stableID("thread", item.sourceKind+"/"+item.thread.Target.ProjectID+"/"+item.thread.Target.ObjectID)
		matchingThreadID = comment.ThreadID == historicalID
	}
	if !found || !matchingThreadID {
		return fmt.Errorf("legacy migration destination comment for %q has a missing or foreign thread", item.sourceKey)
	}
	threadFound := false
	for _, thread := range state.Threads {
		if thread.ID == comment.ThreadID {
			if !sameTargetIdentity(thread.Target, item.thread.Target) || thread.Visibility != item.thread.Visibility {
				return fmt.Errorf("legacy destination thread %q has incompatible target or visibility", thread.ID)
			}
			threadFound = true
			break
		}
	}
	if !threadFound {
		return fmt.Errorf("legacy migration destination comment for %q has a missing or foreign thread", item.sourceKey)
	}
	if prior.SourceDigest == item.digest && prior.DestinationRevision != item.comment.Revision {
		return fmt.Errorf("legacy migration destination revision for %q does not match its source", item.sourceKey)
	}
	return nil
}

func appendScratchpadRevision(state *NativeState, item legacyPlanItem, prior MigrationRecord) error {
	for i := range state.Notes {
		if state.Notes[i].ID != prior.DestinationID {
			continue
		}
		revision := *item.revision
		revision.DocumentID = state.Notes[i].ID
		revision.ParentRevision = state.Notes[i].CurrentRevision
		state.NoteRevisions = append(state.NoteRevisions, revision)
		state.Notes[i].CurrentRevision = revision.ID
		return nil
	}
	return fmt.Errorf("legacy scratchpad mapping %q references missing note %q", item.sourceKey, prior.DestinationID)
}

// ValidateNativeState rejects dangling, duplicated, cyclic, or content-hash
// inconsistent records before any write becomes visible.
func ValidateNativeState(state NativeState) error {
	if state.SchemaVersion <= 0 || state.SchemaVersion > NativeStoreSchemaVersion {
		return fmt.Errorf("unsupported native collaboration schema version %d", state.SchemaVersion)
	}
	docs := map[string]NoteDocument{}
	for _, doc := range state.Notes {
		if _, exists := docs[doc.ID]; exists {
			return fmt.Errorf("duplicate note document %q", doc.ID)
		}
		docs[doc.ID] = doc
	}
	revisions := map[string]NoteRevision{}
	for _, revision := range state.NoteRevisions {
		if _, exists := revisions[revision.ID]; exists {
			return fmt.Errorf("duplicate note revision %q", revision.ID)
		}
		doc, ok := docs[revision.DocumentID]
		if !ok {
			return fmt.Errorf("note revision %q references missing document %q", revision.ID, revision.DocumentID)
		}
		shadow := doc
		shadow.CurrentRevision = revision.ID
		if err := ValidateNote(shadow, revision); err != nil {
			return err
		}
		if digestString(revision.Body) != revision.BodyHash {
			return fmt.Errorf("note revision %q body hash mismatch", revision.ID)
		}
		revisions[revision.ID] = revision
	}
	for _, doc := range state.Notes {
		current, ok := revisions[doc.CurrentRevision]
		if !ok || current.DocumentID != doc.ID {
			return fmt.Errorf("note %q current revision %q is missing or belongs to another document", doc.ID, doc.CurrentRevision)
		}
		if err := validateRevisionChain(doc.ID, doc.CurrentRevision, revisions); err != nil {
			return err
		}
	}
	threads := map[string]CommentThread{}
	for _, thread := range state.Threads {
		if _, exists := threads[thread.ID]; exists {
			return fmt.Errorf("duplicate comment thread %q", thread.ID)
		}
		if err := validateTarget(thread.Target); err != nil {
			return fmt.Errorf("comment thread %q: %w", thread.ID, err)
		}
		if !validVisibility(thread.Visibility) {
			return fmt.Errorf("comment thread %q has invalid visibility %q", thread.ID, thread.Visibility)
		}
		threads[thread.ID] = thread
	}
	comments := map[string]CommentEntry{}
	for _, comment := range state.Comments {
		if _, exists := comments[comment.ID]; exists {
			return fmt.Errorf("duplicate comment %q", comment.ID)
		}
		thread, ok := threads[comment.ThreadID]
		if !ok {
			return fmt.Errorf("comment %q references missing thread %q", comment.ID, comment.ThreadID)
		}
		if err := ValidateComment(thread, comment); err != nil {
			return err
		}
		comments[comment.ID] = comment
	}
	commentRevisions := map[string]map[string]CommentRevision{}
	for _, revision := range state.CommentRevisions {
		if _, ok := comments[revision.CommentID]; !ok {
			return fmt.Errorf("comment revision %q references missing comment %q", revision.ID, revision.CommentID)
		}
		if strings.TrimSpace(revision.ID) == "" || revision.CreatedAt.IsZero() {
			return fmt.Errorf("comment revision for %q requires id and created_at", revision.CommentID)
		}
		if err := validateAuthor(revision.Author); err != nil {
			return fmt.Errorf("comment revision %q author: %w", revision.ID, err)
		}
		if commentRevisions[revision.CommentID] == nil {
			commentRevisions[revision.CommentID] = map[string]CommentRevision{}
		}
		if _, exists := commentRevisions[revision.CommentID][revision.ID]; exists {
			return fmt.Errorf("duplicate comment revision %q for %q", revision.ID, revision.CommentID)
		}
		commentRevisions[revision.CommentID][revision.ID] = revision
	}
	for commentID, revisionsByID := range commentRevisions {
		comment := comments[commentID]
		current, ok := revisionsByID[comment.Revision]
		if !ok || current.Body != comment.Body || current.Tombstone != comment.Tombstone {
			return fmt.Errorf("comment %q current revision %q is missing or does not match", commentID, comment.Revision)
		}
		if err := validateCommentRevisionChain(commentID, comment.Revision, revisionsByID); err != nil {
			return err
		}
	}
	for _, comment := range state.Comments {
		if comment.ParentID == "" {
			continue
		}
		parent, ok := comments[comment.ParentID]
		if !ok || parent.ThreadID != comment.ThreadID {
			return fmt.Errorf("comment %q parent %q is missing or belongs to another thread", comment.ID, comment.ParentID)
		}
		if err := validateCommentChain(comment.ID, comments); err != nil {
			return err
		}
	}
	seenSources := map[string]bool{}
	for _, record := range state.Migrations {
		if strings.TrimSpace(record.BatchID) == "" || strings.TrimSpace(record.SourceKind) == "" || strings.TrimSpace(record.SourceKey) == "" || strings.TrimSpace(record.SourceDigest) == "" || record.MigratedAt.IsZero() {
			return fmt.Errorf("migration record requires batch, source identity, digest, and timestamp")
		}
		if seenSources[record.SourceKey] {
			return fmt.Errorf("duplicate migration source %q", record.SourceKey)
		}
		seenSources[record.SourceKey] = true
		switch record.DestinationKind {
		case ArtifactNote:
			if _, ok := docs[record.DestinationID]; !ok {
				return fmt.Errorf("migration %q references missing note %q", record.SourceKey, record.DestinationID)
			}
			if _, ok := revisions[record.DestinationRevision]; !ok {
				return fmt.Errorf("migration %q references missing note revision %q", record.SourceKey, record.DestinationRevision)
			}
		case ArtifactComment:
			if _, ok := comments[record.DestinationID]; !ok {
				return fmt.Errorf("migration %q references missing comment %q", record.SourceKey, record.DestinationID)
			}
		default:
			return fmt.Errorf("migration %q has invalid destination kind %q", record.SourceKey, record.DestinationKind)
		}
		for _, prior := range record.PriorVersions {
			if strings.TrimSpace(prior.SourceDigest) == "" || strings.TrimSpace(prior.DestinationRevision) == "" || prior.MigratedAt.IsZero() {
				return fmt.Errorf("migration %q has an incomplete prior version", record.SourceKey)
			}
			revision, ok := revisions[prior.DestinationRevision]
			if !ok || revision.DocumentID != record.DestinationID {
				return fmt.Errorf("migration %q prior version references missing or foreign note revision %q", record.SourceKey, prior.DestinationRevision)
			}
		}
	}
	return nil
}

func validateRevisionChain(documentID, current string, revisions map[string]NoteRevision) error {
	seen := map[string]bool{}
	for current != "" {
		if seen[current] {
			return fmt.Errorf("note %q revision cycle at %q", documentID, current)
		}
		seen[current] = true
		revision, ok := revisions[current]
		if !ok || revision.DocumentID != documentID {
			return fmt.Errorf("note %q revision chain crosses missing or foreign revision %q", documentID, current)
		}
		current = revision.ParentRevision
	}
	return nil
}

func validateCommentChain(start string, comments map[string]CommentEntry) error {
	seen := map[string]bool{}
	current := start
	threadID := comments[start].ThreadID
	for current != "" {
		if seen[current] {
			return fmt.Errorf("comment reply cycle at %q", current)
		}
		seen[current] = true
		comment, ok := comments[current]
		if !ok || comment.ThreadID != threadID {
			return fmt.Errorf("comment reply chain crosses missing or foreign comment %q", current)
		}
		current = comment.ParentID
	}
	return nil
}

func validateCommentRevisionChain(commentID, current string, revisions map[string]CommentRevision) error {
	seen := map[string]bool{}
	for current != "" {
		if seen[current] {
			return fmt.Errorf("comment %q revision cycle at %q", commentID, current)
		}
		seen[current] = true
		revision, ok := revisions[current]
		if !ok || revision.CommentID != commentID {
			return fmt.Errorf("comment %q revision chain crosses missing or foreign revision %q", commentID, current)
		}
		current = revision.ParentRevision
	}
	return nil
}

func canonicalizeNativeState(state *NativeState) {
	sort.Slice(state.Notes, func(i, j int) bool { return state.Notes[i].ID < state.Notes[j].ID })
	sort.Slice(state.NoteRevisions, func(i, j int) bool {
		if state.NoteRevisions[i].DocumentID == state.NoteRevisions[j].DocumentID {
			if state.NoteRevisions[i].CreatedAt.Equal(state.NoteRevisions[j].CreatedAt) {
				return state.NoteRevisions[i].ID < state.NoteRevisions[j].ID
			}
			return state.NoteRevisions[i].CreatedAt.Before(state.NoteRevisions[j].CreatedAt)
		}
		return state.NoteRevisions[i].DocumentID < state.NoteRevisions[j].DocumentID
	})
	sort.Slice(state.Threads, func(i, j int) bool { return state.Threads[i].ID < state.Threads[j].ID })
	sort.Slice(state.Comments, func(i, j int) bool {
		if state.Comments[i].ThreadID == state.Comments[j].ThreadID {
			if state.Comments[i].CreatedAt.Equal(state.Comments[j].CreatedAt) {
				return state.Comments[i].ID < state.Comments[j].ID
			}
			return state.Comments[i].CreatedAt.Before(state.Comments[j].CreatedAt)
		}
		return state.Comments[i].ThreadID < state.Comments[j].ThreadID
	})
	sort.Slice(state.CommentRevisions, func(i, j int) bool {
		if state.CommentRevisions[i].CommentID == state.CommentRevisions[j].CommentID {
			if state.CommentRevisions[i].CreatedAt.Equal(state.CommentRevisions[j].CreatedAt) {
				return state.CommentRevisions[i].ID < state.CommentRevisions[j].ID
			}
			return state.CommentRevisions[i].CreatedAt.Before(state.CommentRevisions[j].CreatedAt)
		}
		return state.CommentRevisions[i].CommentID < state.CommentRevisions[j].CommentID
	})
	sort.Slice(state.Migrations, func(i, j int) bool { return state.Migrations[i].SourceKey < state.Migrations[j].SourceKey })
}

func cloneNativeState(state NativeState) NativeState {
	b, _ := json.Marshal(state)
	var out NativeState
	_ = json.Unmarshal(b, &out)
	return out
}

func threadExists(threads []CommentThread, id string) bool {
	for _, thread := range threads {
		if thread.ID == id {
			return true
		}
	}
	return false
}

func parseLegacyTimestamp(raw string) (time.Time, bool) {
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04"} {
		if parsed, err := time.Parse(layout, strings.TrimSpace(raw)); err == nil {
			return parsed.UTC(), true
		}
	}
	return time.Time{}, false
}

func fallbackTime(outer, inner int) time.Time {
	return time.Unix(legacyFallbackEpoch+int64(outer*10000+inner), 0).UTC()
}

func digestString(value string) string {
	sum := sha256.Sum256([]byte(value))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func stableID(prefix, source string) string {
	sum := sha256.Sum256([]byte(source))
	return prefix + "-" + hex.EncodeToString(sum[:8])
}

func shortDigest(value []byte) string {
	sum := sha256.Sum256(value)
	return hex.EncodeToString(sum[:8])
}

func legacyObjectID(kind, projectID string, index int, title string) string {
	return stableID("legacy-"+kind, fmt.Sprintf("%s\x00%d\x00%s", projectID, index, title))
}

func legacyRoadmapCommentID(kind, objectID string, index int, timestamp, text string) string {
	return stableID("legacy-comment", fmt.Sprintf("%s\x00%s\x00%d\x00%s\x00%s", kind, objectID, index, timestamp, text))
}

type legacyPlanIdentity struct {
	Kind      string `json:"kind"`
	Key       string `json:"key"`
	Digest    string `json:"digest"`
	Timestamp string `json:"timestamp,omitempty"`
}

func planIdentity(plan []legacyPlanItem) []legacyPlanIdentity {
	out := make([]legacyPlanIdentity, 0, len(plan))
	for _, item := range plan {
		out = append(out, legacyPlanIdentity{Kind: item.sourceKind, Key: item.sourceKey, Digest: item.digest, Timestamp: item.originalTimestamp})
	}
	return out
}
