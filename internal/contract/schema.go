package contract

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/teamboard"
)

//go:generate go run ./gen -out ../../contract/schema
//go:generate go run ./gen -lang csharp -out ../../windows/Commandem.Contract/Generated

// SchemaDraft is the JSON Schema dialect every file under contract/schema/
// conforms to. Chosen in docs/design-api-contract.md section 1: the same
// dialect internal/agentdef/schema.go already generates, so the repo has
// exactly one schema format rather than two.
const SchemaDraft = "https://json-schema.org/draft/2020-12/schema"

var timeType = reflect.TypeOf(time.Time{})

// PayloadSpec names one covered payload: its stable id (used for the
// schema's "$id" and the checked-in filename), a human title/description,
// and the Go type GenerateSchema reflects over.
type PayloadSpec struct {
	// ID is the payload's stable name, e.g. "status" or "inbox". It
	// becomes the checked-in file contract/schema/<ID>.v1.json and the
	// schema's "$id".
	ID          string
	Title       string
	Description string
	Type        reflect.Type
}

// Payloads is the registry the generator (gen/main.go) and the drift test
// both walk. Adding a new covered payload is: define its Go type in this
// package, add one entry here, run `go generate ./internal/contract/...`,
// and commit the new schema file -- see docs/design-api-contract.md
// section 2.
func Payloads() []PayloadSpec {
	return []PayloadSpec{
		{
			ID: "team_board", Title: "Commandem shared board plaintext v1",
			Description: "Allowlisted client-side board projection sealed by the publisher before transport. Generated from internal/teamboard.Board; do not hand-edit.",
			Type:        reflect.TypeOf(teamboard.Board{}),
		},
		{
			ID: "project_news", Title: "commandem /api/project/news v1",
			Description: "Authenticated exact-project recent retained activity snapshot; older paging is not supported. Generated from internal/contract.ProjectNewsResponse; do not hand-edit.",
			Type:        reflect.TypeOf(ProjectNewsResponse{}),
		},
		{
			ID: "project_news_unavailable", Title: "commandem project news unavailable v1",
			Description: "Project-news handler error body; no partial events or successful snapshot. Generated from internal/contract.ProjectNewsUnavailable; do not hand-edit.",
			Type:        reflect.TypeOf(ProjectNewsUnavailable{}),
		},
		{
			ID:          "status",
			Title:       "commandem /api/status v1",
			Description: "Body of GET /api/status: every registered project, attention-bucketed. Generated from internal/contract.StatusResponse by `go generate ./internal/contract/...`; do not hand-edit.",
			Type:        reflect.TypeOf(StatusResponse{}),
		},
		{
			ID:          "inbox",
			Title:       "commandem /api/inbox v1",
			Description: "Body of GET /api/inbox: the unified, urgency-ranked review inbox. Generated from internal/contract.InboxResponse by `go generate ./internal/contract/...`; do not hand-edit.",
			Type:        reflect.TypeOf(InboxResponse{}),
		},
		{
			ID:          "stream_hello",
			Title:       "commandem stream `hello` event v1",
			Description: "First NDJSON line on every `commandem stream` connection (internal/stream.Encoder.Hello). Generated from internal/contract.StreamHelloEvent; do not hand-edit.",
			Type:        reflect.TypeOf(StreamHelloEvent{}),
		},
		{
			ID:          "stream_snapshot",
			Title:       "commandem stream `snapshot` event v1",
			Description: "NDJSON line carrying the full attention-bucketed project list (internal/stream.Encoder.SnapshotFull/SnapshotStale). Generated from internal/contract.StreamSnapshotEvent; do not hand-edit.",
			Type:        reflect.TypeOf(StreamSnapshotEvent{}),
		},
		{
			ID:          "stream_attention_enter",
			Title:       "commandem stream `attention_enter` event v1",
			Description: "NDJSON line emitted when a project enters the attention bucket (internal/stream.Encoder.AttentionEnter). Generated from internal/contract.StreamAttentionEnterEvent; do not hand-edit.",
			Type:        reflect.TypeOf(StreamAttentionEnterEvent{}),
		},
		{
			ID:          "stream_attention_leave",
			Title:       "commandem stream `attention_leave` event v1",
			Description: "NDJSON line emitted when a project leaves the attention bucket (internal/stream.Encoder.AttentionLeave). Generated from internal/contract.StreamAttentionLeaveEvent; do not hand-edit.",
			Type:        reflect.TypeOf(StreamAttentionLeaveEvent{}),
		},
		{
			ID:          "stream_error",
			Title:       "commandem stream `error` event v1",
			Description: "NDJSON line reporting a source-level failure during a stream tick (internal/stream.Encoder.Error). Generated from internal/contract.StreamErrorEvent; do not hand-edit.",
			Type:        reflect.TypeOf(StreamErrorEvent{}),
		},
		{
			ID:          "stream_approvals",
			Title:       "commandem stream `approvals` event v1",
			Description: "NDJSON line carrying the full pending tool-approval list (internal/stream.Encoder.Approvals). Generated from internal/contract.StreamApprovalsEvent; do not hand-edit.",
			Type:        reflect.TypeOf(StreamApprovalsEvent{}),
		},
		{
			ID:          "chat_event",
			Title:       "commandem chat proxy NDJSON event v1",
			Description: "One commandem-framed line from the chat proxy (served live and by POST /api/chat): delta/message/tool/tool_result/result/confirm/error/... Mirrors internal/agents.ChatEvent (see chat.go's doc comment for why this is a mirror, not a type alias). Generated from internal/contract.ChatEvent; do not hand-edit.",
			Type:        reflect.TypeOf(ChatEvent{}),
		},
		// --- web client P2 additions (docs/design-web-client.md) ---------
		{
			ID:          "project",
			Title:       "commandem /api/project v1",
			Description: "Body of GET /api/project: one project's git/check detail. Generated from internal/contract.ProjectDetail by `go generate ./internal/contract/...`; do not hand-edit.",
			Type:        reflect.TypeOf(ProjectDetail{}),
		},
		{
			ID:          "chat_sessions",
			Title:       "commandem /api/sessions v1",
			Description: "Body of GET /api/sessions: one project's chat session list. Generated from internal/contract.SessionsResponse by `go generate ./internal/contract/...`; do not hand-edit.",
			Type:        reflect.TypeOf(SessionsResponse{}),
		},
		{
			ID:          "chat_session_messages",
			Title:       "commandem /api/session v1",
			Description: "Body of GET /api/session: one chat session's paged transcript. Generated from internal/contract.SessionMessagesResponse by `go generate ./internal/contract/...`; do not hand-edit.",
			Type:        reflect.TypeOf(SessionMessagesResponse{}),
		},
		{
			ID:          "chat_session_archive",
			Title:       "commandem /api/session/archive v1",
			Description: "Body of GET /api/session/archive: a bounded, stable-cursor page of a chat session's full on-disk archive (Mission m-73663058). Generated from internal/contract.ChatArchivePage by `go generate ./internal/contract/...`; do not hand-edit.",
			Type:        reflect.TypeOf(ChatArchivePage{}),
		},
		{
			ID:          "approvals",
			Title:       "commandem /api/approvals v1",
			Description: "Body of GET /api/approvals: pending tool-approval gates. Generated from internal/contract.ApprovalsResponse by `go generate ./internal/contract/...`; do not hand-edit.",
			Type:        reflect.TypeOf(ApprovalsResponse{}),
		},
		{
			ID:          "dispatch",
			Title:       "commandem /api/dispatch v1",
			Description: "Body of POST /api/dispatch and /api/inbox/decision. Approval decisions have their own approval_decision_response contract. Generated from internal/contract.DispatchResponse by `go generate ./internal/contract/...`; do not hand-edit.",
			Type:        reflect.TypeOf(DispatchResponse{}),
		},
		{
			ID:          "pair_devices",
			Title:       "commandem /api/pair/devices v1",
			Description: "Body of GET /api/pair/devices: the read-only paired-device roster. Generated from internal/contract.PairDevicesResponse by `go generate ./internal/contract/...`; do not hand-edit.",
			Type:        reflect.TypeOf(PairDevicesResponse{}),
		},
		{
			ID:          "admiral_lane",
			Title:       "commandem /api/admiral v1",
			Description: "Body of GET /api/admiral: the registered @admiral lane's session id and live and busy flags, with no transcript content. Generated from internal/contract.AdmiralLaneResponse by `go generate ./internal/contract/...`; do not hand-edit.",
			Type:        reflect.TypeOf(AdmiralLaneResponse{}),
		},
		{
			ID:          "admiral_say_request",
			Title:       "commandem /api/admiral/say request v1",
			Description: "Request body of POST /api/admiral/say. Generated from internal/contract.AdmiralSayRequest by `go generate ./internal/contract/...`; do not hand-edit.",
			Type:        reflect.TypeOf(AdmiralSayRequest{}),
		},
		{
			ID:          "admiral_say",
			Title:       "commandem /api/admiral/say v1",
			Description: "Body of POST /api/admiral/say: the staged announce id, never the text. Generated from internal/contract.AdmiralSayResponse by `go generate ./internal/contract/...`; do not hand-edit.",
			Type:        reflect.TypeOf(AdmiralSayResponse{}),
		},
		{
			ID:          "push_id_payload",
			Title:       "commandem Web Push id-only payload v1",
			Description: "The Web Push payload for an owner step or an Admiral message: kind and id only, content fetched after auth. Generated from internal/contract.PushIDPayload by `go generate ./internal/contract/...`; do not hand-edit.",
			Type:        reflect.TypeOf(PushIDPayload{}),
		},
		{
			ID:          "health",
			Title:       "commandem /api/health v1",
			Description: "Body of GET /api/health: the authenticated capability probe. Generated from internal/contract.HealthResponse by `go generate ./internal/contract/...`; do not hand-edit.",
			Type:        reflect.TypeOf(HealthResponse{}),
		},
		{
			ID:          "queue",
			Title:       "commandem /api/queue v1",
			Description: "Body of GET /api/queue: the agent run queue + recent receipts. Generated from internal/contract.QueueResponse by `go generate ./internal/contract/...`; do not hand-edit. See QueueResponse's doc comment for the Receipts field's documented-subset caveat.",
			Type:        reflect.TypeOf(QueueResponse{}),
		},
		{
			ID:          "roadmap",
			Title:       "commandem /api/roadmap v1",
			Description: "Body of GET /api/roadmap: the cross-project roadmap rollup + board data. Generated from internal/contract.RoadmapResponse by `go generate ./internal/contract/...`; do not hand-edit.",
			Type:        reflect.TypeOf(RoadmapResponse{}),
		},
		{
			ID:          "approval_decision_request",
			Title:       "commandem POST /api/approvals/decision request v1",
			Description: "Request body for an approval decision; owning gate socket and nonce remain server-only. Generated from internal/contract.ApprovalDecisionRequest; do not hand-edit.",
			Type:        reflect.TypeOf(ApprovalDecisionRequest{}),
		},
		{
			ID:          "approval_decision_response",
			Title:       "commandem POST /api/approvals/decision response v1",
			Description: "Successful approval decision response: ok, id, and decision. Rejected requests retain their HTTP error response. Generated from internal/contract.ApprovalDecisionResponse; do not hand-edit.",
			Type:        reflect.TypeOf(ApprovalDecisionResponse{}),
		},
		{
			ID:          "chat_decision_request",
			Title:       "commandem POST /api/chat/decision request v1",
			Description: "Answers a confirmation emitted by a running chat turn. Generated from internal/contract.ChatDecisionRequest; do not hand-edit.",
			Type:        reflect.TypeOf(ChatDecisionRequest{}),
		},
		{
			ID:          "owner_steps",
			Title:       "commandem GET /api/steps v1",
			Description: "The open owner steps with the options a client may pick and the hash that pins them. Generated from internal/contract.OwnerStepsResponse; do not hand-edit.",
			Type:        reflect.TypeOf(OwnerStepsResponse{}),
		},
		{
			ID:          "owner_step_answer_request",
			Title:       "commandem POST /api/steps/answer request v1",
			Description: "Picks one of a step's own options by index; the options hash rejects a stale list. Generated from internal/contract.OwnerStepAnswerRequest; do not hand-edit.",
			Type:        reflect.TypeOf(OwnerStepAnswerRequest{}),
		},
		{
			ID:          "owner_step_answer_response",
			Title:       "commandem POST /api/steps/answer and /api/steps/done response v1",
			Description: "Outcome of answering or completing an owner step. Generated from internal/contract.OwnerStepActionResponse; do not hand-edit.",
			Type:        reflect.TypeOf(OwnerStepActionResponse{}),
		},
		{
			ID:          "owner_step_done_request",
			Title:       "commandem POST /api/steps/done request v1",
			Description: "Marks one owner step done. Generated from internal/contract.OwnerStepDoneRequest; do not hand-edit.",
			Type:        reflect.TypeOf(OwnerStepDoneRequest{}),
		},
		{
			ID:          "chat_options",
			Title:       "commandem GET /api/chat/options v1",
			Description: "Discovered provider/model/effort catalog for the chat composer. Generated from internal/contract.ChatOptionsResponse; do not hand-edit.",
			Type:        reflect.TypeOf(ChatOptionsResponse{}),
		},
		{
			ID:          "chat_state",
			Title:       "commandem GET /api/chat/state v1",
			Description: "Effective mode observed from the live chat launcher. Generated from internal/contract.ChatStateResponse; do not hand-edit.",
			Type:        reflect.TypeOf(ChatStateResponse{}),
		},
		{
			ID:          "acp_presets",
			Title:       "commandem ACP presets v1",
			Description: "Passive custom-ACP launch recipes, not built-in dispatch or native qualification. Generated from internal/contract.ACPPresetsResponse; do not hand-edit.",
			Type:        reflect.TypeOf(ACPPresetsResponse{}),
		},
		{
			ID:          "agent_catalog",
			Title:       "commandem agent catalog v1",
			Description: "Static built-in agent declarations with ordered model hints and discovery argv; not runtime capability or installation status. Generated from internal/contract.AgentCatalogResponse; do not hand-edit.",
			Type:        reflect.TypeOf(AgentCatalogResponse{}),
		},
		{
			ID:          "chat_turn_request",
			Title:       "commandem POST /api/chat request v1",
			Description: "One chat turn request, retaining privacy and steering options; the response is streamed ChatEvent NDJSON. Generated from internal/contract.ChatTurnRequest; do not hand-edit.",
			Type:        reflect.TypeOf(ChatTurnRequest{}),
		},
		{
			ID:          "dispatch_request",
			Title:       "commandem POST /api/dispatch request v1",
			Description: "Argv-backed dispatch action request with optional string flags. Generated from internal/contract.DispatchRequest; do not hand-edit.",
			Type:        reflect.TypeOf(DispatchRequest{}),
		},
		{
			ID:          "pair_response",
			Title:       "commandem POST /api/pair response v1",
			Description: "Successful one-time code exchange for a revocable per-device token, scope, and server dispatch ceiling. Generated from internal/contract.PairResponse; do not hand-edit.",
			Type:        reflect.TypeOf(PairResponse{}),
		},
		{
			ID:          "account_device_register_request",
			Title:       "commandem POST /v1/devices request v1",
			Description: "Register a device public key with the account service (bearer session). Generated from internal/contract.AccountDeviceRegisterRequest; do not hand-edit.",
			Type:        reflect.TypeOf(AccountDeviceRegisterRequest{}),
		},
		{
			ID:          "account_device_response",
			Title:       "commandem POST /v1/devices response v1",
			Description: "One registered device key. Generated from internal/contract.AccountDeviceResponse; do not hand-edit.",
			Type:        reflect.TypeOf(AccountDeviceResponse{}),
		},
		{
			ID:          "account_devices_response",
			Title:       "commandem GET /v1/devices response v1",
			Description: "The account's registered device keys. Generated from internal/contract.AccountDevicesResponse; do not hand-edit.",
			Type:        reflect.TypeOf(AccountDevicesResponse{}),
		},
		{
			ID:          "account_assertion_request",
			Title:       "commandem POST /v1/devices/{id}/assertion request v1",
			Description: "Ask the account service for a five-minute device assertion addressed to one of the account's Macs. Generated from internal/contract.AccountAssertionRequest; do not hand-edit.",
			Type:        reflect.TypeOf(AccountAssertionRequest{}),
		},
		{
			ID:          "account_assertion_response",
			Title:       "commandem POST /v1/devices/{id}/assertion response v1",
			Description: "A signed device assertion (compact ES256 token) and its expiry. Generated from internal/contract.AccountAssertionResponse; do not hand-edit.",
			Type:        reflect.TypeOf(AccountAssertionResponse{}),
		},
		{
			ID:          "link_challenge_response",
			Title:       "commandem Mac POST /api/link/challenge response v1",
			Description: "A single-use nonce the phone signs to prove it holds its device key. Generated from internal/contract.LinkChallengeResponse; do not hand-edit.",
			Type:        reflect.TypeOf(LinkChallengeResponse{}),
		},
		{
			ID:          "link_request",
			Title:       "commandem Mac POST /api/link/request request v1",
			Description: "A phone presents its assertion, key and proof; a confirm card appears on the Mac. Generated from internal/contract.LinkRequest; do not hand-edit.",
			Type:        reflect.TypeOf(LinkRequest{}),
		},
		{
			ID:          "link_request_response",
			Title:       "commandem Mac POST /api/link/request response v1",
			Description: "A confirm card is waiting on the Mac; the poll secret is the phone's only credential. Generated from internal/contract.LinkRequestResponse; do not hand-edit.",
			Type:        reflect.TypeOf(LinkRequestResponse{}),
		},
		{
			ID:          "link_poll_request",
			Title:       "commandem Mac POST /api/link/poll request v1",
			Description: "The phone asks whether the owner has decided. Generated from internal/contract.LinkPollRequest; do not hand-edit.",
			Type:        reflect.TypeOf(LinkPollRequest{}),
		},
		{
			ID:          "link_poll_response",
			Title:       "commandem Mac POST /api/link/poll response v1",
			Description: "The owner's decision; the device token is returned once, sealed to the phone key, with allowed. Generated from internal/contract.LinkPollResponse; do not hand-edit.",
			Type:        reflect.TypeOf(LinkPollResponse{}),
		},
		{
			ID:          "project_diff",
			Title:       "commandem /api/project/diff v1",
			Description: "Body of GET /api/project/diff: one project's uncommitted changes, redacted and capped, as a per-file list (file list first, then that file's hunks). Generated from internal/contract.ProjectDiffResponse by `go generate ./internal/contract/...`; do not hand-edit.",
			Type:        reflect.TypeOf(ProjectDiffResponse{}),
		},
		{
			ID:          "swarms",
			Title:       "commandem /api/swarms v1",
			Description: "Body of GET /api/swarms: the bounded, newest-first swarm list (S11). Generated from internal/contract.SwarmListResponse by `go generate ./internal/contract/...`; do not hand-edit.",
			Type:        reflect.TypeOf(SwarmListResponse{}),
		},
		{
			ID:          "swarm",
			Title:       "commandem /api/swarm v1",
			Description: "Body of GET /api/swarm?id=<ref>: one swarm's bounded, redacted report (S11). Generated from internal/contract.SwarmDetailResponse by `go generate ./internal/contract/...`; do not hand-edit.",
			Type:        reflect.TypeOf(SwarmDetailResponse{}),
		},
		{
			ID:          "bots",
			Title:       "commandem /api/bots v1",
			Description: "Body of GET /api/bots: the read-only Bots list, squadron templates (built-in and the owner's own) and Loadout names. Generated from internal/contract.BotsResponse by `go generate ./internal/contract/...`; do not hand-edit.",
			Type:        reflect.TypeOf(BotsResponse{}),
		},
	}
}

// GenerateSchema reflects over spec.Type and builds the published JSON
// Schema document for it. internal/contract/schema_test.go's
// TestContractSchemasInSync compares this output against the checked-in
// contract/schema/<spec.ID>.v1.json byte for byte, so the committed file
// can never silently drift behind a type change -- regenerate with
// `go generate ./internal/contract/...`.
//
// Like internal/agentdef's generator, this describes SHAPE (types, which
// fields are required) rather than business rules; there is no Go-side
// Validate() for these read-only wire payloads to mirror, so shape is the
// whole contract.
func GenerateSchema(spec PayloadSpec) ([]byte, error) {
	root, err := schemaForType(spec.Type)
	if err != nil {
		return nil, fmt.Errorf("contract schema %s: %w", spec.ID, err)
	}
	root["$schema"] = SchemaDraft
	root["$id"] = "https://commandem.app/contract/" + spec.ID + ".v1.json"
	root["title"] = spec.Title
	root["description"] = spec.Description
	data, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal contract schema %s: %w", spec.ID, err)
	}
	return append(data, '\n'), nil
}

func schemaForType(t reflect.Type) (map[string]any, error) {
	return schemaForTypeRec(t, map[reflect.Type]bool{})
}

func schemaForTypeRec(t reflect.Type, seen map[reflect.Type]bool) (map[string]any, error) {
	if t.Kind() == reflect.Pointer {
		return schemaForTypeRec(t.Elem(), seen)
	}
	// time.Time is a struct with unexported wall/ext/loc internals; treat
	// it as the date-time STRING leaf it serializes to (its MarshalJSON
	// output), never recurse into its fields. agentdef's generator never
	// needed this case (agentdef.Definition has no time.Time fields); the
	// contract payloads do (InboxItem.Created).
	if t == timeType {
		return map[string]any{"type": "string", "format": "date-time"}, nil
	}
	switch t.Kind() {
	case reflect.String:
		return map[string]any{"type": "string"}, nil
	case reflect.Bool:
		return map[string]any{"type": "boolean"}, nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return map[string]any{"type": "integer"}, nil
	case reflect.Float32, reflect.Float64:
		// agents.ChatEvent.CostUSD is the first contract payload field with a
		// float kind; agentdef's generator never needed this case.
		return map[string]any{"type": "number"}, nil
	case reflect.Slice, reflect.Array:
		items, err := schemaForTypeRec(t.Elem(), seen)
		if err != nil {
			return nil, err
		}
		return map[string]any{"type": "array", "items": items}, nil
	case reflect.Map:
		// ByKind (map[string]int) and any future free-form metadata map:
		// additionalProperties is left unset (defaults to allowed) per
		// the same "unknown keys survive" doctrine agentdef's generator
		// follows -- see docs/design-api-contract.md section 1.
		return map[string]any{"type": "object"}, nil
	case reflect.Interface:
		return map[string]any{}, nil
	case reflect.Struct:
		if seen[t] {
			return nil, fmt.Errorf("recursive type %s is not supported by this generator", t)
		}
		nested := make(map[reflect.Type]bool, len(seen)+1)
		for k := range seen {
			nested[k] = true
		}
		nested[t] = true
		props := map[string]any{}
		requiredSet := map[string]bool{}
		if err := addStructFields(t, nested, props, requiredSet); err != nil {
			return nil, err
		}
		obj := map[string]any{"type": "object", "properties": props}
		if len(requiredSet) > 0 {
			required := make([]string, 0, len(requiredSet))
			for name := range requiredSet {
				required = append(required, name)
			}
			sort.Strings(required)
			obj["required"] = toAnySlice(required)
		}
		return obj, nil
	default:
		return nil, fmt.Errorf("unsupported kind %s for %s", t.Kind(), t)
	}
}

// addStructFields walks t's fields into props/requiredSet, mutating both in
// place. It mirrors encoding/json's field-promotion rule for an ANONYMOUS
// (embedded) field with no explicit JSON name: such a field's own fields are
// PROMOTED to the parent object rather than nested under a key -- the real
// wire shape of e.g. contract.StreamProject, which embeds project.Project
// with no json tag so every Project field rides at the snapshot event's top
// level (projectWithBucket's actual wire shape, not a "project": {...}
// sub-object). A named field (including a named embedded field, e.g. a
// future `Foo project.Project \`json:"foo"\“) is NOT promoted; it is
// recorded as an ordinary property, the pre-existing behavior.
//
// Fields are walked in declaration order, so a later field (the outer
// struct's own, declared after its embedded type by Go convention) silently
// overwrites a same-named promoted field in props -- the same "shallower
// wins" precedence encoding/json applies, sufficient for this generator's
// real inputs (none of the covered payloads collide on purpose; a genuine
// ambiguous collision is encoding/json's problem to resolve at runtime, not
// this generator's to model exhaustively -- see the "no $ref/oneOf/anyOf"
// scope note in docs/design-api-contract.md section 1).
func addStructFields(t reflect.Type, seen map[reflect.Type]bool, props map[string]any, requiredSet map[string]bool) error {
	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		if field.PkgPath != "" {
			continue // unexported
		}
		tag := field.Tag.Get("json")
		parts := strings.Split(tag, ",")
		name := parts[0]
		if name == "-" {
			continue
		}
		if name == "" && field.Anonymous {
			embedded := field.Type
			for embedded.Kind() == reflect.Pointer {
				embedded = embedded.Elem()
			}
			if embedded.Kind() == reflect.Struct {
				if seen[embedded] {
					return fmt.Errorf("recursive type %s is not supported by this generator", embedded)
				}
				embeddedSeen := make(map[reflect.Type]bool, len(seen)+1)
				for k := range seen {
					embeddedSeen[k] = true
				}
				embeddedSeen[embedded] = true
				if err := addStructFields(embedded, embeddedSeen, props, requiredSet); err != nil {
					return err
				}
				continue
			}
			// An anonymous non-struct (or untyped-empty-name non-anonymous)
			// field with no usable JSON name: nothing to promote or key on.
			continue
		}
		if name == "" {
			continue
		}
		omitempty := false
		for _, opt := range parts[1:] {
			if opt == "omitempty" {
				omitempty = true
			}
		}
		sub, err := schemaForTypeRec(field.Type, seen)
		if err != nil {
			return err
		}
		// A POINTER, SLICE, or MAP field with NO omitempty is a real,
		// observed-in-production wire hazard distinct from the
		// struct-omitempty-noop case below: encoding/json DOES honor
		// omitempty for these kinds (a nil *int/[]T/map[K]V IS omitted
		// when tagged omitempty), but when the tag has no omitempty, a
		// NIL value of any of these three kinds marshals to a literal
		// JSON `null` rather than the type's normal shape -- the field is
		// always PRESENT, but its value can be null OR the real type.
		// Proven against real output (contract/fixtures/stream_snapshot/
		// missing_optionals.json): project.Project's RunningPID/CheckOK/
		// ProgressDone/ProgressTotal (pointers) AND CheckResults (a
		// `[]CheckResult json:"check_results"` with no omitempty) all
		// serialize as null for an unregistered-check, non-running
		// project -- a schema that said plain "integer"/"boolean"/"array"
		// rejected that real, unremarkable JSON. Nullable (JSON Schema
		// 2020-12's "type" as an array) fixes it. An omitempty field of
		// any of these kinds is unaffected (it is OMITTED, never null, so
		// its sub-schema needs no change); nor does a STRING/BOOL/INT/
		// FLOAT field need this (their Go zero value marshals to ""/
		// false/0, never null).
		if !omitempty {
			switch field.Type.Kind() {
			case reflect.Pointer, reflect.Slice, reflect.Map:
				makeNullable(sub)
			}
		}
		props[name] = sub
		delete(requiredSet, name) // a later same-named field redecides requiredness
		// "required" is read straight off the json tag's omitempty, same as
		// agentdef's generator. This is known to UNDER-state requiredness for
		// a struct-typed field tagged omitempty (e.g. InboxItem.Created
		// time.Time `json:"created,omitempty"`): encoding/json's omitempty
		// does nothing for struct types, so the field is always actually
		// present on the wire, but the schema marks it optional because that
		// is what the tag says. Permissive-but-not-wrong: a client built
		// against this schema treats the field as optional, which is a safe
		// (if slightly loose) stance on data that is in practice always
		// there. See contract/fixtures/inbox/zero_time.json and
		// docs/design-api-contract.md section 6.1.
		//
		// A no-omitempty POINTER field is required too (unlike an omitempty
		// one): it is ALWAYS present on the wire, just sometimes null (see
		// makeNullable above) -- so the field.Type.Kind() != reflect.Pointer
		// exclusion that used to blanket-skip every pointer from "required"
		// was too broad; only an OMITTED (omitempty) pointer should be
		// excluded.
		if !omitempty {
			requiredSet[name] = true
		}
	}
	return nil
}

// makeNullable widens sub's "type" keyword to also accept JSON null, in
// place. JSON Schema 2020-12 allows "type" to be an array of allowed
// types; {"type": ["integer", "null"]} validates both 7 and null. Used
// only for a no-omitempty pointer field (see addStructFields) -- the one
// case this generator's Go source genuinely allows a null wire value
// alongside the real type, a gap a plain, single-string "type" cannot
// express. No-op for the reflect.Interface leaf case (sub has no "type"
// key at all, meaning "any value including null" already).
func makeNullable(sub map[string]any) {
	switch t := sub["type"].(type) {
	case string:
		sub["type"] = []any{t, "null"}
	case []any:
		for _, v := range t {
			if v == "null" {
				return
			}
		}
		sub["type"] = append(t, "null")
	}
}

func toAnySlice(values []string) []any {
	out := make([]any, len(values))
	for i, v := range values {
		out[i] = v
	}
	return out
}
