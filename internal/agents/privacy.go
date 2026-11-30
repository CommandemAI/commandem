package agents

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"

	"github.com/CommandemAI/commandem/internal/privacygate"
	"github.com/CommandemAI/commandem/internal/privacyrecovery"
	"github.com/CommandemAI/commandem/internal/support"
)

// ChatPrivacyPhase is a closed wire value shared with contract/vocab.json.
type ChatPrivacyPhase string

const (
	ChatPrivacyPhaseStartup      ChatPrivacyPhase = "startup"
	ChatPrivacyPhaseTurn         ChatPrivacyPhase = "turn"
	ChatPrivacyPhaseSteer        ChatPrivacyPhase = "steer"
	ChatPrivacyPhaseContinuation ChatPrivacyPhase = "continuation"
)

// ChatPrivacyLabel is the content-free label for an owner-written message that
// carried personal data and was admitted. Categories are finding kinds such as
// email_address; no value, line or path ever appears. It rides a `notice` event
// (field privacy_label) whose user_message_id names the admitted turn.
type ChatPrivacyLabel struct {
	MessageID       string   `json:"message_id,omitempty"`
	Categories      []string `json:"categories"`
	InsertedContent bool     `json:"inserted_content,omitempty"`
	RuleID          string   `json:"rule_id"`
	RuleSource      string   `json:"rule_source"`
	Authorship      string   `json:"authorship"`
	Covered         bool     `json:"covered,omitempty"`
}

// ChatPrivacyIssue is a content-free description of a failed privacy check.
// Kind is blocked, review_required, or check_failed; Phase is startup, turn,
// steer, or continuation. AuditFailed is independent of the policy's original disposition.
type ChatPrivacyIssue struct {
	Kind        string `json:"kind"`
	Phase       string `json:"phase"`
	AuditFailed bool   `json:"audit_failed"`
	// Additive. OccurrenceID names this refusal for a `privacy_ack` input line;
	// Ackable says whether an ack is accepted (false for blocks and the owner
	// rule "block"); Categories are finding kinds, never values.
	OccurrenceID string   `json:"occurrence_id,omitempty"`
	Ackable      bool     `json:"ackable,omitempty"`
	Categories   []string `json:"categories,omitempty"`
	// Additive, closed vocabulary only: why this was refused, so a client can
	// name the reason on a card that cannot be answered. Cause is the gate's
	// decision branch (privacy.DecisionCause: credential, strict_mode,
	// classification_posture, ...). RuleID and RuleSource name the
	// personal-data rule and the setting behind it when one applied;
	// Authorship is the resolved authorship of the refused text.
	RuleID     string `json:"rule_id,omitempty"`
	RuleSource string `json:"rule_source,omitempty"`
	Authorship string `json:"authorship,omitempty"`
	Cause      string `json:"cause,omitempty"`
}

// ChatPrivacyAck is the content-free reply to a privacy_ack input line:
// {"type":"privacy_ack","occurrence_id":"po-..."}. After accepted=true the
// client resends the message; the acknowledged values are covered for the
// session. It rides a `notice` event (field privacy_ack).
type ChatPrivacyAck struct {
	OccurrenceID string `json:"occurrence_id"`
	Accepted     bool   `json:"accepted"`
	Reason       string `json:"reason,omitempty"`
}

func privacyAckEvent(occurrence string) ChatEvent {
	ack := &ChatPrivacyAck{OccurrenceID: occurrence, Accepted: true}
	text := "Privacy acknowledged. Send the message again."
	if err := privacygate.Acknowledge(occurrence); err != nil {
		ack.Accepted, ack.Reason = false, err.Error()
		text = "Privacy acknowledgement was not accepted: " + err.Error()
	}
	return ChatEvent{Event: "notice", Ts: nowRFC(), Text: text, PrivacyAck: ack}
}

// Keep returned errors compatible while marking their provenance for the wire
// translator. Ordinary provider failures must never be classified by their text.
type privacyPreflightFailure struct {
	cause    error
	recovery *privacyFailureRecovery
}

// Non-chat runs retain their existing run Inbox path. Missing scope metadata
// never silently opts a legacy caller into Standard recovery persistence.
type privacyRecoveryScope string

const (
	privacyRecoveryStartup      privacyRecoveryScope = "startup"
	privacyRecoveryTurn         privacyRecoveryScope = "turn"
	privacyRecoverySteer        privacyRecoveryScope = "steer"
	privacyRecoveryContinuation privacyRecoveryScope = "continuation"
	privacyRecoveryMixed        privacyRecoveryScope = "mixed"
	privacyRecoveryUnknown      privacyRecoveryScope = "unknown"
	privacyRecoveryNonChat      privacyRecoveryScope = "non_chat"
)

type privacyFailureRecovery struct {
	descriptor privacyrecovery.Descriptor
	root       string
	valid      bool
	once       sync.Once
	episode    *privacyrecovery.Episode
	item       *privacyrecovery.Item
}

func newPrivacyPreflightFailure(opts ChatOpts, cause error, scope privacyRecoveryScope) *privacyPreflightFailure {
	failure := &privacyPreflightFailure{cause: cause}
	if scope == privacyRecoveryNonChat {
		return failure
	}
	state := &privacyFailureRecovery{}
	failure.recovery = state
	issue := privacyChatEvent(ChatEvent{}, failure, "turn").Privacy
	if issue == nil {
		return failure
	}
	descriptor, err := privacyrecovery.NewDescriptor(privacyrecovery.Context{Project: opts.Project,
		Scope: privacyrecovery.Scope(scope), Incognito: opts.Incognito, PrivacyMode: opts.PrivacyMode},
		privacyrecovery.Kind(issue.Kind), issue.AuditFailed)
	if err != nil {
		return failure
	}
	state.descriptor, state.valid = descriptor, true
	if descriptor.Retention == privacyrecovery.Standard {
		state.root = support.CurrentDir()
	}
	return failure
}

func privacyRecoveryTurnScope(opts ChatOpts) privacyRecoveryScope {
	if opts.privacyRecoveryNonChat {
		return privacyRecoveryNonChat
	}
	if opts.privacyRecoveryContinuation {
		return privacyRecoveryContinuation
	}
	return privacyRecoveryTurn
}

func privacyRecoveryInputScope(turn userTurn) privacyRecoveryScope {
	if turn.ID != "" {
		return privacyRecoverySteer
	}
	return privacyRecoveryTurn
}

// All production calls share the process-global finite worker manager. This
// seam allows source-bound controls to prove publication without a provider.
var privacyRecoveryPublish = func(ctx context.Context, root string, episode privacyrecovery.Episode) privacyrecovery.Response {
	return privacyrecovery.DefaultClient().DoAt(ctx, root, privacyrecovery.Request{Operation: privacyrecovery.OperationPublish, Episode: &episode})
}

// The pure classifier is also called on empty events by adapters. Only
// this final outgoing error boundary may publish, once per captured failure.
func privacyRecoveryChatEvent(event ChatEvent, err error, phase string) ChatEvent {
	event = privacyChatEvent(event, err, phase)
	if event.Privacy == nil || (event.Event != "error" && event.Event != "steer_failed") {
		return event
	}
	if event.Event == "error" {
		event.ErrorClass = chatErrorBlockedSend
	}
	var failure *privacyPreflightFailure
	if !errors.As(err, &failure) {
		return event
	}
	state := failure.recovery
	if state == nil || !state.valid {
		event.Message += " A recovery notice could not be created; recovery coverage is incomplete."
		return event
	}
	state.once.Do(func() {
		publication := privacyrecovery.InMemory
		if state.descriptor.Retention == privacyrecovery.Standard {
			publication = privacyrecovery.Saved
		}
		episode, makeErr := privacyrecovery.NewEpisode(state.descriptor, publication, privacyrecovery.NoReason)
		if makeErr != nil {
			return
		}
		if publication == privacyrecovery.Saved {
			response := privacyRecoveryPublish(context.Background(), state.root, episode)
			if response.SchemaVersion == privacyrecovery.SchemaVersion && response.Reason == privacyrecovery.NoReason && !response.Unknown && response.Episode != nil && response.Episode.Validate() == nil &&
				privacyrecovery.SameDescriptor(state.descriptor, response.Episode.Descriptor) && response.Episode.Publication == privacyrecovery.Saved {
				episode = *response.Episode
			} else {
				publication, reason := privacyrecovery.Unavailable, response.Reason
				if response.Unknown {
					publication = privacyrecovery.PersistenceUnknown
				}
				candidate, candidateErr := privacyrecovery.NewEpisode(state.descriptor, publication, reason)
				if candidateErr != nil {
					candidate, _ = privacyrecovery.NewEpisode(state.descriptor, publication, privacyrecovery.IOFailed)
				}
				episode = candidate
			}
		}
		item, itemErr := privacyrecovery.ProjectItem(episode)
		if itemErr != nil {
			return
		}
		state.episode, state.item = &episode, &item
	})
	event.PrivacyRecovery, event.PrivacyRecoveryItem = state.episode, state.item
	if state.episode == nil {
		event.Message += " A recovery notice could not be created; recovery coverage is incomplete."
	}
	return event
}

func (e *privacyPreflightFailure) Error() string { return e.cause.Error() }
func (e *privacyPreflightFailure) Unwrap() error { return e.cause }

// A typed prior admission proves that the ORIGINAL request was accepted. A
// later automatic continuation refusal must neither restore that original as
// unsent nor record its context as denied. This marker never changes retry policy.
type privacyContinuationFailure struct{ cause error }

func (e *privacyContinuationFailure) Error() string {
	return "privacy prevented an automatic continuation after the original request was accepted"
}
func (e *privacyContinuationFailure) Unwrap() error { return e.cause }

func privacyOriginalWasDenied(err error) bool {
	var failure *privacyPreflightFailure
	var continuation *privacyContinuationFailure
	return errors.As(err, &failure) && !errors.As(err, &continuation)
}

// This separate marker records a successful event write, not merely a failed
// check. Outer stream boundaries may suppress their fallback only on this proof.
type emittedPrivacyChatError struct{ cause error }

func (e *emittedPrivacyChatError) Error() string                 { return e.cause.Error() }
func (e *emittedPrivacyChatError) Unwrap() error                 { return e.cause }
func (e *emittedPrivacyChatError) PrivacyChatEventEmitted() bool { return true }

// privacyChatEvent changes only outgoing privacy failures. It deliberately
// preserves event disposition, identity, and the original returned error chain.
func privacyChatEvent(event ChatEvent, err error, phase string) ChatEvent {
	var failure *privacyPreflightFailure
	if !errors.As(err, &failure) {
		return event
	}
	var continuation *privacyContinuationFailure
	if errors.As(err, &continuation) {
		phase = string(ChatPrivacyPhaseContinuation)
	}
	switch ChatPrivacyPhase(phase) {
	case ChatPrivacyPhaseStartup, ChatPrivacyPhaseTurn, ChatPrivacyPhaseSteer, ChatPrivacyPhaseContinuation:
	default:
		return event
	}
	issue := &ChatPrivacyIssue{Kind: "check_failed", Phase: phase}
	event.Message = "privacy gate check failed: this request was not sent. Review the project's Privacy settings before trying again."
	var refusal *privacygate.Refusal
	if errors.As(failure, &refusal) {
		d := refusal.Result.Decision
		issue.RuleID, issue.RuleSource, issue.Authorship, issue.Cause = d.RuleID, d.RuleSource, d.Authorship, string(d.Cause)
		if refusal.AckRequired {
			issue.Kind = "review_required"
			issue.OccurrenceID, issue.Ackable, issue.Categories = refusal.OccurrenceID, refusal.Ackable, refusal.Categories
			event.Message = "privacy gate requires acknowledgement: review the project's Privacy settings before trying again."
		} else {
			issue.Kind = "blocked"
			event.Message = "privacy gate blocked launch: this request was not sent. Review the project's Privacy settings."
		}
	}
	if continuation != nil {
		event.Message = "The original request was already accepted. Privacy prevented the automatic continuation; that continuation was not sent. Review the project's Privacy settings before choosing how to continue."
	}
	var auditFailure interface{ PrivacyAuditCause() string }
	if errors.As(failure, &auditFailure) {
		issue.AuditFailed = true
		event.Message += " Privacy auditing could not be completed."
	}
	var guidance interface{ PrivacyOverrideGuidance() string }
	if errors.As(failure, &guidance) {
		event.Message += " " + guidance.PrivacyOverrideGuidance()
	}
	event.Privacy = issue
	return event
}

// privacyPreflight is the single agents-package path into the Data Use Gate.
// Callers place it immediately before provider process creation or, for a
// persistent chat, before writing each new user payload to that process.
func privacyPreflight(opts ChatOpts, provider, prompt string, opaqueWorkspace bool, scopes ...privacyRecoveryScope) error {
	if opts.Unattended || os.Getenv("COMMANDEM_AGENT_RUN") != "" || os.Getenv("COMMANDEM_PLUGIN") != "" {
		opts.PrivacyOverrideOrigin = ""
		// No ack and no owner claim survives an agent process. The gate also
		// enforces this; stating it here keeps the seam honest on its own.
		opts.PrivacyAcknowledged = false
		opts.privacyAuthorship = string(privacygate.AuthorAgent)
	}
	trigger := privacyTriggerKind(opts, scopes)
	result, err := privacygate.Check(privacygate.Request{
		TriggerKind:    trigger,
		Authorship:     opts.privacyAuthorship,
		CarriedContext: opts.privacyCarried,
		Project:        opts.Project,
		WorkingDir:     opts.WorkingDir,
		Provider:       provider,
		Account:        opts.Account,
		Prompt:         prompt,
		Unattended:     opts.Unattended,
		// The chat session's legacy ack: terminal only, one request (the gate).
		ProcessAck:            opts.PrivacyAcknowledged,
		OpaqueWorkspace:       opaqueWorkspace,
		PrivacyMode:           opts.PrivacyMode,
		OverrideAuthorization: opts.PrivacyAuthorization,
		OverrideOrigin:        opts.PrivacyOverrideOrigin,
		OverrideDisclose:      privacyOverrideDiscloser(opts),
		ProfileHome:           opts.PrivacyProfileHome,
		RuntimeHome:           opts.AgentHome,
	})
	if err != nil {
		if len(scopes) == 1 {
			return newPrivacyPreflightFailure(opts, err, scopes[0])
		}
		return &privacyPreflightFailure{cause: err}
	}
	if result.Decision.Labelled && opts.privacyLabel != nil {
		id := ""
		if len(opts.privacyOverrideMessageIDs) == 1 {
			id = opts.privacyOverrideMessageIDs[0]
		}
		opts.privacyLabel(ChatPrivacyLabel{MessageID: id, Categories: result.Categories,
			InsertedContent: result.Decision.InsertedContent, RuleID: result.Decision.RuleID,
			RuleSource: result.Decision.RuleSource, Authorship: result.Decision.Authorship})
	}
	// An unattended run has no chat to label: note the kinds on its run so
	// the run receipt and Debrief can say personal data was sent.
	if result.Decision.Labelled && opts.Unattended {
		notePrivacyRunLabel(opts.privacyRunID, result.Categories)
	}
	return nil
}

// privacyTriggerKind records the real trigger on the receipt. Receipts used to
// say provider_launch for every chat turn, so a typed turn could not be told
// from an unattended launch except by the unattended bool.
func privacyTriggerKind(opts ChatOpts, scopes []privacyRecoveryScope) string {
	if len(scopes) != 1 {
		return ""
	}
	switch scopes[0] {
	case privacyRecoveryStartup:
		return privacygate.TriggerChatStartup
	case privacyRecoverySteer:
		return privacygate.TriggerChatSteer
	case privacyRecoveryContinuation:
		return privacygate.TriggerChatContinuation
	case privacyRecoveryTurn, privacyRecoveryMixed:
		return privacygate.TriggerChatTurn
	case privacyRecoveryNonChat:
		if opts.Unattended {
			return privacygate.TriggerRunLaunch
		}
	}
	return ""
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// privacyLabelEvent builds the additive `notice` carrying a label. Old clients
// render the text as an ordinary notice and ignore privacy_label.
func privacyLabelEvent(l ChatPrivacyLabel, messageID string) ChatEvent {
	if l.MessageID == "" {
		l.MessageID = messageID
	}
	text := "Personal data detected (" + strings.Join(l.Categories, ", ") + "); sent, not blocked."
	if l.InsertedContent {
		text = "Personal data detected (" + strings.Join(l.Categories, ", ") + ") in inserted content; sent, not blocked."
	}
	return ChatEvent{Event: "notice", Ts: nowRFC(), Text: text, UserMessageID: l.MessageID, PrivacyLabel: &l}
}

func privacyLabelEmitter(emit func(ChatEvent), messageID string) func(ChatPrivacyLabel) {
	return func(l ChatPrivacyLabel) { emit(privacyLabelEvent(l, messageID)) }
}
