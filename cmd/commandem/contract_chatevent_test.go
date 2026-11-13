package main

// TestChatEventMirrorsAgentsType is the drift guard for contract.ChatEvent
// (see internal/contract/chat.go's doc comment for why it's a MIRROR of
// agents.ChatEvent rather than a type alias -- agents.ChatEvent lives in a
// package internal/contract deliberately does not import). It asserts
// field-for-field parity -- JSON name, full tag (so an omitempty drift is
// caught too), and underlying kind -- in BOTH directions via reflection,
// so an added/removed/renamed/retyped field on either side fails here
// instead of silently drifting. This runs from cmd/commandem because it's
// the first package that already imports both internal/agents and
// internal/contract.
import (
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/contract"
)

func TestChatEventMirrorsAgentsType(t *testing.T) {
	agentsFields := jsonFields(reflect.TypeOf(agents.ChatEvent{}))
	contractFields := jsonFields(reflect.TypeOf(contract.ChatEvent{}))

	for name, af := range agentsFields {
		cf, ok := contractFields[name]
		if !ok {
			t.Errorf("agents.ChatEvent field %s (json %q) has no contract.ChatEvent counterpart -- add it to internal/contract/chat.go", af.goName, name)
			continue
		}
		if af.tag != cf.tag {
			t.Errorf("json tag for %q: agents.ChatEvent.%s has %q, contract.ChatEvent.%s has %q",
				name, af.goName, af.tag, cf.goName, cf.tag)
		}
		if af.kind != cf.kind {
			t.Errorf("kind for %q: agents.ChatEvent.%s is %s, contract.ChatEvent.%s is %s",
				name, af.goName, af.kind, cf.goName, cf.kind)
		}
	}
	for name, cf := range contractFields {
		if _, ok := agentsFields[name]; !ok {
			t.Errorf("contract.ChatEvent field %s (json %q) has no agents.ChatEvent counterpart -- it describes a shape agents.ChatEvent doesn't have", cf.goName, name)
		}
	}
}

// A top-level pointer-kind comparison cannot catch drift inside an optional
// payload. Keep the privacy decision's small, content-free wire shape exact.
func TestChatEventPrivacyMirrorsAgentsType(t *testing.T) {
	want := map[string]jsonField{
		"kind":         {tag: "kind", kind: reflect.String},
		"phase":        {tag: "phase", kind: reflect.String},
		"audit_failed": {tag: "audit_failed", kind: reflect.Bool},
		// Additive, content-free (privacy guardrail redesign).
		"occurrence_id": {tag: "occurrence_id,omitempty", kind: reflect.String},
		"ackable":       {tag: "ackable,omitempty", kind: reflect.Bool},
		"categories":    {tag: "categories,omitempty", kind: reflect.Slice},
		// Why it was refused, so a card that cannot be answered can say so.
		"rule_id":     {tag: "rule_id,omitempty", kind: reflect.String},
		"rule_source": {tag: "rule_source,omitempty", kind: reflect.String},
		"authorship":  {tag: "authorship,omitempty", kind: reflect.String},
		"cause":       {tag: "cause,omitempty", kind: reflect.String},
	}
	for _, typ := range []reflect.Type{reflect.TypeOf(agents.ChatEvent{}), reflect.TypeOf(contract.ChatEvent{})} {
		field, ok := typ.FieldByName("Privacy")
		if !ok {
			t.Errorf("%s is missing its optional privacy payload", typ)
			continue
		}
		if field.Tag.Get("json") != "privacy,omitempty" || field.Type.Kind() != reflect.Pointer || field.Type.Elem().Kind() != reflect.Struct {
			t.Errorf("%s.Privacy must be an optional privacy,omitempty struct pointer", typ)
			continue
		}
		got := jsonFields(field.Type.Elem())
		if len(got) != len(want) {
			t.Errorf("%s.Privacy has %d JSON fields, want exactly %d", typ, len(got), len(want))
		}
		for name, expected := range want {
			actual, exists := got[name]
			if !exists || actual.tag != expected.tag || actual.kind != expected.kind {
				t.Errorf("%s.Privacy[%q] = %+v, want tag %q / kind %s", typ, name, actual, expected.tag, expected.kind)
			}
		}
	}
}

type jsonField struct {
	goName string
	tag    string
	kind   reflect.Kind
}

// jsonFields maps JSON field name -> {goName, tag, kind} for every
// EXPORTED, json-tagged field of t. Pointer kinds normalize to their
// element's kind (reflect.Pointer alone can't distinguish *bool from
// *int). A named string type (e.g. agents.ContinuityReason) and plain
// string both report reflect.String via Kind() -- Kind() reflects the
// underlying representation, not the named type -- which is exactly why
// kind (not exact reflect.Type) is the right comparison for a mirror that
// deliberately uses plain string where the original uses a named type
// (see contract.ChatEvent's doc comment).
func jsonFields(t reflect.Type) map[string]jsonField {
	out := map[string]jsonField{}
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.PkgPath != "" {
			continue // unexported (agents.ChatEvent.thinkingBlock)
		}
		tag := f.Tag.Get("json")
		parts := strings.Split(tag, ",")
		name := parts[0]
		if name == "" || name == "-" {
			continue
		}
		kind := f.Type.Kind()
		if kind == reflect.Pointer {
			kind = f.Type.Elem().Kind()
		}
		out[name] = jsonField{goName: f.Name, tag: tag, kind: kind}
	}
	return out
}

func TestChatEventPrivacyOverrideMirrorsAgentsType(t *testing.T) {
	want := map[string]jsonField{
		"occurrence_id":  {tag: "occurrence_id", kind: reflect.String},
		"route":          {tag: "route", kind: reflect.String},
		"classification": {tag: "classification", kind: reflect.String},
		"phase":          {tag: "phase", kind: reflect.String},
		"message_ids":    {tag: "message_ids,omitempty", kind: reflect.Slice},
	}
	for _, typ := range []reflect.Type{reflect.TypeOf(agents.ChatPrivacyOverride{}), reflect.TypeOf(contract.ChatPrivacyOverride{})} {
		got := jsonFields(typ)
		if len(got) != len(want) {
			t.Errorf("%s unexpected disclosure fields", typ)
		}
		for key, value := range want {
			if actual := got[key]; actual.tag != value.tag || actual.kind != value.kind {
				t.Errorf("%s field %s drifted", typ, key)
			}
		}
	}
}
