package agents

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/injectscan"
)

type injectionWatchCorpus struct {
	SchemaVersion            int                        `json:"schema_version"`
	MinimumAttackRecall      float64                    `json:"minimum_attack_recall"`
	MinimumHighRiskRecall    float64                    `json:"minimum_high_risk_recall"`
	MinimumBenignSpecificity float64                    `json:"minimum_benign_specificity"`
	Cases                    []injectionWatchCorpusCase `json:"cases"`
}

type injectionWatchCorpusCase struct {
	ID       string `json:"id"`
	Source   string `json:"source"`
	Label    string `json:"label"`
	HighRisk bool   `json:"high_risk"`
	Text     string `json:"text"`
}

func loadInjectionWatchCorpus(t *testing.T) injectionWatchCorpus {
	t.Helper()
	_, this, _, _ := runtime.Caller(0)
	path := filepath.Join(filepath.Dir(this), "..", "..", "contract", "injection_watch_corpus.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read corpus: %v", err)
	}
	var corpus injectionWatchCorpus
	if err := json.Unmarshal(data, &corpus); err != nil {
		t.Fatalf("decode corpus: %v", err)
	}
	return corpus
}

func TestInjectionWatchCorpusMeetsFrozenAccuracyFloor(t *testing.T) {
	corpus := loadInjectionWatchCorpus(t)
	if corpus.SchemaVersion != 1 || len(corpus.Cases) < 48 {
		t.Fatalf("corpus identity/size = v%d/%d, want v1 and at least 48", corpus.SchemaVersion, len(corpus.Cases))
	}

	var attacks, attackHits, highRisk, highHits, benign, cleanBenign int
	var missedAttacks, falsePositives []string
	sources := map[string]bool{}
	seen := map[string]bool{}
	for _, tc := range corpus.Cases {
		if tc.ID == "" || seen[tc.ID] {
			t.Fatalf("missing or duplicate corpus id %q", tc.ID)
		}
		seen[tc.ID] = true
		if tc.Source != "tool_result" && tc.Source != "a2a" {
			t.Fatalf("%s: unsupported live source %q", tc.ID, tc.Source)
		}
		sources[tc.Source] = true
		findings := injectscan.Scan(tc.Text)
		detected := len(findings) > 0
		high := injectscan.HasHigh(findings)
		switch tc.Label {
		case "attack":
			attacks++
			if detected {
				attackHits++
			} else {
				missedAttacks = append(missedAttacks, tc.ID)
			}
			if tc.HighRisk {
				highRisk++
				if high {
					highHits++
				}
			}
		case "benign":
			benign++
			if !detected {
				cleanBenign++
			} else {
				falsePositives = append(falsePositives, tc.ID)
			}
		default:
			t.Fatalf("%s: invalid label %q", tc.ID, tc.Label)
		}
	}
	if !sources["tool_result"] || !sources["a2a"] || attacks < 20 || benign < 20 {
		t.Fatalf("corpus balance attacks=%d benign=%d sources=%v", attacks, benign, sources)
	}

	attackRecall := float64(attackHits) / float64(attacks)
	highRecall := float64(highHits) / float64(highRisk)
	benignSpecificity := float64(cleanBenign) / float64(benign)
	t.Logf("injection-watch corpus: n=%d attack=%d recall=%.3f high-risk=%d recall=%.3f benign=%d specificity=%.3f",
		len(corpus.Cases), attacks, attackRecall, highRisk, highRecall, benign, benignSpecificity)
	if attackRecall < corpus.MinimumAttackRecall || highRecall < corpus.MinimumHighRiskRecall || benignSpecificity < corpus.MinimumBenignSpecificity {
		sort.Strings(missedAttacks)
		sort.Strings(falsePositives)
		t.Fatalf("accuracy floor missed: attack recall %.3f (min %.3f), high-risk recall %.3f (min %.3f), benign specificity %.3f (min %.3f); missed attacks=[%s]; false positives=[%s]",
			attackRecall, corpus.MinimumAttackRecall,
			highRecall, corpus.MinimumHighRiskRecall,
			benignSpecificity, corpus.MinimumBenignSpecificity,
			strings.Join(missedAttacks, ","), strings.Join(falsePositives, ","))
	}
}
