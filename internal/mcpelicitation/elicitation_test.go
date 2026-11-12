package mcpelicitation

import (
	"encoding/json"
	"strings"
	"testing"
)

func formParams(schema string) json.RawMessage {
	return json.RawMessage(`{"threadId":"thread-fixture","turnId":"turn-fixture","serverName":"fixture-server","mode":"form","message":"Synthetic form","requestedSchema":` + schema + `}`)
}

func parseForm(t *testing.T, schema string) Parsed {
	t.Helper()
	p, err := ParseParams(formParams(schema))
	if err != nil || p.Request.UnsupportedReason != "" {
		t.Fatalf("supported fixture rejected: err=%v unsupported=%t", err, p.Request.UnsupportedReason != "")
	}
	return p
}

func TestParseCanonicalFieldsAndRouting(t *testing.T) {
	p := parseForm(t, `{"type":"object","required":["name","count"],"properties":{
		"name":{"type":"string","title":"Name","description":"Fixture","minLength":1,"maxLength":12,"default":"sample"},
		"enabled":{"type":"boolean","default":false},
		"count":{"type":"integer","minimum":0,"maximum":10,"default":2},
		"ratio":{"type":"number","minimum":0.1},
		"choice":{"type":"string","enum":["a","b"],"enumNames":["Alpha","Beta"]},
		"many":{"type":"array","items":{"type":"string","oneOf":[{"const":"a","title":"Alpha"},{"const":"b","title":"Beta"}]},"minItems":1,"maxItems":2,"uniqueItems":true,"default":["a"]}
	}}`)
	if p.ThreadID != "thread-fixture" || p.TurnID != "turn-fixture" || p.Request.ServerName != "fixture-server" || p.Request.Mode != "form" {
		t.Fatal("routing or request metadata not retained")
	}
	byName := make(map[string]Field)
	for _, field := range p.Request.Fields {
		byName[field.Name] = field
	}
	name, count, enabled, many := byName["name"], byName["count"], byName["enabled"], byName["many"]
	if !name.Required || name.Title != "Name" || name.Description != "Fixture" || name.DefaultText == nil || *name.DefaultText != "sample" || *name.MinLength != 1 || *name.MaxLength != 12 {
		t.Fatal("string field metadata lost")
	}
	if !count.Required || count.DefaultText == nil || *count.DefaultText != "2" || *count.Minimum != 0 || *count.Maximum != 10 || enabled.DefaultBool == nil || *enabled.DefaultBool {
		t.Fatal("numeric or false boolean default lost")
	}
	if many.Type != "array" || many.DefaultText == nil || *many.DefaultText != `["a"]` || len(many.Options) != 2 || many.OptionLabels[1] != "Beta" || *many.MinItems != 1 || *many.MaxItems != 2 {
		t.Fatal("multiple-choice metadata lost")
	}
	encoded, err := json.Marshal(p.Request)
	if err != nil || !strings.Contains(string(encoded), `"server_name"`) || !strings.Contains(string(encoded), `"default_bool":false`) || strings.Contains(string(encoded), "requestedSchema") || strings.Contains(string(encoded), "thread-fixture") {
		t.Fatal("display contract leaked routing/schema or lost snake_case fields")
	}
}

func TestOpenAIFormAndOptionalTurn(t *testing.T) {
	raw := strings.ReplaceAll(string(formParams(`{"type":"object","properties":{}}`)), `"mode":"form"`, `"mode":"openai/form"`)
	raw = strings.ReplaceAll(raw, `"turnId":"turn-fixture",`, "")
	p, err := ParseParams(json.RawMessage(raw))
	if err != nil || p.TurnID != "" || p.Request.Mode != "openai/form" || p.Request.UnsupportedReason != "" || p.ValidateResponse("accept", json.RawMessage(`{}`)) != nil {
		t.Fatal("extended form or empty supported object not accepted")
	}
}

func TestInstalledProtocolNullableMetadataAndTitledArray(t *testing.T) {
	p := parseForm(t, `{"type":"object","$schema":null,"required":null,"properties":{
		"text":{"type":"string","title":null,"description":null,"default":null,"format":null,"minLength":null,"maxLength":null},
		"number":{"type":"number","minimum":null,"maximum":null,"default":null},
		"flag":{"type":"boolean","default":null},
		"choice":{"type":"string","enum":["a","b"],"enumNames":null,"default":null},
		"many":{"type":"array","items":{"anyOf":[{"const":"a","title":"Alpha"},{"const":"b","title":"Beta"}]},"minItems":null,"maxItems":null,"default":["a"]}
	}}`)
	if p.ValidateResponse("accept", json.RawMessage(`{"text":"fixture","number":2,"flag":false,"choice":"a","many":["a","b"]}`)) != nil {
		t.Fatal("installed nullable metadata or titled array rejected")
	}
	for _, field := range p.Request.Fields {
		if field.Name == "text" && (field.DefaultText != nil || field.MinLength != nil || field.MaxLength != nil) {
			t.Fatal("null metadata became a constraint/default")
		}
		if field.Name == "many" && (len(field.OptionLabels) != 2 || field.OptionLabels[0] != "Alpha") {
			t.Fatal("titled array labels lost")
		}
	}
	legacy := strings.Replace(string(formParams(`{"type":"object","properties":{}}`)), `"mode":"form"`, `"mode":"openaiForm"`, 1)
	p, err := ParseParams(json.RawMessage(legacy))
	if err != nil || p.Request.Mode != "openai/form" || p.Request.UnsupportedReason != "" {
		t.Fatal("legacy extended-form alias not normalized")
	}
}

func TestUserVerificationNeverManufacturesProof(t *testing.T) {
	raw := `{"threadId":"thread-fixture","turnId":null,"serverName":"fixture","mode":"openai/userVerification","title":"Confirm this fixture","description":"Device proof is required","challenge":"private-synthetic-challenge"}`
	p, err := ParseParams(json.RawMessage(raw))
	if err != nil || p.Request.UnsupportedReason != UnsupportedMode || p.Request.Message != "Confirm this fixture\n\nDevice proof is required" || p.TurnID != "" {
		t.Fatal("user verification not visibly unsupported with bounded explanation")
	}
	encoded, _ := json.Marshal(p.Request)
	if strings.Contains(string(encoded), "private-synthetic-challenge") || p.ValidateResponse("accept", json.RawMessage(`{"proof":"invented"}`)) == nil || p.ValidateResponse("decline", nil) != nil || p.ValidateResponse("cancel", nil) != nil {
		t.Fatal("user verification challenge/proof or decline boundary failed")
	}
	p, err = ParseParams(json.RawMessage(`{"threadId":"thread-fixture","serverName":"fixture","mode":"future-mode"}`))
	if err != nil || p.Request.UnsupportedReason != UnsupportedMode || p.Request.Message == "" {
		t.Fatal("message-free unknown mode vanished")
	}
}

func TestUnsupportedSchemaRemainsVisibleAndDeclinable(t *testing.T) {
	for name, schema := range map[string]string{
		"nested":                             `{"type":"object","properties":{"x":{"type":"object","properties":{}}}}`,
		"unknown constraint":                 `{"type":"object","properties":{"x":{"type":"string","pattern":"x"}}}`,
		"conditional":                        `{"type":"object","properties":{},"if":{"properties":{}},"then":{"required":["x"]}}`,
		"missing required property":          `{"type":"object","properties":{},"required":["missing"]}`,
		"duplicate required":                 `{"type":"object","properties":{"x":{"type":"string"}},"required":["x","x"]}`,
		"unsupported format":                 `{"type":"object","properties":{"x":{"type":"string","format":"password"}}}`,
		"typed coercion":                     `{"type":"object","properties":{"x":{"type":"integer","minimum":"1"}}}`,
		"enum labels mismatch":               `{"type":"object","properties":{"x":{"type":"string","enum":["a"],"enumNames":[]}}}`,
		"duplicate enum":                     `{"type":"object","properties":{"x":{"type":"string","enum":["a","a"]}}}`,
		"unrepresentable numeric constraint": `{"type":"object","properties":{"x":{"type":"number","minimum":9007199254740993}}}`,
		"default outside schema":             `{"type":"object","properties":{"x":{"type":"string","enum":["a"],"default":"b"}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			p, err := ParseParams(formParams(schema))
			if err != nil || p.Request.UnsupportedReason != UnsupportedSchema || p.Request.Message != "Synthetic form" || len(p.Request.Fields) != 0 {
				t.Fatal("unsupported form disappeared or exposed partial fields")
			}
			if p.ValidateResponse("accept", json.RawMessage(`{}`)) == nil || p.ValidateResponse("decline", nil) != nil || p.ValidateResponse("cancel", json.RawMessage(`null`)) != nil {
				t.Fatal("unsupported form accept/decline controls failed")
			}
		})
	}
}

func TestParseBounds(t *testing.T) {
	properties := make(map[string]any)
	for index := 0; index < MaxFields+1; index++ {
		properties[string(rune('a'+index))] = map[string]any{"type": "string"}
	}
	schema, _ := json.Marshal(map[string]any{"type": "object", "properties": properties})
	p, err := ParseParams(formParams(string(schema)))
	if err != nil || p.Request.UnsupportedReason == "" {
		t.Fatal("excess fields accepted")
	}
	delete(properties, string(rune('a'+MaxFields)))
	schema, _ = json.Marshal(map[string]any{"type": "object", "properties": properties})
	parseForm(t, string(schema))
	choices := make([]string, MaxChoices+1)
	for index := range choices {
		choices[index] = strings.Repeat("x", index+1)
	}
	choiceSchema := func(values []string) string {
		schema, _ := json.Marshal(map[string]any{"type": "object", "properties": map[string]any{"x": map[string]any{"type": "string", "enum": values}}})
		return string(schema)
	}
	p, err = ParseParams(formParams(choiceSchema(choices)))
	if err != nil || p.Request.UnsupportedReason == "" {
		t.Fatal("excess choices accepted")
	}
	parseForm(t, choiceSchema(choices[:MaxChoices]))
	aggregateSchema, _ := json.Marshal(map[string]any{"type": "object", "properties": map[string]any{
		"a": map[string]any{"type": "string", "enum": choices[:33]}, "b": map[string]any{"type": "string", "enum": choices[:33]},
	}})
	p, err = ParseParams(formParams(string(aggregateSchema)))
	if err != nil || p.Request.UnsupportedReason == "" {
		t.Fatal("aggregate choice budget bypassed")
	}
	minimal := `{"type":"object","properties":{}}`
	exact := strings.Replace(minimal, `{}`, `{`+strings.Repeat(" ", MaxSchemaBytes-len(minimal))+`}`, 1)
	parseForm(t, exact)
	// Add one space at the outer opening to cross exactly the schema limit.
	p, err = ParseParams(formParams("{ " + exact[1:]))
	if err != nil || p.Request.UnsupportedReason == "" {
		t.Fatal("excess schema accepted")
	}
	if _, err := ParseParams(json.RawMessage(strings.Repeat(" ", MaxParamsBytes+1))); err == nil {
		t.Fatal("excess params accepted")
	}
}

func TestDuplicateKeysAndMalformedEnvelopesRejected(t *testing.T) {
	for _, raw := range []string{
		`{"threadId":"one","threadId":"two"}`,
		string(formParams(`{"type":"object","properties":{"x":{"type":"string","type":"boolean"}}}`)),
		`[]`, `null`, `{}`, string(formParams(`{"type":"object","properties":{}}`)) + ` {}`,
		strings.Replace(string(formParams(`{"type":"object","properties":{}}`)), `"thread-fixture"`, `""`, 1),
	} {
		if _, err := ParseParams(json.RawMessage(raw)); err != ErrInvalidParams {
			t.Fatal("malformed envelope accepted or raw error leaked")
		}
	}
}

func TestResponseRequiredTypeEnumAndExtraControls(t *testing.T) {
	p := parseForm(t, `{"type":"object","required":["text","flag","integer","number","many"],"properties":{
		"text":{"type":"string","enum":["é","ok"],"minLength":1,"maxLength":2},
		"flag":{"type":"boolean"},"integer":{"type":"integer","minimum":1,"maximum":3},
		"number":{"type":"number","minimum":0.1,"maximum":1},
		"many":{"type":"array","items":{"type":"string","enum":["a","b"]},"minItems":1,"maxItems":2,"uniqueItems":true}
	}}`)
	good := `{"text":"é","flag":false,"integer":2,"number":0.1,"many":["a","b"]}`
	if p.ValidateResponse("accept", json.RawMessage(good)) != nil {
		t.Fatal("known valid typed response rejected")
	}
	for name, content := range map[string]string{
		"missing required":     strings.Replace(good, `"flag":false,`, "", 1),
		"coerced bool":         strings.Replace(good, `false`, `"false"`, 1),
		"coerced integer":      strings.Replace(good, `"integer":2`, `"integer":"2"`, 1),
		"fraction":             strings.Replace(good, `"integer":2`, `"integer":2.5`, 1),
		"large fraction exact": strings.Replace(good, `"integer":2`, `"integer":9007199254740993.5`, 1),
		"below minimum":        strings.Replace(good, `"number":0.1`, `"number":0.09`, 1),
		"above maximum":        strings.Replace(good, `"integer":2`, `"integer":4`, 1),
		"enum":                 strings.Replace(good, `"é"`, `"no"`, 1),
		"array enum":           strings.Replace(good, `["a","b"]`, `["c"]`, 1),
		"array duplicate":      strings.Replace(good, `["a","b"]`, `["a","a"]`, 1),
		"array minimum":        strings.Replace(good, `["a","b"]`, `[]`, 1),
		"null":                 strings.Replace(good, `false`, `null`, 1),
		"extra":                strings.Replace(good, `{"text"`, `{"extra":"not requested","text"`, 1),
		"duplicate":            strings.Replace(good, `{"text"`, `{"flag":true,"text"`, 1),
		"null object":          `null`, "array object": `[]`, "trailing": good + `true`,
	} {
		t.Run(name, func(t *testing.T) {
			if p.ValidateResponse("accept", json.RawMessage(content)) != ErrInvalidResponse {
				t.Fatal("invalid response accepted or raw error leaked")
			}
		})
	}
	if p.ValidateResponse("decline", json.RawMessage(good)) == nil || p.ValidateResponse("cancel", json.RawMessage(good)) == nil || p.ValidateResponse("approve", json.RawMessage(good)) == nil {
		t.Fatal("non-protocol response accepted")
	}
}

func TestOptionalAnswersAreNotCoercedOrFilled(t *testing.T) {
	p := parseForm(t, `{"type":"object","properties":{"optional":{"type":"string","default":"fixture"}}}`)
	if p.ValidateResponse("accept", json.RawMessage(`{}`)) != nil || p.ValidateResponse("accept", json.RawMessage(`{"optional":null}`)) == nil {
		t.Fatal("optional omission and null conflated")
	}
	if p.ValidateResponse("accept", json.RawMessage(strings.Repeat(" ", MaxContentBytes+1))) == nil {
		t.Fatal("unbounded content accepted")
	}
}

func TestIntegerPrecisionAndUnicodeLength(t *testing.T) {
	p := parseForm(t, `{"type":"object","required":["i","s"],"properties":{"i":{"type":"integer"},"s":{"type":"string","minLength":1,"maxLength":1}}}`)
	for _, valid := range []string{`{"i":9007199254740993,"s":"é"}`, `{"i":2.0,"s":"😀"}`, `{"i":2e1,"s":"x"}`} {
		if p.ValidateResponse("accept", json.RawMessage(valid)) != nil {
			t.Fatal("exact integer or Unicode code point length lost")
		}
	}
	for _, invalid := range []string{`{"i":9007199254740993.5,"s":"x"}`, `{"i":2,"s":"xx"}`, `{"i":1e999999999,"s":"x"}`} {
		if p.ValidateResponse("accept", json.RawMessage(invalid)) == nil {
			t.Fatal("precision or numeric bound bypass")
		}
	}
}

func TestURLAcknowledgmentAndUnknownMode(t *testing.T) {
	valid := `{"threadId":"thread-fixture","serverName":"fixture","mode":"url","message":"Synthetic URL flow","url":"https://example.invalid/flow","elicitationId":"elicitation-fixture"}`
	p, err := ParseParams(json.RawMessage(valid))
	if err != nil || p.Request.UnsupportedReason != "" || p.ValidateResponse("accept", json.RawMessage(`null`)) != nil || p.ValidateResponse("accept", json.RawMessage(`{}`)) == nil {
		t.Fatal("URL acknowledgment shape incorrect")
	}
	for _, target := range []string{"file:///tmp/fixture", "javascript:fixture()", "https://user:password@example.invalid/"} {
		raw := strings.Replace(valid, "https://example.invalid/flow", target, 1)
		p, err := ParseParams(json.RawMessage(raw))
		if err != nil || p.Request.UnsupportedReason != UnsupportedURL || p.Request.URL != "" || p.ValidateResponse("accept", nil) == nil || p.ValidateResponse("decline", nil) != nil {
			t.Fatal("unsupported URL not visible and blocked")
		}
	}
	p, err = ParseParams(json.RawMessage(strings.Replace(valid, `"mode":"url"`, `"mode":"future"`, 1)))
	if err != nil || p.Request.UnsupportedReason != UnsupportedMode || p.ValidateResponse("accept", nil) == nil {
		t.Fatal("unknown mode not visible and blocked")
	}
}

func TestSupportedFormatsEnforced(t *testing.T) {
	for _, fixture := range []struct{ format, good, bad string }{
		{"email", "fixture@example.invalid", "not an address"},
		{"uri", "https://example.invalid/path", "relative/path"},
		{"date", "2026-11-10", "2026-02-30"},
		{"date-time", "2026-11-10T12:00:00Z", "yesterday"},
	} {
		t.Run(fixture.format, func(t *testing.T) {
			p := parseForm(t, `{"type":"object","properties":{"x":{"type":"string","format":"`+fixture.format+`"}}}`)
			good, _ := json.Marshal(map[string]string{"x": fixture.good})
			bad, _ := json.Marshal(map[string]string{"x": fixture.bad})
			if p.ValidateResponse("accept", good) != nil || p.ValidateResponse("accept", bad) == nil {
				t.Fatal("format opposition failed")
			}
		})
	}
}
