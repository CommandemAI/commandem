package privacy

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"testing"
)

// The owner-context corpus is the scored eval for the detectors on the text an
// owner actually pastes (terminal output, git remotes, asset names, ids). It is
// synthetic only, its labels were fixed by construction before the scanner was
// run against it, and the file is pinned by hash so a label cannot be edited to
// fit the scanner. Floors are the project's "scored evals" rule: precision and
// recall per detector, and accuracy per class, all >= 0.95.
const ownerContextCorpusSHA = "6932144d6890066edc2f7798f7926991292b646cbcfbcf200066ec3fdd4cf6f7"

const ownerCorpusFloor = 0.95

type ownerCorpusRow struct {
	ID        string `json:"id"`
	Class     string `json:"class"`
	Detector  string `json:"detector"`
	Text      string `json:"text"`
	Want      bool   `json:"want"`
	Rationale string `json:"rationale"`
}

type ownerCorpus struct {
	Rows []ownerCorpusRow `json:"rows"`
}

func ownerCorpusFired(t *testing.T, detector, text string) bool {
	t.Helper()
	res, err := ScanText(text, ProjectPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range res.Findings {
		if detector == "credential" && f.Category == "credential" {
			return true
		}
		if f.Kind == detector {
			return true
		}
	}
	return false
}

func TestOwnerContextCorpusFloors(t *testing.T) {
	raw, err := os.ReadFile("testdata/owner_context_corpus.json")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	if got := hex.EncodeToString(sum[:]); got != ownerContextCorpusSHA {
		t.Fatalf("corpus changed (sha %s); labels are frozen, re-pin only with a written reason", got)
	}
	var corpus ownerCorpus
	if err := json.Unmarshal(raw, &corpus); err != nil {
		t.Fatal(err)
	}
	type counts struct{ tp, fp, fn, tn int }
	byDetector := map[string]*counts{}
	byClass := map[string]*counts{}
	var misses []string
	for _, row := range corpus.Rows {
		got := ownerCorpusFired(t, row.Detector, row.Text)
		d, c := byDetector[row.Detector], byClass[row.Class]
		if d == nil {
			d = &counts{}
			byDetector[row.Detector] = d
		}
		if c == nil {
			c = &counts{}
			byClass[row.Class] = c
		}
		for _, k := range []*counts{d, c} {
			switch {
			case row.Want && got:
				k.tp++
			case !row.Want && got:
				k.fp++
			case row.Want && !got:
				k.fn++
			default:
				k.tn++
			}
		}
		if row.Want != got {
			misses = append(misses, fmt.Sprintf("%s want=%v got=%v", row.ID, row.Want, got))
		}
	}
	ratio := func(n, d int) float64 {
		if d == 0 {
			return 1
		}
		return float64(n) / float64(d)
	}
	var names []string
	for k := range byDetector {
		names = append(names, k)
	}
	sort.Strings(names)
	failed := false
	for _, name := range names {
		k := byDetector[name]
		p, r := ratio(k.tp, k.tp+k.fp), ratio(k.tp, k.tp+k.fn)
		t.Logf("detector %-14s precision=%.3f recall=%.3f tp=%d fp=%d fn=%d tn=%d", name, p, r, k.tp, k.fp, k.fn, k.tn)
		if p < ownerCorpusFloor || r < ownerCorpusFloor {
			failed = true
			t.Errorf("detector %s below floor %.2f: precision=%.3f recall=%.3f", name, ownerCorpusFloor, p, r)
		}
	}
	names = names[:0]
	for k := range byClass {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, name := range names {
		k := byClass[name]
		acc := ratio(k.tp+k.tn, k.tp+k.tn+k.fp+k.fn)
		t.Logf("class    %-24s accuracy=%.3f tp=%d fp=%d fn=%d tn=%d", name, acc, k.tp, k.fp, k.fn, k.tn)
		if acc < ownerCorpusFloor {
			failed = true
			t.Errorf("class %s below floor %.2f: accuracy=%.3f", name, ownerCorpusFloor, acc)
		}
	}
	if failed {
		for _, m := range misses {
			t.Logf("miss: %s", m)
		}
	}
}

// The credential rows are the "do not weaken secret detection" witness: the
// whole credential_recall class must stay detected as the email and card
// detectors are tightened.
func TestOwnerContextCorpusKeepsCredentialRecallPerfect(t *testing.T) {
	raw, _ := os.ReadFile("testdata/owner_context_corpus.json")
	var corpus ownerCorpus
	if err := json.Unmarshal(raw, &corpus); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, row := range corpus.Rows {
		if row.Class == "credential_recall" && row.Want {
			n++
			if !ownerCorpusFired(t, "credential", row.Text) {
				t.Errorf("%s: credential no longer detected", row.ID)
			}
		}
	}
	if n < 20 {
		t.Fatalf("credential_recall has %d positive rows, want >= 20", n)
	}
}
