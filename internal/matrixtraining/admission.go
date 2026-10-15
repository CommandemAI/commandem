package matrixtraining

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
)

const CurrentFeatureRevision = "matrix-link-features-v1"

var featureNames = []string{"similarity", "shared_file", "shared_mission", "same_model", "cross_provider", "time_proximity"}

func ValidateSpec(spec RunSpec) error {
	if spec.Revision != CurrentFeatureRevision || spec.EffectiveAt.IsZero() || spec.Cutoff.IsZero() || spec.Cutoff.Before(spec.EffectiveAt) || !identityText(spec.Seed) || !identityText(spec.Fold) || !identityText(spec.W3JoinRule) || !identityText(spec.FeatureHash) || len(spec.InputHashes) == 0 {
		return errors.New("run requires a known feature revision, explicit effective date/cutoff, seed, fold, join rule and input/feature hashes")
	}
	for name, hash := range spec.InputHashes {
		if !identityText(name) || !identityText(hash) {
			return errors.New("run input hashes are incomplete")
		}
	}
	for _, project := range spec.HeldOutProjects {
		if !identityText(project) {
			return errors.New("held-out project identity is invalid")
		}
	}
	for project := range spec.Participation {
		if !identityText(project) {
			return errors.New("participation project identity is invalid")
		}
	}
	return nil
}

func fields(value string) map[string]bool {
	result := map[string]bool{}
	for _, field := range strings.Fields(value) {
		result[field] = true
	}
	return result
}

var manifestFields = fields(`schema_version captured_at session_id agent account project turn_seq turn_id run_id transition.transition_id transition.plan_revision transition.preview_revision transition.payload_revision transition.matrix_revision entries.state entries.precedence entries.permission entries.exclusion entries.identity entries.matrix_node_id entries.native_session_id entries.provider entries.account entries.project`)
var transitionFields = fields(`schema_version transition_id plan_revision intent policy status errors decision.basis decision.reason_codes source.project_id source.provider source.account source.workspace source.session.matrix_node_id source.session.native_session_id destination.project_id destination.provider destination.account destination.workspace privacy.mode native_resume.target_native_session_id native_resume.target_matrix_node_id`)
var inventoryFields = fields(`project provider account native_id matrix_id aliases`)
var handoffFields = fields(`schema_version origin target generated_at`)
var joinFields = fields(`name window_seconds`)

// ValidateLabelReads is closed-vocabulary L2 admission. A renamed feature/rank
// does not become safe merely because it lacks a known scorer-field substring.
func ValidateLabelReads(signal string, reads []ReadField) error {
	if signal != W1 && signal != W2 && signal != W3 || len(reads) == 0 || len(reads) > 128 {
		return errors.New("label read provenance is absent or unsupported")
	}
	observed := map[string]bool{}
	for _, read := range reads {
		var allowed map[string]bool
		switch read.Source {
		case "contextmanifest.Manifest":
			if signal == W1 || signal == W2 {
				allowed = manifestFields
			}
		case "transitionplan.Plan":
			if signal == W2 {
				allowed = transitionFields
			}
		case "inventory":
			allowed = inventoryFields
			if signal == W3 && read.Field == "started_at" {
				allowed = fields("started_at")
			}
		case "handoff.Briefing":
			if signal == W3 {
				allowed = handoffFields
			}
		case "joinrule":
			if signal == W3 {
				allowed = joinFields
			}
		case "extract.HandoffEvidence":
			if signal == W3 {
				allowed = fields("broadcast")
			}
		}
		if !allowed[read.Field] {
			return errors.New("label reads an unapproved field or scorer-derived value")
		}
		observed[read.Source+":"+read.Field] = true
	}
	required := []string{"contextmanifest.Manifest:entries.state"}
	if signal == W2 {
		required = append(required, "transitionplan.Plan:policy", "transitionplan.Plan:decision.basis")
	}
	if signal == W3 {
		required = []string{"handoff.Briefing:origin", "handoff.Briefing:target", "handoff.Briefing:generated_at", "joinrule:name", "joinrule:window_seconds", "extract.HandoffEvidence:broadcast"}
	}
	for _, field := range required {
		if !observed[field] {
			return errors.New("label provenance omits its behavioral judgment fields")
		}
	}
	return nil
}

func validateFeatures(features FeatureSnapshot, revision string) error {
	if features.Revision != revision || len(features.Values) != len(featureNames) {
		return errors.New("feature snapshot or revision is missing or unsupported")
	}
	for _, name := range featureNames {
		value, ok := features.Values[name]
		if !ok || math.IsNaN(value) || math.IsInf(value, 0) {
			return errors.New("feature snapshot lacks finite explicit values")
		}
		if name != "similarity" && name != "time_proximity" && value != 0 && value != 1 {
			return errors.New("boolean feature must be encoded as zero or one")
		}
	}
	digest, err := FeatureDigest(features)
	if err != nil || features.Hash != digest {
		return errors.New("feature snapshot digest does not bind its revision and values")
	}
	return nil
}

func isCardem(project string) bool {
	project = strings.TrimRight(strings.ReplaceAll(project, "\\", "/"), "/")
	if at := strings.LastIndex(project, "/"); at >= 0 {
		project = project[at+1:]
	}
	return strings.EqualFold(project, "Project3")
}

func participation(spec RunSpec, inventory []Session) ([]ProjectDecision, map[string]bool, error) {
	projects := map[string]bool{}
	for _, s := range inventory {
		projects[s.Project] = true
	}
	for project := range spec.Participation {
		if !projects[project] {
			return nil, nil, errors.New("participation names a project outside frozen inventory")
		}
	}
	held := map[string]bool{}
	for _, project := range spec.HeldOutProjects {
		if !projects[project] {
			return nil, nil, errors.New("held-out project is absent from frozen inventory")
		}
		held[project] = true
	}
	var result []ProjectDecision
	included := map[string]bool{}
	for project := range projects {
		decision := ProjectDecision{Project: project, Included: true, Reason: "default_include"}
		if explicit, found := spec.Participation[project]; found {
			decision.Included = explicit
			decision.Reason = "explicit_include"
			if !explicit {
				decision.Reason = "explicit_exclude"
			}
		}
		if held[project] {
			decision.Included = false
			decision.Reason = "held_out"
		}
		if isCardem(project) {
			decision.Included = false
			decision.Reason = "Project3_hard_exclusion"
		}
		included[project] = decision.Included
		result = append(result, decision)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Project < result[j].Project })
	return result, included, nil
}

func goldLabel(row GoldRow) string {
	if row.Related == nil {
		return "unsure"
	}
	if *row.Related {
		return "related"
	}
	return "unrelated"
}

func dedupeGold(rows []AdmittedGold) ([]AdmittedGold, []Rejection) {
	groups := map[string][]AdmittedGold{}
	for _, row := range rows {
		groups[PairKey(row.Pair)] = append(groups[PairKey(row.Pair)], row)
	}
	result := []AdmittedGold{}
	var rejected []Rejection
	for _, group := range groups {
		sort.Slice(group, func(i, j int) bool {
			if !group[i].JudgmentAt.Equal(group[j].JudgmentAt) {
				return group[i].JudgmentAt.After(group[j].JudgmentAt)
			}
			return stableJSON(group[i]) < stableJSON(group[j])
		})
		winner := group[0]
		conflict := false
		for _, row := range group {
			if row.JudgmentAt.Equal(winner.JudgmentAt) && goldLabel(row.GoldRow) != goldLabel(winner.GoldRow) {
				conflict = true
			}
		}
		for i, row := range group {
			if conflict {
				rejected = append(rejected, Rejection{row.ID, "gold", "equal_time_gold_conflict"})
			} else if i > 0 {
				rejected = append(rejected, Rejection{row.ID, "gold", "superseded_gold"})
			}
		}
		if !conflict {
			result = append(result, winner)
		}
	}
	sort.Slice(result, func(i, j int) bool { return PairKey(result[i].Pair) < PairKey(result[j].Pair) })
	return result, rejected
}

func dedupeWeak(rows []AdmittedWeak) ([]AdmittedWeak, []Rejection) {
	groups := map[string][]AdmittedWeak{}
	for _, row := range rows {
		groups[PairKey(row.Pair)] = append(groups[PairKey(row.Pair)], row)
	}
	result := []AdmittedWeak{}
	var rejected []Rejection
	for _, group := range groups {
		events := map[string][]AdmittedWeak{}
		for _, row := range group {
			events[row.JudgmentEventID] = append(events[row.JudgmentEventID], row)
		}
		// A sealed event supplies one judgment time and label for this pair.
		// Contradictory event metadata cannot be resolved by signal priority,
		// input order, or falling back to an older judgment of the same pair.
		timeConflict, labelConflict := false, false
		for _, event := range events {
			for _, row := range event[1:] {
				timeConflict = timeConflict || !row.JudgmentAt.Equal(event[0].JudgmentAt)
				labelConflict = labelConflict || row.Related != event[0].Related
			}
		}
		if timeConflict || labelConflict {
			reason := "same_event_label_conflict"
			if timeConflict {
				reason = "same_event_timestamp_conflict"
			}
			for _, row := range group {
				rejected = append(rejected, Rejection{row.ID, "weak", reason})
			}
			continue
		}
		var candidates []AdmittedWeak
		for _, event := range events {
			sort.Slice(event, func(i, j int) bool { return stableJSON(event[i]) < stableJSON(event[j]) })
			winner := 0
			for i, row := range event {
				if row.Signal == W2 && event[winner].Signal == W1 {
					winner = i
				}
			}
			for i, row := range event {
				if i == winner {
					continue
				}
				reason := "duplicate_judgment_event"
				if event[winner].Signal == W2 && row.Signal == W1 {
					reason = "W2_supersedes_W1"
				}
				rejected = append(rejected, Rejection{row.ID, "weak", reason})
			}
			candidates = append(candidates, event[winner])
		}
		// Signal precedence has finished within each event. Independent sealed
		// events now follow newest-ledger-wins, including newer W1 removals.
		sort.Slice(candidates, func(i, j int) bool {
			if !candidates[i].JudgmentAt.Equal(candidates[j].JudgmentAt) {
				return candidates[i].JudgmentAt.After(candidates[j].JudgmentAt)
			}
			return stableJSON(candidates[i]) < stableJSON(candidates[j])
		})
		winner := candidates[0]
		conflict := false
		for _, row := range candidates {
			if row.JudgmentAt.Equal(winner.JudgmentAt) && row.Related != winner.Related {
				conflict = true
			}
		}
		for i, row := range candidates {
			if conflict {
				rejected = append(rejected, Rejection{row.ID, "weak", "equal_time_weak_conflict"})
			} else if i > 0 {
				rejected = append(rejected, Rejection{row.ID, "weak", "superseded_weak"})
			}
		}
		if !conflict {
			result = append(result, winner)
		}
	}
	sort.Slice(result, func(i, j int) bool { return PairKey(result[i].Pair) < PairKey(result[j].Pair) })
	return result, rejected
}

// Admit folds only explicit input. Every known session in ANY gold record is
// protected before gold dedupe or row rejection, including unsure judgments.
// Unresolved gold identity aborts rather than silently weakening disjointness.
func Admit(spec RunSpec, inventory []Session, weak []WeakRow, gold []GoldRow) (Admission, error) {
	if err := ValidateSpec(spec); err != nil {
		return Admission{}, err
	}
	if len(weak) > 100000 || len(gold) > 100000 {
		return Admission{}, errors.New("offline admission exceeds bounded row capacity")
	}
	frozen, err := frozenInventory(inventory)
	if err != nil {
		return Admission{}, err
	}
	decisions, included, err := participation(spec, frozen)
	if err != nil {
		return Admission{}, err
	}
	// Copy caller-owned maps/slices and normalize timestamps so later caller
	// mutation cannot change the admitted frozen run specification.
	copySpec := spec
	copySpec.Participation = map[string]bool{}
	for key, value := range spec.Participation {
		copySpec.Participation[key] = value
	}
	copySpec.InputHashes = map[string]string{}
	for key, value := range spec.InputHashes {
		copySpec.InputHashes[key] = value
	}
	copySpec.HeldOutProjects = append([]string{}, spec.HeldOutProjects...)
	sort.Strings(copySpec.HeldOutProjects)
	copySpec.EffectiveAt, copySpec.Cutoff = spec.EffectiveAt.UTC(), spec.Cutoff.UTC()
	result := Admission{Spec: copySpec, Participation: decisions, Gold: []AdmittedGold{}, SampledGold: []AdmittedGold{}, Weak: []AdmittedWeak{}, WithoutW3: []AdmittedWeak{}, Rejected: []Rejection{}}
	protected := map[string]bool{}
	var goldRows, sampledRows []AdmittedGold
	for _, row := range gold {
		pair, err := resolvePair(row.Left, row.Right, frozen)
		if err != nil {
			return Admission{}, fmt.Errorf("gold identity unresolved; fold refused: %w", err)
		}
		protected[sessionKey(pair.A)], protected[sessionKey(pair.B)] = true, true
		goldAllowed := func(project string) bool {
			explicit, set := spec.Participation[project]
			return !isCardem(project) && (!set || explicit)
		}
		if !identityText(row.ID) || row.Provenance != GoldSampled && row.Provenance != GoldExplicit && row.Provenance != GoldInline || row.JudgmentAt.IsZero() || row.JudgmentAt.After(spec.Cutoff) || !goldAllowed(pair.A.Project) || !goldAllowed(pair.B.Project) {
			result.Rejected = append(result.Rejected, Rejection{row.ID, "gold", "gold_metadata_or_participation_refused"})
			continue
		}
		row.JudgmentAt = row.JudgmentAt.UTC()
		if row.Related != nil {
			value := *row.Related
			row.Related = &value
		}
		admitted := AdmittedGold{row, pair}
		goldRows = append(goldRows, admitted)
		if row.Provenance == GoldSampled {
			sampledRows = append(sampledRows, admitted)
		}
	}
	var rejected []Rejection
	result.Gold, rejected = dedupeGold(goldRows)
	result.Rejected = append(result.Rejected, rejected...)
	result.SampledGold, _ = dedupeGold(sampledRows)
	var candidates []AdmittedWeak
	for _, row := range weak {
		pair, resolveErr := resolvePair(row.Left, row.Right, frozen)
		reason := ""
		switch {
		case !identityText(row.ID):
			reason = "weak_identity_missing"
		case !identityText(row.JudgmentEventID):
			reason = "weak_judgment_event_missing_or_invalid"
		case resolveErr != nil:
			reason = "weak_session_unknown_or_ambiguous"
		case !included[pair.A.Project] || !included[pair.B.Project]:
			reason = "project_excluded_or_held_out"
		case protected[sessionKey(pair.A)] || protected[sessionKey(pair.B)]:
			reason = "gold_session_overlap"
		case pair.A.StartedAt.After(spec.Cutoff) || pair.B.StartedAt.After(spec.Cutoff):
			reason = "session_after_frozen_cutoff"
		case row.JudgmentAt.IsZero() || row.JudgmentAt.Before(spec.EffectiveAt) || row.JudgmentAt.After(spec.Cutoff):
			reason = "judgment_outside_frozen_window"
		case math.IsNaN(row.Confidence) || math.IsInf(row.Confidence, 0) || row.Confidence <= 0 || row.Confidence > 1:
			reason = "invalid_confidence"
		}
		if reason == "" && ValidateLabelReads(row.Signal, row.Reads) != nil {
			reason = "L2_unapproved_label_read"
		}
		if reason == "" && validateFeatures(row.Features, spec.Revision) != nil {
			reason = "invalid_feature_snapshot"
		}
		if offer := row.BaselineAtOffer; reason == "" && offer != nil {
			if math.IsNaN(offer.Score) || math.IsInf(offer.Score, 0) || offer.Score < 0 || offer.Score > 1 || offer.ObservedAt.IsZero() || offer.ObservedAt.Before(spec.EffectiveAt) || offer.ObservedAt.After(row.JudgmentAt) {
				reason = "invalid_offer_baseline"
			}
		}
		if reason != "" {
			result.Rejected = append(result.Rejected, Rejection{row.ID, "weak", reason})
			continue
		}
		row.JudgmentAt = row.JudgmentAt.UTC()
		row.Reads = append([]ReadField{}, row.Reads...)
		sort.Slice(row.Reads, func(i, j int) bool {
			return row.Reads[i].Source+"\x00"+row.Reads[i].Field < row.Reads[j].Source+"\x00"+row.Reads[j].Field
		})
		values := map[string]float64{}
		for key, value := range row.Features.Values {
			values[key] = value
		}
		row.Features.Values = values
		if row.BaselineAtOffer != nil {
			offer := *row.BaselineAtOffer
			offer.ObservedAt = offer.ObservedAt.UTC()
			row.BaselineAtOffer = &offer
		}
		candidates = append(candidates, AdmittedWeak{row, pair})
	}
	result.Weak, rejected = dedupeWeak(candidates)
	result.Rejected = append(result.Rejected, rejected...)
	var without []AdmittedWeak
	for _, row := range candidates {
		if row.Signal != W3 {
			without = append(without, row)
		}
	}
	result.WithoutW3, _ = dedupeWeak(without)
	sort.Slice(result.Rejected, func(i, j int) bool { return stableJSON(result.Rejected[i]) < stableJSON(result.Rejected[j]) })
	return result, nil
}
