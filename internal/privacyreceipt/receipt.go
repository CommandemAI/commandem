// Package privacyreceipt stores content-free Data Use Gate decisions.
// It is deliberately separate from conversational and run receipts: Incognito
// may delete every prompt/response artifact while this bounded audit record
// survives to explain why egress was allowed or refused.
package privacyreceipt

import (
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
	return store.AppendLineCapped(path(), b, 0o600, maxRecords)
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
