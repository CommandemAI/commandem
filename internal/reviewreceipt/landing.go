package reviewreceipt

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/missionevidence"
	"github.com/CommandemAI/commandem/internal/readyreport"
	"github.com/CommandemAI/commandem/internal/verifier"
	"github.com/CommandemAI/commandem/internal/verifygate"
)

// ReceiptSchema identifies the stored review format for one landing head.
const ReceiptSchema = "review.v1"

// EvidenceSource identifies the evidence used to assign the check quality.
type EvidenceSource string

const (
	SourceVerifier EvidenceSource = "verifier_unchanged_base"
	SourceReady    EvidenceSource = "ready_report"
	SourceMissing  EvidenceSource = "missing"
)

// LandingSubject identifies the exact head being recorded. If a land rebases
// the work, the caller supplies the resulting head and its actual merge base.
type LandingSubject struct {
	Project   string `json:"project"`
	Branch    string `json:"branch"`
	Head      string `json:"head"`
	MergeBase string `json:"merge_base"`
	Mission   string `json:"mission"`
}

// Receipt records a landing review for one head. VerifierRecord names a
// matching independent attempt, even if the quality had to fall back to READY.
type Receipt struct {
	Schema string `json:"schema"`
	LandingSubject
	Grade
	Source         EvidenceSource `json:"grade_source"`
	Reason         string         `json:"reason"`
	CheckRevision  string         `json:"check_revision,omitempty"`
	VerifierRecord string         `json:"verifier_record,omitempty"`
}

// LandingReview is the persisted receipt and any warning to show on landing.
type LandingReview struct {
	Receipt Receipt
	Link    string
	Warning string
}

// RecordLanding writes one Mission evidence receipt for the pinned head.
// The optional observed record must come from a trusted verifier producer.
// Missing review never returns an error of its own. The land caller displays
// warnings and storage errors without treating them as Git land failures.
func RecordLanding(store missionevidence.Store, subject LandingSubject, report *readyreport.Report, observed *verifier.Record) (LandingReview, error) {
	if strings.TrimSpace(subject.Project) == "" || strings.TrimSpace(subject.Branch) == "" || !isObjectID(subject.Head) || !isObjectID(subject.MergeBase) {
		return LandingReview{}, fmt.Errorf("landing review requires a project, branch, and full head and merge-base object IDs")
	}
	review := gradeLanding(subject, report, observed)
	body, err := json.MarshalIndent(review.Receipt, "", "  ")
	if err != nil {
		return review, err
	}
	link, err := store.Write(subject.Mission, "review-"+subject.Head+".json", append(body, '\n'))
	if err != nil {
		return review, fmt.Errorf("store landing review for %s: %w", subject.Head, err)
	}
	review.Link = link
	return review, nil
}

func gradeLanding(subject LandingSubject, report *readyreport.Report, observed *verifier.Record) LandingReview {
	r := Receipt{
		Schema: ReceiptSchema, LandingSubject: subject,
		Grade: Grade{Outcome: verifier.NoCheck, CheckQuality: NoCheck}, Source: SourceMissing,
	}
	missing := "review receipt missing for landing head " + subject.Head
	if !matchesReady(subject, report) {
		r.Reason = "No READY report matches this landing head, its merge base and Mission."
		return LandingReview{Receipt: r, Warning: missing + ". No check evidence is available."}
	}

	r.Source = SourceReady
	r.CheckRevision = (verifier.Check{Command: report.TestCommand}).Revision()
	r.Grade = Assess(verifier.NoCheck, *report)
	r.Reason = "No independent verifier record matches this project, head, base and check revision. The check quality comes from READY."
	if !matchesVerifier(subject, r.CheckRevision, observed) {
		return LandingReview{Receipt: r, Warning: missing + ". Using READY as a fallback."}
	}

	r.VerifierRecord = observed.ID
	status := verifygate.ObserveUnchangedBase(*observed)
	if status == gatecontract.ResultPassed {
		r.Source = SourceVerifier
		r.Grade = Grade{Outcome: observed.Outcome, CheckQuality: NoCheck}
		if r.Outcome == verifier.Verified || r.Outcome == verifier.PassedUnapproved {
			r.Outcome = verifier.NotDiscriminating
		}
		r.Reason = "The verifier observed this exact check pass on the unchanged base."
		return LandingReview{Receipt: r}
	}

	r.Grade = Assess(observed.Outcome, *report)
	if r.Outcome == verifier.Verified {
		r.Outcome = verifier.NotDiscriminating
	}
	if status == gatecontract.ResultRejected {
		r.Reason = "The verifier observed a rejection on the unchanged base but does not distinguish compilation failure from behavioral rejection. The check quality comes from READY."
	} else {
		r.Reason = "The verifier has no usable unchanged-base observation for this check. The check quality comes from READY."
	}
	return LandingReview{Receipt: r}
}

func matchesReady(subject LandingSubject, report *readyreport.Report) bool {
	return report != nil && report.Schema == readyreport.Schema &&
		report.Branch == subject.Branch && report.Head == subject.Head &&
		report.MergeBase == subject.MergeBase && report.Mission == subject.Mission
}

func matchesVerifier(subject LandingSubject, revision string, record *verifier.Record) bool {
	return record != nil && record.Schema == 1 && record.ID != "" && revision != "" &&
		record.Check.Kind == "command" && record.Check.Revision == revision &&
		record.Project == subject.Project && record.Subject.BaseCommit == subject.MergeBase &&
		record.Subject.WorkCommit == subject.Head && record.Subject.PatchSHA256 == "" &&
		slices.Contains(verifier.AllOutcomes(), record.Outcome)
}

func isObjectID(id string) bool {
	if (len(id) != 40 && len(id) != 64) || strings.ToLower(id) != id {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil
}
