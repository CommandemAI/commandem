package matrixtraining

import (
	"encoding/json"
	"math"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/matrixreserve"
)

// The reserved project is local configuration; tests pin a neutral fixture.
func init() { os.Setenv(matrixreserve.EnvVar, "Keystone") }

func fixture(t *testing.T) (RunSpec, []Session, WeakRow) {
	t.Helper()
	clock := time.Date(2026, 10, 15, 12, 0, 0, 0, time.UTC)
	inventory := []Session{
		{Provider: "claude", NativeID: "a", MatrixID: "matrix:a", Aliases: []string{"old:a"}, Project: "Origin", StartedAt: clock.Add(-time.Hour)},
		{Provider: "codex", Account: "work", NativeID: "b", MatrixID: "matrix:b", Project: "Destination", StartedAt: clock.Add(-time.Hour)},
		{Provider: "gemini", NativeID: "c", MatrixID: "matrix:c", Project: "Confidential", StartedAt: clock.Add(-time.Hour)},
		{Provider: "claude", Account: "work", NativeID: "a", MatrixID: "matrix:d", Project: "Restricted", StartedAt: clock.Add(-time.Hour)},
		{Provider: "local", NativeID: "e", MatrixID: "matrix:e", Project: "Holdout", StartedAt: clock.Add(-time.Hour)},
		{Provider: "claude", NativeID: "f", MatrixID: "matrix:f", Project: "Keystone", StartedAt: clock.Add(-time.Hour)},
	}
	features := FeatureSnapshot{Revision: CurrentFeatureRevision, Values: map[string]float64{"similarity": .2, "shared_file": 0, "shared_mission": 0, "same_model": 0, "cross_provider": 1, "time_proximity": .5}}
	features.Hash, _ = FeatureDigest(features)
	spec := RunSpec{Revision: CurrentFeatureRevision, EffectiveAt: clock.Add(-time.Hour), Cutoff: clock.Add(time.Hour), Seed: "seed-one", Fold: "fold-one", W3JoinRule: "last_origin_before_first_target_after_v1", FeatureHash: features.Hash, InputHashes: map[string]string{"synthetic": BytesDigest([]byte("synthetic frozen input"))}, Participation: map[string]bool{}}
	row := WeakRow{ID: "behavior-one", Signal: W1, Left: ref(inventory[0]), Right: ref(inventory[1]), Related: true, Confidence: .7, JudgmentAt: clock, Features: features, Reads: []ReadField{{Source: "contextmanifest.Manifest", Field: "entries.state"}}}
	row = withJudgmentEvent(t, row, "sealed-event-one")
	return spec, inventory, row
}

// Use the wire field so the exact regression can run against the old struct:
// the previous implementation ignores this field rather than failing to build.
func withJudgmentEvent(t *testing.T, row WeakRow, event string) WeakRow {
	t.Helper()
	raw, err := json.Marshal(row)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	fields["judgment_event_id"], err = json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	raw, err = json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &row); err != nil {
		t.Fatal(err)
	}
	return row
}

func ref(s Session) SessionRef {
	return SessionRef{Provider: s.Provider, Account: s.Account, NativeID: s.NativeID}
}
func judgment(value bool) *bool { return &value }

func mustAdmit(t *testing.T, spec RunSpec, inventory []Session, weak []WeakRow, gold []GoldRow) Admission {
	t.Helper()
	result, err := Admit(spec, inventory, weak, gold)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestIdentitySeparatesProfilesAndResolvesOnlyFrozenAliases(t *testing.T) {
	_, inventory, _ := fixture(t)
	defaultSession, err := ResolveSession(SessionRef{Provider: "claude", NativeID: "a"}, inventory)
	if err != nil || defaultSession.Project != "Origin" {
		t.Fatalf("empty default account changed: session=%+v err=%v", defaultSession, err)
	}
	workSession, err := ResolveSession(SessionRef{Provider: "claude", Account: "work", NativeID: "a"}, inventory)
	if err != nil || workSession.Project != "Restricted" {
		t.Fatalf("named profile collapsed: session=%+v err=%v", workSession, err)
	}
	if _, err := ResolveSession(SessionRef{Provider: "claude", Account: "default", NativeID: "a"}, inventory); err == nil {
		t.Fatal("literal default account was inferred from empty account")
	}
	a, err := ResolvePair(SessionRef{MatrixID: "old:a"}, ref(inventory[1]), inventory)
	if err != nil {
		t.Fatal(err)
	}
	b, err := ResolvePair(ref(inventory[1]), SessionRef{MatrixID: "matrix:a"}, inventory)
	if err != nil || PairKey(a) != PairKey(b) {
		t.Fatal("reverse alias pair was not canonical")
	}
	for _, invalid := range []SessionRef{{NativeID: "a"}, {MatrixID: "run-identity"}, {Provider: "codex", Account: "work", NativeID: "b", MatrixID: "matrix:a"}} {
		if _, err := ResolveSession(invalid, inventory); err == nil {
			t.Fatalf("unproven identity admitted: %+v", invalid)
		}
	}
	inventory[1].Aliases = []string{"old:a"}
	if _, err := ResolveSession(SessionRef{MatrixID: "old:a"}, inventory); err == nil {
		t.Fatal("ambiguous Matrix alias admitted")
	}
	if _, err := ResolvePair(ref(inventory[0]), SessionRef{MatrixID: "matrix:a"}, inventory); err == nil {
		t.Fatal("alias self pair admitted")
	}
}

func TestAdmissionRefusesFeatureAndRankCheaters(t *testing.T) {
	for _, cheater := range []ReadField{{Source: "contextmanifest.Manifest", Field: "similarity"}, {Source: "presentation", Field: "choice_index"}} {
		t.Run(cheater.Field, func(t *testing.T) {
			spec, inventory, row := fixture(t)
			// Deliberately bad producer copies a scorer value (or its ranked UI
			// re-encoding) into the label and declares that actual source read.
			row.Related = row.Features.Values["similarity"] > .1
			row.Reads = append(row.Reads, cheater)
			result := mustAdmit(t, spec, inventory, []WeakRow{row}, nil)
			if len(result.Weak) != 0 || len(result.Rejected) != 1 || result.Rejected[0].Reason != "L2_unapproved_label_read" {
				t.Fatalf("feature-copy/rank cheater crossed actual L2 guard: %+v", result)
			}
		})
	}
	// Genuine behavioral label is unchanged when independent covariates change.
	for _, similarity := range []float64{0, 1} {
		spec, inventory, row := fixture(t)
		row.Related = false
		row.Features.Values["similarity"] = similarity
		row.Features.Hash, _ = FeatureDigest(row.Features)
		result := mustAdmit(t, spec, inventory, []WeakRow{row}, nil)
		if len(result.Weak) != 1 || result.Weak[0].Related {
			t.Fatal("scorer perturbation changed actual behavioral label")
		}
	}
}

func TestAdmissionRefusesMissingOrNonfiniteEvidenceAndKeepsBoundaryJudgments(t *testing.T) {
	for _, invalid := range []string{"missing_feature", "extra_feature", "revision", "digest", "nan_feature", "boolean", "confidence", "offer", "early", "late", "reads"} {
		t.Run(invalid, func(t *testing.T) {
			spec, inventory, row := fixture(t)
			switch invalid {
			case "missing_feature":
				delete(row.Features.Values, "similarity")
			case "extra_feature":
				row.Features.Values["task_content"] = 1
			case "revision":
				row.Features.Revision = "future-revision"
			case "digest":
				row.Features.Hash = "unbound"
			case "nan_feature":
				row.Features.Values["similarity"] = math.NaN()
			case "boolean":
				row.Features.Values["shared_file"] = .5
			case "confidence":
				row.Confidence = math.Inf(1)
			case "offer":
				row.BaselineAtOffer = &BaselineOffer{Score: math.NaN(), ObservedAt: row.JudgmentAt}
			case "early":
				row.JudgmentAt = spec.EffectiveAt.Add(-time.Nanosecond)
			case "late":
				row.JudgmentAt = spec.Cutoff.Add(time.Nanosecond)
			case "reads":
				row.Reads = nil
			}
			result := mustAdmit(t, spec, inventory, []WeakRow{row}, nil)
			if len(result.Weak) != 0 {
				t.Fatal("missing or invalid evidence admitted")
			}
			t.Logf("case=%s accepted=%d refusals=%+v", invalid, len(result.Weak), result.Rejected)
		})
	}
	for _, boundary := range []string{"effective", "cutoff"} {
		spec, inventory, row := fixture(t)
		row.JudgmentAt = spec.EffectiveAt
		if boundary == "cutoff" {
			row.JudgmentAt = spec.Cutoff
		}
		if result := mustAdmit(t, spec, inventory, []WeakRow{row}, nil); len(result.Weak) != 1 {
			t.Fatal("inclusive judgment boundary rejected")
		}
	}
	spec, inventory, row := fixture(t)
	spec.EffectiveAt = time.Time{}
	if _, err := Admit(spec, inventory, []WeakRow{row}, nil); err == nil {
		t.Fatal("effective date was guessed")
	}
}

func TestAdmissionFreezesParticipationAndAlwaysExcludesReservedAndHeldout(t *testing.T) {
	spec, inventory, row := fixture(t)
	row.Left, row.Right = ref(inventory[2]), ref(inventory[3])
	if result := mustAdmit(t, spec, inventory, []WeakRow{row}, nil); len(result.Weak) != 1 {
		t.Fatal("privacy-sensitive projects were not default included")
	}
	for _, denied := range []string{"explicit", "Keystone", "heldout"} {
		t.Run(denied, func(t *testing.T) {
			spec, inventory, row := fixture(t)
			switch denied {
			case "explicit":
				spec.Participation[inventory[0].Project] = false
			case "Keystone":
				row.Left = ref(inventory[5])
				spec.Participation["Keystone"] = true
			case "heldout":
				spec.HeldOutProjects = []string{inventory[0].Project}
			}
			result := mustAdmit(t, spec, inventory, []WeakRow{row}, nil)
			if len(result.Weak) != 0 {
				t.Fatal("excluded project crossed admission")
			}
			t.Logf("case=%s accepted=%d participation=%+v refusals=%+v", denied, len(result.Weak), result.Participation, result.Rejected)
		})
	}
}

// With no reserved project configured the floor is inert: the same row that
// the pinned fixture refuses is admitted. This is the control that shows the
// exclusion above comes from configuration, not from a name in the source.
func TestAdmissionReservedFloorIsInertWhenUnconfigured(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	t.Setenv("COMMANDEM_SUPPORT_DIR", home)
	spec, inventory, row := fixture(t)
	row.Left = ref(inventory[5])
	if result := mustAdmit(t, spec, inventory, []WeakRow{row}, nil); len(result.Weak) != 0 {
		t.Fatal("configured reserved project crossed admission")
	}
	t.Setenv(matrixreserve.EnvVar, "")
	result := mustAdmit(t, spec, inventory, []WeakRow{row}, nil)
	if len(result.Weak) != 1 {
		t.Fatalf("unconfigured floor still excluded the fixture project: %+v", result.Participation)
	}
	for _, decision := range result.Participation {
		if decision.Reason == matrixreserve.Reason {
			t.Fatalf("unconfigured floor recorded a reserved decision: %+v", decision)
		}
	}
}

func TestJoinedGoldProtectsAllSessionsAndKeepsSampledJudgments(t *testing.T) {
	spec, inventory, row := fixture(t)
	sampled := GoldRow{ID: "sampled", Provenance: GoldSampled, Left: SessionRef{MatrixID: "old:a"}, Right: ref(inventory[1]), Related: judgment(true), JudgmentAt: row.JudgmentAt}
	explicit := sampled
	explicit.ID, explicit.Provenance, explicit.Related, explicit.JudgmentAt = "explicit", GoldExplicit, judgment(false), sampled.JudgmentAt.Add(time.Second)
	row.Right = ref(inventory[2])
	result := mustAdmit(t, spec, inventory, []WeakRow{row}, []GoldRow{sampled, explicit})
	if len(result.Weak) != 0 || len(result.Gold) != 1 || *result.Gold[0].Related || len(result.SampledGold) != 1 || !*result.SampledGold[0].Related {
		t.Fatal("joined gold overlap/newest/sample-only isolation failed")
	}
	t.Logf("joined_gold=%d sampled_gold=%d weak=%d refusals=%+v", len(result.Gold), len(result.SampledGold), len(result.Weak), result.Rejected)
	unsure := sampled
	unsure.Provenance, unsure.Related = GoldInline, nil
	if result := mustAdmit(t, spec, inventory, []WeakRow{row}, []GoldRow{unsure}); len(result.Weak) != 0 {
		t.Fatal("unsure gold session leaked into weak")
	}
	explicit.JudgmentAt = sampled.JudgmentAt
	result = mustAdmit(t, spec, inventory, []WeakRow{row}, []GoldRow{sampled, explicit})
	if len(result.Gold) != 0 || len(result.Weak) != 0 {
		t.Fatal("equal-time conflicting gold chose by input order or lost session protection")
	}
	t.Logf("equal_time_conflict gold=%d weak=%d refusals=%+v", len(result.Gold), len(result.Weak), result.Rejected)
	unknown := sampled
	unknown.Left = SessionRef{MatrixID: "unknown-session"}
	if _, err := Admit(spec, inventory, []WeakRow{row}, []GoldRow{unknown}); err == nil {
		t.Fatal("unknown gold identity silently weakened overlap exclusion")
	}
	spec.HeldOutProjects = []string{inventory[0].Project}
	result = mustAdmit(t, spec, inventory, nil, []GoldRow{sampled})
	if len(result.Gold) != 1 {
		t.Fatal("held-out grading project was removed from gold")
	}
}

func TestDedupeAndAblationAreIndependentOfInputOrder(t *testing.T) {
	spec, inventory, first := fixture(t)
	second := first
	second.ID, second.Signal = "explicit-second", W2
	second.Left, second.Right = first.Right, first.Left
	second.Reads = append(append([]ReadField{}, first.Reads...), ReadField{"transitionplan.Plan", "policy"}, ReadField{"transitionplan.Plan", "decision.basis"})
	third := first
	third.ID, third.Left, third.Right = "other-first", ref(inventory[2]), ref(inventory[3])
	handoff := third
	handoff.ID, handoff.Signal, handoff.JudgmentAt = "handoff-newer", W3, first.JudgmentAt.Add(time.Second)
	handoff = withJudgmentEvent(t, handoff, "targeted-handoff-event")
	handoff.Reads = []ReadField{{"handoff.Briefing", "origin"}, {"handoff.Briefing", "target"}, {"handoff.Briefing", "generated_at"}, {"joinrule", "name"}, {"joinrule", "window_seconds"}, {"extract.HandoffEvidence", "broadcast"}}
	rows := []WeakRow{first, second, third, handoff}
	result := mustAdmit(t, spec, inventory, rows, nil)
	if len(result.Weak) != 2 || len(result.WithoutW3) != 2 {
		t.Fatal("dedupe or independent W3 ablation count wrong")
	}
	seen, without := map[string]bool{}, map[string]bool{}
	for _, row := range result.Weak {
		seen[row.ID] = true
	}
	for _, row := range result.WithoutW3 {
		without[row.ID] = true
	}
	if !seen[second.ID] || !seen[handoff.ID] || !without[second.ID] || !without[third.ID] {
		t.Fatal("W2 preference or without-W3 re-admission failed")
	}
	t.Logf("with_W3_ids=%v without_W3_ids=%v refusals=%+v", seen, without, result.Rejected)
	for left, right := 0, len(rows)-1; left < right; left, right = left+1, right-1 {
		rows[left], rows[right] = rows[right], rows[left]
	}
	reversed := mustAdmit(t, spec, inventory, rows, nil)
	a, _ := json.Marshal(result)
	b, _ := json.Marshal(reversed)
	if !reflect.DeepEqual(a, b) {
		t.Fatal("input row order changed deterministic admission")
	}
	first.Features.Values["similarity"] = .99
	spec.Participation["Origin"] = true
	_, mutated := result.Spec.Participation["Origin"]
	if mutated || result.Weak[0].Features.Values["similarity"] == .99 {
		t.Fatal("caller mutation changed frozen result")
	}
}

func TestWeakJudgmentEventsRespectHistoryAndSharedEventIntegrity(t *testing.T) {
	spec, inventory, base := fixture(t)
	makeRow := func(id, signal, event string, related bool, offset time.Duration) WeakRow {
		row := base
		row.ID, row.Signal, row.Related = id, signal, related
		row.JudgmentAt = base.JudgmentAt.Add(offset)
		if signal == W2 {
			row.Reads = append(append([]ReadField{}, row.Reads...), ReadField{"transitionplan.Plan", "policy"}, ReadField{"transitionplan.Plan", "decision.basis"})
		}
		if signal == W3 {
			row.Reads = []ReadField{{"handoff.Briefing", "origin"}, {"handoff.Briefing", "target"}, {"handoff.Briefing", "generated_at"}, {"joinrule", "name"}, {"joinrule", "window_seconds"}, {"extract.HandoffEvidence", "broadcast"}}
		}
		return withJudgmentEvent(t, row, event)
	}
	for _, tc := range []struct {
		name        string
		rows        []WeakRow
		want        string
		wantWithout string
	}{
		{"newer-negative-W1-beats-old-W2", []WeakRow{makeRow("old-resume", W2, "old-event", true, 0), makeRow("new-removal", W1, "new-event", false, time.Second)}, "new-removal", "new-removal"},
		{"newer-W2-beats-old-W1", []WeakRow{makeRow("old-selection", W1, "old-event", false, 0), makeRow("new-resume", W2, "new-event", true, time.Second)}, "new-resume", "new-resume"},
		{"same-event-prefers-W2", []WeakRow{makeRow("selection", W1, "shared-event", true, 0), makeRow("resume", W2, "shared-event", true, 0)}, "resume", "resume"},
		{"same-event-label-conflict", []WeakRow{makeRow("removal", W1, "shared-event", false, 0), makeRow("resume", W2, "shared-event", true, 0)}, "", ""},
		{"same-event-time-conflict", []WeakRow{makeRow("selection", W1, "shared-event", true, time.Second), makeRow("resume", W2, "shared-event", true, 0)}, "", ""},
		{"same-event-corruption-never-resurrects-old-label", []WeakRow{makeRow("old-selection", W1, "old-event", true, -time.Second), makeRow("new-removal", W1, "shared-event", false, 0), makeRow("new-resume", W2, "shared-event", true, 0)}, "", ""},
		{"equal-time-other-event-conflict", []WeakRow{makeRow("removal", W1, "other-event", false, 0), makeRow("resume", W2, "shared-event", true, 0)}, "", ""},
		{"equal-time-other-event-consistent", []WeakRow{makeRow("a-selection", W1, "other-event", true, 0), makeRow("z-resume", W2, "shared-event", true, 0)}, "a-selection", "a-selection"},
		{"without-W3-restores-old-event", []WeakRow{makeRow("old-resume", W2, "old-event", true, 0), makeRow("new-handoff", W3, "handoff-event", true, time.Second)}, "new-handoff", "old-resume"},
		{"missing-event", []WeakRow{makeRow("missing", W1, "", true, 0)}, "", ""},
		{"invalid-event", []WeakRow{makeRow("invalid", W1, "bad\nevent", true, 0)}, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var first []byte
			var orders [][]WeakRow
			var permute func([]WeakRow, int)
			permute = func(rows []WeakRow, start int) {
				if start == len(rows) {
					orders = append(orders, append([]WeakRow{}, rows...))
					return
				}
				for i := start; i < len(rows); i++ {
					rows[start], rows[i] = rows[i], rows[start]
					permute(rows, start+1)
					rows[start], rows[i] = rows[i], rows[start]
				}
			}
			permute(append([]WeakRow{}, tc.rows...), 0)
			for _, order := range orders {
				for _, reversePair := range []bool{false, true} {
					rows := append([]WeakRow{}, order...)
					if reversePair {
						for i := range rows {
							rows[i].Left, rows[i].Right = rows[i].Right, rows[i].Left
						}
					}
					got := mustAdmit(t, spec, inventory, rows, nil)
					check := func(name string, rows []AdmittedWeak, want string) {
						t.Helper()
						if want == "" {
							if len(rows) != 0 {
								t.Fatalf("%s admitted inconsistent/missing event: %+v", name, rows)
							}
						} else if len(rows) != 1 || rows[0].ID != want {
							t.Fatalf("%s expected judgment %s, got %+v", name, want, rows)
						}
					}
					check("default", got.Weak, tc.want)
					check("without-W3", got.WithoutW3, tc.wantWithout)
					// Source references preserve supplied alias direction. Canonical
					// pair identity, label, winner and refusal set must agree.
					for i := range got.Weak {
						got.Weak[i].Left, got.Weak[i].Right = ref(got.Weak[i].Pair.A), ref(got.Weak[i].Pair.B)
					}
					for i := range got.WithoutW3 {
						got.WithoutW3[i].Left, got.WithoutW3[i].Right = ref(got.WithoutW3[i].Pair.A), ref(got.WithoutW3[i].Pair.B)
					}
					encoded, err := json.Marshal(got)
					if err != nil {
						t.Fatal(err)
					}
					if first == nil {
						first = encoded
					} else if !reflect.DeepEqual(first, encoded) {
						t.Fatal("input order or reverse pair changed event admission")
					}
				}
			}
		})
	}
}
