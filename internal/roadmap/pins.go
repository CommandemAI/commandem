package roadmap

// Owner-pinned Missions/Campaigns: see the roadmap pin sort design note (internal).
//
// A pin is OWNER VIEW STATE, not roadmap content -- it says "keep this at
// the top of my view," nothing more, and carries no meaning for an agent, a
// gate, or a sync. So pins are deliberately NOT written to a project's
// commandem.toml (the in-repo, git-tracked, agent-visible manifest); they
// persist in the support dir instead, exactly like state.json's ack/snooze
// state (cmd/commandem/state.go), which this file mirrors structurally:
// store.WithLock for the cross-process read-modify-write, store.WriteAtomic
// for the durable write, store.QuarantineCorrupt on a parse failure (the
// corrupt bytes survive for recovery; commandem self-heals empty rather than
// failing every roadmap/status/board call), and a schema-version ceiling
// that refuses to rewrite a file a newer binary wrote. Per CLAUDE.md's
// "contract resilience" doctrine: additive-only fields, never a silent wipe
// of recoverable bytes.
//
// Pins are keyed by the DURABLE ref ("Project@m-xxxxxxxx" /
// "Project@c-xxxxxxxx", the same convention MissionRef.String() and the
// board's CampaignCard refs already use fleet-wide), not a positional index,
// so a pin survives --move, a reorder, or any other write that shuffles
// position -- it follows the Mission/Campaign's assigned identity.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// PinsSchemaVersion is the current on-disk schema for roadmap_pins.json.
// Bump only on a breaking change (CLAUDE.md's additive-only rule); a
// SchemaVersion greater than this refuses write-back (see mutatePins).
const PinsSchemaVersion = 1

type pinsDoc struct {
	SchemaVersion int                  `json:"schema_version"`
	Missions      map[string]time.Time `json:"missions"`
	Campaigns     map[string]time.Time `json:"campaigns"`
}

func pinsPath() string { return support.Path("roadmap_pins.json") }

func loadPins() (*pinsDoc, error) {
	d := &pinsDoc{SchemaVersion: PinsSchemaVersion, Missions: map[string]time.Time{}, Campaigns: map[string]time.Time{}}
	data, err := os.ReadFile(pinsPath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return d, nil
		}
		return nil, fmt.Errorf("read roadmap pins: %w", err)
	}
	if err := json.Unmarshal(data, d); err != nil {
		// Corrupt roadmap_pins.json: quarantine the bytes (preserved as
		// roadmap_pins.json.corrupt for recovery) and self-heal empty rather
		// than failing every roadmap/board call until a manual repair. A
		// FUTURE-schema file parses fine (unknown keys ignored) and is caught
		// by mutatePins' ceiling instead, so only genuinely-corrupt files
		// land here.
		d = &pinsDoc{SchemaVersion: PinsSchemaVersion, Missions: map[string]time.Time{}, Campaigns: map[string]time.Time{}}
		if dst, qerr := store.QuarantineCorrupt(pinsPath()); qerr == nil {
			log.Warnf("roadmap pins: corrupt %s quarantined to %s; starting empty (parse: %v)", pinsPath(), dst, err)
		} else {
			log.Warnf("roadmap pins: corrupt %s could not be quarantined (%v); starting empty (parse: %v)", pinsPath(), qerr, err)
		}
		return d, nil
	}
	if d.Missions == nil {
		d.Missions = map[string]time.Time{}
	}
	if d.Campaigns == nil {
		d.Campaigns = map[string]time.Time{}
	}
	return d, nil
}

// errPinsNoChange lets a mutatePins callback signal "nothing to do" (e.g.
// unpinning something that wasn't pinned) so the file isn't rewritten.
var errPinsNoChange = errors.New("roadmap pins: no change")

func mutatePins(fn func(*pinsDoc) error) error {
	return store.WithLock(pinsPath(), func() error {
		d, err := loadPins()
		if err != nil {
			return err
		}
		if d.SchemaVersion > PinsSchemaVersion {
			return fmt.Errorf("roadmap_pins.json written by a newer commandem (v%d > v%d); refusing to rewrite (run `commandem update`)",
				d.SchemaVersion, PinsSchemaVersion)
		}
		if err := fn(d); err != nil {
			if errors.Is(err, errPinsNoChange) {
				return nil
			}
			return err
		}
		return savePins(d)
	})
}

func savePins(d *pinsDoc) error {
	d.SchemaVersion = PinsSchemaVersion
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal roadmap pins: %w", err)
	}
	return store.WriteAtomic(pinsPath(), b, 0o644)
}

func missionPinRef(project, id string) (string, error) {
	project = strings.TrimSpace(project)
	if project == "" || !validMissionID(id) {
		return "", fmt.Errorf("pin requires a project and a valid Mission id (got project %q, id %q)", project, id)
	}
	return project + "@" + id, nil
}

func campaignPinRef(project, id string) (string, error) {
	project = strings.TrimSpace(project)
	if project == "" || !validCampaignPinID(id) {
		return "", fmt.Errorf("pin requires a project and a valid Campaign id (got project %q, id %q)", project, id)
	}
	return project + "@" + id, nil
}

// validCampaignPinID mirrors registry's own (unexported) validCampaignID
// shape check (c- + 8 lowercase hex chars) without importing registry just
// for this -- the shape is a stable, already-pinned-down wire convention.
func validCampaignPinID(id string) bool {
	if len(id) != 10 || !strings.HasPrefix(id, "c-") {
		return false
	}
	for _, c := range id[2:] {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// PinMission marks project's Mission id pinned. Idempotent: pinning an
// already-pinned Mission is a no-op, not an error.
func PinMission(project, id string) error {
	ref, err := missionPinRef(project, id)
	if err != nil {
		return err
	}
	return mutatePins(func(d *pinsDoc) error {
		if _, ok := d.Missions[ref]; ok {
			return errPinsNoChange
		}
		d.Missions[ref] = time.Now().UTC()
		return nil
	})
}

// UnpinMission removes project's Mission id from the pinned set. Idempotent.
func UnpinMission(project, id string) error {
	ref, err := missionPinRef(project, id)
	if err != nil {
		return err
	}
	return mutatePins(func(d *pinsDoc) error {
		if _, ok := d.Missions[ref]; !ok {
			return errPinsNoChange
		}
		delete(d.Missions, ref)
		return nil
	})
}

// PinCampaign marks project's Campaign id pinned. Idempotent.
func PinCampaign(project, id string) error {
	ref, err := campaignPinRef(project, id)
	if err != nil {
		return err
	}
	return mutatePins(func(d *pinsDoc) error {
		if _, ok := d.Campaigns[ref]; ok {
			return errPinsNoChange
		}
		d.Campaigns[ref] = time.Now().UTC()
		return nil
	})
}

// UnpinCampaign removes project's Campaign id from the pinned set. Idempotent.
func UnpinCampaign(project, id string) error {
	ref, err := campaignPinRef(project, id)
	if err != nil {
		return err
	}
	return mutatePins(func(d *pinsDoc) error {
		if _, ok := d.Campaigns[ref]; !ok {
			return errPinsNoChange
		}
		delete(d.Campaigns, ref)
		return nil
	})
}

// PinnedMissionRefs returns the full pinned-Mission ref set ("Project@m-..."
// -> pinned). Degrades to an empty map on a read failure rather than
// surfacing an error -- pins are supplementary view state, never required
// to render a roadmap.
func PinnedMissionRefs() map[string]bool {
	d, err := loadPins()
	if err != nil {
		return map[string]bool{}
	}
	out := make(map[string]bool, len(d.Missions))
	for ref := range d.Missions {
		out[ref] = true
	}
	return out
}

// PinnedCampaignRefs is PinnedMissionRefs' Campaign sibling.
func PinnedCampaignRefs() map[string]bool {
	d, err := loadPins()
	if err != nil {
		return map[string]bool{}
	}
	out := make(map[string]bool, len(d.Campaigns))
	for ref := range d.Campaigns {
		out[ref] = true
	}
	return out
}

// AnnotatePinned marks each view's Pinned field in place from the durable
// pin store, scoped to one project (the single-project `roadmap <project>
// --json` path). A view with no Id (never persisted through WriteRoadmap)
// is simply never pinnable and is left Pinned=false; this never errors.
func AnnotatePinned(project string, missions []MissionView, campaigns []CampaignView) {
	pinnedM := PinnedMissionRefs()
	pinnedC := PinnedCampaignRefs()
	for i := range missions {
		if id := missions[i].Mission.Id; id != "" {
			missions[i].Pinned = pinnedM[project+"@"+id]
		}
	}
	for i := range campaigns {
		if id := campaigns[i].Campaign.Id; id != "" {
			campaigns[i].Pinned = pinnedC[project+"@"+id]
		}
	}
}

// PruneStalePins removes any pinned ref that no longer matches a real
// Mission/Campaign anywhere in the two FLEET-WIDE sets given (every live
// "Project@m-xxxxxxxx" / "Project@c-xxxxxxxx" ref known to exist right now).
// Only a fleet-wide caller (BoardData) has that full picture, so this is
// called from there, not from the single-project view -- a project-scoped
// read simply never matches a pin belonging to a removed item, which is
// already inert (never rendered, never a crash) without needing to prune
// anything at that smaller scope.
//
// scannedProjects guards against a transient read failure masquerading as
// deletion: BoardData `continue`s past a project whose manifest fails to
// load this pass, which would otherwise contribute ZERO live refs for that
// project and look identical to "every one of its Missions was removed."
// A ref is only ever pruned when its OWN project is named in
// scannedProjects (i.e. that project's manifest DID load this pass and
// simply no longer contains the pinned id) -- a project missing from
// scannedProjects entirely is left alone, pins intact, until a pass that
// actually reads it successfully.
//
// A no-op (no write) when nothing is stale, via the same errPinsNoChange
// convention every other mutator uses, so an ordinary `roadmap --board`
// call costs nothing extra on the common path.
func PruneStalePins(liveMissionRefs, liveCampaignRefs, scannedProjects map[string]bool) {
	staleIn := func(ref string, live map[string]bool) bool {
		if live[ref] {
			return false
		}
		i := strings.LastIndex(ref, "@")
		if i <= 0 {
			return false // malformed; never ours to delete
		}
		return scannedProjects[ref[:i]]
	}
	_ = mutatePins(func(d *pinsDoc) error {
		changed := false
		for ref := range d.Missions {
			if staleIn(ref, liveMissionRefs) {
				delete(d.Missions, ref)
				changed = true
			}
		}
		for ref := range d.Campaigns {
			if staleIn(ref, liveCampaignRefs) {
				delete(d.Campaigns, ref)
				changed = true
			}
		}
		if !changed {
			return errPinsNoChange
		}
		return nil
	})
}
