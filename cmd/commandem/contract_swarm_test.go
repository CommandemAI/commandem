package main

// Structural drift guard for the swarms (S11) web contract types
// (internal/contract/swarm.go), which -- unlike most contract.* mirrors --
// describe a FLATTENED shape: swarm.ReportWorker anonymously embeds
// Worker+Outcome, so their fields are JSON-PROMOTED onto one flat worker
// object on the wire. contract_webtypes_test.go's jsonFields helper only
// inspects a type's own direct fields (it does not follow Go's anonymous
// embedding promotion), so it cannot exercise that flattening -- a REAL
// decode/re-encode round trip against the actual GET /api/swarms +
// GET /api/swarm handlers is the only check that does.

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/swarm"
)

// TestSwarmsContractRoundTrip proves contract.SwarmListResponse and
// contract.SwarmDetailResponse can losslessly decode the REAL
// GET /api/swarms / GET /api/swarm wire bytes web_swarms.go's handlers
// actually produce: unmarshal the raw response into the contract type,
// re-marshal it, and diff the result against a generic decode of the
// original bytes. A field renamed, retyped, or silently dropped on either
// side shows up as a diff.
func TestSwarmsContractRoundTrip(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", "")
	t.Setenv("POLARIS_HOME", "")
	now := time.Now()
	s := swarm.New(swarm.OriginConduct, "ship it", now)
	s.Name = "nightly"
	if _, err := s.AddWorker(swarm.Worker{
		Project: "alpha", Surface: "local", Task: "do the thing",
		Agent: "claude", Model: "sonnet",
	}, "owner", now); err != nil {
		t.Fatal(err)
	}
	if err := swarm.Open().Create(s); err != nil {
		t.Fatal(err)
	}

	srv := newTestWebServer(t)

	t.Run("list", func(t *testing.T) {
		w := webReq(t, srv, http.MethodGet, "/api/swarms?limit=5", "test-web-token", "")
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", w.Code, w.Body.String())
		}
		assertRoundTripsLosslessly(t, w.Body.Bytes(), &contract.SwarmListResponse{})
	})

	t.Run("detail", func(t *testing.T) {
		w := webReq(t, srv, http.MethodGet, "/api/swarm?id="+s.ID, "test-web-token", "")
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", w.Code, w.Body.String())
		}
		assertRoundTripsLosslessly(t, w.Body.Bytes(), &contract.SwarmDetailResponse{})
	})
}

// assertRoundTripsLosslessly decodes raw into both a generic map and the
// given contract type, re-marshals the contract type, decodes THAT back
// into a generic map, and asserts the two generic maps are equal -- a
// decode-reencode-decode sandwich that catches a silently dropped,
// renamed, or mistyped field without hand-writing one assertion per field.
func assertRoundTripsLosslessly(t *testing.T, raw []byte, into any) {
	t.Helper()
	var want map[string]any
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatalf("decode raw into a generic map: %v", err)
	}
	if err := json.Unmarshal(raw, into); err != nil {
		t.Fatalf("decode raw into %T: %v", into, err)
	}
	reencoded, err := json.Marshal(into)
	if err != nil {
		t.Fatalf("re-marshal %T: %v", into, err)
	}
	var got map[string]any
	if err := json.Unmarshal(reencoded, &got); err != nil {
		t.Fatalf("decode re-marshaled %T: %v", into, err)
	}
	wantJSON, _ := json.MarshalIndent(want, "", "  ")
	gotJSON, _ := json.MarshalIndent(got, "", "  ")
	if string(wantJSON) != string(gotJSON) {
		t.Errorf("%T round trip changed the wire shape.\nreal server response:\n%s\n\nafter decode -> %T -> re-encode:\n%s", into, wantJSON, into, gotJSON)
	}
}
