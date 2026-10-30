package chattransport

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"reflect"
	"testing"
)

func TestPrepareSubmissionSharesActualCodecAndSocketDigest(t *testing.T) {
	inputs := make(chan string, 4)
	f := newTransportFixture(t, Limits{}, inputSession(inputs))
	client, info := f.attached()
	f.synced(client, info)
	for i, raw := range []string{
		"{ \"text\" : \"<>&\u2028\u2029  inside string  \" }",
		`{"text":"a\/b\u003c\u2028\u2029"}`,
	} {
		ordinal := uint64(i + 1)
		prepared, err := PrepareSubmission(info.Limits, info.Generation, ordinal, json.RawMessage(raw))
		if err != nil {
			t.Fatal(err)
		}
		if f.server.Status().CommandHighWater != ordinal-1 {
			t.Fatal("pure preparation admitted a command")
		}
		hash := sha256.Sum256(prepared.Payload)
		if prepared.Encoding != SubmissionEncoding || prepared.Digest != hex.EncodeToString(hash[:]) || prepared.FrameBytes <= len(prepared.Payload) || prepared.FrameBytes > info.Limits.FrameBytes {
			t.Fatal("preparation metadata/digest/frame bound changed")
		}
		again, err := PrepareSubmission(info.Limits, info.Generation, ordinal, prepared.Payload)
		if err != nil || !reflect.DeepEqual(again, prepared) {
			t.Fatalf("prepared bytes are not a fixed point: %v", err)
		}
		if i == 0 && bytes.Equal(prepared.Payload, []byte(raw)) {
			t.Fatal("known mutable structural/JS-separator input did not discriminate")
		}
		if i == 1 && !bytes.Equal(prepared.Payload, []byte(raw)) {
			t.Fatal("already stable escape spelling changed")
		}
		receipt, err := client.Submit(f.ctx, ordinal, prepared.Payload)
		if err != nil || receipt.Ordinal != ordinal || receipt.Digest != prepared.Digest || receipt.Duplicate {
			t.Fatalf("actual socket admission digest differs: %+v %v", receipt, err)
		}
		nextInput(t, inputs, string(prepared.Payload))
		duplicate, err := client.Submit(f.ctx, ordinal, prepared.Payload)
		if err != nil || !duplicate.Duplicate || duplicate.Digest != prepared.Digest {
			t.Fatalf("actual duplicate receipt changed: %+v %v", duplicate, err)
		}
	}
	if err := client.Stop(f.ctx); err != nil {
		t.Fatal(err)
	}
	if !waitChannel(t, f.server.CallbackDone(), "prepared input consumer joined") {
		t.FailNow()
	}
	select {
	case extra := <-inputs:
		t.Fatalf("duplicate was forwarded: %q", extra)
	default:
	}
}

func TestPrepareSubmissionRejectsInvalidOrExpandedPayloads(t *testing.T) {
	for name, payload := range map[string]json.RawMessage{
		"empty": nil, "array": []byte(`[]`), "malformed": []byte(`{"text":`),
		"invalid-utf8":   []byte("{\"text\":\"\xff\"}"),
		"input-limit":    []byte(`{"text":"` + string(bytes.Repeat([]byte("x"), 80)) + `"}`),
		"expanded-limit": []byte("{\"text\":\"" + string(bytes.Repeat([]byte("\u2028"), 8)) + "\"}"),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := PrepareSubmission(Limits{CommandBytes: 48}, 1, 1, payload); err == nil {
				t.Fatal("invalid or expanded command was prepared")
			}
		})
	}
	for _, pair := range [][2]uint64{{0, 1}, {1, 0}} {
		if _, err := PrepareSubmission(Limits{}, pair[0], pair[1], []byte(`{"text":"valid"}`)); err == nil {
			t.Fatal("zero generation/ordinal was accepted")
		}
	}
	if _, err := PrepareSubmission(Limits{FrameBytes: 128}, 1, 1, []byte(`{"text":"valid"}`)); err == nil {
		t.Fatal("insufficient metadata/frame reservation was accepted")
	}
	prepared, err := PrepareSubmission(Limits{}, math.MaxUint64, math.MaxUint64, []byte(`{"text":"valid"}`))
	if err != nil || prepared.FrameBytes <= len(prepared.Payload) {
		t.Fatalf("full-width metadata did not fit preflight: %+v %v", prepared, err)
	}
}
