package transitionplan

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/contextmanifest"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// BridgeDeliveryAcceptance is supplied only after the fresh destination
// request bytes have crossed the app-to-proxy stdin boundary and the provider
// has reported its real session identity. It proves delivery of context, not a
// successful provider result.
type BridgeDeliveryAcceptance struct {
	SchemaVersion int       `json:"schema_version"`
	ProjectID     string    `json:"project_id"`
	Provider      string    `json:"provider"`
	Account       string    `json:"account"`
	Model         string    `json:"model,omitempty"`
	Effort        string    `json:"effort,omitempty"`
	OwnerID       string    `json:"owner_id"`
	SessionID     string    `json:"session_id"`
	TurnID        string    `json:"turn_id"`
	TurnSequence  int       `json:"turn_sequence,omitempty"`
	RequestText   string    `json:"request_text"`
	WrittenAt     time.Time `json:"written_at"`
}

// SealBridgeDelivery rerenders the reviewed bridge from its revision-bound
// evidence, checks that the exact canonical payload crossed the boundary once,
// and only then promotes selected Matrix entries to delivered. It performs no
// filesystem I/O, so callers can prove the fail-closed contract independently
// from persistence.
func SealBridgeDelivery(plan Plan, preview BridgePreview, review BridgeReview,
	current CurrentBridgeEvidence, reviewed ReviewedBridge,
	acceptance BridgeDeliveryAcceptance,
) (contextmanifest.Manifest, error) {
	if acceptance.SchemaVersion != BridgeSchemaVersion || acceptance.OwnerID == "" ||
		acceptance.SessionID == "" || acceptance.TurnID == "" ||
		acceptance.TurnSequence < 1 || acceptance.WrittenAt.IsZero() {
		return contextmanifest.Manifest{}, errors.New("bridge delivery runtime identity is incomplete")
	}
	if plan.Destination.Session.Kind != "fresh" || plan.Destination.Session.NativeSessionID != "" ||
		plan.Destination.Session.MatrixNodeID != "" {
		return contextmanifest.Manifest{}, errors.New("bridge delivery destination is not fresh")
	}
	// Native session IDs belong to a provider/Profile namespace. A matching
	// opaque string in another namespace is not a resume of the source session.
	// Project/workspace changes, however, do not create another native namespace.
	if plan.Source != nil && acceptance.Provider == plan.Source.Provider &&
		normalizedBridgeAccount(acceptance.Account) == normalizedBridgeAccount(plan.Source.Account) &&
		acceptance.SessionID == plan.Source.Session.NativeSessionID {
		return contextmanifest.Manifest{}, errors.New("bridge delivery reused the source provider session")
	}
	if acceptance.ProjectID != plan.Destination.ProjectID ||
		acceptance.Provider != plan.Destination.Provider ||
		normalizedBridgeAccount(acceptance.Account) != normalizedBridgeAccount(plan.Destination.Account) {
		return contextmanifest.Manifest{}, errors.New("bridge delivery destination identity changed")
	}
	if plan.Destination.RequestedModel != "" && acceptance.Model != plan.Destination.RequestedModel {
		return contextmanifest.Manifest{}, errors.New("bridge delivery requested model changed")
	}
	if plan.Destination.RequestedEffort != "" && acceptance.Effort != plan.Destination.RequestedEffort {
		return contextmanifest.Manifest{}, errors.New("bridge delivery requested effort changed")
	}

	rerendered := RenderReviewedBridge(plan, preview, review, current)
	if rerendered.Status != "ready" || rerendered.Payload == "" || rerendered.ManifestDraft == nil ||
		reviewed.Status != "ready" || reviewed.Payload == "" || reviewed.ManifestDraft == nil ||
		rerendered.Payload != reviewed.Payload || rerendered.PayloadRevision != reviewed.PayloadRevision ||
		!reflect.DeepEqual(rerendered.ManifestDraft, reviewed.ManifestDraft) {
		return contextmanifest.Manifest{}, errors.New("reviewed bridge evidence or payload changed before delivery")
	}
	if strings.Count(acceptance.RequestText, reviewed.Payload) != 1 {
		return contextmanifest.Manifest{}, errors.New("request must contain the exact reviewed bridge payload once")
	}

	manifest := cloneBridgeManifest(*rerendered.ManifestDraft)
	if !manifest.CapturedAt.IsZero() || manifest.RunID != "" || manifest.SessionID != "" ||
		manifest.TurnSeq != 0 || manifest.TurnID != "" || manifest.Transition == nil {
		return contextmanifest.Manifest{}, errors.New("prospective bridge manifest already claims runtime delivery")
	}
	delivered := 0
	for index := range manifest.Entries {
		if manifest.Entries[index].State == "delivered" {
			return contextmanifest.Manifest{}, errors.New("prospective bridge manifest already contains delivered context")
		}
		if manifest.Entries[index].State == "selected" {
			manifest.Entries[index].State = "delivered"
			delivered++
		}
	}
	if delivered == 0 {
		return contextmanifest.Manifest{}, errors.New("prospective bridge manifest has no selected context")
	}
	manifest.CapturedAt = acceptance.WrittenAt.UTC()
	manifest.RunID = acceptance.OwnerID
	manifest.SessionID = acceptance.SessionID
	manifest.TurnSeq = acceptance.TurnSequence
	manifest.TurnID = acceptance.TurnID
	manifest.Agent = acceptance.Provider
	manifest.Project = acceptance.ProjectID
	manifest.Account = normalizedBridgeAccount(acceptance.Account)
	manifest.Model = acceptance.Model
	manifest.Effort = acceptance.Effort
	manifest.RequestBytes = len([]byte(acceptance.RequestText))
	manifest.TokenEstimate = (manifest.RequestBytes + 3) / 4
	manifest.Entries = append(manifest.Entries, contextmanifest.TextEntry(
		"delivered", "task", "turn:"+acceptance.TurnID, acceptance.RequestText,
		acceptance.ProjectID, manifest.Account, "user",
		&contextmanifest.Ref{Kind: "transcript", ID: acceptance.SessionID}))
	return manifest, nil
}

// WriteBridgeDelivery serializes delivery sealing across chats, then refuses
// to create a second manifest for an already-delivered transition. Identical
// retries return the original manifest; changed retries fail closed. Private or
// non-durable deliveries cannot create even a directory or lock. Callers may
// use SealBridgeDelivery for pure in-memory evidence instead.
func WriteBridgeDelivery(plan Plan, preview BridgePreview, review BridgeReview,
	current CurrentBridgeEvidence, reviewed ReviewedBridge,
	acceptance BridgeDeliveryAcceptance,
) (contextmanifest.Manifest, string, bool, error) {
	if plan.Privacy.Mode != PrivacyStandard || plan.Bridge.Delivery.Retention != "durable" {
		return contextmanifest.Manifest{}, "", false,
			errors.New("bridge delivery persistence requires standard privacy and durable retention")
	}
	base := support.Path("context_manifests")
	if base == "" {
		return contextmanifest.Manifest{}, "", false, errors.New("context manifest support directory unavailable")
	}
	if err := os.MkdirAll(base, 0o700); err != nil {
		return contextmanifest.Manifest{}, "", false, err
	}
	if err := os.Chmod(base, 0o700); err != nil {
		return contextmanifest.Manifest{}, "", false, err
	}
	release, err := store.Lock(filepath.Join(base, ".bridge-delivery"))
	if err != nil {
		return contextmanifest.Manifest{}, "", false, err
	}
	defer release()

	existing, err := contextmanifest.List(acceptance.OwnerID)
	if err != nil {
		return contextmanifest.Manifest{}, "", false, err
	}
	// A request-boundary retry carries the same transition and local turn but
	// normally leaves sequence allocation to this writer. Reuse the original
	// sequence before sealing so an acknowledgement lost after the atomic write
	// can be recognized as the same delivery instead of consuming a new turn.
	if acceptance.TurnSequence == 0 {
		for _, prior := range existing {
			if prior.Transition != nil && prior.Transition.TransitionID == plan.TransitionID {
				acceptance.TurnSequence = prior.TurnSeq
				break
			}
		}
		if acceptance.TurnSequence == 0 {
			acceptance.TurnSequence = contextmanifest.NextSequence(acceptance.OwnerID)
		}
	}
	manifest, err := SealBridgeDelivery(plan, preview, review, current, reviewed, acceptance)
	if err != nil {
		return contextmanifest.Manifest{}, "", false, err
	}
	for _, prior := range existing {
		if prior.Transition != nil && prior.Transition.TransitionID == plan.TransitionID {
			if sameBridgeDelivery(prior, manifest) {
				return prior, bridgeManifestID(prior), true, nil
			}
			return contextmanifest.Manifest{}, "", false,
				fmt.Errorf("transition %s was already delivered on another request", plan.TransitionID)
		}
		if prior.TurnSeq == manifest.TurnSeq {
			return contextmanifest.Manifest{}, "", false,
				fmt.Errorf("context turn %d is already occupied", manifest.TurnSeq)
		}
	}
	if _, err := contextmanifest.Write(manifest); err != nil {
		return contextmanifest.Manifest{}, "", false, err
	}
	return manifest, bridgeManifestID(manifest), false, nil
}

func sameBridgeDelivery(a, b contextmanifest.Manifest) bool {
	// Exact means exact: request text is stored only in this local manifest,
	// and every route/revision/time field participates. Comparing a handful of
	// identity fields could misclassify a changed same-length task as a retry.
	return reflect.DeepEqual(a, b)
}

func cloneBridgeManifest(value contextmanifest.Manifest) contextmanifest.Manifest {
	data, _ := json.Marshal(value)
	var cloned contextmanifest.Manifest
	_ = json.Unmarshal(data, &cloned)
	return cloned
}

func bridgeManifestID(manifest contextmanifest.Manifest) string {
	data, _ := json.Marshal(manifest)
	sum := sha256.Sum256(data)
	return "manifest:" + hex.EncodeToString(sum[:])
}

func normalizedBridgeAccount(value string) string {
	if value == "" {
		return "default"
	}
	return value
}
