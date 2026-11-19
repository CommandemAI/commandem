package githubadapter

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/planningsync"
)

const (
	MissionPollDefaultLimit = 20
	MissionPollMaxLimit     = 100
	missionPollTimeout      = 30 * time.Second
)

// IssueReadRequest carries only the exact non-secret binding identity. There
// is deliberately no mutation method in the read-only reader contract.
type IssueReadRequest struct {
	Connection planningsync.ConnectionRef   `json:"connection"`
	Repository string                       `json:"repository"`
	Object     planningsync.RemoteObjectRef `json:"object"`
}

// IssueObservation contains the two Issue fields this preview can compare.
// Body/checklists and deletion are outside this slice. Absence is a read error,
// never a synthetic empty object or a deletion instruction.
type IssueObservation struct {
	IssueReadRequest
	NodeID        string
	Revision      string
	Title         string
	State         string
	IsPullRequest bool
}

// ErrMissionIssueReadUnavailable is a sanitized refusal reason, not evidence
// of deletion or an unavailable success entry. PreviewMissionPoll returns it
// only for the CLI reader's exact request-bound final GET process failure.
var ErrMissionIssueReadUnavailable = errors.New("GitHub Mission Issue read_unavailable; deletion_or_access_unknown")

// ErrMissionRepositoryIsFork is a disclosed policy refusal: the bound
// repository was read successfully and IS the fork, not an unavailable or
// unidentified resource. PreviewMissionPoll returns it only for the CLI
// reader's exact request-bound fork determination.
var ErrMissionRepositoryIsFork = errors.New("GitHub Mission polling repository_is_fork; point the binding at the canonical repository")

// ErrMissionLoginMismatch is a disclosed identity refusal: the reader's own
// "user" GET succeeded and reported a login that is NOT the saved account,
// not a process failure or ambiguous evidence. PreviewMissionPoll returns it
// only for the CLI reader's exact request-bound login determination.
var ErrMissionLoginMismatch = errors.New("GitHub Mission polling login_mismatch; the active GitHub login does not match the saved account")

// ErrMissionRateLimited is a disclosed transient refusal: the reader's own
// process-failure classification (mirroring classifyCLIResult's rate-limit
// substrings for the mutation path, github_cli_runner.go) recognized a
// GitHub rate limit on one of the three bounded GETs. It carries no provider
// text; only the classification crosses this boundary.
var ErrMissionRateLimited = errors.New("GitHub Mission polling rate_limited; GitHub rate-limited this read")

type IssueReader interface {
	ReadIssue(context.Context, IssueReadRequest) (IssueObservation, error)
}

// loginMismatchError is request-bound like issueReadUnavailableError and
// missionRepositoryForkError (see PreviewMissionPoll): only the reader's own
// successful "user" GET for THIS exact request can produce it, so a
// differently-targeted or fabricated claim cannot be admitted as login
// evidence.
type loginMismatchError struct {
	request IssueReadRequest
}

func (*loginMismatchError) Error() string { return ErrMissionLoginMismatch.Error() }

// missionRateLimitedError is request-bound like the other three reasons:
// only the reader's own exit-code/stderr classification for THIS exact
// request may advance to ErrMissionRateLimited.
type missionRateLimitedError struct {
	request IssueReadRequest
}

func (*missionRateLimitedError) Error() string { return ErrMissionRateLimited.Error() }

// MissionPollFailureCode classifies a PreviewMissionPoll error into the
// shared, closed vocabulary (planningsync.KnownFailureCodes) the separate
// read-only Mission poll health ledger may record. Only the four disclosed,
// request-bound reasons classify; a validation refusal that never reached a
// GitHub read, or any other opaque provider failure, returns ok=false so
// nothing unclassified -- and no raw provider text -- ever reaches the
// ledger. err is matched by identity (errors.Is against the four public
// sentinels PreviewMissionPoll itself returns), never by inspecting the
// private request-bound evidence types directly.
func MissionPollFailureCode(err error) (code string, ok bool) {
	switch {
	case err == nil:
		return "", false
	case errors.Is(err, ErrMissionIssueReadUnavailable):
		return "read_unavailable", true
	case errors.Is(err, ErrMissionRepositoryIsFork):
		return "repository_is_fork", true
	case errors.Is(err, ErrMissionLoginMismatch):
		return "login_mismatch", true
	case errors.Is(err, ErrMissionRateLimited):
		return "rate_limited", true
	default:
		return "", false
	}
}

type MissionFieldStamp struct {
	LocalDigest  string `json:"local_digest"`
	RemoteDigest string `json:"remote_digest"`
}

// MissionSyncStamp is an additive, content-free field baseline. It must be
// persisted by the owner only after an accepted successful sync. A polling
// observation never advances it. Legacy SyncHash alone cannot create it.
type MissionSyncStamp struct {
	SchemaVersion  int                                      `json:"schema_version"`
	BindingID      string                                   `json:"binding_id"`
	Target         IssueReadRequest                         `json:"target"`
	NodeID         string                                   `json:"node_id"`
	MappingDigest  string                                   `json:"mapping_digest"`
	LocalRevision  string                                   `json:"local_revision"`
	RemoteRevision string                                   `json:"remote_revision"`
	Fields         map[planningsync.Field]MissionFieldStamp `json:"fields"`
}

// MissionReconciliationContract preserves the common binding at top level.
// Existing legacy extensions can coexist with mission_sync_stamp; callers
// adding a stamp must preserve other extension bytes during their own save.
type MissionReconciliationContract struct {
	planningsync.Binding
	Stamp *MissionSyncStamp `json:"mission_sync_stamp,omitempty"`
}

// MissionPollTarget joins a durable binding snapshot with a freshly projected
// authored Mission (roadmapsource.ProjectMission), not a remote-shaped source.
type MissionPollTarget struct {
	Binding collabsync.CapabilityBinding
	Source  planningsync.PlanningObject
}

type FieldDisposition string

const (
	FieldUnchanged     FieldDisposition = "unchanged"
	FieldLocalChanged  FieldDisposition = "local_changed"
	FieldRemoteChanged FieldDisposition = "remote_changed"
	FieldConverged     FieldDisposition = "converged"
	FieldConflict      FieldDisposition = "conflict"
)

// FieldReconciliation discloses causes and field identities, not field values.
// This diagnostic is not an outbound review or an automatic merge decision.
type FieldReconciliation struct {
	Field         planningsync.Field `json:"field"`
	RemoteField   string             `json:"remote_field"`
	LocalChanged  bool               `json:"local_changed"`
	RemoteChanged bool               `json:"remote_changed"`
	Disposition   FieldDisposition   `json:"disposition"`
}

// MissionLifecycleDisposition labels an exact observed disagreement, not an
// accepted transition, deletion proof or instruction to mutate a Mission.
type MissionLifecycleDisposition string

const LifecycleRemoteClosedLocalOpen MissionLifecycleDisposition = "remote_closed_local_open"

type MissionReconciliation struct {
	BindingID            string                      `json:"binding_id"`
	Target               IssueReadRequest            `json:"target"`
	LocalRevision        string                      `json:"local_revision"`
	RemoteRevision       string                      `json:"remote_revision,omitempty"`
	BaseLocal            string                      `json:"base_local_revision,omitempty"`
	BaseRemote           string                      `json:"base_remote_revision,omitempty"`
	BaselineNeeded       bool                        `json:"baseline_needed"`
	HasConflicts         bool                        `json:"has_conflicts"`
	LifecycleDisposition MissionLifecycleDisposition `json:"lifecycle_disposition,omitempty"`
	Fields               []FieldReconciliation       `json:"fields"`
	DeferredFields       []planningsync.Field        `json:"deferred_fields"`
}

type MissionPollPreview struct {
	SchemaVersion int                     `json:"schema_version"`
	Entries       []MissionReconciliation `json:"entries"`
	Polled        int                     `json:"polled"`
	HasMore       bool                    `json:"has_more"`
}

var missionPollFields = []planningsync.Field{planningsync.FieldTitle, planningsync.FieldStatus}

// NewMissionSyncStamp prepares baseline metadata only when the accepted local
// projection agrees with the observed remote fields. It neither persists nor
// proves a successful provider write; the sync owner must supply that evidence.
func NewMissionSyncStamp(binding planningsync.Binding, source planningsync.PlanningObject, remote IssueObservation) (MissionSyncStamp, error) {
	request, projected, err := missionPollIdentity(binding, source)
	if err != nil {
		return MissionSyncStamp{}, err
	}
	if err := validateIssueObservation(request, remote); err != nil {
		return MissionSyncStamp{}, err
	}
	values := issueFields(remote)
	stamp := MissionSyncStamp{SchemaVersion: 1, BindingID: binding.ID, Target: request, NodeID: remote.NodeID,
		MappingDigest: reconciliationDigest(binding.Mapping), LocalRevision: source.Revision, RemoteRevision: remote.Revision,
		Fields: make(map[planningsync.Field]MissionFieldStamp)}
	for _, field := range missionPollFields {
		if projected[field] != values[field] {
			return MissionSyncStamp{}, errors.New("Mission field baseline requires matching accepted local and remote projections")
		}
		stamp.Fields[field] = MissionFieldStamp{LocalDigest: reconciliationDigest(source.Fields[field]), RemoteDigest: reconciliationDigest(values[field])}
	}
	return stamp, nil
}

// PreviewMissionPoll performs one bounded pass, without store access, cursor
// advancement, local mutations, remote writes or baseline refresh. Only the
// selected prefix is inspected; HasMore makes unprocessed targets explicit.
// Readers must honor context cancellation and deadlines.
func PreviewMissionPoll(ctx context.Context, reader IssueReader, targets []MissionPollTarget, limit int) (MissionPollPreview, error) {
	if reader == nil {
		return MissionPollPreview{}, errors.New("GitHub Issue reader is required")
	}
	if limit == 0 {
		limit = MissionPollDefaultLimit
	}
	if limit < 1 || limit > MissionPollMaxLimit {
		return MissionPollPreview{}, errors.New("Mission polling limit must be between 1 and 100")
	}
	count := min(limit, len(targets))
	contracts := make([]MissionReconciliationContract, count)
	projected := make([]map[planningsync.Field]string, count)
	type remoteKey struct{ repository, kind, id string }
	seenBindings, seenSources, seenRemotes := map[string]bool{}, map[planningsync.ObjectRef]bool{}, map[remoteKey]bool{}
	// Validate the entire selected batch before invoking any reader.
	for i, target := range targets[:count] {
		contract, projection, err := decodeMissionPollTarget(target)
		if err != nil {
			return MissionPollPreview{}, fmt.Errorf("Mission polling target %d: %w", i+1, err)
		}
		request := issueReadIdentity(contract.Binding)
		key := remoteKey{strings.ToLower(request.Repository), request.Object.RemoteKind, request.Object.RemoteID}
		if seenBindings[contract.ID] || seenSources[target.Source.Ref] || seenRemotes[key] {
			return MissionPollPreview{}, errors.New("Mission polling batch has duplicate binding, source or remote ownership")
		}
		seenBindings[contract.ID], seenSources[target.Source.Ref], seenRemotes[key] = true, true, true
		contracts[i], projected[i] = contract, projection
	}
	ctx, cancel := context.WithTimeout(ctx, missionPollTimeout)
	defer cancel()
	preview := MissionPollPreview{SchemaVersion: 1, Entries: make([]MissionReconciliation, 0, count), HasMore: len(targets) > count}
	for i, target := range targets[:count] {
		if err := ctx.Err(); err != nil {
			return MissionPollPreview{}, fmt.Errorf("Mission polling interrupted: %w", err)
		}
		contract := contracts[i]
		request := issueReadIdentity(contract.Binding)
		entry := MissionReconciliation{BindingID: contract.ID, Target: request, LocalRevision: target.Source.Revision,
			Fields: []FieldReconciliation{}, DeferredFields: deferredMissionFields(target.Source)}
		if contract.Stamp == nil {
			entry.BaselineNeeded = true
			preview.Entries = append(preview.Entries, entry)
			continue
		}
		remote, err := reader.ReadIssue(ctx, request)
		if ctx.Err() != nil {
			return MissionPollPreview{}, fmt.Errorf("Mission polling interrupted: %w", ctx.Err())
		}
		if err != nil {
			// Admit only our private, exact-target evidence. A public sentinel,
			// matching text or wrapped provider error is not trustworthy evidence.
			if unavailable, ok := err.(*issueReadUnavailableError); ok && unavailable != nil && unavailable.request == request {
				return MissionPollPreview{}, ErrMissionIssueReadUnavailable
			}
			if fork, ok := err.(*missionRepositoryForkError); ok && fork != nil && fork.request == request {
				return MissionPollPreview{}, ErrMissionRepositoryIsFork
			}
			if mismatch, ok := err.(*loginMismatchError); ok && mismatch != nil && mismatch.request == request {
				return MissionPollPreview{}, ErrMissionLoginMismatch
			}
			if limited, ok := err.(*missionRateLimitedError); ok && limited != nil && limited.request == request {
				return MissionPollPreview{}, ErrMissionRateLimited
			}
			// Provider errors may contain private Issue text or credentials.
			return MissionPollPreview{}, errors.New("GitHub Mission polling read failed")
		}
		if err := validateIssueObservation(request, remote); err != nil {
			return MissionPollPreview{}, err
		}
		if remote.NodeID != contract.Stamp.NodeID {
			return MissionPollPreview{}, errors.New("GitHub Mission polling response changed the stamped Issue identity")
		}
		entry.BaseLocal, entry.BaseRemote = contract.Stamp.LocalRevision, contract.Stamp.RemoteRevision
		entry.RemoteRevision = remote.Revision
		// Compare current explicit projections independently of field baselines.
		// A closed Issue may still disagree after local edits reopen the projection.
		if remote.State == "closed" && projected[i][planningsync.FieldStatus] == "open" {
			entry.LifecycleDisposition = LifecycleRemoteClosedLocalOpen
		}
		values := issueFields(remote)
		for _, field := range missionPollFields {
			base := contract.Stamp.Fields[field]
			localChanged := reconciliationDigest(target.Source.Fields[field]) != base.LocalDigest
			remoteChanged := reconciliationDigest(values[field]) != base.RemoteDigest
			disposition := FieldUnchanged
			switch {
			case localChanged && remoteChanged && projected[i][field] != values[field]:
				disposition = FieldConflict
			case localChanged && remoteChanged:
				disposition = FieldConverged
			case localChanged:
				disposition = FieldLocalChanged
			case remoteChanged:
				disposition = FieldRemoteChanged
			}
			entry.HasConflicts = entry.HasConflicts || disposition == FieldConflict
			entry.Fields = append(entry.Fields, FieldReconciliation{Field: field, RemoteField: contract.Mapping.Kinds[planningsync.KindMission].Fields[field],
				LocalChanged: localChanged, RemoteChanged: remoteChanged, Disposition: disposition})
		}
		preview.Polled++
		preview.Entries = append(preview.Entries, entry)
	}
	return preview, nil
}

func decodeMissionPollTarget(target MissionPollTarget) (MissionReconciliationContract, map[planningsync.Field]string, error) {
	var contract MissionReconciliationContract
	if err := json.Unmarshal(target.Binding.Contract, &contract); err != nil {
		return contract, nil, errors.New("durable Mission polling contract is unreadable")
	}
	binding := target.Binding
	if binding.Capability != planningsync.RuntimeCapability || binding.Provider != Provider || !binding.PullEnabled ||
		binding.ID != contract.ID || binding.Provider != contract.Connection.Provider || binding.Account != contract.Connection.Account ||
		binding.Profile != contract.Connection.Profile || binding.LocalProject != contract.LocalProject || binding.RemoteContainer != contract.RemoteContainer ||
		binding.MappingVersion != contract.Mapping.Version || binding.Direction != string(contract.Direction) || binding.Authority != string(contract.Authority) {
		return contract, nil, errors.New("durable Mission polling binding envelope is inconsistent or pull is disabled")
	}
	request, projected, err := missionPollIdentity(contract.Binding, target.Source)
	if err != nil {
		return contract, nil, err
	}
	if stamp := contract.Stamp; stamp != nil {
		if stamp.SchemaVersion != 1 || stamp.BindingID != contract.ID || stamp.Target != request || stamp.NodeID == "" ||
			stamp.MappingDigest != reconciliationDigest(contract.Mapping) || strings.TrimSpace(stamp.LocalRevision) == "" || strings.TrimSpace(stamp.RemoteRevision) == "" || len(stamp.Fields) != len(missionPollFields) {
			return contract, nil, errors.New("Mission polling field stamp is incomplete or belongs to another identity or mapping")
		}
		for _, field := range missionPollFields {
			item := stamp.Fields[field]
			if !validReconciliationDigest(item.LocalDigest) || !validReconciliationDigest(item.RemoteDigest) {
				return contract, nil, errors.New("Mission polling field stamp has missing or invalid field evidence")
			}
		}
	}
	return contract, projected, nil
}

func missionPollIdentity(binding planningsync.Binding, source planningsync.PlanningObject) (IssueReadRequest, map[planningsync.Field]string, error) {
	if err := planningsync.ValidateBinding(binding); err != nil {
		return IssueReadRequest{}, nil, errors.New("Mission polling requires a valid Planning binding")
	}
	owner, repo, err := splitRepository(binding.RemoteContainer)
	if err != nil || !validGitHubPathPart(owner) || !validGitHubPathPart(repo) || binding.Connection.Provider != Provider || binding.Connection.Endpoint != "" || binding.Direction == planningsync.DirectionExport {
		return IssueReadRequest{}, nil, errors.New("Mission polling requires an exact GitHub repository and pull-capable connection")
	}
	remote := binding.RemoteObject
	if remote == nil || remote.RemoteKind != "issue" || remote.Source != source.Ref || source.Ref.Kind != planningsync.KindMission || strings.TrimSpace(source.Revision) == "" {
		return IssueReadRequest{}, nil, errors.New("Mission polling requires the exact bound authored Mission Issue")
	}
	number, err := strconv.Atoi(remote.RemoteID)
	if err != nil || number < 1 || strconv.Itoa(number) != remote.RemoteID {
		return IssueReadRequest{}, nil, errors.New("Mission polling Issue identity must be a canonical positive number")
	}
	mapping := binding.Mapping.Kinds[planningsync.KindMission]
	if mapping.ProjectionMode != planningsync.ProjectionObject || mapping.Fields[planningsync.FieldTitle] != "title" || mapping.Fields[planningsync.FieldStatus] != "state" || len(mapping.ValueMappings[planningsync.FieldTitle]) != 0 {
		return IssueReadRequest{}, nil, errors.New("Mission polling supports direct title and explicitly mapped status fields only")
	}
	title := source.Fields[planningsync.FieldTitle]
	state, ok := mapping.ValueMappings[planningsync.FieldStatus][source.Fields[planningsync.FieldStatus]]
	if strings.TrimSpace(title) == "" || !ok || state != "open" && state != "closed" {
		return IssueReadRequest{}, nil, errors.New("Mission polling requires a title and an explicit open/closed status projection")
	}
	return issueReadIdentity(binding), map[planningsync.Field]string{planningsync.FieldTitle: title, planningsync.FieldStatus: state}, nil
}

func issueReadIdentity(binding planningsync.Binding) IssueReadRequest {
	return IssueReadRequest{Connection: binding.Connection, Repository: binding.RemoteContainer, Object: *binding.RemoteObject}
}

func validateIssueObservation(request IssueReadRequest, remote IssueObservation) error {
	if remote.IssueReadRequest != request || strings.TrimSpace(remote.NodeID) == "" || strings.TrimSpace(remote.Revision) == "" || strings.TrimSpace(remote.Title) == "" || remote.State != "open" && remote.State != "closed" || remote.IsPullRequest {
		return errors.New("GitHub Mission polling returned an incomplete or retargeted Issue observation")
	}
	return nil
}

func issueFields(remote IssueObservation) map[planningsync.Field]string {
	return map[planningsync.Field]string{planningsync.FieldTitle: remote.Title, planningsync.FieldStatus: remote.State}
}

func deferredMissionFields(source planningsync.PlanningObject) []planningsync.Field {
	fields := []planningsync.Field{}
	for field := range source.Fields {
		if field != planningsync.FieldTitle && field != planningsync.FieldStatus {
			fields = append(fields, field)
		}
	}
	if source.Parent != nil {
		fields = append(fields, planningsync.FieldParent)
	}
	if len(source.Relations) > 0 {
		fields = append(fields, planningsync.FieldDependencies)
	}
	sort.Slice(fields, func(i, j int) bool { return fields[i] < fields[j] })
	return fields
}

func reconciliationDigest(value any) string {
	raw, _ := json.Marshal(value) // Only fixed, JSON-encodable contract types enter here.
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func validReconciliationDigest(value string) bool {
	if len(value) != len("sha256:")+sha256.Size*2 || !strings.HasPrefix(value, "sha256:") {
		return false
	}
	_, err := hex.DecodeString(strings.TrimPrefix(value, "sha256:"))
	return err == nil
}
