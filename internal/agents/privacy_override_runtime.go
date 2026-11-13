package agents

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	continuationpkg "github.com/CommandemAI/commandem/internal/continuation"
	"github.com/CommandemAI/commandem/internal/privacy"
	"github.com/CommandemAI/commandem/internal/privacygate"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
)

// ChatPrivacyOverride describes an authorized attempt, not provider delivery.
// The durable record and checked disclosure precede the write. A later write
// failure can leave both, without proving that any provider received the text.
type ChatPrivacyOverride struct {
	OccurrenceID   string   `json:"occurrence_id"`
	Route          string   `json:"route"`
	Classification string   `json:"classification"`
	Phase          string   `json:"phase"`
	MessageIDs     []string `json:"message_ids,omitempty"`
}

// All encoders for this opted-in stream share one write lock. An ignored short
// write in a legacy emitter must not turn a checked override notice into success.
type privacyChatWriter struct {
	mu      sync.Mutex
	out     io.Writer
	failure error
}

func (w *privacyChatWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.failure != nil {
		return 0, w.failure
	}
	n, err := w.out.Write(p)
	if err == nil && n != len(p) {
		err = io.ErrShortWrite
	}
	if err != nil {
		w.failure = err
	}
	return n, err
}

func preparePrivacyOverrideOutput(opts ChatOpts, out io.Writer) (ChatOpts, io.Writer) {
	if opts.PrivacyAuthorization == nil {
		return opts, out
	}
	wrapped := &privacyChatWriter{out: out}
	opts.privacyOverrideOutput = wrapped
	if opts.privacyOverrideStderr == nil {
		opts.privacyOverrideStderr = os.Stderr
	}
	opts.privacyOverridePhase = "startup"
	opts.privacyOverrideMessageIDs = nil
	return opts, wrapped
}

func privacyOverrideDiscloser(opts ChatOpts) func(privacygate.OverrideDisclosure) error {
	if opts.PrivacyAuthorization == nil || opts.privacyOverrideOutput == nil || opts.privacyOverrideStderr == nil {
		return nil
	}
	return func(use privacygate.OverrideDisclosure) error {
		text := "Project privacy override authorized this attempt for sensitive-content review."
		if use.Route == privacy.OverrideClassified {
			switch use.Classification {
			case privacy.ClassificationConfidential:
				text = "Project privacy override authorized this attempt for Confidential classification."
			case privacy.ClassificationRestricted:
				text = "Project privacy override authorized this attempt for Restricted classification."
			default:
				return fmt.Errorf("unsupported privacy override classification")
			}
		}
		line := []byte("commandem: " + text + "\n")
		n, err := opts.privacyOverrideStderr.Write(line)
		if err != nil {
			return err
		}
		if n != len(line) {
			return io.ErrShortWrite
		}
		useWire := &ChatPrivacyOverride{OccurrenceID: use.OccurrenceID, Route: string(use.Route), Classification: string(use.Classification), Phase: opts.privacyOverridePhase, MessageIDs: append([]string(nil), opts.privacyOverrideMessageIDs...)}
		event := ChatEvent{Event: "notice", Ts: nowRFC(), Text: text, PrivacyOverride: useWire}
		if len(useWire.MessageIDs) == 1 {
			event.UserMessageID = useWire.MessageIDs[0]
		}
		return json.NewEncoder(opts.privacyOverrideOutput).Encode(event)
	}
}

func privacyMessageIdentity(id string) bool {
	if len(id) == 0 || len(id) > 128 {
		return false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.' || c == ':') {
			return false
		}
	}
	return true
}

// A wire marker is a cooperating client's declaration, not authentication of
// same-UID software. Never accept owner_start from a turn, infer owner from a
// session grant, or use the steering ID to change ordinary turn semantics.
func privacyTurnOpts(opts ChatOpts, turn userTurn, phase string) ChatOpts {
	opts.privacyAuthorship = turn.Authorship
	opts.PrivacyOverrideOrigin = ""
	opts.privacyOverridePhase = phase
	opts.privacyOverrideMessageIDs = nil
	id := turn.PrivacyMessageID
	if turn.ID != "" {
		id = turn.ID
	}
	if privacyMessageIdentity(id) {
		opts.privacyOverrideMessageIDs = []string{id}
	}
	if turn.PrivacyOrigin == "owner" && privacyMessageIdentity(id) {
		opts.PrivacyOverrideOrigin = "owner"
	}
	return opts
}

// privacyAuthorshipOpts carries one turn's declared authorship to the gate on
// the ordinary (non-override) chat path.
func privacyAuthorshipOpts(opts ChatOpts, turn userTurn) ChatOpts {
	opts.privacyAuthorship = turn.Authorship
	return opts
}
func privacyAutomaticOpts(opts ChatOpts, phase string) ChatOpts {
	opts.privacyAuthorship = string(privacygate.AuthorAutomatic)
	opts.PrivacyOverrideOrigin = "automatic"
	opts.privacyOverridePhase = phase
	opts.privacyOverrideMessageIDs = nil
	return opts
}

// These fields exist only in the existing Commandem queue envelope. The
// classifier constructs them from admitted input; sendTurns strips them before
// combining provider messages. No provider envelope field conveys authority.
type privacyQueuedOrigin struct {
	Origin     string `json:"origin"`
	MessageID  string `json:"message_id"`
	Authorship string `json:"authorship,omitempty"`
	Text       string `json:"text,omitempty"`
	RoadmapRef string `json:"roadmap_ref,omitempty"`
	Sequence   int    `json:"sequence,omitempty"`
	steering   bool
}
type privacyQueuedClaudeInput struct {
	Input   json.RawMessage      `json:"commandem_input"`
	ID      string               `json:"commandem_id,omitempty"`
	Privacy *privacyQueuedOrigin `json:"commandem_privacy,omitempty"`
}

func privacyBatchOpts(opts ChatOpts, origins []privacyQueuedOrigin) ChatOpts {
	opts = privacyAutomaticOpts(opts, "turn")
	opts.privacyAuthorship = batchAuthorship(origins)
	allOwner := len(origins) > 0
	for _, o := range origins {
		if privacyMessageIdentity(o.MessageID) {
			opts.privacyOverrideMessageIDs = append(opts.privacyOverrideMessageIDs, o.MessageID)
		}
		if o.Origin != "owner" || !privacyMessageIdentity(o.MessageID) {
			allOwner = false
		}
	}
	if allOwner {
		opts.PrivacyOverrideOrigin = "owner"
	}
	if len(origins) == 1 && origins[0].steering {
		opts.privacyOverridePhase = "steer"
	}
	return opts
}

// batchAuthorship combines queued turns: one value only when every turn
// declares the same; owner_composed mixed with owner_relayed is owner_relayed
// (the weaker claim); any other mix, or an empty batch, is unknown.
func batchAuthorship(origins []privacyQueuedOrigin) string {
	if len(origins) == 0 {
		return string(privacygate.AuthorUnknown)
	}
	relayed, composed := false, 0
	first := origins[0].Authorship
	same := true
	for _, o := range origins {
		same = same && o.Authorship == first
		switch privacygate.Authorship(o.Authorship) {
		case privacygate.AuthorOwnerComposed:
			composed++
		case privacygate.AuthorOwnerRelayed:
			relayed = true
		}
	}
	if same {
		return first
	}
	if composed+countRelayed(origins) == len(origins) && relayed {
		return string(privacygate.AuthorOwnerRelayed)
	}
	return string(privacygate.AuthorUnknown)
}

func countRelayed(origins []privacyQueuedOrigin) int {
	n := 0
	for _, o := range origins {
		if privacygate.Authorship(o.Authorship) == privacygate.AuthorOwnerRelayed {
			n++
		}
	}
	return n
}

// Reuses existing holders/recorders. This is not a second queue, recovery store
// or authorization latch: the same serialized queue entries carry their local
// metadata and the existing reseed holder commits only a successful dispatch.
type privacyClaudeDispatch struct {
	reseed   *reseedHolder
	recorder *refusalRecorder
	tail     *convTail
	roadmap  *sessionRoadmapRecorder
	owner    string
}

// A local pipe bound, not a provider generation timeout. An unavailable
// deadline is a closed failure; no goroutine or unbounded fallback is started.
const privacyOverrideWriteBound = 5 * time.Second

func privacyClaudeWrite(opts ChatOpts, origins []privacyQueuedOrigin, input []byte, stdin io.Writer) (seed string, retErr error) {
	// Capture the same immutable batch identity before every possible failure,
	// including an unsupported writer or a failed channel deadline.
	dispatch := privacyBatchOpts(opts, origins)
	if opts.privacyOverrideOutput != nil {
		dispatch.privacyLabel = func(l ChatPrivacyLabel) {
			e := privacyLabelEvent(l, "")
			_ = json.NewEncoder(opts.privacyOverrideOutput).Encode(e)
		}
	}
	scope := privacyRecoveryBatchScope(origins)
	bounded, ok := stdin.(interface{ SetWriteDeadline(time.Time) error })
	if !ok {
		return "", newPrivacyPreflightFailure(dispatch, &privacyOverrideChannelFailure{}, scope)
	}
	if err := bounded.SetWriteDeadline(time.Now().Add(privacyOverrideWriteBound)); err != nil {
		return "", newPrivacyPreflightFailure(dispatch, &privacyOverrideChannelFailure{}, scope)
	}
	defer func() { retErr = errors.Join(retErr, bounded.SetWriteDeadline(time.Time{})) }()
	var holder *reseedHolder
	if opts.privacyClaudeDispatch != nil {
		holder = opts.privacyClaudeDispatch.reseed
	}
	d := opts.privacyClaudeDispatch
	// Reuse the existing recorder locks so an immediate provider result cannot
	// run before the successful dispatch has committed its matching result slot.
	if d != nil {
		if d.roadmap != nil {
			d.roadmap.mu.Lock()
			defer d.roadmap.mu.Unlock()
		}
		if d.recorder != nil {
			d.recorder.mu.Lock()
			defer d.recorder.mu.Unlock()
		}
		if d.tail != nil {
			d.tail.mu.Lock()
			defer d.tail.mu.Unlock()
		}
	}
	return holder.takeAfterCheck(func(seed string) error {
		wire := input
		if seed != "" {
			var err error
			wire, err = claudeUserMessage(continuationpkg.ComposeAutomaticInput(extractUserText(input), seed), nil)
			if err != nil {
				return err
			}
		}
		checked := dispatch
		checked.privacyCarried = seed
		if err := privacyPreflight(checked, "claude", extractUserText(input), true, scope); err != nil {
			return err
		}
		wire = append(wire, '\n')
		n, err := stdin.Write(wire)
		if err == nil && n != len(wire) {
			err = io.ErrShortWrite
		}
		if err == nil {
			privacyClaudeDelivered(opts, origins, seed, extractUserText(input))
		}
		return err
	})
}

func privacyRecoveryBatchScope(origins []privacyQueuedOrigin) privacyRecoveryScope {
	if len(origins) == 0 {
		return privacyRecoveryUnknown
	}
	turn, steer := false, false
	for _, origin := range origins {
		// Missing queue-origin metadata cannot establish an ordinary or steer
		// dispatch, even when neighboring entries carry valid metadata.
		if origin.Origin == "" || !privacyMessageIdentity(origin.MessageID) {
			return privacyRecoveryUnknown
		}
		if origin.steering {
			steer = true
		} else {
			turn = true
		}
	}
	if turn && steer {
		return privacyRecoveryMixed
	}
	if steer {
		return privacyRecoverySteer
	}
	return privacyRecoveryTurn
}
func privacyClaudeDelivered(opts ChatOpts, origins []privacyQueuedOrigin, seed, requestText string) {
	d := opts.privacyClaudeDispatch
	if d == nil || len(origins) == 0 {
		return
	}
	text := ""
	ref := origins[0].RoadmapRef
	for i, o := range origins {
		if i > 0 {
			text += "\n\n"
		}
		text += o.Text
		if o.RoadmapRef != ref {
			ref = ""
		}
	}
	if d.recorder != nil {
		d.recorder.lastTurn = text
		d.recorder.lastSeed = seed
	}
	if d.tail != nil {
		if text != "" {
			d.tail.msgs = append(d.tail.msgs, tailMsg{role: "user", text: text})
			if len(d.tail.msgs) > maxTailMsgs {
				d.tail.msgs = d.tail.msgs[len(d.tail.msgs)-maxTailMsgs:]
			}
		}
	}
	// One combined provider turn yields one result. Conflicting references are
	// deliberately unbound rather than attached to a different future result.
	if d.roadmap != nil {
		normalized, _ := sessiongraph.NormalizeMissionRef(opts.Project, ref)
		d.roadmap.pending = append(d.roadmap.pending, normalized)
	}
}

func decrementPrivacyPending(pending *atomic.Int32, n int32) {
	for {
		before := pending.Load()
		after := before - n
		if after < 0 {
			after = 0
		}
		if pending.CompareAndSwap(before, after) {
			return
		}
	}
}

// Observational filesystem capture runs outside the send/recorder/reseed locks.
// Project entry reads retain their existing behavior and are not part of the
// checked durable override authorization or the reader's progress guarantee.
func privacyClaudeCapture(opts ChatOpts, origins []privacyQueuedOrigin, seed, requestText string) {
	d := opts.privacyClaudeDispatch
	if d == nil || opts.Incognito || len(origins) == 0 {
		return
	}
	texts := make([]string, 0, len(origins))
	for _, o := range origins {
		texts = append(texts, o.Text)
	}
	captureClaudeContext(opts, d.owner, origins[0].Sequence, strings.Join(texts, "\n\n"), continuationpkg.ComposeAutomaticInput(requestText, seed), seed)
}

// A closed remedy for an unavailable checked channel, not a policy allow.
type privacyOverrideChannelFailure struct{}

func (*privacyOverrideChannelFailure) Error() string {
	return "privacy override send channel cannot enforce the required bounded write"
}
func (*privacyOverrideChannelFailure) PrivacyOverrideGuidance() string {
	return "Send channel: this client cannot make a checked bounded Privacy override send. Start a fresh local stdio session with a current compatible Commandem client. A project preference cannot override a failed send channel."
}
