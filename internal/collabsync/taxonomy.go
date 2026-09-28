package collabsync

// ConversationSchemaVersion versions the product-level distinction between
// Notes, Comments, Board Messages, Agent Chat, and external tracker comments.
// It is separate from SchemaVersion because the taxonomy is also consumed by
// surfaces that do not participate in Notes & Comments synchronization.
const ConversationSchemaVersion = 1

// ConversationKind identifies what an action opens. These values are a wire
// contract: UI labels and icons may evolve, but callers must not route one kind
// through another kind's persistence or delivery path.
type ConversationKind string

const (
	ConversationPrivateNote            ConversationKind = "private_note"
	ConversationLocalComment           ConversationKind = "local_comment"
	ConversationBoardMessage           ConversationKind = "board_message"
	ConversationAgentChat              ConversationKind = "agent_chat"
	ConversationExternalTrackerComment ConversationKind = "external_tracker_comment"
)

type AudienceSemantics string

const (
	AudienceOwnerPrivate    AudienceSemantics = "owner_private"
	AudienceLocalProject    AudienceSemantics = "local_project"
	AudienceAddressed       AudienceSemantics = "addressed_projects"
	AudienceProviderSession AudienceSemantics = "provider_session"
	AudienceExternal        AudienceSemantics = "reviewed_external"
)

type PersistenceSemantics string

const (
	PersistenceNoteRevisions  PersistenceSemantics = "native_note_revisions"
	PersistenceCommentThread  PersistenceSemantics = "native_comment_thread"
	PersistenceBoardStore     PersistenceSemantics = "board_message_store"
	PersistenceProviderChat   PersistenceSemantics = "provider_session_and_local_index"
	PersistenceExternalThread PersistenceSemantics = "external_thread_with_binding_and_receipt"
)

type NotificationSemantics string

const (
	NotifyExplicitWatchers NotificationSemantics = "explicit_mentions_or_watchers"
	NotifyThreadPolicy     NotificationSemantics = "mentions_watchers_and_thread_policy"
	NotifyUnreadRecipient  NotificationSemantics = "addressed_recipient_unread"
	NotifyProviderState    NotificationSemantics = "provider_turn_and_attention_state"
	NotifyExternalPolicy   NotificationSemantics = "external_mentions_watchers_and_sync_failures"
)

type FailureSemantics string

const (
	FailureKeepLocalDraft    FailureSemantics = "keep_local_draft"
	FailureKeepLocalComment  FailureSemantics = "keep_local_comment_and_retry_mirror"
	FailureKeepBoardDraft    FailureSemantics = "preserve_board_draft_for_retry"
	FailurePreserveChatTurn  FailureSemantics = "preserve_prompt_and_session_for_retry"
	FailureKeepExternalDraft FailureSemantics = "keep_reviewed_external_draft"
)

// ConversationDefinition is the provider-neutral routing description used by
// product surfaces. TargetKinds is empty only when a future kind owns a target
// outside the native Project/Campaign/Mission hierarchy.
type ConversationDefinition struct {
	SchemaVersion int                   `json:"schema_version"`
	Kind          ConversationKind      `json:"kind"`
	Label         string                `json:"label"`
	TargetKinds   []TargetKind          `json:"target_kinds"`
	Audience      AudienceSemantics     `json:"audience"`
	Persistence   PersistenceSemantics  `json:"persistence"`
	Notifications NotificationSemantics `json:"notifications"`
	Failure       FailureSemantics      `json:"failure"`
	StartsAgent   bool                  `json:"starts_agent"`
	ConsumesQuota bool                  `json:"consumes_quota"`
	ExternalWrite bool                  `json:"external_write"`
}

var conversationDefinitions = []ConversationDefinition{
	{
		SchemaVersion: ConversationSchemaVersion,
		Kind:          ConversationPrivateNote, Label: "Private Note",
		TargetKinds: []TargetKind{TargetProject, TargetCampaign, TargetMission},
		Audience:    AudienceOwnerPrivate, Persistence: PersistenceNoteRevisions,
		Notifications: NotifyExplicitWatchers, Failure: FailureKeepLocalDraft,
	},
	{
		SchemaVersion: ConversationSchemaVersion,
		Kind:          ConversationLocalComment, Label: "Local Comment",
		TargetKinds: []TargetKind{TargetProject, TargetCampaign, TargetMission},
		Audience:    AudienceLocalProject, Persistence: PersistenceCommentThread,
		Notifications: NotifyThreadPolicy, Failure: FailureKeepLocalComment,
	},
	{
		SchemaVersion: ConversationSchemaVersion,
		Kind:          ConversationBoardMessage, Label: "Board Message",
		TargetKinds: []TargetKind{TargetProject},
		Audience:    AudienceAddressed, Persistence: PersistenceBoardStore,
		Notifications: NotifyUnreadRecipient, Failure: FailureKeepBoardDraft,
	},
	{
		SchemaVersion: ConversationSchemaVersion,
		Kind:          ConversationAgentChat, Label: "Work in Chat",
		TargetKinds: []TargetKind{TargetProject},
		Audience:    AudienceProviderSession, Persistence: PersistenceProviderChat,
		Notifications: NotifyProviderState, Failure: FailurePreserveChatTurn,
		StartsAgent: true, ConsumesQuota: true,
	},
	{
		SchemaVersion: ConversationSchemaVersion,
		Kind:          ConversationExternalTrackerComment, Label: "External Tracker Comment",
		TargetKinds: []TargetKind{TargetProject, TargetCampaign, TargetMission},
		Audience:    AudienceExternal, Persistence: PersistenceExternalThread,
		Notifications: NotifyExternalPolicy, Failure: FailureKeepExternalDraft,
		ExternalWrite: true,
	},
}

// ConversationTaxonomy returns a copy so a caller cannot mutate the canonical
// routing table or another caller's result.
func ConversationTaxonomy() []ConversationDefinition {
	out := make([]ConversationDefinition, len(conversationDefinitions))
	for i, definition := range conversationDefinitions {
		out[i] = definition
		out[i].TargetKinds = append([]TargetKind(nil), definition.TargetKinds...)
	}
	return out
}

func ConversationDefinitionFor(kind ConversationKind) (ConversationDefinition, bool) {
	for _, definition := range conversationDefinitions {
		if definition.Kind == kind {
			definition.TargetKinds = append([]TargetKind(nil), definition.TargetKinds...)
			return definition, true
		}
	}
	return ConversationDefinition{}, false
}
