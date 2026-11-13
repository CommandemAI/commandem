package journal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLegacyActiveBroadModeRetainsInvalidEventContract(t *testing.T) {
	j := enabledFixture(t)
	c, err := j.readCheckpoint()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(j.Dir, c.Segment)
	before := contents(t, path)
	checkpoint := contents(t, j.checkpointPath())
	if err = os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	_, err = j.Append(context.Background(), event(t))
	if !errors.Is(err, ErrInvalidEvent) || !strings.Contains(err.Error(), "mode") {
		t.Fatalf("active mode violation lost typed invalid-event contract: %v", err)
	}
	if !bytes.Equal(before, contents(t, path)) || !bytes.Equal(checkpoint, contents(t, j.checkpointPath())) {
		t.Fatal("mode refusal changed source/publication")
	}
}
func TestVerifyExplainedPhysicalLineStillChecksProofAndOrigin(t *testing.T) {
	j := integratedFixture(t, time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC))
	c, err := j.readCheckpoint()
	if err != nil {
		t.Fatal(err)
	}
	e, err := j.prepare(event(t))
	if err != nil {
		t.Fatal(err)
	}
	e.Actor = Actor{Kind: "owner", Basis: "claimed", Proof: &Proof{Method: "touchid", KeyID: "fixture", Sig: "synthetic"}}
	e.Origin.Test = true
	raw, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(struct{ Offset, Bytes int64 }{c.Bytes, int64(len(raw))})
	tail, err := j.prepare(Event{Type: TornTail, Payload: payload})
	if err != nil {
		t.Fatal(err)
	}
	traw, err := json.Marshal(tail)
	if err != nil {
		t.Fatal(err)
	}
	both := append(append(append([]byte(nil), raw...), '\n'), append(traw, '\n')...)
	appendFixturePublished(t, j, both)
	ops := j.fs()
	ops.isDefault = func(string) bool { return true }
	j.ops = &ops
	r := j.Verify()
	if r.Count("torn_explained") != 1 || r.Count("proof_present") != 1 || r.Count("test_origin") != 3 {
		t.Fatalf("logical torn explanation hid physical proof/origin: %+v", r)
	}
}
func TestVerifyMalformedOriginDoesNotHideIndependentProof(t *testing.T) {
	j := integratedFixture(t, time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC))
	e, err := j.prepare(event(t))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	var object map[string]json.RawMessage
	if err = json.Unmarshal(raw, &object); err != nil {
		t.Fatal(err)
	}
	object["type"] = json.RawMessage(`"unknown.fixture"`)
	object["actor"] = json.RawMessage(`{"kind":"owner","basis":"claimed","proof":{"method":"touchid","key_id":"fixture","sig":"synthetic"}}`)
	object["origin"] = json.RawMessage(`{"test":"not-a-boolean"}`)
	raw, err = json.Marshal(object)
	if err != nil {
		t.Fatal(err)
	}
	appendFixturePublished(t, j, append(raw, '\n'))
	r := j.Verify()
	if r.Count("proof_present") != 1 || !r.HasSevere() {
		t.Fatalf("unrelated typed origin failure hid physical proof: %+v", r)
	}
}
