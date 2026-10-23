package main

// Narrow execution/projection controls. Existing standalone snapshot inspection
// may read absent provenance; actual execution must require a closed source.
import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
)

func TestOpRouteConfigurationMissingOrUnknownSourceCannotExecute(t *testing.T) {
	for _, source := range []string{"", "future_configuration_source"} {
		t.Run(map[bool]string{true: "missing", false: "unknown"}[source == ""], func(t *testing.T) {
			f := newOpRouteFixture(t)
			f.operation.Stages[0].Lanes = f.operation.Stages[0].Lanes[:1]
			o := f.authorize(t)
			lane := &o.Stages[0].Lanes[0]
			if lane.AuthorizedRoute == nil || lane.AuthorizedRoute.ConfigurationSource != "manifest" {
				t.Fatal("INSTRUMENT_INVALID_CONFIGURATION_EXECUTION_ORIGINAL_SOURCE")
			}
			before := opRouteConfigurationRecordBytes(t, o.ID)
			bad := *lane.AuthorizedRoute
			bad.ConfigurationSource = source
			if source == "" {
				// Absent source is deliberately legal for legacy standalone inspection.
				// A freshly rehashed, schema-valid value must still fail runtime admission.
				var err error
				bad, err = bad.WithRevision()
				if err != nil || bad.Validate() != nil {
					t.Fatalf("INSTRUMENT_INVALID_CONFIGURATION_EMPTY_REHASH: %v", err)
				}
			} else {
				// Unknown source cannot be schema-valid by design. Preserve integrity via
				// the production digest seam, then admit the separate schema refusal.
				bad.Revision = ""
				digest, err := opRouteDigest(bad)
				if err != nil {
					t.Fatal(err)
				}
				bad.Revision = digest
				if err := bad.Validate(); err == nil || !strings.Contains(strings.ToLower(err.Error()), "configuration") {
					t.Fatalf("INSTRUMENT_INVALID_CONFIGURATION_UNKNOWN_SCHEMA_CONTROL: %v", err)
				}
			}
			lane.AuthorizedRoute = &bad
			if err := opCheckRouteBindings(o, 0); err == nil || !strings.Contains(strings.ToLower(err.Error()), "route") {
				t.Errorf("CONFIGURATION_SOURCE_EXECUTION_GATE_ADMITTED: source%q err%v", source, err)
			}
			if _, err := opRevalidateLaneRoute(f.projects[0], &bad); err == nil {
				t.Errorf("CONFIGURATION_SOURCE_TURN_REVALIDATION_ADMITTED: source%q", source)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			if _, _, err := opDispatchStage(ctx, o, 0); err == nil {
				t.Errorf("CONFIGURATION_SOURCE_DISPATCH_ADMITTED: source%q", source)
			}
			f.assertNoDispatch(t) // Actual owned fake ledger, AgentRun and Swarm witnesses.
			if after := opRouteConfigurationRecordBytes(t, o.ID); !bytes.Equal(before, after) {
				t.Errorf("CONFIGURATION_SOURCE_REFUSAL_MUTATED_SAVED_OPERATION: source%q", source)
			}
		})
	}
}

func TestOpRouteConfigurationSourceHumanStatusMatchesJSON(t *testing.T) {
	for _, source := range []string{"manifest", "registry_only_no_manifest"} {
		t.Run(source, func(t *testing.T) {
			f, op := opRouteConfigurationDraft(t)
			if source == "registry_only_no_manifest" {
				if err := os.Remove(filepath.Join(f.root, registry.ManifestName)); err != nil {
					t.Fatal(err)
				}
				if _, err := os.Lstat(filepath.Join(f.root, registry.ManifestName)); !os.IsNotExist(err) {
					t.Fatal("INSTRUMENT_INVALID_CONFIGURATION_HUMAN_ABSENCE")
				}
			}
			if code, out := execVerb(t, "op", "start", op.ID, "--yes", "--json"); code != 0 {
				t.Fatalf("CONFIGURATION_HUMAN_AUTHORIZATION_REFUSED: %d %s", code, out)
			}
			before := opRouteConfigurationRecordBytes(t, op.ID)
			if got := opRouteConfigurationStatusSource(t, op.ID); got != source {
				t.Errorf("CONFIGURATION_HUMAN_JSON_SOURCE_MISSING: got%q want%q", got, source)
			}
			code, out := execVerb(t, "op", "status", op.ID)
			if code != 0 {
				t.Fatalf("CONFIGURATION_HUMAN_STATUS_UNAVAILABLE: %d %s", code, out)
			}
			laneLine := ""
			for _, line := range strings.Split(out, "\n") {
				if strings.HasPrefix(strings.TrimSpace(line), "lane s0-l1:") {
					if laneLine != "" {
						t.Fatal("INSTRUMENT_INVALID_CONFIGURATION_HUMAN_DUPLICATE_LANE")
					}
					laneLine = line
				}
			}
			// Exact token comparison: "manifest" is a substring of the other enum.
			// Merely Contains would falsely accept registry_only_no_manifest here.
			tokens := strings.FieldsFunc(laneLine, func(c rune) bool {
				return !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_')
			})
			matchedSource := false
			for _, token := range tokens {
				if token == source {
					matchedSource = true
				}
			}
			if laneLine == "" || !matchedSource {
				t.Errorf("CONFIGURATION_SOURCE_HUMAN_STATUS_MISSING: want%q line%q", source, laneLine)
			}
			if after := opRouteConfigurationRecordBytes(t, op.ID); !bytes.Equal(before, after) {
				t.Error("CONFIGURATION_HUMAN_STATUS_REWROTE_OPERATION")
			}
			f.noDispatch(t)
		})
	}
}
