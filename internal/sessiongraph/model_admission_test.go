package sessiongraph

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"reflect"
	"testing"
)

// Raw JSON maps keep these controls compilable against the pre-admission source.
func admissionArtifact() map[string]any {
	return map[string]any{
		"schema_version": 2, "feature_revision": CurrentLinkFeatureRevision,
		"version": "fixture-current", "active": true,
		"weights": []float64{-1, 3, 0, 0, 0, 0, 0},
	}
}

func admissionGraph() Graph {
	return Graph{Nodes: []Node{{ID: "a"}, {ID: "b"}}, Edges: []Edge{
		{Parent: "a", Child: "b", Kind: "similar", Weight: .7},
		{Parent: "a", Child: "b", Kind: "lineage", Weight: 1},
	}}
}

func writeAdmissionArtifact(t *testing.T, artifact map[string]any) []byte {
	t.Helper()
	b, err := json.Marshal(artifact)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(modelPath(), b, 0o600); err != nil {
		t.Fatal(err)
	}
	return b
}

func TestLinkModelAdmissionRejectsIncompatibleActiveArtifacts(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(map[string]any)
	}{
		{"legacy_schema", func(m map[string]any) { m["schema_version"] = 1 }},
		{"future_schema", func(m map[string]any) { m["schema_version"] = 3 }},
		{"missing_feature_revision", func(m map[string]any) { delete(m, "feature_revision") }},
		{"unknown_feature_revision", func(m map[string]any) { m["feature_revision"] = "future-features" }},
		{"short_weights", func(m map[string]any) { m["weights"] = []float64{-1, 3} }},
		{"extra_weights", func(m map[string]any) { m["weights"] = []float64{-1, 3, 0, 0, 0, 0, 0, 8} }},
		{"empty_version", func(m map[string]any) { m["version"] = "" }},
		{"blank_version", func(m map[string]any) { m["version"] = " \t" }},
		{"padded_version", func(m map[string]any) { m["version"] = " fixture-current " }},
		{"control_in_version", func(m map[string]any) { m["version"] = "fixture\nforged" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			artifact := admissionArtifact()
			tc.mutate(artifact)
			before := writeAdmissionArtifact(t, artifact)
			if _, err := LoadLinkModel(); err == nil {
				t.Error("incompatible active artifact reported loadable")
			}
			g, baseline := admissionGraph(), admissionGraph()
			ApplyActiveModel(&g)
			if !reflect.DeepEqual(g, baseline) {
				t.Errorf("incompatible artifact changed deterministic graph: %+v", g.Edges)
			}
			after, err := os.ReadFile(modelPath())
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(before, after) {
				t.Error("refused artifact was rewritten")
			}
		})
	}
}

func TestLinkModelAdmissionCurrentAndInactiveControls(t *testing.T) {
	for _, active := range []bool{true, false} {
		t.Run(map[bool]string{true: "active", false: "inactive"}[active], func(t *testing.T) {
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			artifact := admissionArtifact()
			artifact["active"] = active
			before := writeAdmissionArtifact(t, artifact)
			m, err := LoadLinkModel()
			if err != nil {
				t.Fatal(err)
			}
			if m.Active != active || m.Version != "fixture-current" {
				t.Fatalf("lost model identity: %+v", m)
			}
			g := admissionGraph()
			ApplyActiveModel(&g)
			if active {
				if g.Edges[0].Weight != .75 || g.Edges[0].BaselineWeight != .7 || g.Edges[0].ScoreSource != "learned:fixture-current" {
					t.Fatalf("current model not applied: %+v", g.Edges[0])
				}
				if g.Edges[1] != admissionGraph().Edges[1] {
					t.Fatal("non-similarity edge changed")
				}
			} else if !reflect.DeepEqual(g, admissionGraph()) {
				t.Fatal("inactive model changed graph")
			}
			after, err := os.ReadFile(modelPath())
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(before, after) {
				t.Fatal("read/apply rewrote artifact")
			}
		})
	}
}

func TestLinkModelAdmissionRefusesInvalidSaveWithoutReplacingCurrent(t *testing.T) {
	for _, version := range []string{"", " ", "fixture\nforged"} {
		t.Run(version, func(t *testing.T) {
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			before := writeAdmissionArtifact(t, admissionArtifact())
			var m LinkModel
			if err := json.Unmarshal(before, &m); err != nil {
				t.Fatal(err)
			}
			m.Version = version
			if err := SaveLinkModel(m); err == nil {
				t.Error("invalid active save succeeded")
			}
			after, err := os.ReadFile(modelPath())
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(before, after) {
				t.Error("invalid save replaced current artifact")
			}
		})
	}
}

func TestLinkModelAdmissionNonfiniteWeightsAlreadyRefused(t *testing.T) {
	for _, value := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		t.Setenv("COMMANDEM_HOME", t.TempDir())
		before := writeAdmissionArtifact(t, admissionArtifact())
		var m LinkModel
		if err := json.Unmarshal(before, &m); err != nil {
			t.Fatal(err)
		}
		m.Weights[0] = value
		if err := SaveLinkModel(m); err == nil {
			t.Fatal("nonfinite weight saved")
		}
		after, err := os.ReadFile(modelPath())
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(before, after) {
			t.Fatal("nonfinite save changed current artifact")
		}
	}
}

func TestLinkModelAdmissionLegacyRollbackPreservesEvidence(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	legacy := map[string]any{"schema_version": 1, "version": "fixture-v1", "active": true, "weights": []float64{-1, 3}}
	writeAdmissionArtifact(t, legacy)
	g := admissionGraph()
	ApplyActiveModel(&g)
	if !reflect.DeepEqual(g, admissionGraph()) {
		t.Error("legacy model silently reinterpreted as current features")
	}
	if err := RollbackLinkModel(); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadLinkModel()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Active || loaded.SchemaVersion != 1 || loaded.Version != "fixture-v1" || !reflect.DeepEqual(loaded.Weights, []float64{-1, 3}) {
		t.Fatalf("rollback migrated/discarded legacy evidence: %+v", loaded)
	}
	b, err := os.ReadFile(modelPath())
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	if _, exists := raw["feature_revision"]; exists {
		t.Fatal("rollback invented feature provenance")
	}
}

func TestLinkModelAdmissionMissingAndMalformedFallbackControls(t *testing.T) {
	for _, tc := range []struct{ name, raw string }{
		{"missing", ""},
		{"malformed_json", `{"active":true`},
		{"nonfinite_numeric_json", `{"schema_version":2,"active":true,"version":"fixture","weights":[1e309]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			if tc.raw != "" {
				if err := os.WriteFile(modelPath(), []byte(tc.raw), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := LoadLinkModel(); err == nil {
				t.Fatal("unreadable artifact reported loadable")
			}
			g := admissionGraph()
			ApplyActiveModel(&g)
			if !reflect.DeepEqual(g, admissionGraph()) {
				t.Fatal("unreadable artifact changed deterministic graph")
			}
			after, err := os.ReadFile(modelPath())
			if tc.raw == "" {
				if !os.IsNotExist(err) {
					t.Fatalf("missing artifact was created: err=%v", err)
				}
			} else if err != nil || string(after) != tc.raw {
				t.Fatalf("malformed artifact was rewritten: err=%v", err)
			}
		})
	}
}

// Supplemental construction control reuses the existing synthetic training
// fixture; it never reads feedback or models from owner storage.
func TestLinkModelAdmissionTrainedProducerBindsCurrentFeatures(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	m, err := TrainLinkModel(trainingFeedback(MinimumTrainingLabels))
	if err != nil {
		t.Fatal(err)
	}
	if m.FeatureRevision != CurrentLinkFeatureRevision || m.SchemaVersion != 2 {
		t.Fatalf("trained producer metadata = schema %d revision %q", m.SchemaVersion, m.FeatureRevision)
	}
	if err := SaveLinkModel(m); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadLinkModel()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(loaded.Weights, m.Weights) || loaded.FeatureRevision != m.FeatureRevision || !loaded.Active {
		t.Fatal("trained current model did not round-trip")
	}
}
