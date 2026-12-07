package announce

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/support"
)

const (
	deliveryMaxFiles     = 500
	deliveryMaxBytes     = 64 * 1024
	deliveryMaxReceivers = 16
	deliveryMaxStages    = 8
	deliveryAckWindow    = 30 * time.Second
)

// Checked against the shared cross-version vocabulary by both clients.
const (
	deliveryLaneSelected         = "lane_selected"
	deliveryWriteStarted         = "write_started"
	deliveryBytesWritten         = "bytes_written"
	deliveryTurnStarted          = "turn_started"
	deliveryProviderAcknowledged = "provider_acknowledged"
	deliveryPrivacyRefused       = "privacy_refused"
	deliveryRetired              = "retired"
	deliveryAckUnknown           = "unknown"
	deliveryAckUnavailable       = "unavailable"
	deliveryAckCodexSteer        = "codex_steer"
	deliveryWriteFailed          = "write_failed"
	deliveryProcessRetired       = "process_retired"
	deliveryObserverCapacity     = "observer_capacity"
	deliveryConfirmationDeadline = "confirmation_deadline"
	deliveryObserverFailed       = "observer_failed"
	deliveryRoutingUnobserved    = "routing_unobserved"
)

// DeliveryStatus is observation beside a frozen routing receipt. It never
// supplies dispatch, replay, cancellation, or provider permission.
type DeliveryStatus struct {
	ID                   string                   `json:"id"`
	Status               string                   `json:"status"`
	SourceStatus         string                   `json:"source_status"`
	SelectedAt           *time.Time               `json:"selected_at,omitempty"`
	ConfirmationDeadline *time.Time               `json:"confirmation_deadline,omitempty"`
	Receivers            []DeliveryReceiverStatus `json:"receivers"`
	OverflowCount        int                      `json:"overflow_count"`
	Incomplete           bool                     `json:"incomplete"`
}

type DeliveryReceiverStatus struct {
	Lane            string          `json:"lane"`
	BubbleID        string          `json:"bubble_id,omitempty"`
	Generation      *int64          `json:"generation,omitempty"`
	Acknowledgement string          `json:"acknowledgement"`
	Status          string          `json:"status"`
	Label           string          `json:"label"`
	LastStage       string          `json:"last_stage"`
	Stages          []DeliveryStage `json:"stages"`
}

type DeliveryStage struct {
	Stage     string    `json:"stage"`
	At        time.Time `json:"at"`
	Reason    string    `json:"reason,omitempty"`
	EpisodeID string    `json:"episode_id,omitempty"`
}

type deliveryTrace struct {
	SchemaVersion        int                `json:"schema_version"`
	ID                   string             `json:"id"`
	SelectedAt           time.Time          `json:"selected_at"`
	ConfirmationDeadline time.Time          `json:"confirmation_deadline"`
	Receivers            []deliveryReceiver `json:"receivers"`
	OverflowCount        int                `json:"overflow_count"`
}

type deliveryReceiver struct {
	Lane            string          `json:"lane"`
	BubbleID        string          `json:"bubble_id,omitempty"`
	Generation      *int64          `json:"generation,omitempty"`
	Acknowledgement string          `json:"acknowledgement"`
	Stages          []DeliveryStage `json:"stages"`
}

var deliveryUUID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
var deliveryEpisode = regexp.MustCompile(`^pvr-[0-9a-f]{24}$`)

// DeliveryStatuses inspects the existing store without creating a support root.
func DeliveryStatuses(receipts []Receipt, now time.Time) ([]DeliveryStatus, string) {
	return ReadDeliveryStatuses(support.InspectionPath("announce_delivery"), receipts, now)
}

// ReadDeliveryStatuses never writes, repairs, migrates, or quarantines evidence.
// os.Root confines leaf opens to the inspected directory descriptor; identity,
// ownership, no-follow, link-count and byte bounds also apply to each file.
func ReadDeliveryStatuses(directory string, receipts []Receipt, now time.Time) ([]DeliveryStatus, string) {
	unavailable := func(source string) ([]DeliveryStatus, string) {
		out := make([]DeliveryStatus, 0, len(receipts))
		for _, receipt := range receipts {
			out = append(out, DeliveryStatus{ID: receipt.ID, Status: "observation_unavailable",
				SourceStatus: source, Receivers: []DeliveryReceiverStatus{}})
		}
		return out, source
	}
	if directory == "" {
		return unavailable("missing")
	}
	if now.IsZero() {
		return unavailable("invalid")
	}
	before, err := os.Lstat(directory)
	if errors.Is(err, os.ErrNotExist) {
		return unavailable("missing")
	}
	flags, supported := namedReadFlags()
	if err != nil || !supported || !namedDirectorySafe(before) {
		return unavailable("unsafe")
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return unavailable("unsafe")
	}
	defer root.Close()
	dir, err := root.Open(".")
	if err != nil {
		return unavailable("unsafe")
	}
	defer dir.Close()
	opened, err := dir.Stat()
	if err != nil || !namedDirectorySafe(opened) || !os.SameFile(before, opened) {
		return unavailable("unsafe")
	}
	entries, err := dir.ReadDir(deliveryMaxFiles + 5)
	if err != nil && !errors.Is(err, io.EOF) {
		return unavailable("unsafe")
	}
	if len(entries) > deliveryMaxFiles+4 {
		return unavailable("over_limit")
	}
	traces := make(map[string]deliveryTrace)
	for _, entry := range entries {
		name := entry.Name()
		// The native serial writer owns this fixed zero-byte private lock.
		// Validate the held descriptor exactly like a trace leaf, then omit it
		// from JSON parsing. A name-only exception would admit unsafe objects.
		if name == ".delivery.lck" {
			body, safe := readDeliveryFile(root, name, flags)
			if !safe || len(body) != 0 {
				return unavailable("unsafe")
			}
			continue
		}
		// A bounded allowance for the native writer's atomic temporary files.
		if strings.HasPrefix(name, ".") && strings.HasSuffix(name, ".tmp") {
			continue
		}
		if filepath.Ext(name) != ".json" || !validBoundedToken(strings.TrimSuffix(name, ".json"), maxReceiptIDBytes) {
			return unavailable("invalid")
		}
		if len(traces) == deliveryMaxFiles {
			return unavailable("over_limit")
		}
		body, safe := readDeliveryFile(root, name, flags)
		if !safe {
			return unavailable("unsafe")
		}
		var trace deliveryTrace
		if json.Unmarshal(body, &trace) != nil || name != trace.ID+".json" || !validDeliveryTrace(&trace, now) {
			return unavailable("invalid")
		}
		traces[trace.ID] = trace
	}
	after, err := os.Lstat(directory)
	if err != nil || !namedDirectorySafe(after) || !os.SameFile(opened, after) {
		return unavailable("unsafe")
	}
	out := make([]DeliveryStatus, 0, len(receipts))
	seen := make(map[string]bool)
	for _, receipt := range receipts {
		if !validBoundedToken(receipt.ID, maxReceiptIDBytes) || seen[receipt.ID] {
			return unavailable("invalid")
		}
		seen[receipt.ID] = true
		trace, exists := traces[receipt.ID]
		if !exists {
			status, source := "observation_unavailable", "missing"
			if len(traces) == deliveryMaxFiles {
				status, source = "observation_capacity", "capacity"
			}
			out = append(out, DeliveryStatus{ID: receipt.ID, Status: status,
				SourceStatus: source, Receivers: []DeliveryReceiverStatus{}})
			continue
		}
		out = append(out, projectDeliveryStatus(trace, receipt, now))
	}
	return out, "available"
}

func readDeliveryFile(root *os.Root, name string, flags int) ([]byte, bool) {
	before, err := root.Lstat(name)
	if err != nil || !namedDataFileSafe(before) || before.Size() > deliveryMaxBytes {
		return nil, false
	}
	file, err := root.OpenFile(name, flags, 0)
	if err != nil {
		return nil, false
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !namedDataFileSafe(opened) || !os.SameFile(before, opened) || opened.Size() > deliveryMaxBytes {
		return nil, false
	}
	body, err := io.ReadAll(io.LimitReader(file, deliveryMaxBytes+1))
	if err != nil || len(body) > deliveryMaxBytes {
		return nil, false
	}
	after, err := root.Lstat(name)
	return body, err == nil && namedDataFileSafe(after) && os.SameFile(opened, after) &&
		opened.Size() == after.Size() && opened.ModTime().Equal(after.ModTime())
}

func validDeliveryTrace(trace *deliveryTrace, now time.Time) bool {
	if trace.SchemaVersion != 1 || !validBoundedToken(trace.ID, maxReceiptIDBytes) || trace.SelectedAt.IsZero() ||
		trace.SelectedAt.After(now) || trace.ConfirmationDeadline.Sub(trace.SelectedAt) != deliveryAckWindow ||
		trace.OverflowCount < 0 || len(trace.Receivers) > deliveryMaxReceivers ||
		(len(trace.Receivers) == 0 && trace.OverflowCount == 0) {
		return false
	}
	seen := make(map[string]bool)
	for i := range trace.Receivers {
		r := &trace.Receivers[i]
		if !ValidLaneAddress(r.Lane) || len(r.Lane) > maxLaneBytes || seen[r.Lane] ||
			(r.BubbleID != "" && !deliveryUUID.MatchString(r.BubbleID)) || (r.Generation != nil && *r.Generation < 0) {
			return false
		}
		seen[r.Lane] = true
		switch r.Acknowledgement {
		case deliveryAckUnknown, deliveryAckUnavailable:
		case deliveryAckCodexSteer:
			if r.BubbleID == "" || r.Generation == nil || !strings.HasPrefix(r.Lane, "codex@") {
				return false
			}
		default:
			return false
		}
		stages := make([]DeliveryStage, 0, deliveryMaxStages)
		indices := make(map[string]int)
		prior := trace.SelectedAt
		for _, stage := range r.Stages {
			if stage.At.IsZero() || stage.At.Before(prior) || stage.At.After(now) ||
				(stage.EpisodeID != "" && !deliveryEpisode.MatchString(stage.EpisodeID)) {
				return false
			}
			prior = stage.At
			switch stage.Stage {
			case deliveryLaneSelected, deliveryWriteStarted, deliveryBytesWritten, deliveryTurnStarted, deliveryProviderAcknowledged, deliveryPrivacyRefused, deliveryRetired:
			default:
				return false
			}
			switch stage.Reason {
			case "", deliveryWriteFailed, deliveryPrivacyRefused, deliveryProcessRetired, deliveryObserverCapacity, deliveryConfirmationDeadline, deliveryObserverFailed, deliveryRoutingUnobserved:
			default:
				return false
			}
			if at, duplicate := indices[stage.Stage]; duplicate {
				old := &stages[at]
				if (old.Reason != "" && stage.Reason != "" && old.Reason != stage.Reason) ||
					(old.EpisodeID != "" && stage.EpisodeID != "" && old.EpisodeID != stage.EpisodeID) {
					return false
				}
				if stage.Reason != "" {
					old.Reason = stage.Reason
				}
				if stage.EpisodeID != "" {
					old.EpisodeID = stage.EpisodeID
				}
				continue
			}
			indices[stage.Stage] = len(stages)
			stages = append(stages, stage)
		}
		selected, hasSelected := indices[deliveryLaneSelected]
		start, hasStart := indices[deliveryWriteStarted]
		written, hasWritten := indices[deliveryBytesWritten]
		turned, hasTurn := indices[deliveryTurnStarted]
		ack, hasAck := indices[deliveryProviderAcknowledged]
		if len(stages) > deliveryMaxStages || !hasSelected || selected != 0 ||
			(hasWritten && (!hasStart || start >= written)) ||
			(hasTurn && (!hasWritten || written >= turned)) ||
			// A provider may acknowledge while the writer is still returning
			// from write(2). Both observations are required, in either order.
			(hasAck && (r.Acknowledgement != deliveryAckCodexSteer || !hasStart || !hasWritten || start >= ack)) {
			return false
		}
		r.Stages = stages
	}
	return true
}

func projectDeliveryStatus(trace deliveryTrace, receipt Receipt, now time.Time) DeliveryStatus {
	out := DeliveryStatus{ID: trace.ID, SourceStatus: "available", SelectedAt: &trace.SelectedAt,
		ConfirmationDeadline: &trace.ConfirmationDeadline, Receivers: []DeliveryReceiverStatus{},
		OverflowCount: trace.OverflowCount, Incomplete: trace.OverflowCount > 0}
	states := make(map[string]bool)
	for _, receiver := range trace.Receivers {
		r := DeliveryReceiverStatus{Lane: receiver.Lane, BubbleID: receiver.BubbleID, Generation: receiver.Generation,
			Acknowledgement: receiver.Acknowledgement, Stages: receiver.Stages}
		present := make(map[string]bool)
		failed, refused, capacity, deadlineRetired, observerFailed, routed := false, false, false, false, false, false
		for _, stage := range receiver.Stages {
			if stage.Stage != deliveryRetired {
				r.LastStage = stage.Stage
			}
			present[stage.Stage] = true
			failed = failed || stage.Reason == deliveryWriteFailed
			refused = refused || stage.Stage == deliveryPrivacyRefused || stage.Reason == deliveryPrivacyRefused
			capacity = capacity || stage.Reason == deliveryObserverCapacity
			deadlineRetired = deadlineRetired || (stage.Stage == deliveryRetired && stage.Reason == deliveryConfirmationDeadline)
			observerFailed = observerFailed || stage.Reason == deliveryObserverFailed
			routed = routed || stage.Reason == deliveryRoutingUnobserved
		}
		switch {
		case failed:
			r.Status = deliveryWriteFailed
		case refused:
			r.Status = deliveryPrivacyRefused
		case capacity:
			r.Status = "incomplete"
			out.Incomplete = true
		case observerFailed:
			r.Status = "observation_incomplete"
			out.Incomplete = true
		case routed:
			r.Status = deliveryRoutingUnobserved
			out.Incomplete = true
		case present[deliveryProviderAcknowledged]:
			r.Status = deliveryProviderAcknowledged
		case present[deliveryTurnStarted]:
			r.Status = deliveryTurnStarted
		case present[deliveryBytesWritten] && receiver.Acknowledgement == deliveryAckUnavailable:
			// This input has no provider acknowledgement. The recorded write
			// is the delivery fact (2026-12-07). A turn start is its own state.
			r.Status = "delivered"
		case receiver.Acknowledgement == deliveryAckUnavailable:
			r.Status = "acknowledgement_unavailable"
		case receiver.Acknowledgement == deliveryAckUnknown:
			r.Status = "coverage_unknown"
		case deadlineRetired && !now.Before(trace.ConfirmationDeadline):
			r.Status = "not_confirmed"
		case present[deliveryRetired]:
			r.Status = deliveryRetired
		case !now.Before(trace.ConfirmationDeadline):
			// Missing/dead observer evidence is not a provider timeout.
			// Only the successfully persisted deadline observation above
			// may establish that the acknowledgement was not confirmed.
			r.Status = "observation_incomplete"
			out.Incomplete = true
		default:
			r.Status = "awaiting_confirmation"
		}
		r.Label = DeliveryStatusLabel(DeliveryStatus{Status: r.Status})
		states[r.Status] = true
		out.Receivers = append(out.Receivers, r)
	}
	// An omitted receiver can never turn the observed subset into an all-ack
	// claim. Legacy fanout counts expose incomplete sidecars without backfill.
	if receipt.MatchingLanes > len(trace.Receivers) || len(trace.Receivers) == 0 {
		out.Incomplete = true
	}
	switch {
	case len(states) > 1:
		out.Status = "mixed"
	case len(states) == 1:
		for state := range states {
			out.Status = state
		}
	default:
		out.Status = "incomplete"
	}
	if out.Incomplete && out.Status == deliveryProviderAcknowledged {
		out.Status = "incomplete"
	}
	return out
}

// DeliveryStatusLabel is deliberately independent of legacy OutcomeDelivered.
func DeliveryStatusLabel(status DeliveryStatus) string {
	switch status.Status {
	case deliveryProviderAcknowledged:
		return "accepted by agent"
	case deliveryRoutingUnobserved:
		return "observation unavailable after routing"
	case "observation_capacity":
		return "trace capacity reached; observation unavailable"
	case "observation_unavailable":
		return "delivery observation unavailable"
	case "observation_incomplete":
		return "delivery observation incomplete"
	case "delivered":
		return "delivered"
	case deliveryTurnStarted:
		return "turn started"
	case "acknowledgement_unavailable":
		return "acknowledgement unavailable"
	case "coverage_unknown":
		return "acknowledgement coverage unknown"
	case "awaiting_confirmation":
		return "awaiting confirmation"
	case "not_confirmed":
		return "not confirmed"
	case deliveryWriteFailed:
		return "write failed"
	case deliveryPrivacyRefused:
		return "privacy refused"
	case deliveryRetired:
		return "retired without confirmation"
	case "mixed":
		return "mixed receiver observations"
	case "incomplete":
		return "incomplete observation"
	default:
		return "confirmation unavailable"
	}
}
