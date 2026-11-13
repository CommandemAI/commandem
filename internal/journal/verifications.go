package journal

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
)

type VerificationRef struct {
	RecordedOutcome string          `json:"recorded_outcome"`
	Corroborated    bool            `json:"corroborated"`
	Label           string          `json:"label"`
	Ref             Ref             `json:"ref"`
	ID              string          `json:"id"`
	RunID           string          `json:"run_id"`
	MissionRef      string          `json:"mission_ref"`
	Outcome         string          `json:"outcome"`
	Reason          string          `json:"reason,omitempty"`
	At              time.Time       `json:"at"`
	Payload         json.RawMessage `json:"payload"`
}

func (j *Journal) VerificationsForRun(runID string) ([]VerificationRef, ScanStats, error) {
	return j.verifications(runID, "")
}
func (j *Journal) VerificationsForMission(ref string) ([]VerificationRef, ScanStats, error) {
	return j.verifications("", ref)
}
func (j *Journal) verifications(runID, mission string) ([]VerificationRef, ScanStats, error) {
	out := []VerificationRef{}
	if runID == "" && mission == "" {
		return out, ScanStats{}, nil
	}
	r, sourceErr := j.collectReadSnapshot(scanOptions{Types: map[string]bool{CheckRunCompleted: true}, Run: runID, Mission: mission, RawCandidates: true})
	var malformed projectionErrors
	eligible := r.Rows[:0]
	values := map[Ref]VerificationRef{}
	for _, row := range r.Rows {
		ref, e := row.Ref, row.Event
		if e.V != Version || e.Type != CheckRunCompleted {
			continue
		}
		var p struct {
			ID         string `json:"id"`
			RunID      string `json:"run_id"`
			MissionRef string `json:"mission_ref"`
			Outcome    string `json:"outcome"`
			Reason     string `json:"reason"`
			Project    string `json:"project"`
			Check      struct {
				ID       string `json:"id"`
				Revision string `json:"revision"`
			} `json:"check"`
		}
		if json.Unmarshal(e.Payload, &p) != nil || p.Outcome == "" {
			malformed.add(ref, "verification metadata is unreadable")
			continue
		}
		// Envelope/payload disagreements are not guessed into a link. Raw bytes stay
		// available via Scan/show; the projection reports incomplete data.
		conflict := (e.Subject.Verification != "" && p.ID != "" && e.Subject.Verification != p.ID) || (e.Subject.Run != "" && p.RunID != "" && e.Subject.Run != p.RunID) || (e.Subject.Mission != "" && p.MissionRef != "" && e.Subject.Mission != p.MissionRef)
		if conflict {
			malformed.add(ref, "verification binding disagrees")
			continue
		}
		if e.Subject.Project != "" && p.Project != "" && e.Subject.Project != p.Project {
			malformed.add(ref, "verification project binding disagrees")
			continue
		}
		if e.Subject.Check != "" {
			// The real verifier Record.CheckInfo (dc3fae250) reports revision,
			// kind/label/binding/accepted, NOT a check id. A named envelope can
			// therefore cross-check its revision without inventing an id.
			// A revision-only subject also matches the available producer data.
			prefix, revision := splitCheckSubject(e.Subject.Check)
			if p.Check.Revision == "" || revision == "" {
				malformed.add(ref, "verification check metadata is incomplete")
				continue
			}
			if revision != p.Check.Revision || (p.Check.ID != "" && prefix != "" && prefix != p.Check.ID) {
				malformed.add(ref, "verification check binding disagrees")
				continue
			}
		}

		v := VerificationRef{Ref: ref, ID: e.Subject.Verification, RunID: e.Subject.Run, MissionRef: e.Subject.Mission, Outcome: "recorded", RecordedOutcome: p.Outcome, Corroborated: false, Label: "recorded (not confirmed)", Reason: p.Reason, At: e.TS, Payload: append(json.RawMessage(nil), e.Payload...)}
		if v.ID == "" {
			v.ID = p.ID
		}
		if v.RunID == "" {
			v.RunID = p.RunID
		}
		if v.MissionRef == "" {
			v.MissionRef = p.MissionRef
		}
		if v.ID == "" {
			malformed.add(ref, "verification id is missing")
			continue
		}
		if (runID != "" && v.RunID != runID) || (mission != "" && v.MissionRef != mission) {
			continue
		}
		eligible = append(eligible, row)
		values[ref] = v
	}
	winners, duplicates := typedWinners(eligible, Confirmed)
	r.Stats.Duplicates = duplicates
	r.Stats.Events = len(winners)
	for _, row := range winners {
		out = append(out, values[row.Ref])
	}
	return out, r.Stats, errors.Join(sourceErr, malformed.err())
}

// splitCheckSubject accepts the record's revision alone or the envelope's
// id@revision spelling. A missing payload id never proves a subject prefix.
func splitCheckSubject(subject string) (prefix, revision string) {
	if at := strings.LastIndexByte(subject, '@'); at >= 0 {
		if at == 0 || at == len(subject)-1 {
			return "", ""
		}
		return subject[:at], subject[at+1:]
	}
	return "", subject
}
