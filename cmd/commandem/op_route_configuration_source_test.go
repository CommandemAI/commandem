package main

// Configuration-source controls inspect additive wire metadata instead of new
// typed fields. Only genuine descriptor absence permits registry-only fallback.
import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/operation"
	"github.com/CommandemAI/commandem/internal/registry"
)

func opRouteConfigurationDraft(t *testing.T) (opRouteAuthFixture, *operation.Operation) {
	t.Helper()
	f := opRouteAuthFixtureNew(t)
	// Anonymous ordinary work carries no Mission gate/study binding whose earlier
	// load failure could mask the route configuration boundary under test.
	op := operation.New("Configuration source control", "", time.Now())
	op.Stages = []operation.Stage{{Index: 0, Status: operation.StagePending, Lanes: []operation.Lane{{ID: "s0-l1", Project: "routeauth", Task: "Ordinary configuration source control", Agent: "claude", Model: "sonnet", Account: "default", State: operation.LanePlanned}}}}
	if err := operation.Open().Create(op); err != nil {
		t.Fatal("INSTRUMENT_INVALID_CONFIGURATION_DRAFT:", err)
	}
	cfg, err := opResolveRegistryProject("routeauth")
	if err != nil || cfg.Name != "routeauth" || !sameHome(cfg.WorkingDir, f.root) {
		t.Fatalf("INSTRUMENT_INVALID_CONFIGURATION_REGISTRY: %+v %v", cfg, err)
	}
	if got, err := registry.LoadManifest(f.root); err != nil || got.Name != "routeauth" {
		t.Fatalf("INSTRUMENT_INVALID_CONFIGURATION_ORIGINAL: %+v %v", got, err)
	}
	f.noDispatch(t)
	return f, op
}

func opRouteConfigurationSnapshotSource(t *testing.T, op *operation.Operation) string {
	t.Helper()
	b, err := json.Marshal(op)
	if err != nil {
		t.Fatal(err)
	}
	var wire struct {
		Stages []struct {
			Lanes []struct {
				AuthorizedRoute struct {
					Source string `json:"configuration_source"`
				} `json:"authorized_route"`
			} `json:"lanes"`
		} `json:"stages"`
	}
	if json.Unmarshal(b, &wire) != nil || len(wire.Stages) != 1 || len(wire.Stages[0].Lanes) != 1 {
		t.Fatal("INSTRUMENT_INVALID_CONFIGURATION_SNAPSHOT_JSON")
	}
	return wire.Stages[0].Lanes[0].AuthorizedRoute.Source
}

func opRouteConfigurationStatusSource(t *testing.T, id string) string {
	t.Helper()
	code, out := execVerb(t, "op", "status", id, "--json")
	if code != 0 {
		t.Fatalf("CONFIGURATION_STATUS_UNAVAILABLE: %d %s", code, out)
	}
	var wire struct {
		Status struct {
			Routes []struct {
				LaneID string `json:"lane_id"`
				Source string `json:"configuration_source"`
			} `json:"routes"`
		} `json:"status"`
	}
	if json.Unmarshal([]byte(out), &wire) != nil {
		t.Fatal("INSTRUMENT_INVALID_CONFIGURATION_STATUS_JSON")
	}
	for _, route := range wire.Status.Routes {
		if route.LaneID == "s0-l1" {
			return route.Source
		}
	}
	return ""
}

func opRouteConfigurationRecordBytes(t *testing.T, id string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(operation.Open().Dir(), id+".json"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestOpRouteConfigurationSourceGenuineAbsenceAndManifestAuthorize(t *testing.T) {
	for _, source := range []string{"manifest", "registry_only_no_manifest"} {
		t.Run(source, func(t *testing.T) {
			f, op := opRouteConfigurationDraft(t)
			if source == "registry_only_no_manifest" {
				if err := os.Remove(filepath.Join(f.root, registry.ManifestName)); err != nil {
					t.Fatal(err)
				}
				if _, err := os.Lstat(filepath.Join(f.root, registry.ManifestName)); !os.IsNotExist(err) {
					t.Fatal("INSTRUMENT_INVALID_CONFIGURATION_NOT_ABSENT")
				}
				// Missing source is witnessed independently; don't rely on LoadManifest's
				// wrapped error string or mistakenly treat a dangling symlink as absence.
				if _, err := registry.LoadManifest(f.root); err == nil {
					t.Fatal("INSTRUMENT_INVALID_CONFIGURATION_MISSING_STILL_PARSES")
				}
			}
			code, out := execVerb(t, "op", "start", op.ID, "--yes", "--json")
			if code != 0 {
				t.Errorf("CONFIGURATION_SOURCE_AUTHORIZATION_REFUSED: source%s exit%d %s", source, code, out)
				f.noDispatch(t)
				return
			}
			loaded, err := operation.Open().Load(op.ID)
			if err != nil || loaded.Status != operation.StatusScheduled {
				t.Fatalf("INSTRUMENT_INVALID_CONFIGURATION_AUTH_READ: %+v %v", loaded, err)
			}
			if got := opRouteConfigurationSnapshotSource(t, loaded); got != source {
				t.Errorf("CONFIGURATION_SOURCE_SNAPSHOT_MISSING: got%q want%q", got, source)
			}
			if got := opRouteConfigurationStatusSource(t, op.ID); got != source {
				t.Errorf("CONFIGURATION_SOURCE_STATUS_MISSING: got%q want%q", got, source)
			}
			f.noDispatch(t)
		})
	}
}

func TestOpRouteConfigurationSourceBadDescriptorsRefuseWithoutWrites(t *testing.T) {
	for _, kind := range []string{"malformed", "directory", "unreadable", "outside-symlink", "dangling-symlink"} {
		t.Run(kind, func(t *testing.T) {
			f, op := opRouteConfigurationDraft(t)
			path := filepath.Join(f.root, registry.ManifestName)
			original, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "malformed":
				if err := os.WriteFile(path, []byte("name = [ definitely broken TOML"), 0600); err != nil {
					t.Fatal(err)
				}
				if _, err := registry.LoadManifest(f.root); err == nil {
					t.Fatal("INSTRUMENT_INVALID_CONFIGURATION_MALFORMED_NOT_DELIVERED")
				}
			case "directory":
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(path, 0700); err != nil {
					t.Fatal(err)
				}
				if st, err := os.Lstat(path); err != nil || !st.IsDir() {
					t.Fatal("INSTRUMENT_INVALID_CONFIGURATION_DIRECTORY")
				}
			case "unreadable":
				// Exact owned regular-file permission control; never recurse or follow a
				// symlink. Elevated hosts that can still read are explicitly inconclusive.
				st, err := os.Lstat(path)
				if err != nil || !st.Mode().IsRegular() || st.Mode()&os.ModeSymlink != 0 {
					t.Fatal("INSTRUMENT_INVALID_CONFIGURATION_PERMISSION_FILE")
				}
				if err := os.Chmod(path, 0000); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if current, e := os.Lstat(path); e == nil && current.Mode().IsRegular() && current.Mode()&os.ModeSymlink == 0 && os.SameFile(st, current) {
						_ = os.Chmod(path, 0600)
					}
				})
				if _, err := os.ReadFile(path); err == nil {
					t.Skip("INCONCLUSIVE: this host can read the owned mode000 manifest; unreadable admission not established")
				}
			case "outside-symlink", "dangling-symlink":
				target := filepath.Join(t.TempDir(), "outside-commandem.toml")
				if kind == "outside-symlink" {
					if err := os.WriteFile(target, original, 0600); err != nil {
						t.Fatal(err)
					}
				}
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, path); err != nil {
					t.Fatal(err)
				}
				if st, err := os.Lstat(path); err != nil || st.Mode()&os.ModeSymlink == 0 {
					t.Fatal("INSTRUMENT_INVALID_CONFIGURATION_SYMLINK")
				}
				if kind == "outside-symlink" {
					resolved, err := filepath.EvalSymlinks(path)
					rel, re := filepath.Rel(f.root, resolved)
					if err != nil || re != nil || !(rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator))) {
						t.Fatal("INSTRUMENT_INVALID_CONFIGURATION_ESCAPE")
					}
					// Existing parser follows this healthy outside file. The route boundary
					// must refuse it regardless of valid TOML contents.
					if _, err := registry.LoadManifest(f.root); err != nil {
						t.Fatal("INSTRUMENT_INVALID_CONFIGURATION_OUTSIDE_TARGET_PARSE:", err)
					}
				} else if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Fatal("INSTRUMENT_INVALID_CONFIGURATION_DANGLING_TARGET")
				}
			}
			before := opRouteConfigurationRecordBytes(t, op.ID)
			code, out := execVerb(t, "op", "start", op.ID, "--yes", "--json")
			if code == 0 {
				t.Errorf("INVALID_CONFIGURATION_AUTHORIZED: kind%s %s", kind, out)
			}
			if after := opRouteConfigurationRecordBytes(t, op.ID); !bytes.Equal(before, after) {
				t.Errorf("INVALID_CONFIGURATION_MUTATED_OPERATION: kind%s", kind)
			}
			loaded, err := operation.Open().Load(op.ID)
			if err != nil || loaded.Status != operation.StatusDraft {
				t.Errorf("INVALID_CONFIGURATION_CHANGED_STATUS: kind%s status%v err%v", kind, loaded, err)
			}
			f.noDispatch(t)
		})
	}
}

func TestOpRouteConfigurationSourceSnapshotIsNotRecapturedOnLaterManifestChange(t *testing.T) {
	f, op := opRouteConfigurationDraft(t)
	path := filepath.Join(f.root, registry.ManifestName)
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if code, out := execVerb(t, "op", "start", op.ID, "--yes", "--json"); code != 0 {
		t.Errorf("REGISTRY_ONLY_AUTHORIZATION_REFUSED: %d %s", code, out)
		f.noDispatch(t)
		return
	}
	before := opRouteConfigurationRecordBytes(t, op.ID)
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	if cfg, err := registry.LoadManifest(f.root); err != nil || cfg.Name != "routeauth" {
		t.Fatal("INSTRUMENT_INVALID_CONFIGURATION_LATER_MANIFEST")
	}
	loaded, err := operation.Open().Load(op.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := opRouteConfigurationSnapshotSource(t, loaded); got != "registry_only_no_manifest" {
		t.Errorf("CONFIGURATION_SOURCE_RECAPTURED: %q", got)
	}
	if got := opRouteConfigurationStatusSource(t, op.ID); got != "registry_only_no_manifest" {
		t.Errorf("CONFIGURATION_SOURCE_STATUS_RECAPTURED: %q", got)
	}
	if after := opRouteConfigurationRecordBytes(t, op.ID); !bytes.Equal(before, after) {
		t.Error("CONFIGURATION_STATUS_READ_REWROTE_OPERATION")
	}
	f.noDispatch(t)
}

func TestOpRouteConfigurationSourceReachesActualResultAndReceipt(t *testing.T) {
	f := newOpRouteFixture(t)
	f.operation.Stages[0].Lanes = f.operation.Stages[0].Lanes[:1]
	lane := &f.operation.Stages[0].Lanes[0]
	lane.MissionRef = ""
	lane.GateContract = nil
	// Keep the real temporary Git tree clean so dispatch admission is independent
	// of a deliberate manifest absence. Only this fixture's exact tracked file.
	opGateGit(t, f.projects[0].WorkingDir, "rm", registry.ManifestName)
	opGateGit(t, f.projects[0].WorkingDir, "commit", "-qm", "test: ordinary registry-only project")
	if _, err := os.Lstat(filepath.Join(f.projects[0].WorkingDir, registry.ManifestName)); !os.IsNotExist(err) {
		t.Fatal("INSTRUMENT_INVALID_CONFIGURATION_DISPATCH_NOT_ABSENT")
	}
	if got := opGateGit(t, f.projects[0].WorkingDir, "status", "--porcelain"); got != "" {
		t.Fatal("INSTRUMENT_INVALID_CONFIGURATION_DISPATCH_DIRTY")
	}
	if err := operation.Open().Create(f.operation); err != nil {
		t.Fatal(err)
	}
	if code, out := execVerb(t, "op", "start", f.operation.ID, "--yes", "--json"); code != 0 {
		t.Errorf("REGISTRY_ONLY_DISPATCH_AUTHORIZATION_REFUSED: %d %s", code, out)
		f.assertNoDispatch(t)
		return
	}
	f.assertNoDispatch(t)
	o, err := operation.Open().Load(f.operation.ID)
	if err != nil {
		t.Fatal(err)
	}
	results := f.dispatch(t, o)
	w := f.witness(t, lane.Task)
	if len(results) != 1 || results[0].RunID != w.Run.RunID {
		t.Fatal("INSTRUMENT_INVALID_CONFIGURATION_DISPATCH_JOIN")
	}
	opRouteAssertDelivered(t, w, lane.Model, lane.Account, f.homes[lane.Account], "")
	b, err := json.Marshal(results[0])
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]any
	if json.Unmarshal(b, &wire) != nil {
		t.Fatal(err)
	}
	if got, _ := wire["route_configuration_source"].(string); got != "registry_only_no_manifest" {
		t.Errorf("CONFIGURATION_SOURCE_RESULT_MISSING: %q", got)
	}
	// Reuse the actual receipt reader: no raw paths or metadata supplied by the
	// test enters the result/receipt fields being verified here.
	receipts, err := agents.RecentReceipts(0)
	if err != nil {
		t.Fatal(err)
	}
	matched := 0
	for _, receipt := range receipts {
		if receipt.RunID == w.Run.RunID {
			matched++
			b, err := json.Marshal(receipt)
			if err != nil {
				t.Fatal(err)
			}
			wire = map[string]any{}
			if json.Unmarshal(b, &wire) != nil {
				t.Fatal(err)
			}
			if got, _ := wire["route_configuration_source"].(string); got != "registry_only_no_manifest" {
				t.Errorf("CONFIGURATION_SOURCE_RECEIPT_MISSING: %q", got)
			}
		}
	}
	if matched != 1 {
		t.Errorf("INSTRUMENT_INVALID_CONFIGURATION_RECEIPT_JOIN: %d", matched)
	}
}
