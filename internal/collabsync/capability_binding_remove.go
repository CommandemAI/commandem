package collabsync

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"reflect"
	"strconv"
	"strings"
	"unicode/utf8"

	basestore "github.com/CommandemAI/commandem/internal/store"
)

const CapabilityBindingRemovalSchemaVersion = 1

// Removal is deliberately restricted to unused collaboration configuration.
// It is not a generic capability deletion or content/provider deletion API.
type CapabilityBindingRemovalRequest struct {
	SchemaVersion  int    `json:"schema_version"`
	BindingID      string `json:"binding_id"`
	ContractDigest string `json:"contract_digest"`
}

type CapabilityBindingRemovalPlan struct {
	SchemaVersion int                             `json:"schema_version"`
	Request       CapabilityBindingRemovalRequest `json:"request"`
	Binding       *CapabilityBinding              `json:"binding,omitempty"`
	Checkpoint    *BindingCheckpoint              `json:"checkpoint,omitempty"`
	StateDigest   string                          `json:"state_digest"`
	Allowed       bool                            `json:"allowed"`
	Denials       []string                        `json:"denials"`
	Disclosures   []string                        `json:"disclosures"`
	Digest        string                          `json:"digest"`
}

type CapabilityBindingRemovalResult struct {
	SchemaVersion int    `json:"schema_version"`
	BindingID     string `json:"binding_id"`
	ReviewDigest  string `json:"review_digest"`
	Removed       bool   `json:"removed"`
}

// PrepareCapabilityBindingRemoval never calls Load/update: those compatibility
// paths may migrate or quarantine. Preview reads retained operations state
// locally for proof/validation; its bodies never enter the plan or output.
func PrepareCapabilityBindingRemoval(store *OperationsStore, request CapabilityBindingRemovalRequest) (CapabilityBindingRemovalPlan, error) {
	if err := validateBindingRemovalRequest(store, request); err != nil {
		return CapabilityBindingRemovalPlan{}, err
	}
	if err := store.checkBindingRemovalArtifacts(); err != nil {
		return CapabilityBindingRemovalPlan{}, err
	}
	state, proof, err := store.readBindingRemovalState()
	if err != nil {
		return CapabilityBindingRemovalPlan{}, err
	}
	return prepareBindingRemovalState(state, proof, request)
}

func validateBindingRemovalRequest(store *OperationsStore, request CapabilityBindingRemovalRequest) error {
	if store == nil || strings.TrimSpace(store.path) == "" {
		return errors.New("binding removal requires an operations store path")
	}
	if request.SchemaVersion != CapabilityBindingRemovalSchemaVersion {
		return errors.New("unsupported binding removal request schema")
	}
	if !validLocalMarkdownSetupIdentity(request.BindingID) || !validProofDigest(request.ContractDigest) {
		return errors.New("binding removal requires exact binding identity and stored contract digest")
	}
	return nil
}

func prepareBindingRemovalState(state OperationsState, proof string, request CapabilityBindingRemovalRequest) (CapabilityBindingRemovalPlan, error) {
	plan := CapabilityBindingRemovalPlan{SchemaVersion: CapabilityBindingRemovalSchemaVersion, Request: request, StateDigest: proof,
		Denials: []string{}, Disclosures: []string{
			"Removes only unused saved collaboration destination configuration and its empty checkpoint.",
			"Preserves native content, destination files, provider objects, credentials and every other saved record; no provider is contacted.",
			"Any operations-file change invalidates this review. Retained use or a touched checkpoint requires a separate recovery workflow.",
			"This local configuration action is not content deletion, outbound approval or account authentication.",
		}}
	binding, found := capabilityBinding(state, CollaborationCapability, request.BindingID)
	if !found {
		plan.Denials = append(plan.Denials, "saved collaboration binding was not found")
	} else {
		// Refuse an opaque or malformed collaboration contract before including it
		// in a configuration-only review. No source bodies are inspected.
		var contract Binding
		if err := decodeBindingRemovalJSON(binding.Contract, &contract); err != nil {
			return CapabilityBindingRemovalPlan{}, errors.New("saved collaboration binding contract is not strict configuration")
		}
		runtime, err := runtimeBindingFromCapability(binding)
		if err != nil || ValidateBinding(runtime.Binding) != nil || binding.PushEnabled != (contract.Direction != DirectionPull) || binding.PullEnabled != (contract.Direction != DirectionPush) {
			return CapabilityBindingRemovalPlan{}, errors.New("saved collaboration binding contract metadata is invalid")
		}
		copy := cloneCapabilityBinding(binding)
		plan.Binding = &copy
		checkpoint := checkpointFor(state, capabilityCheckpointID(CollaborationCapability, binding.ID))
		plan.Checkpoint = &checkpoint
		if binding.ContractDigest != request.ContractDigest {
			plan.Denials = append(plan.Denials, "stored binding contract no longer matches the requested digest")
		}
		if checkpoint.PullCursor != "" || checkpoint.PushCursor != "" || !checkpoint.RateLimitedUntil.IsZero() || !checkpoint.UpdatedAt.Equal(binding.UpdatedAt) {
			plan.Denials = append(plan.Denials, "binding checkpoint is not pristine unused configuration")
		}
		used := func(capability, id string) bool { return capability == CollaborationCapability && id == binding.ID }
		for _, record := range state.CapabilityReviews {
			if used(record.Capability, record.BindingID) {
				plan.Denials = append(plan.Denials, "binding has retained reviews")
				break
			}
		}
		for _, record := range state.CapabilityOutbox {
			if used(record.Capability, record.BindingID) {
				plan.Denials = append(plan.Denials, "binding has retained outbound operations")
				break
			}
		}
		for _, record := range state.CapabilityInbox {
			if used(record.Capability, record.BindingID) {
				plan.Denials = append(plan.Denials, "binding has retained inbound events")
				break
			}
		}
		for _, record := range state.CapabilityReceipts {
			if used(record.Capability, record.BindingID) {
				plan.Denials = append(plan.Denials, "binding has retained receipts")
				break
			}
		}
		for _, record := range state.CapabilityConflicts {
			if used(record.Capability, record.BindingID) {
				plan.Denials = append(plan.Denials, "binding has retained capability conflicts")
				break
			}
		}
		for _, record := range state.CapabilityTombstones {
			if used(record.Capability, record.BindingID) {
				plan.Denials = append(plan.Denials, "binding has retained tombstones")
				break
			}
		}
		for _, record := range state.Drafts {
			if record.BindingID == binding.ID {
				plan.Denials = append(plan.Denials, "binding has retained drafts")
				break
			}
		}
		for _, record := range state.Merges {
			if record.BindingID == binding.ID {
				plan.Denials = append(plan.Denials, "binding has retained merges")
				break
			}
		}
		for _, record := range state.Conflicts {
			if record.BindingID == binding.ID {
				plan.Denials = append(plan.Denials, "binding has retained Note conflicts")
				break
			}
		}
	}
	plan.Allowed = len(plan.Denials) == 0
	raw, err := json.Marshal(plan)
	if err != nil {
		return CapabilityBindingRemovalPlan{}, errors.New("cannot encode binding removal review")
	}
	plan.Digest = rawDigest(raw)
	if !validProofDigest(plan.Digest) {
		return CapabilityBindingRemovalPlan{}, errors.New("cannot digest binding removal review")
	}
	return plan, nil
}

// ApplyCapabilityBindingRemoval checks the complete review both before and
// after the cooperative store lock. A later refusal can create the usual .lck
// file; no operations, temporary or content file is replaced on refusal.
func ApplyCapabilityBindingRemoval(store *OperationsStore, plan CapabilityBindingRemovalPlan, approvedDigest string) (CapabilityBindingRemovalResult, error) {
	if plan.SchemaVersion != CapabilityBindingRemovalSchemaVersion {
		return CapabilityBindingRemovalResult{}, errors.New("unsupported binding removal plan schema")
	}
	if !plan.Allowed || !validProofDigest(plan.Digest) || subtle.ConstantTimeCompare([]byte(plan.Digest), []byte(approvedDigest)) != 1 {
		return CapabilityBindingRemovalResult{}, errors.New("binding removal requires the exact approved allowed review digest")
	}
	current, err := PrepareCapabilityBindingRemoval(store, plan.Request)
	if err != nil {
		return CapabilityBindingRemovalResult{}, err
	}
	if !bindingRemovalPlansEqual(current, plan) {
		return CapabilityBindingRemovalResult{}, errors.New("binding removal review no longer matches saved configuration")
	}
	release, err := basestore.Lock(store.path)
	if err != nil {
		return CapabilityBindingRemovalResult{}, errors.New("cannot lock saved collaboration configuration")
	}
	defer release()
	if err := store.checkBindingRemovalArtifacts(); err != nil {
		return CapabilityBindingRemovalResult{}, err
	}
	state, proof, err := store.readBindingRemovalState()
	if err != nil {
		return CapabilityBindingRemovalResult{}, err
	}
	current, err = prepareBindingRemovalState(state, proof, plan.Request)
	if err != nil {
		return CapabilityBindingRemovalResult{}, err
	}
	if !current.Allowed || !bindingRemovalPlansEqual(current, plan) {
		return CapabilityBindingRemovalResult{}, errors.New("binding removal review no longer matches saved configuration")
	}
	for i, binding := range state.CapabilityBindings {
		if binding.Capability == CollaborationCapability && binding.ID == plan.Request.BindingID {
			state.CapabilityBindings = append(state.CapabilityBindings[:i], state.CapabilityBindings[i+1:]...)
			break
		}
	}
	for i, checkpoint := range state.Checkpoints {
		if checkpoint.BindingID == capabilityCheckpointID(CollaborationCapability, plan.Request.BindingID) {
			state.Checkpoints = append(state.Checkpoints[:i], state.Checkpoints[i+1:]...)
			break
		}
	}
	if err := ValidateOperationsState(state); err != nil {
		return CapabilityBindingRemovalResult{}, errors.New("binding removal would invalidate retained collaboration state")
	}
	if err := store.checkBindingRemovalArtifacts(); err != nil {
		return CapabilityBindingRemovalResult{}, err
	}
	if err := store.writeUnlocked(state); err != nil {
		return CapabilityBindingRemovalResult{}, errors.New("cannot persist binding configuration removal")
	}
	return CapabilityBindingRemovalResult{SchemaVersion: CapabilityBindingRemovalSchemaVersion, BindingID: plan.Request.BindingID, ReviewDigest: plan.Digest, Removed: true}, nil
}

func (s *OperationsStore) checkBindingRemovalArtifacts() error {
	for _, suffix := range []string{".lck", ".tmp"} {
		info, err := os.Lstat(s.path + suffix)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil || !info.Mode().IsRegular() {
			return errors.New("binding removal requires unambiguous regular store artifacts")
		}
		if suffix == ".tmp" {
			return errors.New("binding removal refuses an existing operations temporary file")
		}
	}
	return nil
}

// Reuse the owned-format duplicate/unknown-member decoder, not any adapter IO.
// Exact file bytes, including formatting, bind the conservative state proof.
func (s *OperationsStore) readBindingRemovalState() (OperationsState, string, error) {
	info, err := os.Lstat(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return emptyOperationsState(), bindingRemovalBytesDigest(nil), nil
	}
	if err != nil || !info.Mode().IsRegular() {
		return OperationsState{}, "", errors.New("binding removal requires a regular saved operations file")
	}
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return OperationsState{}, "", errors.New("cannot read saved collaboration configuration")
	}
	var state OperationsState
	if !utf8.Valid(raw) || decodeBindingRemovalJSON(raw, &state) != nil {
		return OperationsState{}, "", errors.New("binding removal refuses invalid or ambiguous saved operations JSON")
	}
	if state.SchemaVersion != OperationsStoreSchemaVersion {
		return OperationsState{}, "", errors.New("binding removal requires the current operations schema; migration or replacement is refused")
	}
	if err := ValidateOperationsState(state); err != nil {
		return OperationsState{}, "", errors.New("binding removal refuses invalid saved collaboration state")
	}
	return state, bindingRemovalBytesDigest(raw), nil
}

func bindingRemovalBytesDigest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// RawMessage configuration passes through JSON transport, which can change
// whitespace and member order. Compare every logical plan field canonically;
// StateDigest still binds the exact saved file bytes, not transported spelling.
func bindingRemovalPlansEqual(left, right CapabilityBindingRemovalPlan) bool {
	l, le := json.Marshal(left)
	r, re := json.Marshal(right)
	return le == nil && re == nil && rawDigest(l) != "" && rawDigest(l) == rawDigest(r)
}

// DisallowUnknownFields alone still folds case aliases such as ID/id, erasing
// ambiguous owned metadata on the next write. Require exact struct-tag spelling
// while leaving opaque RawMessage objects and map keys unmodified. The existing
// owned-format decoder additionally rejects duplicate members and trailing JSON.
func decodeBindingRemovalJSON(raw []byte, target any) error {
	if !utf8.Valid(raw) || !validBindingRemovalJSONUnicode(raw) {
		return errors.New("binding removal JSON contains malformed Unicode")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	first, err := decoder.Token()
	if err != nil || first != json.Delim('{') {
		return errors.New("binding removal JSON must be an object")
	}
	if err := inspectBindingRemovalMembers(decoder, '{', reflect.TypeOf(target), 1); err != nil {
		return err
	}
	return decodeOwnedMarkdownJSON(raw, target)
}

// encoding/json substitutes U+FFFD for unpaired UTF-16 escapes. Such a read
// would rewrite an unrelated owned record on removal. Reuse the strict CLI
// boundary's spelling rule locally; valid pairs, literal U+FFFD and escaped
// backslashes remain valid, without changing any existing store reader.
func validBindingRemovalJSONUnicode(raw []byte) bool {
	inString := false
	for i := 0; i < len(raw); i++ {
		if raw[i] == '"' {
			inString = !inString
		} else if inString && raw[i] == '\\' {
			if i+1 >= len(raw) {
				return false
			}
			if raw[i+1] != 'u' {
				i++
				continue
			}
			if i+6 > len(raw) {
				return false
			}
			code, err := strconv.ParseUint(string(raw[i+2:i+6]), 16, 16)
			if err != nil || (code >= 0xdc00 && code <= 0xdfff) {
				return false
			}
			if code >= 0xd800 && code <= 0xdbff {
				if i+12 > len(raw) || raw[i+6] != '\\' || raw[i+7] != 'u' {
					return false
				}
				low, err := strconv.ParseUint(string(raw[i+8:i+12]), 16, 16)
				if err != nil || low < 0xdc00 || low > 0xdfff {
					return false
				}
				i += 6
			}
			i += 5
		}
	}
	return true
}

func inspectBindingRemovalMembers(decoder *json.Decoder, kind json.Delim, schema reflect.Type, depth int) error {
	if depth > 64 {
		return errors.New("binding removal JSON nesting is unsupported")
	}
	for schema != nil && schema.Kind() == reflect.Pointer {
		schema = schema.Elem()
	}
	if schema == reflect.TypeOf(json.RawMessage{}) {
		schema = nil
	}
	for decoder.More() {
		var child reflect.Type
		if kind == '{' {
			key, err := decoder.Token()
			name, ok := key.(string)
			if err != nil || !ok {
				return errors.New("binding removal JSON member is invalid")
			}
			if schema != nil {
				switch schema.Kind() {
				case reflect.Map:
					child = schema.Elem()
				case reflect.Struct:
					for i := 0; i < schema.NumField(); i++ {
						field := schema.Field(i)
						if field.PkgPath == "" && strings.Split(field.Tag.Get("json"), ",")[0] == name {
							child = field.Type
							break
						}
					}
					if child == nil {
						return errors.New("binding removal JSON does not match exact owned member spelling")
					}
				}
			}
		} else if schema != nil && (schema.Kind() == reflect.Slice || schema.Kind() == reflect.Array) {
			child = schema.Elem()
		}
		value, err := decoder.Token()
		if err != nil {
			return errors.New("binding removal JSON value is invalid")
		}
		if delimiter, ok := value.(json.Delim); ok {
			if delimiter != '{' && delimiter != '[' {
				return errors.New("binding removal JSON container is invalid")
			}
			if err := inspectBindingRemovalMembers(decoder, delimiter, child, depth+1); err != nil {
				return err
			}
		}
	}
	closing := json.Delim('}')
	if kind == '[' {
		closing = ']'
	}
	last, err := decoder.Token()
	if err != nil || last != closing {
		return errors.New("binding removal JSON closing member is invalid")
	}
	return nil
}
