package providertrace

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/providerparity"
)

const traceCall = `{"type":"response_item","payload":{"type":"function_call","call_id":"c","name":"shell","arguments":"{\"cmd\":\"fixture\"}"}}` + "\n"
const traceOutput = `{"type":"response_item","payload":{"type":"function_call_output","call_id":"c","output":"body says succeeded but status unknown"}}` + "\n"

func codexTraceFixture(t *testing.T, body string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "rollout.jsonl")
	if err := os.WriteFile(path, []byte(fmt.Sprintf(`{"type":"session_meta","payload":{"id":"s","cwd":%q}}`+"\n", dir)+body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path, dir
}

func readCodexFixture(t *testing.T, body string) Trace {
	t.Helper()
	path, dir := codexTraceFixture(t, body)
	got, err := ReadCodex(providerparity.Identity{Provider: "codex", Profile: "work"}, path, "s", dir)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestCodexArchiveUniquePairDoesNotInferStatus(t *testing.T) {
	got := readCodexFixture(t, traceCall+traceOutput)
	if len(got.Events) != 2 || got.Events[1].ResultOf != 1 || got.Events[1].IsError != nil || got.Events[1].DurationMS != nil || got.Fidelity.Tools != FidelityObserved || got.Fidelity.Results != FidelityDegraded {
		t.Fatalf("trace=%+v", got)
	}
}

func TestCodexArchiveAmbiguousOrMissingEvidenceCannotPair(t *testing.T) {
	for name, body := range map[string]string{
		"orphan":                     traceOutput,
		"duplicate call":             traceCall + traceCall + traceOutput,
		"duplicate output":           traceCall + traceOutput + traceOutput,
		"backward":                   traceOutput + traceCall,
		"empty id":                   strings.ReplaceAll(traceCall+traceOutput, `"call_id":"c"`, `"call_id":""`),
		"wrong id":                   traceCall + strings.ReplaceAll(traceOutput, `"call_id":"c"`, `"call_id":"other"`),
		"second output unsupported":  traceCall + traceOutput + `{"type":"response_item","payload":{"type":"function_call_output","call_id":"c","output":{"unexpected":"body"}}}` + "\n",
		"second call malformed name": traceCall + traceOutput + `{"type":"response_item","payload":{"type":"function_call","call_id":"c"}}` + "\n",
		"unsupported call collision": traceCall + `{"type":"response_item","payload":{"type":"web_search_call","call_id":"c"}}` + "\n" + traceOutput,
		"malformed evidence":         traceCall + "{broken}\n" + traceOutput,
	} {
		t.Run(name, func(t *testing.T) {
			got := readCodexFixture(t, body)
			for _, e := range got.Events {
				if e.ResultOf != 0 || e.IsError != nil {
					t.Fatalf("invented pairing/status: %+v", got)
				}
			}
			if len(got.Gaps) == 0 {
				t.Fatal("missing gap")
			}
		})
	}
	got := readCodexFixture(t, traceCall)
	if len(got.Events) != 1 || got.Fidelity.Results != FidelityUnavailable || got.Events[0].IsError != nil {
		t.Fatalf("missing result=%+v", got)
	}
}

func TestCodexArchiveEmptyBodyIsObservedButNullIsNot(t *testing.T) {
	for _, output := range []string{`""`, `[]`} {
		got := readCodexFixture(t, traceCall+strings.Replace(traceOutput, `"body says succeeded but status unknown"`, output, 1))
		if len(got.Events) != 2 || got.Events[1].ResultOf != 1 || got.Events[1].Text != "" {
			t.Fatalf("empty body=%+v", got)
		}
	}
	got := readCodexFixture(t, traceCall+strings.Replace(traceOutput, `"body says succeeded but status unknown"`, `null`, 1))
	if len(got.Events) != 1 || got.Fidelity.Results != FidelityUnavailable {
		t.Fatalf("null body invented: %+v", got)
	}
}

func TestCodexArchiveMissingInputAndUnsupportedToolStayLimited(t *testing.T) {
	for _, body := range []string{
		`{"type":"response_item","payload":{"type":"function_call","call_id":"c","name":"shell"}}` + "\n",
		traceCall + `{"type":"response_item","payload":{"type":"web_search_call","call_id":"other"}}` + "\n",
	} {
		got := readCodexFixture(t, body)
		if got.Fidelity.Tools != FidelityDegraded {
			t.Fatalf("missing detail/support presented as complete: %+v", got)
		}
	}
}

func TestCodexArchiveOwnershipRefusesPartialEvidence(t *testing.T) {
	path, dir := codexTraceFixture(t, traceCall+traceOutput+`{"type":"session_meta","payload":{"id":"foreign","cwd":"/foreign"}}`+"\n")
	for _, id := range []string{"s", "foreign"} {
		got, err := ReadCodex(providerparity.Identity{Provider: "codex", Profile: "work"}, path, id, dir)
		if err == nil || len(got.Events) != 0 {
			t.Fatalf("changed identity accepted: %+v %v", got, err)
		}
	}
	path, dir = codexTraceFixture(t, traceCall)
	for _, identity := range []providerparity.Identity{{Provider: "gemini", Profile: "work"}, {Provider: "codex"}} {
		if _, err := ReadCodex(identity, path, "s", dir); err == nil {
			t.Fatal("wrong owner accepted")
		}
	}
	if _, err := ReadCodex(providerparity.Identity{Provider: "codex", Profile: "work"}, path, "s", "/foreign"); err == nil {
		t.Fatal("wrong project accepted")
	}
}

func TestCodexArchiveRepresentationAndSourceOrder(t *testing.T) {
	prompt := `{"timestamp":"2026-10-10T10:00:00Z","type":"event_msg","payload":{"type":"user_message","message":"prompt"}}` + "\n"
	reply := `{"timestamp":"2026-10-10T10:00:00Z","type":"event_msg","payload":{"type":"agent_message","message":"reply"}}` + "\n"
	got := readCodexFixture(t, prompt+traceCall+traceOutput+reply)
	if len(got.Events) != 4 || got.Events[0].Kind != EventPrompt || got.Events[1].Kind != EventTool || got.Events[3].Kind != EventAssistant || got.Events[2].ResultOf != 2 {
		t.Fatalf("archive order lost: %+v", got)
	}
	modern := `{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"prompt"}]}}` + "\n"
	got = readCodexFixture(t, prompt+modern+traceCall+traceOutput)
	if len(got.Events) != 3 || got.Events[0].Text != "prompt" {
		t.Fatalf("duplicate messages: %+v", got)
	}
}

func TestCodexArchiveBoundsAndMalformedRecordsRemainDegraded(t *testing.T) {
	for name, body := range map[string]string{
		"bytes":     traceCall + strings.Repeat(" \n", codexTraceBytes/2),
		"line":      traceCall + strings.Repeat("x", codexTraceLineBytes+1) + "\n" + traceOutput,
		"events":    strings.Repeat(traceCall, codexTraceEvents+1),
		"text":      traceCall + strings.Replace(traceOutput, "body says succeeded but status unknown", strings.Repeat("x", codexTraceTextRunes+1), 1),
		"malformed": traceCall + "{broken}\n" + traceOutput,
		"timestamp": strings.Replace(traceCall, `"type":"response_item"`, `"timestamp":"invalid","type":"response_item"`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			got := readCodexFixture(t, body)
			if got.Fidelity.Messages != FidelityDegraded || got.Fidelity.Tools != FidelityDegraded || len(got.Events) > codexTraceEvents {
				t.Fatalf("bounds not graded: %+v", got.Fidelity)
			}
		})
	}
}
