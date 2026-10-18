package main

import (
	"encoding/json"
	"net/http"
	"os"
	"reflect"
	"testing"

	"github.com/CommandemAI/commandem/internal/activity"
	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/support"
)

func TestProjectNewsContractIsActivitySubset(t *testing.T) {
	source := jsonFields(reflect.TypeOf(activity.Event{}))
	projection := jsonFields(reflect.TypeOf(contract.ProjectNewsEvent{}))
	for name, field := range projection {
		original, exists := source[name]
		if !exists || field.tag != original.tag || field.kind != original.kind {
			t.Errorf("news field %q drifted from source", name)
		}
	}
	for _, private := range []string{"detail", "comments"} {
		if _, exposed := projection[private]; exposed {
			t.Errorf("private field %q exposed", private)
		}
	}
}

func TestProjectNewsActualHandlerConformsToGeneratedSchema(t *testing.T) {
	s := newsFixture(t, "schema-news-target")
	check := func(payload string, wBody []byte) map[string]any {
		t.Helper()
		schema, err := os.ReadFile("../../contract/schema/" + payload + ".v1.json")
		if err != nil {
			t.Fatal(err)
		}
		var instance map[string]any
		if err := json.Unmarshal(wBody, &instance); err != nil {
			t.Fatal(err)
		}
		if err := validateAgainstContractSchema(instance, schema); err != nil {
			t.Fatal(err)
		}
		delete(instance, "project")
		if err := validateAgainstContractSchema(instance, schema); err == nil {
			t.Fatal("schema validator accepted missing required project")
		}
		return instance
	}
	w := webReq(t, s, http.MethodGet, "/api/project/news?name=schema-news-target", "test-web-token", "")
	if w.Code != 200 {
		t.Fatalf("success status=%d", w.Code)
	}
	instance := check("project_news", w.Body.Bytes())
	instance["project"], instance["count"] = "schema-news-target", "wrong-type"
	schema, _ := os.ReadFile("../../contract/schema/project_news.v1.json")
	if err := validateAgainstContractSchema(instance, schema); err == nil {
		t.Fatal("schema validator accepted wrong count type")
	}
	if err := os.WriteFile(support.Path("history.jsonl"), []byte("{invalid"), 0o600); err != nil {
		t.Fatal(err)
	}
	w = webReq(t, s, http.MethodGet, "/api/project/news?name=schema-news-target", "test-web-token", "")
	if w.Code != 503 {
		t.Fatalf("source refusal status=%d", w.Code)
	}
	check("project_news_unavailable", w.Body.Bytes())
}
