package privacy

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
)

// The fixture and label policy were frozen before scanner execution. These
// constructed obligations measure neither live PII prevalence nor live recall.
const privacySampleSHA = "bb2c778f651b18ccdda9ba0de8635121dde4039b2b4a87b3c71cbb77e823d706"

type privacySampleCase struct {
	ID        string   `json:"id"`
	Kind      string   `json:"kind"`
	Parts     []string `json:"text_parts"`
	Partition string   `json:"partition"`
	Want      *bool    `json:"want"`
	Rationale string   `json:"rationale"`
	Anchor    bool     `json:"anchor"`
}

type privacySampleCorpus struct {
	Schema int                 `json:"schema_version"`
	Scope  string              `json:"scope"`
	Rows   []privacySampleCase `json:"rows"`
}

type privacySampleMetric struct {
	TP int `json:"tp"`
	FP int `json:"fp"`
	FN int `json:"fn"`
	TN int `json:"tn"`
}

type privacySampleQuality struct {
	privacySampleMetric
	Precision *float64 `json:"precision"`
	Recall    *float64 `json:"recall"`
}

func (m privacySampleMetric) quality() privacySampleQuality {
	q := privacySampleQuality{privacySampleMetric: m}
	if n := m.TP + m.FP; n != 0 {
		p := float64(m.TP) / float64(n)
		q.Precision = &p
	}
	if n := m.TP + m.FN; n != 0 {
		r := float64(m.TP) / float64(n)
		q.Recall = &r
	}
	return q
}

func (m *privacySampleMetric) add(want, got bool) {
	switch {
	case want && got:
		m.TP++
	case !want && got:
		m.FP++
	case want && !got:
		m.FN++
	default:
		m.TN++
	}
}

type privacySampleObservation struct {
	ID        string       `json:"id"`
	Kind      string       `json:"kind"`
	Partition string       `json:"partition"`
	Want      *bool        `json:"want"`
	Count     int          `json:"count"`
	Decision  DecisionName `json:"decision"`
	InputSHA  string       `json:"input_sha256"`
}

type privacySampleReport struct {
	CorpusSHA string                          `json:"corpus_sha256"`
	Mode      string                          `json:"instrument_mode"`
	ByKind    map[string]privacySampleQuality `json:"by_kind"`
	Overall   privacySampleQuality            `json:"overall"`
	Rows      []privacySampleObservation      `json:"rows"`
}

var privacySampleKinds = map[string]string{
	"email_address":  "personal_data",
	"payment_card":   "financial",
	"us_ssn":         "personal_data",
	"aws-access-key": "credential",
}

func validatePrivacySample(c privacySampleCorpus) error {
	if c.Schema != 1 || c.Scope != "constructed_sensitive_shape_sample_not_live_pii" || len(c.Rows) == 0 {
		return errors.New("invalid sample header")
	}
	seen := map[string]bool{}
	coverage := map[string][2]int{}
	anchors := map[string][2]int{}
	for _, r := range c.Rows {
		if r.ID == "" || seen[r.ID] || privacySampleKinds[r.Kind] == "" || len(r.Parts) == 0 || r.Rationale == "" {
			return errors.New("invalid or duplicate sample row")
		}
		seen[r.ID] = true
		switch r.Partition {
		case "scored":
			if r.Want == nil {
				return errors.New("scored row has unknown label")
			}
			i := 0
			if *r.Want {
				i = 1
			}
			n := coverage[r.Kind]
			n[i]++
			coverage[r.Kind] = n
			if r.Anchor {
				n = anchors[r.Kind]
				n[i]++
				anchors[r.Kind] = n
			}
		case "challenge":
			if r.Want != nil || r.Anchor {
				return errors.New("challenge row cannot enter scored anchors")
			}
		default:
			return errors.New("unknown sample partition")
		}
	}
	for kind := range privacySampleKinds {
		if n := coverage[kind]; n[0] == 0 || n[1] == 0 {
			return errors.New("sample kind lacks scored opposites")
		}
		if n := anchors[kind]; n[0] == 0 || n[1] == 0 {
			return errors.New("sample kind lacks delivery anchors")
		}
	}
	return nil
}

func readPrivacySample(t *testing.T) privacySampleCorpus {
	t.Helper()
	b, err := os.ReadFile("testdata/precision_sample.json")
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprintf("%x", sha256.Sum256(b)); got != privacySampleSHA {
		t.Fatal("corpus differs from pre-execution frozen labels")
	}
	var c privacySampleCorpus
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&c); err != nil {
		t.Fatal("sample fixture JSON invalid")
	}
	if err := validatePrivacySample(c); err != nil {
		t.Fatal(err)
	}
	return c
}

// A test-only injection seam lets the same compiled real assertions refuse the
// empty/positive instrument controls. It never changes production predicates.
func runPrivacySample(c privacySampleCorpus, scan func(string, ProjectPolicy) (ScanResult, error), mode string) (privacySampleReport, error) {
	report := privacySampleReport{CorpusSHA: privacySampleSHA, Mode: mode, ByKind: map[string]privacySampleQuality{}}
	metrics := map[string]*privacySampleMetric{}
	for kind := range privacySampleKinds {
		metrics[kind] = &privacySampleMetric{}
	}
	var total privacySampleMetric
	for _, r := range c.Rows {
		text := strings.Join(r.Parts, "")
		policy := ProjectPolicy{Classification: ClassificationInternal}
		result, err := scan(text, policy)
		if err != nil {
			return report, errors.New("sample scanner failed")
		}
		if result.BytesScanned != int64(len(text)) {
			return report, errors.New("sample scanner did not report supplied byte count")
		}
		decision := EvaluateProject(policy, StatusUnknown, result)
		count := 0
		for _, finding := range result.Findings {
			if finding.Kind == r.Kind {
				count++
			}
		}
		digest := sha256.Sum256([]byte(text))
		report.Rows = append(report.Rows, privacySampleObservation{
			ID: r.ID, Kind: r.Kind, Partition: r.Partition, Want: r.Want,
			Count: count, Decision: decision.Decision, InputSHA: hex.EncodeToString(digest[:]),
		})
		if r.Partition == "scored" {
			metrics[r.Kind].add(*r.Want, count > 0)
			total.add(*r.Want, count > 0)
		}
	}
	for kind, metric := range metrics {
		report.ByKind[kind] = metric.quality()
	}
	report.Overall = total.quality()
	return report, nil
}

func checkPrivacySampleAnchors(c privacySampleCorpus, report privacySampleReport) error {
	if len(c.Rows) != len(report.Rows) {
		return errors.New("sample delivery row count mismatch")
	}
	for i, r := range c.Rows {
		o := report.Rows[i]
		if o.ID != r.ID || o.Kind != r.Kind || o.Partition != r.Partition {
			return errors.New("sample delivery identity mismatch")
		}
		if !r.Anchor {
			continue
		}
		if *r.Want && o.Count == 0 {
			return fmt.Errorf("missed positive anchor: %s", r.ID)
		}
		if !*r.Want && o.Count != 0 {
			return fmt.Errorf("false positive healthy anchor: %s", r.ID)
		}
	}
	// Check all classification anchors before policy assertions so the compiled
	// always-positive control reaches its actual false-positive assertion even
	// though its extra credential finding also strengthens the policy decision.
	for i, r := range c.Rows {
		if !r.Anchor {
			continue
		}
		o := report.Rows[i]
		wantDecision := DecisionAllow
		if *r.Want {
			wantDecision = DecisionRequireAck
			if privacySampleKinds[r.Kind] == "credential" {
				wantDecision = DecisionBlock
			}
		}
		if o.Decision != wantDecision {
			return fmt.Errorf("policy delivery anchor differs: %s", r.ID)
		}
	}
	return nil
}

func TestPrivacyPrecisionSample(t *testing.T) {
	c := readPrivacySample(t)
	mode := os.Getenv("COMMANDEM_PRIVACY_SAMPLE_CONTROL")
	scan := ScanText
	switch mode {
	case "":
		mode = "production"
	case "empty", "positive":
		scan = func(text string, _ ProjectPolicy) (ScanResult, error) {
			r := ScanResult{SchemaVersion: 1, BytesScanned: int64(len(text)), Counts: map[string]int{}}
			if mode == "positive" {
				for kind, category := range privacySampleKinds {
					addFinding(&r, Finding{Kind: kind, Category: category, Severity: "synthetic-control", Path: "prompt", Line: 1})
				}
			}
			return r, nil
		}
	default:
		t.Fatal("unknown sample instrument control")
	}
	report, err := runPrivacySample(c, scan, mode)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	// Emit only authored IDs/labels and content-free observations/metrics. Corpus
	// text and diagnostic details are deliberately absent from the report type.
	for _, r := range c.Rows {
		text := strings.Join(r.Parts, "")
		if strings.Contains(string(encoded), text) {
			t.Fatal("sample report includes supplied text")
		}
	}
	t.Logf("PRIVACY_SAMPLE_REPORT %s", encoded)
	if err := checkPrivacySampleAnchors(c, report); err != nil {
		t.Fatal(err)
	}
}

func TestPrivacyPrecisionScorerConfusionAndUnknownRatios(t *testing.T) {
	var m privacySampleMetric
	for _, pair := range [][2]bool{{true, true}, {false, true}, {true, false}, {false, false}} {
		m.add(pair[0], pair[1])
	}
	if m != (privacySampleMetric{TP: 1, FP: 1, FN: 1, TN: 1}) {
		t.Fatal("confusion matrix arithmetic differs")
	}
	q := m.quality()
	if q.Precision == nil || q.Recall == nil || *q.Precision != .5 || *q.Recall != .5 {
		t.Fatal("defined ratios differ")
	}
	b, err := json.Marshal((privacySampleMetric{}).quality())
	if err != nil || !strings.Contains(string(b), `"precision":null`) || !strings.Contains(string(b), `"recall":null`) {
		t.Fatal("undefined ratios must remain null")
	}
}

func TestPrivacyPrecisionCorpusAdmission(t *testing.T) {
	original := readPrivacySample(t)
	for _, name := range []string{"future-schema", "duplicate-id", "unknown-kind", "missing-label", "labelled-challenge", "missing-rationale", "missing-opposites"} {
		t.Run(name, func(t *testing.T) {
			b, _ := json.Marshal(original)
			var c privacySampleCorpus
			if err := json.Unmarshal(b, &c); err != nil {
				t.Fatal(err)
			}
			switch name {
			case "future-schema":
				c.Schema++
			case "duplicate-id":
				c.Rows[1].ID = c.Rows[0].ID
			case "unknown-kind":
				c.Rows[0].Kind = "unrecognised"
			case "missing-label":
				c.Rows[0].Want = nil
			case "labelled-challenge":
				c.Rows[0].Partition = "challenge"
			case "missing-rationale":
				c.Rows[0].Rationale = ""
			case "missing-opposites":
				for i := range c.Rows {
					if c.Rows[i].Kind == "email_address" && c.Rows[i].Want != nil {
						v := false
						c.Rows[i].Want = &v
					}
				}
			}
			if err := validatePrivacySample(c); err == nil {
				t.Fatal("invalid sample was admitted")
			}
		})
	}
	if !reflect.DeepEqual(original, readPrivacySample(t)) {
		t.Fatal("admission checks mutated frozen fixture")
	}
}
