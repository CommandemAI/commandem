package announce

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// Keep the link outside the app-owned stage and receipt documents. Older app
// releases replace those documents using typed records without Mission fields.
const missionLinkDir = "announce_mission_links"
const maxMissionLinkBytes = 4096
const missionLinkSchema = 1

type missionLink struct {
	SchemaVersion int       `json:"schema_version"`
	ID            string    `json:"id"`
	Project       string    `json:"project"`
	StagedAt      time.Time `json:"staged_at"`
	Ref           string    `json:"mission_ref"`
}

// WriteMissionNote stages one exact live note whose Mission ref has already
// been resolved against the destination's registered roadmap.
func WriteMissionNote(r Record, ref string) error {
	return writeMissionNote(r, ref, Write)
}

func writeMissionNote(r Record, ref string, stage func(Record) error) error {
	if !validBoundedToken(r.ID, maxReceiptIDBytes) || sanitize(r.ID) != r.ID ||
		!validProject(r.Project) || r.CreatedAt.IsZero() || !ValidLaneAddress(r.To) || r.Draft ||
		!validMissionLinkRef(ref, r.Project) {
		return errors.New("announce: invalid exact note Mission linkage")
	}
	dir := support.Path(missionLinkDir)
	if dir == "" {
		return errors.New("announce: Mission link support path unavailable")
	}
	path := filepath.Join(dir, r.ID+".json")
	if err := support.GuardTestWrite(path); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if info, err := os.Lstat(dir); err != nil || !namedDirectorySafe(info) {
		return errors.New("announce: Mission link directory is not privately owned")
	}
	unlock, err := namedLock(filepath.Join(dir, ".stage.lck"))
	if err != nil {
		return err
	}
	defer unlock()
	for _, existing := range []string{path, recordPath(r.ID), ackPath(r.ID)} {
		if _, err := os.Lstat(existing); !errors.Is(err, os.ErrNotExist) {
			if err != nil {
				return err
			}
			return errors.New("announce: note ID already exists")
		}
	}
	if _, err := lookupBaseReceipt(r.ID, r.CreatedAt); !errors.Is(err, ErrReceiptNotFound) {
		if err != nil {
			return err
		}
		return errors.New("announce: note ID already has a receipt")
	}
	data, err := json.Marshal(missionLink{SchemaVersion: missionLinkSchema, ID: r.ID, Project: r.Project, StagedAt: r.CreatedAt, Ref: ref})
	if err != nil {
		return err
	}
	if len(data) > maxMissionLinkBytes {
		return errors.New("announce: Mission link exceeds its storage limit")
	}
	if err := store.WriteAtomic(path, data, 0o600); err != nil {
		return fmt.Errorf("announce: save Mission link: %w", err)
	}
	// Publish the stage only after the link is durable. A reader never sees
	// a detached link as a note. Only this writer can roll back this fresh
	// link, and Write reports errors before the stage's publish rename.
	if err := stage(r); err != nil {
		if rollback := os.Remove(path); rollback != nil {
			return errors.Join(err, fmt.Errorf("announce: roll back Mission link: %w", rollback))
		}
		return err
	}
	return nil
}

var missionLinkID = regexp.MustCompile(`^m-[0-9a-f]{8}$`)

func validMissionLinkRef(raw, project string) bool {
	id, ok := strings.CutPrefix(raw, project+"@")
	return ok && missionLinkID.MatchString(id)
}

func missionRefForReceipt(view ReceiptView) string {
	data, err := readReceiptDocument(support.InspectionPath(missionLinkDir, view.ID+".json"), maxMissionLinkBytes)
	if err != nil {
		return ""
	}
	var link missionLink
	// The desktop receipt formats the stage time to milliseconds.
	if json.Unmarshal(data, &link) != nil || link.SchemaVersion != missionLinkSchema || link.ID != view.ID || link.Project != view.Project ||
		!link.StagedAt.Truncate(time.Millisecond).Equal(view.StagedAt.Truncate(time.Millisecond)) ||
		!validMissionLinkRef(link.Ref, view.Project) {
		return ""
	}
	return link.Ref
}
