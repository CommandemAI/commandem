package privacyrecovery

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func codecEpisode() Episode {
	return Episode{Descriptor: Descriptor{SchemaVersion: SchemaVersion, ID: "pvr-000000000000000000000001", Project: "Example", CreatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Kind: Blocked, Scope: Turn, Retention: Standard}, Publication: Saved, ReviewState: Unreviewed}
}

func TestStoreCodecClosedSchema(t *testing.T) {
	episode := codecEpisode()
	valid, err := encodeStore([]Episode{episode})
	if err != nil {
		t.Fatal(err)
	}
	records, err := decodeStore(valid)
	if err != nil || len(records) != 1 || !SameDescriptor(records[0].Descriptor, episode.Descriptor) {
		t.Fatalf("valid control: %v %v", records, err)
	}
	changes := map[string][2]string{
		"missing-field":         {`,"audit_failed":false`, ``},
		"null-bool":             {`"audit_failed":false`, `"audit_failed":null`},
		"case-alias":            {`"audit_failed":false`, `"AUDIT_FAILED":false`},
		"duplicate-envelope":    {`"schema_version":1,"records"`, `"schema_version":1,"schema_version":1,"records"`},
		"duplicate-nested":      {`"project":"Example"`, `"project":"Example","project":"Example"`},
		"unknown-nested":        {`"project":"Example"`, `"project":"Example","text":"forbidden"`},
		"kind":                  {`"kind":"blocked"`, `"kind":"approved"`},
		"scope":                 {`"scope":"turn"`, `"scope":"arbitrary"`},
		"private":               {`"retention":"standard"`, `"retention":"ephemeral"`},
		"publication":           {`"publication":"saved"`, `"publication":"persistence_unknown"`},
		"reviewed-missing-time": {`"review_state":"unreviewed"`, `"review_state":"reviewed"`},
		"unexpected-time":       {`"reviewed_at":null`, `"reviewed_at":"2026-01-01T01:00:00Z"`},
		"null-records":          {`"records":[` + string(mustCodecJSON(t, episode)) + `]`, `"records":null`},
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			candidate := bytes.Replace(valid, []byte(change[0]), []byte(change[1]), 1)
			if bytes.Equal(valid, candidate) {
				t.Fatal("invalid fixture was not delivered")
			}
			if _, err := decodeStore(candidate); !errors.Is(err, ErrStoreCorrupt) {
				t.Fatalf("invalid accepted: %v", err)
			}
		})
	}
	duplicate := mustCodecJSON(t, storeEnvelope{SchemaVersion: 1, Records: []Episode{episode, episode}})
	if _, err := decodeStore(duplicate); !errors.Is(err, ErrStoreCorrupt) {
		t.Fatalf("duplicate ID accepted: %v", err)
	}
}
func mustCodecJSON(t *testing.T, value any) []byte {
	t.Helper()
	body, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func TestDecodeStrictJSONRejectsAliasesDuplicatesAndTrailing(t *testing.T) {
	type request struct {
		Operation string `json:"operation"`
		Nested    *struct {
			Flag bool `json:"flag"`
		} `json:"nested,omitempty"`
	}
	for _, raw := range []string{
		`{"operation":"list","Operation":"publish"}`,
		`{"Operation":"list"}`,
		`{"operation":"list","operation":"list"}`,
		`{"operation":"list","nested":{"flag":true,"flag":false}}`,
		`{"operation":"list","nested":{"FLAG":true}}`,
		`{"operation":"list","nested":{"flag":null}}`,
		`{"operation":"list"} {}`,
		`{"operation":null}`,
	} {
		var target request
		if err := DecodeStrictJSON([]byte(raw), &target); !errors.Is(err, ErrStoreCorrupt) {
			t.Fatalf("accepted %s: %v", raw, err)
		}
	}
	var target request
	if err := DecodeStrictJSON([]byte(`{"operation":"list","nested":{"flag":false}}`), &target); err != nil || target.Operation != "list" || target.Nested == nil || target.Nested.Flag {
		t.Fatalf("valid strict control: %+v %v", target, err)
	}
}

func TestStoreCodecReviewedTimestampAndBounds(t *testing.T) {
	episode := codecEpisode()
	earlier := episode.Descriptor.CreatedAt.Add(-time.Second)
	episode.ReviewState = Reviewed
	episode.ReviewedAt = &earlier
	body := mustCodecJSON(t, storeEnvelope{SchemaVersion: 1, Records: []Episode{episode}})
	if _, err := decodeStore(body); !errors.Is(err, ErrStoreCorrupt) {
		t.Fatalf("inconsistent timestamp: %v", err)
	}
	later := episode.Descriptor.CreatedAt.Add(time.Hour)
	episode.ReviewedAt = &later
	if _, err := encodeStore([]Episode{episode}); err != nil {
		t.Fatalf("valid reviewed control: %v", err)
	}
	records := make([]Episode, MaxStoreRecords+1)
	if _, err := encodeStore(records); !errors.Is(err, ErrStoreCapacity) {
		t.Fatalf("record cap: %v", err)
	}
	if _, err := decodeStore(bytes.Repeat([]byte(" "), MaxStoreBytes+1)); !errors.Is(err, ErrStoreCorrupt) {
		t.Fatalf("byte cap: %v", err)
	}
}
