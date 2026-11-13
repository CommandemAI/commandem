// Package privacyreceipt stores content-free Data Use Gate decisions.
// It is deliberately separate from conversational and run receipts: Incognito
// may delete every prompt/response artifact while this bounded audit record
// survives to explain why egress was allowed or refused.
package privacyreceipt

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/privacy"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

const maxRecords = 500

// maxLabelled is the retention cap of labelled sends (appendClassCapped);
// maxRunLabels bounds the run label record (run_label.go).
const (
	maxLabelled  = 2000
	maxRunLabels = 2000
)

var saltMu sync.Mutex

func NewID() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err == nil {
		return "pr-" + hex.EncodeToString(b[:])
	}
	return "pr-" + time.Now().UTC().Format("20060102T150405.000000000")
}

type Receipt struct {
	SchemaVersion    int            `json:"schema_version"`
	DecisionID       string         `json:"decision_id"`
	Timestamp        time.Time      `json:"timestamp"`
	TriggerKind      string         `json:"trigger_kind"`
	Project          string         `json:"project,omitempty"`
	Classification   string         `json:"classification"`
	Provider         string         `json:"provider"`
	Account          string         `json:"account"`
	ProductFamily    string         `json:"product_family,omitempty"`
	Posture          string         `json:"posture"`
	EvidenceRevision string         `json:"evidence_revision,omitempty"`
	Egress           string         `json:"egress"`
	Retention        string         `json:"retention"`
	Decision         string         `json:"decision"`
	Rule             string         `json:"rule"`
	FindingCounts    map[string]int `json:"finding_counts,omitempty"`
	FindingDigests   []string       `json:"finding_digests,omitempty"`
	Restricted       bool           `json:"restricted_context,omitempty"`
	Acknowledged     bool           `json:"acknowledged,omitempty"`
	Unattended       bool           `json:"unattended,omitempty"`
	Unknowns         []string       `json:"unknowns,omitempty"`
	// Additive (schema_version stays 1). Authorship is the resolved
	// privacygate authorship; RuleID/RuleSource name the decision row and the
	// setting that produced it; Labelled means an owner-written message was
	// admitted with a label instead of a refusal; AckScope is how a
	// require_ack was acknowledged (turn, session, process). Categories only,
	// never values.
	Authorship string   `json:"authorship,omitempty"`
	RuleID     string   `json:"rule_id,omitempty"`
	RuleSource string   `json:"rule_source,omitempty"`
	Labelled   bool     `json:"labelled,omitempty"`
	AckScope   string   `json:"ack_scope,omitempty"`
	Categories []string `json:"categories,omitempty"`
}

// DigestFindings creates stable-within-this-installation identifiers from
// content-free finding metadata. Exact paths and line locations never enter
// the receipt; the per-installation 0600 salt prevents cross-machine joining.
func DigestFindings(findings []privacy.Finding) ([]string, error) {
	if len(findings) == 0 {
		return []string{}, nil
	}
	saltMu.Lock()
	defer saltMu.Unlock()
	saltPath := dataPath("privacy_receipt_salt")
	salt, err := os.ReadFile(saltPath)
	if os.IsNotExist(err) {
		salt = make([]byte, 32)
		if _, err = rand.Read(salt); err == nil {
			// Separate processes may both have observed absence. Serialize the
			// publication and re-read so every caller uses the first winner.
			var release func()
			release, err = store.Lock(saltPath)
			if err == nil {
				persisted, readErr := os.ReadFile(saltPath)
				switch {
				case readErr == nil:
					salt = persisted
				case os.IsNotExist(readErr):
					err = store.WriteAtomic(saltPath, salt, 0o600)
				default:
					err = readErr
				}
				release()
			}
		}
	}
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(findings))
	for _, finding := range findings {
		mac := hmac.New(sha256.New, salt)
		_, _ = mac.Write([]byte(strings.Join([]string{finding.Category, finding.Kind, finding.Path, strconv.Itoa(finding.Line)}, "\x00")))
		out = append(out, hex.EncodeToString(mac.Sum(nil)[:12]))
	}
	sort.Strings(out)
	return out, nil
}

func dataPath(name string) string {
	if root := strings.TrimSpace(os.Getenv("COMMANDEM_PRIVACY_RECEIPT_HOME")); root != "" {
		return filepath.Join(root, name)
	}
	return support.Path(name)
}

func path() string { return dataPath("privacy_receipts.jsonl") }

func Append(r Receipt) error {
	r.SchemaVersion = 1
	if r.Timestamp.IsZero() {
		r.Timestamp = time.Now().UTC()
	}
	if r.DecisionID == "" {
		r.DecisionID = NewID()
	}
	if r.TriggerKind == "" {
		r.TriggerKind = "provider_launch"
	}
	if r.Retention == "" {
		r.Retention = "standard"
	}
	if r.Egress == "" {
		if r.Provider == "local" || r.Provider == "apple" {
			r.Egress = "local_only"
		} else {
			r.Egress = "provider_cloud"
		}
	}
	if r.FindingCounts == nil {
		r.FindingCounts = map[string]int{}
	}
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return appendClassCapped(path(), b)
}

// Retention classes. A stored line belongs to exactly one.
const (
	classOther    = iota // refusals, review decisions, and anything unparseable
	classAllow           // an allow with nothing to say
	classLabelled        // an allow that sent personal data with a label
	classCount
)

// classCaps: how many of the most recent rows of each class are kept.
var classCaps = [classCount]int{classOther: maxRecords, classAllow: maxRecords, classLabelled: maxLabelled}

// The exact bytes encoding/json writes for the two fields that decide a
// class. Inside a JSON string a quote is always escaped, so neither sequence
// can occur in a value (a project name, a rule text); matching them is exact
// for every line this package wrote.
var (
	compactDecision = []byte(`"decision":"`)
	compactAllow    = []byte(`"decision":"allow"`)
	compactLabelled = []byte(`"labelled":true`)
)

// lineClass sorts a stored line into its retention class. A line that is not
// one whole JSON object (torn, corrupt) counts as "other", so corruption is
// never evicted as allow noise.
//
// Every append classifies every stored line (up to 3000), so a line in the
// compact form this package writes is classified by a byte search; only a
// line in some other formatting (hand-edited) is parsed.
func lineClass(line []byte) int {
	t := bytes.TrimSpace(line)
	if len(t) < 2 || t[0] != '{' || t[len(t)-1] != '}' {
		return classOther
	}
	allow, labelled := false, false
	if bytes.Contains(t, compactDecision) {
		allow, labelled = bytes.Contains(t, compactAllow), bytes.Contains(t, compactLabelled)
	} else {
		var probe struct {
			Decision string `json:"decision"`
			Labelled bool   `json:"labelled"`
		}
		if json.Unmarshal(t, &probe) != nil {
			return classOther
		}
		allow, labelled = probe.Decision == "allow", probe.Labelled
	}
	switch {
	case !allow:
		return classOther
	case labelled:
		return classLabelled
	default:
		return classAllow
	}
}

// appendClassCapped keeps the most recent rows of each class separately: the
// last maxRecords clean allows, the last maxRecords non-allow rows and the
// last maxLabelled labelled sends (so at most 2*maxRecords+maxLabelled lines).
//
// With a single cap, allow traffic evicted every refusal within about 15
// hours (2026-11-13 evidence: 497 of 500 rows were allow). Labelled sends
// then shared the allow cap, so the one record of personal data that was sent
// was evicted by clean traffic within about a day; they are their own class.
// Additive: the file format, schema and the other two caps are unchanged.
func appendClassCapped(path string, line []byte) error {
	return store.WithLock(path, func() error {
		if err := store.AppendLine(path, line, 0o600); err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil // best-effort: the append already landed
		}
		lines := store.SplitLines(data)
		if len(lines) <= maxRecords {
			return nil
		}
		keep := make([]bool, len(lines))
		var seen [classCount]int
		for i := len(lines) - 1; i >= 0; i-- {
			class := lineClass(lines[i])
			seen[class]++
			keep[i] = seen[class] <= classCaps[class]
		}
		over := false
		for class, n := range seen {
			over = over || n > classCaps[class]
		}
		if !over {
			return nil
		}
		out := make([]byte, 0, len(data))
		for i, l := range lines {
			if keep[i] {
				out = append(out, l...)
				out = append(out, '\n')
			}
		}
		return store.WriteAtomic(path, out, 0o600)
	})
}

func Recent(n int) ([]Receipt, error) {
	if n <= 0 {
		return []Receipt{}, nil
	}
	b, err := os.ReadFile(path())
	if os.IsNotExist(err) {
		return []Receipt{}, nil
	}
	if err != nil {
		return nil, err
	}
	lines := store.SplitLines(b)
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	out := make([]Receipt, 0, len(lines))
	for _, line := range lines {
		var r Receipt
		if json.Unmarshal(line, &r) == nil {
			out = append(out, r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Timestamp.Before(out[j].Timestamp) })
	return out, nil
}
