// matrix-weak-sample is an offline research driver, not an installed product
// command. It accepts only explicit frozen input and never loads live ledgers.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"

	core "github.com/CommandemAI/commandem/internal/matrixtraining"
	"github.com/CommandemAI/commandem/internal/matrixtraining/extract"
	"github.com/CommandemAI/commandem/internal/matrixtraining/participation"
	"github.com/CommandemAI/commandem/internal/matrixtraining/report"
)

type frozenInput struct {
	SchemaVersion       int                     `json:"schema_version"`
	Spec                core.RunSpec            `json:"spec"`
	Extraction          extract.Input           `json:"extraction"`
	Gold                []core.GoldRow          `json:"gold"`
	ParticipationConfig *participation.Snapshot `json:"participation_config,omitempty"`
}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "matrix-weak-sample:", err)
		os.Exit(1)
	}
}

func run(args []string, stdout io.Writer) error {
	flags := flag.NewFlagSet("matrix-weak-sample", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	input := flags.String("input", "", "explicit frozen metadata JSON")
	output := flags.String("output", "", "new private study directory")
	if flags.Parse(args) != nil || flags.NArg() != 0 || *input == "" || *output == "" {
		return errors.New("supply --input <frozen.json> and --output <new-study-directory>")
	}
	raw, err := readFrozen(*input)
	if err != nil {
		return err
	}
	var frozen frozenInput
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&frozen); err != nil {
		return errors.New("invalid frozen input schema; no export written")
	}
	var trailing any
	if decoder.Decode(&trailing) != io.EOF || frozen.SchemaVersion != 1 {
		return errors.New("expected exactly one schema-version-1 input object")
	}
	inputHash := core.BytesDigest(raw)
	if frozen.Spec.InputHashes == nil {
		frozen.Spec.InputHashes = map[string]string{}
	}
	if previous := frozen.Spec.InputHashes["frozen_input"]; previous != "" && previous != inputHash {
		return errors.New("frozen input hash does not match input bytes")
	}
	frozen.Spec.InputHashes["frozen_input"] = inputHash
	participationResolution, err := freezeParticipation(&frozen)
	if err != nil {
		return err
	}
	featureHash, err := core.Digest(featureInputs(frozen.Extraction))
	if err != nil || (frozen.Spec.FeatureHash != "" && frozen.Spec.FeatureHash != featureHash) {
		return errors.New("feature evidence hash does not match frozen snapshots")
	}
	frozen.Spec.FeatureHash = featureHash
	if frozen.Spec.W3JoinRule != frozen.Extraction.Join.Name {
		return errors.New("frozen handoff join rule does not match extraction")
	}
	rows := extract.Extract(frozen.Extraction)
	admitted, err := core.Admit(frozen.Spec, frozen.Extraction.Inventory, rows.Weak, frozen.Gold)
	if err != nil {
		return errors.New("invalid frozen run or identity/gold evidence; no export written")
	}
	drops := make([]report.Drop, len(rows.Drops))
	for i, drop := range rows.Drops {
		drops[i] = report.Drop{EvidenceID: drop.EvidenceID, Signal: drop.Signal, Reason: drop.Reason}
	}
	export, err := report.Build(report.Input{
		Spec: admitted.Spec, Admission: admitted, InputHash: inputHash,
		JoinRule: frozen.Extraction.Join.Name, JoinWindowSeconds: frozen.Extraction.Join.WindowSeconds,
		Drops: drops,
	})
	if err != nil {
		return errors.New("export evidence could not be bound to the frozen run")
	}
	var exportValue any = export
	if participationResolution != nil {
		exportValue = struct {
			report.Export
			ParticipationResolution *participation.Resolution `json:"participation_resolution"`
		}{export, participationResolution}
	}
	encoded, err := json.MarshalIndent(exportValue, "", "  ")
	if err != nil {
		return errors.New("cannot encode metadata-only export")
	}
	if err := writePrivate(*output, append(encoded, '\n')); err != nil {
		return err
	}
	// Extraction success is deliberately distinct from research qualification.
	return json.NewEncoder(stdout).Encode(struct {
		ExtractedCandidates int  `json:"extracted_candidates"`
		ExtractionDrops     int  `json:"extraction_drops"`
		ResearchReady       bool `json:"research_ready"`
		PromotionAuthorized bool `json:"promotion_authorized"`
	}{ExtractedCandidates: len(rows.Weak), ExtractionDrops: len(rows.Drops)})
}

// Preserve snapshot identities as well as vectors in the aggregate binding.
// Sort map keys; no wall clock, live feature recomputation, or content is used.
func featureInputs(input extract.Input) []extract.Snapshot {
	result := make([]extract.Snapshot, 0)
	for _, manifest := range input.Manifests {
		keys := make([]string, 0, len(manifest.Candidates))
		for key := range manifest.Candidates {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			result = append(result, manifest.Candidates[key])
		}
	}
	for _, transition := range input.Transitions {
		result = append(result, transition.Snapshot)
	}
	for _, handoff := range input.Handoffs {
		result = append(result, handoff.Snapshot)
	}
	return result
}
