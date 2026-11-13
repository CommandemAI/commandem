package journal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
)

func TestRawEnvelopeRoundTripAndWriterRefusal(t *testing.T) {
	raw := json.RawMessage(`{"v":2,"id":"future-id","type":"future.fact","future_field":{"binding":"synthetic","values":[1,true,"retained"]}}`)
	t.Run("unknown-fields-survive-marshaling", func(t *testing.T) {
		got, err := json.Marshal(Event{V: 2, Raw: raw})
		if err != nil {
			t.Fatal(err)
		}
		var wantCompact, gotCompact bytes.Buffer
		if err = json.Compact(&wantCompact, raw); err != nil {
			t.Fatal(err)
		}
		if err = json.Compact(&gotCompact, got); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(gotCompact.Bytes(), wantCompact.Bytes()) {
			t.Errorf("future raw envelope lost fields during marshal: got %s want %s", got, raw)
		}
	})
	for _, existing := range []bool{false, true} {
		name := "absent-journal"
		if existing {
			name = "existing-journal"
		}
		t.Run(name, func(t *testing.T) {
			j := fixture(t)
			if existing {
				enableFixture(t, j)
				if _, err := j.Append(context.Background(), event(t)); err != nil {
					t.Fatal(err)
				}
			}
			before := contents(t, j.segmentPath())
			e := event(t)
			e.Raw = raw
			_, err := j.Append(context.Background(), e)
			if !errors.Is(err, ErrInvalidEvent) {
				t.Errorf("raw reader envelope admitted to writer: %v", err)
			}
			if after := contents(t, j.segmentPath()); !bytes.Equal(before, after) {
				t.Error("raw refusal changed segment bytes")
			}
			if !existing {
				if _, err = os.Stat(j.Dir); !os.IsNotExist(err) {
					t.Errorf("raw refusal created journal directory: %v", err)
				}
			}
		})
	}
	t.Run("ordinary-envelope-remains-supported", func(t *testing.T) {
		j := enabledFixture(t)
		e := event(t)
		raw, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		var got Event
		if err = json.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
		if got.ID != e.ID || got.Type != e.Type || got.Subject != e.Subject || len(got.Raw) != 0 {
			t.Fatalf("ordinary envelope changed: %+v", got)
		}
		if _, err = j.Append(context.Background(), e); err != nil {
			t.Fatalf("ordinary append refused: %v", err)
		}
	})
}
