// Package contextmanifest records the context Commandem can prove it delivered
// to one model turn. It stores identities, revisions, bounded user-owned text,
// and explicit unknowns; it never guesses at provider-owned prompt assembly.
package contextmanifest

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

const (
	SchemaVersion   = 1
	MaxManifestSize = 64 * 1024
	MaxTextSize     = 16 * 1024
)

type Retrieval struct {
	Query        string        `json:"query,omitempty"`
	Ranker       string        `json:"ranker,omitempty"`
	Score        float64       `json:"score,omitempty"`
	ScoreSource  string        `json:"score_source,omitempty"`
	Rank         int           `json:"rank,omitempty"`
	Candidates   int           `json:"candidates,omitempty"`
	RankingTrace *RankingTrace `json:"ranking_trace,omitempty"`
}

// RankingTrace describes the selected search algorithm. The embedding ranker
// can include keyword fallback for entries without vectors; it does not attest
// that every returned entry was scored by cosine or that a provider was reached.
// Absence means legacy/unknown provenance, distinct from an explicit no-attempt.
type RankingTrace struct {
	ConfiguredBackend string `json:"configured_backend"`
	Attempted         bool   `json:"attempted"`
	EffectiveRanker   string `json:"effective_ranker"`
	FallbackReason    string `json:"fallback_reason,omitempty"`
	RebuildCommand    string `json:"rebuild_command,omitempty"`
	AlgorithmRevision string `json:"algorithm_revision"`
	ModelRevision     string `json:"model_revision"`
}

type Ref struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	URL  string `json:"url,omitempty"`
}

type Entry struct {
	ID                   string     `json:"id"`
	State                string     `json:"state"`
	Kind                 string     `json:"kind"`
	Identity             string     `json:"identity"`
	Project              string     `json:"project,omitempty"`
	Provider             string     `json:"provider,omitempty"`
	Account              string     `json:"account,omitempty"`
	WorkspaceKind        string     `json:"workspace_kind,omitempty"`
	WorkspaceID          string     `json:"workspace_id,omitempty"`
	MatrixNodeID         string     `json:"matrix_node_id,omitempty"`
	NativeSessionID      string     `json:"native_session_id,omitempty"`
	Revision             string     `json:"revision,omitempty"`
	Bytes                int        `json:"bytes,omitempty"`
	SourceBytes          int        `json:"source_bytes,omitempty"`
	PayloadBytes         int        `json:"payload_bytes,omitempty"`
	TokenEstimate        int        `json:"token_estimate,omitempty"`
	SourceTokenEstimate  int        `json:"source_token_estimate,omitempty"`
	PayloadTokenEstimate int        `json:"payload_token_estimate,omitempty"`
	Content              string     `json:"content,omitempty"`
	Truncated            bool       `json:"truncated,omitempty"`
	Redacted             bool       `json:"redacted,omitempty"`
	Permission           string     `json:"permission"`
	Retrieval            *Retrieval `json:"retrieval,omitempty"`
	Precedence           string     `json:"precedence,omitempty"`
	Exclusion            string     `json:"exclusion,omitempty"`
	Confidence           string     `json:"confidence,omitempty"`
	ReasonCodes          []string   `json:"reason_codes,omitempty"`
	Ref                  *Ref       `json:"ref,omitempty"`
}

type TransitionRef struct {
	TransitionID          string                       `json:"transition_id"`
	PlanRevision          string                       `json:"plan_revision"`
	PreviewRevision       string                       `json:"preview_revision"`
	PayloadRevision       string                       `json:"payload_revision,omitempty"`
	MatrixRevision        string                       `json:"matrix_revision"`
	ScorerKind            string                       `json:"scorer_kind,omitempty"`
	ScorerVersion         string                       `json:"scorer_version,omitempty"`
	FallbackVersion       string                       `json:"fallback_version,omitempty"`
	SimilarityObservation *MatrixSimilarityObservation `json:"similarity_observation,omitempty"`
}

type Limit struct {
	Code   string `json:"code"`
	Detail string `json:"detail"`
}

// ContinuityEvidence names a cache-prefix discontinuity Commandem observed at
// the request/provider boundary. It is intentionally weaker than a cache-miss
// claim: provider cache state and the resulting billing effect remain unknown.
type ContinuityEvidence struct {
	Reason     string    `json:"reason"`
	ObservedAt time.Time `json:"observed_at"`
}

type Manifest struct {
	SchemaVersion int       `json:"schema_version"`
	CapturedAt    time.Time `json:"captured_at"`
	RunID         string    `json:"run_id,omitempty"`
	SessionID     string    `json:"session_id,omitempty"`
	TurnSeq       int       `json:"turn_seq"`
	// TurnID binds a request-boundary artifact to the app/provider turn that
	// caused it. Older manifests have only TurnSeq and decode unchanged.
	TurnID        string               `json:"turn_id,omitempty"`
	Agent         string               `json:"agent"`
	Model         string               `json:"model,omitempty"`
	Effort        string               `json:"effort,omitempty"`
	Project       string               `json:"project,omitempty"`
	Account       string               `json:"account,omitempty"`
	RequestBytes  int                  `json:"request_bytes"`
	TokenEstimate int                  `json:"token_estimate"`
	Entries       []Entry              `json:"entries"`
	Unknown       []string             `json:"unknown"`
	Limits        []Limit              `json:"limits,omitempty"`
	Continuity    []ContinuityEvidence `json:"continuity,omitempty"`
	Transition    *TransitionRef       `json:"transition,omitempty"`
}

type Failure struct {
	Owner   string    `json:"owner"`
	TurnSeq int       `json:"turn_seq"`
	At      time.Time `json:"at"`
	Error   string    `json:"error"`
}

type Contrast struct {
	ID               string    `json:"id"`
	CreatedAt        time.Time `json:"created_at"`
	Owner            string    `json:"owner"`
	TurnSeq          int       `json:"turn_seq"`
	EntryID          string    `json:"entry_id"`
	EntryRevision    string    `json:"entry_revision,omitempty"`
	ManifestRevision string    `json:"manifest_revision"`
	Arms             []string  `json:"arms"`
	Status           string    `json:"status"`
	OpenContext      string    `json:"open_context"`
}

var unsafeOwner = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

func New(runID, sessionID string, turnSeq int, agent, model, effort, project, account string, requestBytes int) Manifest {
	return Manifest{
		SchemaVersion: SchemaVersion, CapturedAt: time.Now().UTC(), RunID: runID,
		SessionID: sessionID, TurnSeq: turnSeq, Agent: agent, Model: model,
		Effort: effort, Project: project, Account: account, RequestBytes: requestBytes,
		TokenEstimate: tokens(requestBytes), Entries: []Entry{},
		Unknown: []string{"provider_system_prompt", "provider_file_reads", "compaction_summary"},
	}
}

// NewDraft creates prospective context evidence before a request exists. It
// deliberately carries no capture time, run/session identity, or turn number;
// the request boundary must stamp those facts before Write can accept it.
func NewDraft(agent, model, effort, project, account string) Manifest {
	return Manifest{SchemaVersion: SchemaVersion, Agent: agent, Model: model,
		Effort: effort, Project: project, Account: account, Entries: []Entry{},
		Unknown: []string{"provider_system_prompt", "provider_file_reads", "compaction_summary"}}
}

// TextEntry retains only bounded, redacted text Commandem itself assembled.
func TextEntry(state, kind, identity, content, project, account, precedence string, ref *Ref) Entry {
	original := []byte(content)
	revision := digest(original)
	// Redact before truncation so a secret spanning the byte boundary cannot be
	// split into a fragment the detector no longer recognizes. The byte cap is
	// then applied at a UTF-8 boundary.
	masked, masks := secrets.Redact(content)
	bounded, truncated := truncateUTF8Bytes(masked, MaxTextSize)
	e := Entry{State: state, Kind: kind, Identity: identity, Project: project,
		Account: account, Revision: revision, Bytes: len([]byte(content)), SourceBytes: len([]byte(content)),
		TokenEstimate: tokens(len([]byte(content))), SourceTokenEstimate: tokens(len([]byte(content))), Content: bounded,
		Truncated: truncated, Redacted: masks > 0, Permission: "allowed",
		Precedence: precedence, Ref: ref}
	e.ID = entryID(e.Kind, e.Identity, e.Revision)
	if state == "delivered" {
		e.PayloadBytes = len([]byte(bounded))
		e.PayloadTokenEstimate = tokens(e.PayloadBytes)
	}
	return e
}

func truncateUTF8Bytes(value string, max int) (string, bool) {
	if max < 0 || len(value) <= max {
		return value, false
	}
	end := max
	for end > 0 && !utf8.ValidString(value[:end]) {
		end--
	}
	bounded := value[:end]
	if marker := strings.LastIndex(bounded, "[redacted"); marker >= 0 && !strings.Contains(bounded[marker:], "]") {
		bounded = bounded[:marker]
	}
	return bounded, true
}

// IdentityEntry records a candidate or source without copying its content.
func IdentityEntry(state, kind, identity, revision, project, account, permission, precedence, exclusion string, bytes int, retrieval *Retrieval, ref *Ref) Entry {
	e := Entry{State: state, Kind: kind, Identity: identity, Project: project,
		Account: account, Revision: revision, Bytes: bytes, SourceBytes: bytes, TokenEstimate: tokens(bytes), SourceTokenEstimate: tokens(bytes),
		Permission: permission, Precedence: precedence, Exclusion: exclusion,
		Retrieval: retrieval, Ref: ref}
	if e.Permission == "" {
		e.Permission = "unknown"
	}
	e.ID = entryID(e.Kind, e.Identity, e.Revision)
	return e
}

// ProjectEntries records discoverable project context by identity and revision
// only. Provider-owned loading remains unknown; these entries are "available",
// never silently upgraded to delivered.
func ProjectEntries(workingDir, project, account string) []Entry {
	if workingDir == "" {
		return nil
	}
	paths := []struct{ rel, kind string }{{"CLAUDE.md", "directive_block"}, {"AGENTS.md", "directive_block"}, {"GEMINI.md", "directive_block"}, {".mcp.json", "mcp_server"}}
	for _, pattern := range []string{".claude/agents/*.md", ".claude/skills/*/SKILL.md", ".agents/skills/*/SKILL.md"} {
		matches, _ := filepath.Glob(filepath.Join(workingDir, pattern))
		for _, match := range matches {
			rel, err := filepath.Rel(workingDir, match)
			if err != nil {
				continue
			}
			kind := "agent_def"
			if strings.Contains(rel, string(filepath.Separator)+"skills"+string(filepath.Separator)) {
				kind = "skill"
			}
			paths = append(paths, struct{ rel, kind string }{rel, kind})
		}
	}
	var out []Entry
	seen := map[string]bool{}
	for _, candidate := range paths {
		path := filepath.Join(workingDir, candidate.rel)
		if seen[path] {
			continue
		}
		seen[path] = true
		b, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		identity := support.CollapseHome(path)
		out = append(out, IdentityEntry("available", candidate.kind, identity,
			digest(b), project, account, "allowed", "project", "", len(b), nil,
			&Ref{Kind: "file", ID: identity, URL: "commandem://file/" + identity}))
	}
	return out
}

func Write(m Manifest) (string, error) { return writeAt(support.Path("context_manifests"), m) }

func RecordFailure(owner string, turnSeq int, err error) {
	if err == nil || support.Path("context_manifest_failures.jsonl") == "" {
		return
	}
	f := Failure{Owner: owner, TurnSeq: turnSeq, At: time.Now().UTC(), Error: err.Error()}
	if b, marshalErr := json.Marshal(f); marshalErr == nil {
		_ = store.AppendLine(support.Path("context_manifest_failures.jsonl"), b, 0o600)
	}
}

func Failures(owner string) []Failure {
	b, err := os.ReadFile(support.Path("context_manifest_failures.jsonl"))
	if err != nil {
		return nil
	}
	var out []Failure
	for _, line := range store.SplitLines(b) {
		var f Failure
		if json.Unmarshal(line, &f) == nil && f.Owner == owner {
			out = append(out, f)
		}
	}
	return out
}

// ForkContrast freezes a no-spend paired experiment draft. It records the
// exact source manifest revision and the one entry removed by the contrast;
// execution remains a separate, explicit Experiments workflow.
func ForkContrast(m Manifest, entryID string) (Contrast, error) {
	var selected *Entry
	for i := range m.Entries {
		if m.Entries[i].ID == entryID {
			selected = &m.Entries[i]
			break
		}
	}
	if selected == nil {
		return Contrast{}, fmt.Errorf("context entry %q not found", entryID)
	}
	owner := firstNonEmpty(m.RunID, m.SessionID)
	b, err := json.Marshal(m)
	if err != nil {
		return Contrast{}, err
	}
	shortEntry := strings.TrimPrefix(entryID, "ctx:")
	id := fmt.Sprintf("context-%s-t%d-without-%s", strings.Trim(unsafeOwner.ReplaceAllString(owner, "-"), "-."), m.TurnSeq, shortEntry)
	contrast := Contrast{ID: id, CreatedAt: time.Now().UTC(), Owner: owner,
		TurnSeq: m.TurnSeq, EntryID: entryID, EntryRevision: selected.Revision,
		ManifestRevision: digest(b), Arms: []string{"captured", "without:" + entryID},
		Status: "draft", OpenContext: fmt.Sprintf("commandem://context/%s/%d", owner, m.TurnSeq)}
	data, err := json.MarshalIndent(contrast, "", "  ")
	if err != nil {
		return Contrast{}, err
	}
	path := support.Path(filepath.Join("context_contrasts", id+".json"))
	if path == "" {
		return Contrast{}, errors.New("context contrast support directory unavailable")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return Contrast{}, err
	}
	if err := store.WriteAtomic(path, append(data, '\n'), 0o600); err != nil {
		return Contrast{}, err
	}
	return contrast, nil
}

func Contrasts() []Contrast {
	dir := support.Path("context_contrasts")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []Contrast
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		b, readErr := os.ReadFile(filepath.Join(dir, entry.Name()))
		if readErr != nil {
			continue
		}
		var contrast Contrast
		if json.Unmarshal(b, &contrast) == nil && contrast.ID != "" {
			out = append(out, contrast)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out
}

func writeAt(base string, m Manifest) (string, error) {
	if base == "" {
		return "", errors.New("context manifest support directory unavailable")
	}
	owner := firstNonEmpty(m.RunID, m.SessionID)
	owner = strings.Trim(unsafeOwner.ReplaceAllString(owner, "-"), "-.")
	if owner == "" || m.TurnSeq < 1 {
		return "", errors.New("context manifest needs a run/session identity and positive turn sequence")
	}
	m.SchemaVersion = SchemaVersion
	if m.CapturedAt.IsZero() {
		m.CapturedAt = time.Now().UTC()
	}
	if m.Unknown == nil {
		m.Unknown = []string{}
	}
	if m.Entries == nil {
		m.Entries = []Entry{}
	}
	path := filepath.Join(base, owner, strconv.Itoa(m.TurnSeq)+".json")
	data, err := boundedJSON(&m)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	if err := os.Chmod(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	// Context capture is on the request boundary and must not delay the model.
	// Atomic rename protects readers; unlike authority-bearing state, this
	// best-effort observational artifact deliberately avoids an fsync.
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return "", err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	if err := os.Rename(tmp, path); err != nil {
		return "", err
	}
	return path, nil
}

func boundedJSON(m *Manifest) ([]byte, error) {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil || len(data) <= MaxManifestSize {
		return data, err
	}
	for i := range m.Entries {
		if m.Entries[i].Content != "" {
			m.Entries[i].Content = ""
			m.Entries[i].Truncated = true
		}
	}
	m.Limits = append(m.Limits, Limit{Code: "manifest_truncated", Detail: "retained text was removed to keep the manifest at or below 64 KiB"})
	data, err = json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, err
	}
	for len(data) > MaxManifestSize && len(m.Entries) > 0 {
		m.Entries = m.Entries[:len(m.Entries)-1]
		data, err = json.MarshalIndent(m, "", "  ")
		if err != nil {
			return nil, err
		}
	}
	if len(data) > MaxManifestSize {
		return nil, fmt.Errorf("context manifest metadata exceeds %d bytes", MaxManifestSize)
	}
	return data, nil
}

func Read(owner string, turnSeq int) (Manifest, string, error) {
	owner = strings.Trim(unsafeOwner.ReplaceAllString(owner, "-"), "-.")
	path := filepath.Join(support.Path("context_manifests"), owner, strconv.Itoa(turnSeq)+".json")
	b, err := os.ReadFile(path)
	if err != nil {
		return Manifest{}, path, err
	}
	var m Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return Manifest{}, path, err
	}
	return m, path, nil
}

func List(owner string) ([]Manifest, error) {
	owner = strings.Trim(unsafeOwner.ReplaceAllString(owner, "-"), "-.")
	dir := filepath.Join(support.Path("context_manifests"), owner)
	ents, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Manifest
	for _, ent := range ents {
		if ent.IsDir() || filepath.Ext(ent.Name()) != ".json" {
			continue
		}
		b, readErr := os.ReadFile(filepath.Join(dir, ent.Name()))
		if readErr != nil {
			continue
		}
		var m Manifest
		if json.Unmarshal(b, &m) == nil {
			out = append(out, m)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TurnSeq < out[j].TurnSeq })
	return out, nil
}

// NextSequence returns the next 1-based turn for an owner. Interactive chat
// proxies can restart while the app keeps the same conversation identity, so
// starting from one on every subprocess would make old message links open the
// wrong manifest.
func NextSequence(owner string) int {
	manifests, err := List(owner)
	if err != nil {
		return 1
	}
	next := 1
	for _, manifest := range manifests {
		if manifest.TurnSeq >= next {
			next = manifest.TurnSeq + 1
		}
	}
	return next
}

// Revision is the deterministic content digest of a manifest. Feedback
// ledgers (bridge-outcome usefulness, bridge-relationship correctness) bind
// a rating to this exact value so a rating can never silently drift onto a
// different delivered manifest than the one the user actually saw.
func Revision(m Manifest) (string, error) {
	b, err := json.Marshal(m)
	if err != nil {
		return "", fmt.Errorf("encode context manifest: %w", err)
	}
	return digest(b), nil
}

// RequireDeliveredBridge proves a manifest carries a real, request-boundary
// delivered Matrix bridge (never a reviewed-but-undelivered preview, and
// never a dismissal) before any feedback can be recorded against it. When
// candidateID is empty the whole bridge is being judged; otherwise that
// exact entry must itself be one of the delivered entries. Both of Mission
// 600's feedback ledgers (bridgefeedback for content usefulness,
// relationshipfeedback for inferred-relationship correctness) share this
// check so neither signal can be backdated onto unreviewed or undelivered
// evidence, and so the two ledgers' delivery bar never silently diverges.
func RequireDeliveredBridge(m Manifest, candidateID string) (*TransitionRef, string, error) {
	if m.SchemaVersion != SchemaVersion || m.Transition == nil {
		return nil, "", errors.New("feedback needs a delivered transition context manifest")
	}
	transition := m.Transition
	if transition.TransitionID == "" || transition.PlanRevision == "" || transition.PreviewRevision == "" ||
		transition.PayloadRevision == "" || transition.MatrixRevision == "" {
		return nil, "", errors.New("feedback needs complete transition revisions")
	}
	if m.CapturedAt.IsZero() || m.TurnSeq < 1 || (m.RunID == "" && m.SessionID == "") {
		return nil, "", errors.New("feedback needs request-boundary runtime identity")
	}
	delivered := false
	candidateDelivered := candidateID == ""
	for _, entry := range m.Entries {
		if entry.State != "delivered" || entry.Precedence != "matrix" {
			continue
		}
		delivered = true
		if entry.Identity == candidateID {
			candidateDelivered = true
		}
	}
	if !delivered {
		return nil, "", errors.New("feedback needs at least one delivered Matrix entry")
	}
	if !candidateDelivered {
		return nil, "", errors.New("candidate was not delivered in the referenced bridge")
	}
	revision, err := Revision(m)
	if err != nil {
		return nil, "", err
	}
	return transition, revision, nil
}

func digest(b []byte) string {
	s := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(s[:])
}
func entryID(kind, identity, revision string) string {
	s := sha256.Sum256([]byte(kind + "\x00" + identity + "\x00" + revision))
	return "ctx:" + hex.EncodeToString(s[:4])
}
func tokens(n int) int { return (n + 3) / 4 }
func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
