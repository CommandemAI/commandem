package planningsync

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// MissionPollHealthSchemaVersion is the mission-poll-health.json schema this
// binary writes. A file stamped higher was written by a newer commandem;
// recordMissionPollObservation refuses to rewrite it, the same ceiling
// discipline as links.json/monitor.json/state.json (see CLAUDE.md's
// "Contract resilience" doctrine).
const MissionPollHealthSchemaVersion = 1

// MissionPollHealthObservation is ONE binding's most recent Mission polling
// outcome.
//
// Mission polling itself (PreviewMissionPoll / `sync planning
// --preview-mission-poll`) performs NO write of any kind -- see
// previewSavedMissionPoll and TestMissionPollOwnerAcceptedStampAndNoWritePreview's
// before/after byte-equality assertion on the operations store. This ledger
// cannot live in that no-write path without giving the preview a side
// effect it explicitly refuses today, and it cannot live in collabsync's
// push/pull CapabilityHealth/CapabilityOutbox store either: that store is
// fed by capabilities that PERSIST operations, and Mission polling persists
// none by design (see the planning mission poll cli design note (internal)'s addendum).
// So this is a separate, explicitly-scoped ledger, written ONLY by the
// dedicated `sync planning --observe-mission-poll-health` surface
// (cmd/commandem/planning_sync_mission_poll_health.go) -- never by the
// preview path, and never implicitly.
//
// Storage is latest-observation-PER-BINDING, not an append-only log: a
// later "ok" observation overwrites an earlier failure for that same
// binding, so an account/Profile's health clears on its very next
// successful poll (healthConnections only elevates a group's state for a
// binding whose CURRENT ledger entry is a failure code).
type MissionPollHealthObservation struct {
	Provider  string `json:"provider"`
	Account   string `json:"account"`
	Profile   string `json:"profile"`
	BindingID string `json:"binding_id"`
	// Result is "ok" or one of planningsync.KnownFailureCodes. Never raw
	// provider text, titles, field values or credentials.
	Result string    `json:"result"`
	At     time.Time `json:"at"`
}

type missionPollHealthState struct {
	SchemaVersion int                            `json:"schema_version"`
	Observations  []MissionPollHealthObservation `json:"observations"`
}

func missionPollHealthPath() string { return support.Path("mission-poll-health.json") }

func emptyMissionPollHealthState() missionPollHealthState {
	return missionPollHealthState{SchemaVersion: MissionPollHealthSchemaVersion, Observations: []MissionPollHealthObservation{}}
}

// loadMissionPollHealthState reads mission-poll-health.json. A missing or
// unreadable file yields an empty state; a CORRUPT file is quarantined (not
// silently returned empty) so the next record call can't overwrite real
// history, matching links.LoadState's doctrine.
func loadMissionPollHealthState() missionPollHealthState {
	path := missionPollHealthPath()
	if path == "" {
		return emptyMissionPollHealthState()
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return emptyMissionPollHealthState()
	}
	var state missionPollHealthState
	if err := json.Unmarshal(data, &state); err != nil {
		if quarantined, qerr := store.QuarantineCorrupt(path); qerr == nil {
			log.Errorf("planningsync: corrupt %s quarantined to %s: %v", path, quarantined, err)
		} else {
			log.Errorf("planningsync: corrupt %s (quarantine failed: %v): %v", path, qerr, err)
		}
		return emptyMissionPollHealthState()
	}
	if state.Observations == nil {
		state.Observations = []MissionPollHealthObservation{}
	}
	return state
}

func saveMissionPollHealthState(state missionPollHealthState) error {
	path := missionPollHealthPath()
	if path == "" {
		return nil
	}
	state.SchemaVersion = MissionPollHealthSchemaVersion
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(path, data, 0o644)
}

// RecordMissionPollObservation persists ONE binding's classified Mission
// polling outcome. result must be "ok" or a planningsync.IsKnownFailureCode
// value; any other value is refused rather than silently accepted, so an
// unclassified/opaque poll error (see githubadapter.MissionPollFailureCode)
// can never leak into this ledger. Called ONLY by the dedicated
// health-observation surface, never by the no-write preview path.
func RecordMissionPollObservation(provider, account, profile, bindingID, result string) error {
	if provider == "" || account == "" || profile == "" || bindingID == "" {
		return fmt.Errorf("Mission poll health observation requires provider, account, profile and binding id")
	}
	if result != "ok" && !IsKnownFailureCode(result) {
		return fmt.Errorf("Mission poll health observation result %q is not ok or a known failure code", result)
	}
	path := missionPollHealthPath()
	if path == "" {
		return fmt.Errorf("Mission poll health observation has no support directory to persist to")
	}
	return store.WithLock(path, func() error {
		state := loadMissionPollHealthState()
		if state.SchemaVersion > MissionPollHealthSchemaVersion {
			return fmt.Errorf("mission-poll-health.json written by a newer commandem (v%d > v%d); refusing to rewrite (run `commandem update`)",
				state.SchemaVersion, MissionPollHealthSchemaVersion)
		}
		now := time.Now().UTC()
		found := false
		for i := range state.Observations {
			obs := &state.Observations[i]
			if obs.Provider == provider && obs.Account == account && obs.Profile == profile && obs.BindingID == bindingID {
				obs.Result, obs.At = result, now
				found = true
				break
			}
		}
		if !found {
			state.Observations = append(state.Observations, MissionPollHealthObservation{
				Provider: provider, Account: account, Profile: profile, BindingID: bindingID, Result: result, At: now,
			})
		}
		return saveMissionPollHealthState(state)
	})
}

// LoadMissionPollHealthObservations returns every durable observation,
// read-only. Runtime.Snapshot folds these into the account/Profile-scoped
// ConnectionHealth view (healthConnections) alongside push-side
// CapabilityHealth/CapabilityOutbox signals.
func LoadMissionPollHealthObservations() []MissionPollHealthObservation {
	return append([]MissionPollHealthObservation(nil), loadMissionPollHealthState().Observations...)
}
