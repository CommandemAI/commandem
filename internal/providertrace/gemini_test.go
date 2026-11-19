package providertrace

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/providerparity"
)

func geminiTraceFixture(t *testing.T, body string) (path, cwd, home string) {
	t.Helper()
	cwd, home = t.TempDir(), t.TempDir()
	path = writeGeminiTraceFixture(t, home, cwd, "owned", body)
	return path, cwd, home
}

func writeGeminiTraceFixture(t *testing.T, home, cwd, sessionID, body string) string {
	t.Helper()
	root := filepath.Join(home, ".gemini", "tmp", "fixture")
	path := filepath.Join(root, "chats", "session-fixture.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".project_root"), []byte(cwd), 0o600); err != nil {
		t.Fatal(err)
	}
	header := fmt.Sprintf("{\"sessionId\":%q,\"projectHash\":\"%x\",\"kind\":\"chat\"}\n", sessionID, sha256.Sum256([]byte(cwd)))
	if err := os.WriteFile(path, []byte(header+body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func readGeminiTraceFixture(t *testing.T, body string) Trace {
	t.Helper()
	path, cwd, home := geminiTraceFixture(t, body)
	got, err := ReadGemini(providerparity.Identity{Provider: "gemini", Profile: "work"}, path, "owned", cwd, home)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func geminiSavedMessage(id, kind, rawContent string, calls ...string) string {
	tools := ""
	if len(calls) > 0 {
		tools = `,"toolCalls":[` + strings.Join(calls, ",") + `]`
	}
	return fmt.Sprintf(`{"id":%q,"type":%q,"timestamp":"2026-10-11T10:00:00Z","content":%s%s}`+"\n", id, kind, rawContent, tools)
}

func geminiSavedCall(id, name, rawResult string) string {
	result := ""
	if rawResult != "" {
		result = `,"result":` + rawResult
	}
	return fmt.Sprintf(`{"id":%q,"name":%q,"args":{"command":"fixture input"},"status":"success","timestamp":"2026-10-11T10:00:01Z"%s}`, id, name, result)
}

func geminiSavedResponse(id, name, rawBody string) string {
	return fmt.Sprintf(`{"functionResponse":{"id":%q,"name":%q,"response":%s}}`, id, name, rawBody)
}

func geminiSavedPair(id, output string) string {
	return geminiSavedCall(id, "shell", "["+geminiSavedResponse(id, "shell", fmt.Sprintf(`{"output":%q}`, output))+"]")
}

func geminiPromptAndCall(call string) string {
	return geminiSavedMessage("u1", "user", `"fixture prompt"`) + geminiSavedMessage("a1", "gemini", `"fixture reply"`, call)
}

func TestGeminiSavedResponseHasExactParentAndUnknownExecutionStatus(t *testing.T) {
	body := geminiPromptAndCall(geminiSavedPair("c1", "succeeded despite saved status error"))
	body = strings.Replace(body, `"status":"success"`, `"status":"error"`, 1)
	got := readGeminiTraceFixture(t, body)
	if len(got.Events) != 4 || got.Events[0].Kind != EventPrompt || got.Events[1].Kind != EventAssistant || got.Events[2].Kind != EventTool || got.Events[3].Kind != EventToolResult {
		t.Fatalf("saved messages, call or response lost: %+v", got)
	}
	call, result := got.Events[2], got.Events[3]
	if call.Tool != "shell" || call.CallID != "c1" || !strings.Contains(call.ToolDetail, "fixture input") || result.Text != `{"output":"succeeded despite saved status error"}` || result.CallID != "c1" || result.Tool != "shell" || result.ResultOf != call.Sequence {
		t.Fatalf("saved body or exact correlation changed: %+v", got)
	}
	if call.IsError != nil || result.IsError != nil || call.DurationMS != nil || result.DurationMS != nil || got.Fidelity.Tools != FidelityObserved || got.Fidelity.Results != FidelityDegraded {
		t.Fatalf("archive status or completion timestamp became execution proof: %+v", got)
	}
}

func TestGeminiSavedParallelResponsesSelectExactIDAndNameOnce(t *testing.T) {
	shared := "[" + geminiSavedResponse("c1", "shell", `{"output":"first"}`) + "," + geminiSavedResponse("c2", "read_file", `{"output":"second"}`) + "]"
	body := geminiSavedMessage("u1", "user", `"parallel fixture"`) +
		geminiSavedMessage("a1", "gemini", `"checking"`, geminiSavedCall("c1", "shell", shared), geminiSavedCall("c2", "read_file", shared)) +
		geminiSavedMessage("responses", "user", shared)
	got := readGeminiTraceFixture(t, body)
	if len(got.Events) != 6 || got.Events[2].Kind != EventTool || got.Events[3].Kind != EventTool || got.Events[4].Kind != EventToolResult || got.Events[5].Kind != EventToolResult {
		t.Fatalf("parallel calls, mirrored responses or projection order changed: %+v", got)
	}
	want := map[string]string{"c1": `{"output":"first"}`, "c2": `{"output":"second"}`}
	seen := map[string]int{}
	for _, result := range got.Events[4:] {
		seen[result.CallID]++
		if result.Text != want[result.CallID] || result.ResultOf < 1 || got.Events[result.ResultOf-1].CallID != result.CallID || got.Events[result.ResultOf-1].Tool != result.Tool || result.IsError != nil {
			t.Fatalf("parallel response crossed call identity: %+v", result)
		}
	}
	if seen["c1"] != 1 || seen["c2"] != 1 {
		t.Fatalf("mirrored response-only user parts duplicated results: %+v", seen)
	}
}

func TestGeminiSavedReplacementSnapshotAndRewindDiscardSupersededEvidence(t *testing.T) {
	old := geminiPromptAndCall(geminiSavedPair("old-call", "old body"))
	updated := geminiSavedMessage("a1", "gemini", `"updated reply"`, geminiSavedPair("new-call", "new body"))
	t.Run("replacement preserves insertion position", func(t *testing.T) {
		got := readGeminiTraceFixture(t, old+geminiSavedMessage("u2", "user", `"second prompt"`)+updated)
		if len(got.Events) != 5 || got.Events[1].Text != "updated reply" || got.Events[2].CallID != "new-call" || got.Events[3].Text != `{"output":"new body"}` || got.Events[4].Text != "second prompt" {
			t.Fatalf("replacement duplicated/moved message or retained old call: %+v", got)
		}
		assertGeminiTraceOmits(t, got, "old-call", "old body", "fixture reply")
	})
	t.Run("snapshot replaces entire collection", func(t *testing.T) {
		snapshot := strings.TrimSpace(geminiSavedMessage("u3", "user", `"snapshot prompt"`)) + "," + strings.TrimSpace(geminiSavedMessage("a3", "gemini", `"snapshot reply"`, geminiSavedPair("snapshot-call", "snapshot body")))
		got := readGeminiTraceFixture(t, old+`{"$set":{"messages":[`+snapshot+"]}}\n")
		if len(got.Events) != 4 || got.Events[0].Text != "snapshot prompt" || got.Events[2].CallID != "snapshot-call" || got.Events[3].Text != `{"output":"snapshot body"}` {
			t.Fatalf("snapshot retained replaced collection: %+v", got)
		}
		assertGeminiTraceOmits(t, got, "old-call", "old body", "fixture prompt")
	})
	t.Run("rewind removes target and suffix", func(t *testing.T) {
		tail := geminiSavedMessage("u2", "user", `"rewound prompt"`) + geminiSavedMessage("a2", "gemini", `"rewound reply"`, geminiSavedPair("rewound-call", "rewound body"))
		got := readGeminiTraceFixture(t, old+tail+"{\"$rewindTo\":\"u2\"}\n")
		if len(got.Events) != 4 || got.Events[2].CallID != "old-call" || got.Events[3].Text != `{"output":"old body"}` {
			t.Fatalf("rewind removed preceding evidence or retained suffix: %+v", got)
		}
		assertGeminiTraceOmits(t, got, "rewound-call", "rewound body", "rewound prompt", "rewound reply")
	})
}

func assertGeminiTraceOmits(t *testing.T, trace Trace, forbidden ...string) {
	t.Helper()
	for _, event := range trace.Events {
		for _, text := range forbidden {
			if strings.Contains(event.Text, text) || strings.Contains(event.ToolDetail, text) || event.CallID == text {
				t.Fatalf("superseded archive observation reappeared: %q in %+v", text, event)
			}
		}
	}
}

func TestGeminiSavedAmbiguousOrMissingResponseCannotAcquireCallParent(t *testing.T) {
	valid := geminiSavedPair("c1", "body")
	response := geminiSavedResponse("c1", "shell", `{"output":"body"}`)
	for name, calls := range map[string][]string{
		"wrong response id":              {geminiSavedCall("c1", "shell", "["+geminiSavedResponse("other", "shell", `{"output":"body"}`)+"]")},
		"empty call and result id":       {geminiSavedPair("", "body")},
		"whitespace id":                  {geminiSavedPair(" ", "body")},
		"wrong response name":            {geminiSavedCall("c1", "shell", "["+geminiSavedResponse("c1", "other", `{"output":"body"}`)+"]")},
		"duplicate calls":                {valid, valid},
		"duplicate responses":            {geminiSavedCall("c1", "shell", "["+response+","+response+"]")},
		"competing response name":        {geminiSavedCall("c1", "shell", "["+response+","+geminiSavedResponse("c1", "other", `{"output":"other body"}`)+"]")},
		"competing missing name":         {geminiSavedCall("c1", "shell", "["+response+`,{"functionResponse":{"id":"c1","response":{"output":"other body"}}}]`)},
		"null result":                    {geminiSavedCall("c1", "shell", "null")},
		"missing result":                 {geminiSavedCall("c1", "shell", "")},
		"empty result parts":             {geminiSavedCall("c1", "shell", "[]")},
		"null response body":             {geminiSavedCall("c1", "shell", "["+geminiSavedResponse("c1", "shell", "null")+"]")},
		"unsupported raw result":         {geminiSavedCall("c1", "shell", `{"output":"body"}`)},
		"missing name collision":         {valid, `{"id":"c1","args":{},"result":null}`},
		"duplicate call id property":     {strings.Replace(valid, `"id":"c1"`, `"id":"other","id":"c1"`, 1)},
		"duplicate call name property":   {strings.Replace(valid, `"name":"shell"`, `"name":"other","name":"shell"`, 1)},
		"duplicate response id property": {geminiSavedCall("c1", "shell", "["+strings.Replace(response, `"id":"c1"`, `"id":"other","id":"c1"`, 1)+"]")},
		"unsupported response sibling":   {geminiSavedCall("c1", "shell", "["+response+`,{"inlineData":{"mimeType":"image/png","data":"synthetic"}}]`)},
		"malformed call collision":       {valid, `{"id":42,"name":"shell","args":{},"result":null}`},
	} {
		t.Run(name, func(t *testing.T) {
			body := geminiSavedMessage("u1", "user", `"fixture prompt"`) + geminiSavedMessage("a1", "gemini", `"checking"`, calls...)
			got := readGeminiTraceFixture(t, body)
			for _, event := range got.Events {
				if event.ResultOf != 0 || event.IsError != nil || event.DurationMS != nil {
					t.Fatalf("ambiguous/missing evidence became a paired outcome: %+v", got)
				}
			}
			if len(got.Gaps) == 0 {
				t.Fatalf("ambiguous/missing evidence had no gap: %+v", got)
			}
		})
	}
	t.Run("same id in distinct messages", func(t *testing.T) {
		got := readGeminiTraceFixture(t, geminiPromptAndCall(valid)+geminiSavedMessage("a2", "gemini", `"second call"`, valid))
		for _, event := range got.Events {
			if event.ResultOf != 0 {
				t.Fatalf("call id reused across distinct messages was treated as unique: %+v", got)
			}
		}
	})
}

func TestGeminiSavedCaseVariantSchemaFieldsCannotShadowCanonicalEvidence(t *testing.T) {
	valid := geminiSavedPair("c1", "body")
	response := geminiSavedResponse("c1", "shell", `{"output":"body"}`)
	message := geminiSavedMessage("a1", "gemini", `"checking"`, valid)
	cases := map[string]string{
		"call id":                    geminiSavedMessage("a1", "gemini", `"checking"`, strings.Replace(valid, `"id":"c1"`, `"id":"other","ID":"c1"`, 1)),
		"call name":                  geminiSavedMessage("a1", "gemini", `"checking"`, strings.Replace(valid, `"name":"shell"`, `"name":"other","Name":"shell"`, 1)),
		"function response envelope": geminiSavedMessage("a1", "gemini", `"checking"`, geminiSavedCall("c1", "shell", `[{"functionResponse":{"id":"other","name":"other","response":{"output":"other body"}},"FunctionResponse":{"id":"c1","name":"shell","response":{"output":"body"}}}]`)),
		"response id":                geminiSavedMessage("a1", "gemini", `"checking"`, geminiSavedCall("c1", "shell", "["+strings.Replace(response, `"id":"c1"`, `"id":"other","ID":"c1"`, 1)+"]")),
		"response name":              geminiSavedMessage("a1", "gemini", `"checking"`, geminiSavedCall("c1", "shell", "["+strings.Replace(response, `"name":"shell"`, `"name":"other","Name":"shell"`, 1)+"]")),
		"message tool calls":         strings.Replace(message, `"toolCalls":[`, `"toolCalls":[],"ToolCalls":[`, 1),
		"message type":               strings.Replace(message, `"type":"gemini"`, `"type":"user","Type":"gemini"`, 1),
	}
	for name, shadowed := range cases {
		t.Run(name, func(t *testing.T) {
			got := readGeminiTraceFixture(t, geminiSavedMessage("u1", "user", `"fixture prompt"`)+shadowed)
			for _, event := range got.Events {
				if event.ResultOf != 0 || event.IsError != nil || event.DurationMS != nil {
					t.Fatalf("case-variant schema field acquired a result parent: %+v", got)
				}
			}
			if len(got.Gaps) == 0 {
				t.Fatalf("case-variant unsupported evidence had no gap: %+v", got)
			}
		})
	}
	t.Run("response body keys remain case sensitive data", func(t *testing.T) {
		body := `{"output":"body","Output":"body variant","id":"body id","ID":"body id variant","name":"body name","Name":"body name variant","functionResponse":"body data","FunctionResponse":"body data variant"}`
		got := readGeminiTraceFixture(t, geminiPromptAndCall(geminiSavedCall("c1", "shell", "["+geminiSavedResponse("c1", "shell", body)+"]")))
		if len(got.Events) != 4 || got.Events[3].Text != body || got.Events[3].ResultOf != got.Events[2].Sequence || got.Events[3].IsError != nil || got.Events[3].DurationMS != nil {
			t.Fatalf("opaque response body keys were treated as schema fields: %+v", got)
		}
	})
}

func TestGeminiSavedEmptyStructuredOutputIsObservedWithoutStatus(t *testing.T) {
	for name, response := range map[string]string{"empty output": `{"output":""}`, "structured body": `{"content":[{"type":"text","text":"failed"}],"metadata":{"count":0}}`, "error text": `{"error":"fixture says failed"}`} {
		t.Run(name, func(t *testing.T) {
			call := geminiSavedCall("c1", "shell", "["+geminiSavedResponse("c1", "shell", response)+"]")
			got := readGeminiTraceFixture(t, geminiPromptAndCall(call))
			if len(got.Events) != 4 || got.Events[3].Text != response || got.Events[3].ResultOf != got.Events[2].Sequence || got.Events[3].IsError != nil || got.Events[3].DurationMS != nil {
				t.Fatalf("structured response was lost or interpreted as execution status: %+v", got)
			}
		})
	}
	for _, missing := range []string{"", "null", "[]"} {
		got := readGeminiTraceFixture(t, geminiPromptAndCall(geminiSavedCall("c1", "shell", missing)))
		if len(got.Events) != 3 || got.Fidelity.Results != FidelityUnavailable {
			t.Fatalf("missing result parts became an observed empty body: %+v", got)
		}
	}
}

func TestGeminiSavedOwnerRevalidationRefusesForeignEvidence(t *testing.T) {
	validBody := geminiPromptAndCall(geminiSavedPair("c1", "body"))
	for name, mutate := range map[string]func(path, cwd, home string){
		"changed session metadata": func(path, cwd, home string) { appendGeminiFixtureRecord(t, path, `{"$set":{"sessionId":"foreign"}}`) },
		"changed hash metadata":    func(path, cwd, home string) { appendGeminiFixtureRecord(t, path, `{"$set":{"projectHash":"foreign"}}`) },
		"changed top-level session": func(path, cwd, home string) {
			appendGeminiFixtureRecord(t, path, fmt.Sprintf(`{"sessionId":"foreign","projectHash":"%x"}`, sha256.Sum256([]byte(cwd))))
		},
		"changed project marker": func(path, cwd, home string) {
			if err := os.WriteFile(filepath.Join(home, ".gemini", "tmp", "fixture", ".project_root"), []byte(t.TempDir()), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"inconsistent project markers": func(path, cwd, home string) {
			dir := filepath.Join(home, ".gemini", "history", "fixture")
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, ".project_root"), []byte(t.TempDir()), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"changed kind to subagent": func(path, cwd, home string) { appendGeminiFixtureRecord(t, path, `{"$set":{"kind":"subagent"}}`) },
	} {
		t.Run(name, func(t *testing.T) {
			path, cwd, home := geminiTraceFixture(t, validBody)
			mutate(path, cwd, home)
			got, err := ReadGemini(providerparity.Identity{Provider: "gemini", Profile: "work"}, path, "owned", cwd, home)
			if err == nil || len(got.Events) != 0 {
				t.Fatalf("changed declared owner exposed partial evidence: %+v err=%v", got, err)
			}
		})
	}
	path, cwd, home := geminiTraceFixture(t, validBody)
	for _, identity := range []providerparity.Identity{{Provider: "codex", Profile: "work"}, {Provider: "gemini"}} {
		if _, err := ReadGemini(identity, path, "owned", cwd, home); err == nil {
			t.Fatalf("wrong provider/Profile accepted: %+v", identity)
		}
	}
	for name, args := range map[string][3]string{"foreign session": {"foreign", cwd, home}, "foreign project": {"owned", t.TempDir(), home}, "foreign Profile root": {"owned", cwd, t.TempDir()}} {
		t.Run(name, func(t *testing.T) {
			if got, err := ReadGemini(providerparity.Identity{Provider: "gemini", Profile: "work"}, path, args[0], args[1], args[2]); err == nil || len(got.Events) != 0 {
				t.Fatalf("foreign ownership accepted: %+v err=%v", got, err)
			}
		})
	}
}

func appendGeminiFixtureRecord(t *testing.T, path, record string) {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(body, []byte(record+"\n")...), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestGeminiSavedSameSessionIDStaysInsideSelectedProfile(t *testing.T) {
	cwd, firstHome, secondHome := t.TempDir(), t.TempDir(), t.TempDir()
	first := writeGeminiTraceFixture(t, firstHome, cwd, "same-id", geminiPromptAndCall(geminiSavedPair("c1", "first Profile")))
	second := writeGeminiTraceFixture(t, secondHome, cwd, "same-id", geminiPromptAndCall(geminiSavedPair("c1", "second Profile")))
	t.Setenv("GEMINI_CLI_HOME", secondHome)
	for _, fixture := range []struct{ path, home, profile, output string }{{first, firstHome, "default", "first Profile"}, {second, secondHome, "work", "second Profile"}} {
		got, err := ReadGemini(providerparity.Identity{Provider: "gemini", Profile: fixture.profile}, fixture.path, "same-id", cwd, fixture.home)
		if err != nil || len(got.Events) != 4 || got.Identity.Profile != fixture.profile || got.Events[3].Text != fmt.Sprintf(`{"output":%q}`, fixture.output) {
			t.Fatalf("native id or inherited environment crossed Profile: %+v err=%v", got, err)
		}
	}
}

func TestGeminiSavedLegacyMessagesRemainCompatibleWithoutHashCertification(t *testing.T) {
	path, cwd, home := geminiTraceFixture(t, "")
	body := `{"sessionId":"owned","kind":"chat","messages":[{"id":"u1","type":"user","content":"legacy prompt"},{"id":"a1","type":"model","content":[{"text":"legacy reply"}]}]}`
	jsonPath := strings.TrimSuffix(path, "l")
	if err := os.WriteFile(jsonPath, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := ReadGemini(providerparity.Identity{Provider: "gemini", Profile: "work"}, jsonPath, "owned", cwd, home)
	if err != nil || len(got.Events) != 2 || got.Events[0].Text != "legacy prompt" || got.Events[1].Text != "legacy reply" || got.Fidelity.Tools != FidelityUnavailable || got.Fidelity.Results != FidelityUnavailable {
		t.Fatalf("legacy marker-owned message compatibility changed: %+v err=%v", got, err)
	}
	foundHashGap := false
	for _, gap := range got.Gaps {
		if strings.Contains(strings.ToLower(gap.Reason), "hash") {
			foundHashGap = true
		}
	}
	if !foundHashGap {
		t.Fatalf("legacy archive without projectHash was silently certified: %+v", got.Gaps)
	}
}

func TestGeminiSavedBoundsAndMalformedEvidenceDegradeAndWithholdJoins(t *testing.T) {
	valid := geminiPromptAndCall(geminiSavedPair("c1", "body"))
	var tooMany strings.Builder
	tooMany.WriteString(valid)
	for i := 0; i < 2001; i++ {
		tooMany.WriteString(geminiSavedMessage(fmt.Sprintf("tail-%d", i), "gemini", `"tail"`))
	}
	for name, body := range map[string]string{
		"bytes":               valid + strings.Repeat(" \n", 8*1024*1024/2),
		"line":                valid + geminiSavedMessage("long", "gemini", fmt.Sprintf("%q", strings.Repeat("x", 1024*1024+1))),
		"messages":            tooMany.String(),
		"text":                geminiPromptAndCall(geminiSavedPair("c1", strings.Repeat("x", 8001))),
		"malformed":           valid + "{broken}\n",
		"timestamp":           strings.Replace(valid, `"timestamp":"2026-10-11T10:00:01Z"`, `"timestamp":"invalid"`, 1),
		"unsupported content": strings.Replace(valid, `"content":"fixture reply"`, `"content":[{"inlineData":{"mimeType":"image/png","data":"synthetic"}}]`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			got := readGeminiTraceFixture(t, body)
			if got.Fidelity.Messages != FidelityDegraded || got.Fidelity.Tools != FidelityDegraded || len(got.Events) > 2000 || len(got.Gaps) == 0 {
				t.Fatalf("bounded or malformed evidence was presented as complete: %+v", got.Fidelity)
			}
			for _, event := range got.Events {
				if event.ResultOf != 0 || event.IsError != nil || event.DurationMS != nil || len([]rune(event.Text)) > 8100 || len([]rune(event.ToolDetail)) > 8100 {
					t.Fatalf("bounded/malformed evidence established a join or escaped text cap: %+v", event)
				}
			}
		})
	}
}
