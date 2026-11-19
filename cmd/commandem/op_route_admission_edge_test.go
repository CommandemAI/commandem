package main

// These controls target two source-found admission/read-model gaps on the
// composed candidate, not the earlier no-route-feature baseline. They reuse
// only existing Cobra/store/Profile APIs and the admitted private auth fixture.
import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/operation"
	"github.com/CommandemAI/commandem/internal/provider"
)

type opRouteAdmissionConfirmationReader struct {
	beforeFirstRead func()
	input           *strings.Reader
	called          bool
}

func (r *opRouteAdmissionConfirmationReader) Read(p []byte) (int, error) {
	if !r.called {
		r.called = true
		r.beforeFirstRead()
	}
	return r.input.Read(p)
}

func opRouteAdmissionExecute(t *testing.T, in io.Reader, out *bytes.Buffer, args ...string) int {
	t.Helper()
	cmd := newRootCmd()
	cmd.SetIn(in)
	cmd.SetOut(out)
	cmd.SetErr(out)
	cmd.SetArgs(args)
	err := cmd.Execute()
	if err == nil {
		return 0
	}
	var exit *exitErr
	if errors.As(err, &exit) {
		return exit.code
	}
	// A parser/setup error cannot masquerade as the expected route refusal:
	// the test below also demands the actual confirmation callback admission.
	return 1
}

func TestOpRouteAdmissionAPIRegistrationMustStillExistAtConfirmation(t *testing.T) {
	for _, remove := range []bool{false, true} {
		name := "unchanged_registration_authorizes"
		if remove {
			name = "removed_registration_refuses_atomically"
		}
		t.Run(name, func(t *testing.T) {
			f := opRouteAuthFixtureNew(t)
			var requests atomic.Int32
			endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				http.Error(w, "no API request is allowed during route authorization", http.StatusServiceUnavailable)
			}))
			t.Cleanup(endpoint.Close)
			t.Setenv("OP_ROUTE_EDGE_NO_CREDENTIAL", "")
			profile := provider.Profile{Name: "edge-api", Family: "openai-compatible", BaseURL: endpoint.URL + "/v1", CredentialRef: "OP_ROUTE_EDGE_NO_CREDENTIAL", Models: []string{"fixture-api"}, DefaultModel: "fixture-api"}
			if err := provider.Save(profile); err != nil {
				t.Fatalf("SETUP_INVALID: private API declaration: %v", err)
			}
			if actual, err := provider.Get(profile.Name); err != nil || actual.Name != profile.Name || actual.BaseURL != profile.BaseURL {
				t.Fatalf("SETUP_INVALID: initial actual API registration=%+v err=%v", actual, err)
			}
			op := f.draft(t, "api:"+profile.Name, "fixture-api", "", true, false)
			before := opGateCompatBytes(t, op.ID)
			var output bytes.Buffer
			confirmations := 0
			reader := &opRouteAdmissionConfirmationReader{input: strings.NewReader("yes\n")}
			reader.beforeFirstRead = func() {
				confirmations++
				if !strings.Contains(output.String(), "Authorize "+op.ID) {
					t.Fatal("SETUP_INVALID: confirmation reader ran before the actual owner authorization prompt")
				}
				// Delivery witness: initial validation succeeded and the command
				// is now asking the owner, not still parsing or preparing fixtures.
				if remove {
					if err := provider.Remove(profile.Name); err != nil {
						t.Fatalf("SETUP_INVALID: remove owned API registration during confirmation: %v", err)
					}
					if _, err := provider.Get(profile.Name); err == nil {
						t.Fatal("SETUP_INVALID: removed API registration still resolves")
					}
				} else if _, err := provider.Get(profile.Name); err != nil {
					t.Fatalf("SETUP_INVALID: healthy API registration unexpectedly unavailable: %v", err)
				}
			}
			code := opRouteAdmissionExecute(t, reader, &output, "op", "start", op.ID, "--json")
			if confirmations != 1 || !reader.called {
				t.Fatalf("SETUP_INVALID: actual confirmation deliveries=%d reader_called=%t output=%s", confirmations, reader.called, output.String())
			}
			loaded, err := operation.Open().Load(op.ID)
			if err != nil {
				t.Fatal(err)
			}
			if remove {
				if code == 0 {
					t.Errorf("API_AUTH_COMMIT_RECHECK_MISSING: removed API registration was authorized: %s", output.String())
				} else if !strings.Contains(strings.ToLower(output.String()), "unknown_api_profile") {
					t.Errorf("API registration refusal did not preserve the closed unknown_api_profile category: %s", output.String())
				}
				if !bytes.Equal(before, opGateCompatBytes(t, op.ID)) {
					t.Error("removed API registration changed operation bytes, status, route snapshot or authorization events")
				}
				if loaded.Status != operation.StatusDraft {
					t.Errorf("removed API registration operation status=%s, want draft", loaded.Status)
				}
			} else {
				if code != 0 || loaded.Status != operation.StatusScheduled {
					t.Errorf("healthy unchanged API registration failed: code=%d status=%s output=%s", code, loaded.Status, output.String())
				}
				authorized := 0
				for _, event := range loaded.Events {
					if event.Kind == operation.EventAuthorized {
						authorized++
					}
				}
				if authorized != 1 {
					t.Errorf("healthy authorization events=%d, want exactly one", authorized)
				}
			}
			f.noDispatch(t)
			if requests.Load() != 0 {
				t.Errorf("authorization sent %d API request(s)", requests.Load())
			}
		})
	}
}

func TestOpRouteAdmissionDroppedLaneIsNotAdvertisedEditable(t *testing.T) {
	f := opRouteAuthFixtureNew(t)
	// Two healthy planned lanes in the same pending stage discriminate a
	// missing lane-state check from a blanket "nothing editable" repair.
	op := f.draft(t, "claude", "sonnet", "default", false, true)
	if code, out := execVerb(t, "op", "adjust", op.ID, "--drop-lane", "s0-l1", "--json"); code != 0 {
		t.Fatalf("SETUP_INVALID: existing drop-lane action failed: %d %s", code, out)
	}
	loaded, err := operation.Open().Load(op.ID)
	if err != nil || len(loaded.Stages) != 1 || len(loaded.Stages[0].Lanes) != 2 {
		t.Fatalf("SETUP_INVALID: stored two-lane draft=%+v err=%v", loaded, err)
	}
	states := map[string]operation.LaneState{}
	for _, lane := range loaded.Stages[0].Lanes {
		states[lane.ID] = lane.State
	}
	if states["s0-l1"] != operation.LaneSkipped || states["s0-l0"] != operation.LanePlanned || operation.DeriveStageStatus(&loaded.Stages[0]) != operation.StagePending {
		t.Fatalf("SETUP_INVALID: dropped/planned lane delivery=%v stage=%s", states, operation.DeriveStageStatus(&loaded.Stages[0]))
	}
	before := opGateCompatBytes(t, op.ID)
	code, out := execVerb(t, "op", "status", op.ID, "--json")
	if code != 0 {
		t.Fatalf("actual status JSON failed: %d %s", code, out)
	}
	var wire struct {
		Status struct {
			Routes []struct {
				LaneID   string `json:"lane_id"`
				Editable *bool  `json:"editable"`
			} `json:"routes"`
		} `json:"status"`
	}
	if err := json.Unmarshal([]byte(out), &wire); err != nil {
		t.Fatalf("actual status JSON decode: %v output=%s", err, out)
	}
	if len(wire.Status.Routes) != 2 {
		t.Fatalf("actual status must retain both route identities: %s", out)
	}
	seen := map[string]bool{}
	for _, row := range wire.Status.Routes {
		if row.Editable == nil || seen[row.LaneID] {
			t.Fatalf("missing editability or duplicated route identity: %s", out)
		}
		seen[row.LaneID] = true
		switch row.LaneID {
		case "s0-l1":
			if *row.Editable {
				t.Error("DROPPED_ROUTE_EDITABILITY_FALSE_CLAIM: skipped lane was advertised editable")
			}
		case "s0-l0":
			if !*row.Editable {
				t.Error("healthy planned lane lost editability; blanket-disable repair is not valid")
			}
		default:
			t.Fatalf("unexpected route identity %q", row.LaneID)
		}
	}
	if !bytes.Equal(before, opGateCompatBytes(t, op.ID)) {
		t.Error("status projection mutated the operation")
	}
	f.noDispatch(t)
}

func TestOpRouteAdmissionAmbientManagedProfileKeepsCanonicalName(t *testing.T) {
	f := opRouteAuthFixtureNew(t)
	opRouteAuthNamedProfile(t, "claude", "Review", f.claudeHome)
	op := f.draft(t, "claude", "sonnet", "", false, false)
	if code, out := execVerb(t, "op", "start", op.ID, "--yes", "--json"); code != 0 {
		t.Fatalf("admitted ambient Profile authorization failed: %d %s", code, out)
	}
	var wire struct {
		Stages []struct {
			Lanes []struct {
				AuthorizedRoute struct {
					Binding struct {
						Account       string `json:"account"`
						AccountSource string `json:"account_source"`
					} `json:"binding"`
				} `json:"authorized_route"`
			} `json:"lanes"`
		} `json:"stages"`
	}
	if err := json.Unmarshal(opGateCompatBytes(t, op.ID), &wire); err != nil || len(wire.Stages) != 1 || len(wire.Stages[0].Lanes) != 1 {
		t.Fatalf("invalid actual saved snapshot: %v", err)
	}
	binding := wire.Stages[0].Lanes[0].AuthorizedRoute.Binding
	if binding.Account != "Review" || binding.AccountSource != "env" {
		t.Errorf("AMBIENT_CANONICAL_PROFILE_LOST: saved Account=%q source=%q, want canonical Review/env", binding.Account, binding.AccountSource)
	}
	f.noDispatch(t)
}

func TestOpRouteAdmissionRemovedLateAPIProfileCannotDispatch(t *testing.T) {
	f := opRouteAuthFixtureNew(t)
	var requests atomic.Int32
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests.Add(1); http.Error(w, "fixture only", 503) }))
	t.Cleanup(endpoint.Close)
	t.Setenv("OP_ROUTE_STALE_NO_CREDENTIAL", "")
	p := provider.Profile{Name: "stale-api", Family: "openai-compatible", BaseURL: endpoint.URL + "/v1", CredentialRef: "OP_ROUTE_STALE_NO_CREDENTIAL", Models: []string{"fixture-api"}, DefaultModel: "fixture-api"}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Get(p.Name); err != nil {
		t.Fatal(err)
	}
	op := f.draft(t, "api:"+p.Name, "fixture-api", "", true, false)
	if code, out := execVerb(t, "op", "start", op.ID, "--yes", "--json"); code != 0 {
		t.Fatalf("admitted API draft could not authorize: %d %s", code, out)
	}
	loaded, err := operation.Open().Load(op.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := provider.Remove(p.Name); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Get(p.Name); err == nil {
		t.Fatal("removed API declaration still resolves")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, _, err = opDispatchStage(ctx, loaded, 0)
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "profile") {
		t.Errorf("STALE_API_ROUTE_DISPATCH_NOT_REFUSED: %v", err)
	}
	f.noDispatch(t)
	if requests.Load() != 0 {
		t.Errorf("stale declaration made %d endpoint calls", requests.Load())
	}
}
