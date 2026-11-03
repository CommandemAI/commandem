package providerparity

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestTranscriptClientCoverageRequiresExactIdentity(t *testing.T) {
	for _, query := range []struct {
		surface Surface
		agent   string
		client  TranscriptClient
	}{
		{HistoryView, "codex", TranscriptMacOS},
		{"", "codex", TranscriptMacOS},
		{TranscriptCondensing, "", TranscriptMacOS},
		{TranscriptCondensing, "unknown", TranscriptMacOS},
		{TranscriptCondensing, "goose", TranscriptMacOS},
		{TranscriptCondensing, "gemini-acp", TranscriptMacOS},
		{TranscriptCondensing, "codex", ""},
		{TranscriptCondensing, "codex", "unknown"},
		{TranscriptCondensing, "codex", "MacOS"},
	} {
		got, err := ResolveTranscriptClientCoverage(query.surface, query.agent, query.client)
		if err == nil || got.Status != TranscriptCoverageUnknown || got.RuntimeVerified || len(got.Evidence) != 0 {
			t.Errorf("undeclared query %+v returned %+v, %v", query, got, err)
		}
		if got.Agent != query.agent || got.Client != query.client || got.Surface != query.surface {
			t.Errorf("query identity was replaced by a fallback: %+v", got)
		}
	}
}

func TestTranscriptClientCoverageCannotBorrowMacDeclaration(t *testing.T) {
	for client, want := range map[TranscriptClient]TranscriptCoverageStatus{
		TranscriptMacOS:          TranscriptFixtureDeclared,
		TranscriptIOS:            TranscriptFixtureDeclared,
		TranscriptWeb:            TranscriptFixtureDeclared,
		TranscriptWindowsPreview: TranscriptFixtureDeclared,
	} {
		got, err := ResolveTranscriptClientCoverage(TranscriptCondensing, "codex", client)
		if err != nil || got.Status != want || got.RuntimeVerified {
			t.Fatalf("codex/%s = %+v, %v; want %s without runtime verification", client, got, err, want)
		}
		if got.Reason == "" || len(got.Limitations) == 0 {
			t.Fatalf("codex/%s has no scope disclosure", client)
		}
	}
	for _, agent := range []string{"claude", "gemini", "local", "antigravity", "grok"} {
		got, err := ResolveTranscriptClientCoverage(TranscriptCondensing, agent, TranscriptMacOS)
		if err != nil || got.Status != TranscriptCoverageUnknown || got.CorpusCases != 0 || got.RuntimeVerified {
			t.Errorf("%s borrowed Codex canonical coverage: %+v, %v", agent, got, err)
		}
	}
}

func TestTranscriptClaudeReadableGroupingCoverageIsRouteScoped(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "contract", "fixtures", "transcript_presentation", "v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(data)
	const corpusSHA = "d9070db232ec40a6d474277eb276383fd94a3cdf9122798aa6790f0c84e49e8d"
	if hex.EncodeToString(digest[:]) != corpusSHA {
		t.Fatal("the existing shared corpus must remain unchanged")
	}
	var corpus struct {
		Cases []struct {
			ID       string `json:"id"`
			Messages []struct {
				Details []struct{ Kind, Text string }
			} `json:"messages"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &corpus); err != nil {
		t.Fatal(err)
	}
	wantCases := map[string][2]int{
		"real_http_17_detail_kind_sequence": {17, 7},
		"real_http_29_detail_kind_sequence": {29, 12},
	}
	matched := 0
	for _, scenario := range corpus.Cases {
		want, selected := wantCases[scenario.ID]
		if !selected {
			continue
		}
		if len(scenario.Messages) != 1 || len(scenario.Messages[0].Details) != want[0] {
			t.Fatalf("readable route fixture %s changed its message/detail shape", scenario.ID)
		}
		tools, thinking := 0, 0
		for _, detail := range scenario.Messages[0].Details {
			switch detail.Kind {
			case "tool":
				tools++
			case "thinking":
				if strings.TrimSpace(detail.Text) == "" {
					t.Fatal("readable Claude coverage must not borrow empty-reasoning semantics")
				}
				thinking++
			default:
				t.Fatalf("undeclared readable detail kind %q", detail.Kind)
			}
		}
		if tools != want[1] || thinking != want[0]-want[1] {
			t.Fatalf("readable fixture %s tool/thinking counts changed", scenario.ID)
		}
		matched++
	}
	if matched != 2 {
		t.Fatal("both existing readable 17/29 mapped cases must be delivered")
	}
	for client, consumer := range map[TranscriptClient]string{
		TranscriptIOS: "ios/Tests/CommandemAPITests.swift",
		TranscriptWeb: "web/src/components/ChatMessageBubble.test.tsx",
	} {
		got, err := ResolveTranscriptClientCoverage(TranscriptCondensing, "claude", client)
		if err != nil || got.Status != TranscriptFixtureDeclared || got.CorpusCases != 2 || got.CorpusSHA256 != corpusSHA || got.RuntimeVerified {
			t.Errorf("claude/%s must declare only the two already-fine readable mapped grouping cases, without runtime attestation: %+v, %v", client, got, err)
		}
		for _, required := range []string{"contract/fixtures/transcript_presentation/v1.json", "cmd/commandem/web_chat_claude_shared_route_test.go", consumer} {
			found := false
			for _, evidence := range got.Evidence {
				found = found || evidence == required
			}
			if !found {
				t.Errorf("claude/%s lacks repository-scoped route/consumer evidence %s", client, required)
			}
		}
		limits := strings.ToLower(strings.ReplaceAll(strings.Join(got.Limitations, " "), "-", " "))
		for _, required := range []string{"narration", "live provider", "empty", "encryption"} {
			if !strings.Contains(limits, required) {
				t.Errorf("claude/%s must disclose its %s coverage boundary", client, required)
			}
		}
	}
	entries := TranscriptClientCoverageMatrix()
	if len(entries) != 42 {
		t.Fatalf("coverage universe changed: %d cells", len(entries))
	}
	for _, entry := range entries {
		if entry.RuntimeVerified {
			t.Fatalf("fixture metadata must not attest runtime: %s/%s", entry.Agent, entry.Client)
		}
		if entry.Agent == "codex" && (entry.Client == TranscriptMacOS || entry.Client == TranscriptIOS || entry.Client == TranscriptWeb || entry.Client == TranscriptWindowsPreview) {
			if entry.Status != TranscriptFixtureDeclared || entry.CorpusCases != 16 || entry.CorpusSHA256 != corpusSHA {
				t.Errorf("Codex's projection declarations changed: %+v", entry)
			}
			continue
		}
		if entry.Agent == "claude" && (entry.Client == TranscriptIOS || entry.Client == TranscriptWeb) {
			continue
		}
		want := TranscriptCoverageUnknown
		if entry.Client == TranscriptAndroid || entry.Client == TranscriptSessionsCLI || entry.Client == TranscriptTUI {
			want = TranscriptNotApplicable
		}
		if entry.Status != want || entry.CorpusCases != 0 {
			t.Errorf("unverified or text-only cell borrowed readable Claude coverage: %+v", entry)
		}
	}
}

func TestTranscriptClientsWithoutStepRendererAreExplicitlyNotApplicable(t *testing.T) {
	for _, client := range []TranscriptClient{TranscriptAndroid, TranscriptSessionsCLI, TranscriptTUI} {
		for _, agent := range []string{"claude", "codex", "gemini", "local", "antigravity", "grok"} {
			got, err := ResolveTranscriptClientCoverage(TranscriptCondensing, agent, client)
			if err != nil || got.Status != TranscriptNotApplicable || got.RuntimeVerified || got.CorpusCases != 0 || len(got.Evidence) == 0 {
				t.Errorf("%s/%s = %+v, %v", agent, client, got, err)
			}
		}
	}
}

func TestTranscriptCoverageNamesTransportAndCanaryLimits(t *testing.T) {
	gemini, _ := ResolveTranscriptClientCoverage(TranscriptCondensing, "gemini", TranscriptMacOS)
	if !strings.Contains(strings.Join(gemini.Limitations, " "), "headless and ACP") {
		t.Fatal("Gemini transport differences were hidden")
	}
	for _, agent := range []string{"antigravity", "grok"} {
		got, _ := ResolveTranscriptClientCoverage(TranscriptCondensing, agent, TranscriptWeb)
		if got.RuntimeVerified || !strings.Contains(strings.Join(got.Limitations, " "), "canary") {
			t.Fatalf("%s canary was implied: %+v", agent, got)
		}
	}
}

func TestTranscriptCoverageCorpusAndEvidenceStayRepositoryScoped(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "contract", "fixtures", "transcript_presentation", "v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(data)
	var corpus struct {
		Cases []struct {
			ID string `json:"id"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &corpus); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, scenario := range corpus.Cases {
		if scenario.ID == "" || seen[scenario.ID] {
			t.Fatalf("invalid corpus case %q", scenario.ID)
		}
		seen[scenario.ID] = true
	}
	for _, client := range []TranscriptClient{TranscriptMacOS, TranscriptIOS, TranscriptWeb, TranscriptWindowsPreview} {
		got, _ := ResolveTranscriptClientCoverage(TranscriptCondensing, "codex", client)
		if got.CorpusSHA256 != hex.EncodeToString(digest[:]) || got.CorpusCases != 16 || got.CorpusCases != len(corpus.Cases) {
			t.Fatalf("%s corpus declaration drifted: %+v", client, got)
		}
	}
	if !seen["real_http_17_detail_kind_sequence"] || !seen["real_http_29_detail_kind_sequence"] || !seen["single_readable_thinking"] || !seen["counted_empty_reasoning_with_retained_tool_and_omission"] || !seen["omission_notice_without_activity"] {
		t.Fatal("required singleton/17/29 fixture identities absent")
	}
	for _, entry := range TranscriptClientCoverageMatrix() {
		for _, evidence := range entry.Evidence {
			if filepath.IsAbs(evidence) || strings.Contains(evidence, "..") || strings.Contains(evidence, "\\") {
				t.Fatalf("non-repository evidence path %q", evidence)
			}
			if _, err := os.Stat(filepath.Join("..", "..", filepath.FromSlash(evidence))); err != nil {
				t.Fatalf("declared source evidence %q: %v", evidence, err)
			}
		}
	}
}

func TestTranscriptCoverageMatrixIsScopedAndIndependent(t *testing.T) {
	entries := TranscriptClientCoverageMatrix()
	if len(entries) != 6*7 {
		t.Fatalf("got %d entries, want exactly six agents/seven clients", len(entries))
	}
	agents := map[string]bool{}
	seen := map[string]bool{}
	for _, entry := range entries {
		key := entry.Agent + "/" + string(entry.Client)
		if entry.Surface != TranscriptCondensing || seen[key] || entry.RuntimeVerified {
			t.Fatalf("inflated/duplicate entry %+v", entry)
		}
		agents[entry.Agent], seen[key] = true, true
	}
	if len(agents) != 6 || agents["goose"] || agents["gemini-acp"] {
		t.Fatalf("wrong agent universe: %v", agents)
	}
	if !reflect.DeepEqual(entries, TranscriptClientCoverageMatrix()) {
		t.Fatal("matrix is nondeterministic")
	}
	entry, _ := ResolveTranscriptClientCoverage(TranscriptCondensing, "codex", TranscriptMacOS)
	entry.Evidence[0] = "changed"
	entry.Limitations[0] = "changed"
	again, _ := ResolveTranscriptClientCoverage(TranscriptCondensing, "codex", TranscriptMacOS)
	if again.Evidence[0] == "changed" || again.Limitations[0] == "changed" {
		t.Fatal("caller changed shared declarations")
	}
}

func TestTranscriptCoverageDoesNotChangeLegacyContract(t *testing.T) {
	before, err := json.Marshal(Baseline())
	if err != nil {
		t.Fatal(err)
	}
	providers := append([]string(nil), Providers...)
	_ = TranscriptClientCoverageMatrix()
	after, err := json.Marshal(Baseline())
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) || !reflect.DeepEqual(providers, Providers) {
		t.Fatal("client sidecar changed legacy provider contract")
	}
	if !reflect.DeepEqual(Providers, []string{"claude", "codex", "gemini", "local"}) {
		t.Fatal("legacy provider universe expanded")
	}
	for _, provider := range []string{"antigravity", "grok", "goose"} {
		if err := (Identity{Provider: provider, Profile: "default"}).Validate(); err == nil {
			t.Fatalf("sidecar widened legacy identity to %s", provider)
		}
	}
	var wire map[string]json.RawMessage
	if err := json.Unmarshal(after, &wire); err != nil {
		t.Fatal(err)
	}
	if len(wire) != 2 || wire["schema_version"] == nil || wire["claims"] == nil {
		t.Fatalf("legacy wire fields changed: %v", wire)
	}
	for _, forbidden := range []string{"fixture_declared", "runtime_verified", "corpus_sha256", "windows_preview"} {
		if strings.Contains(string(after), forbidden) {
			t.Fatalf("sidecar leaked into legacy JSON: %s", forbidden)
		}
	}
}

// TestTranscriptDesignDocTableMatchesCoverageMatrix keeps the written
// agent-by-client declaration honest: the table in the design note must agree
// cell for cell with ResolveTranscriptClientCoverage, so a promotion (or a
// stale unknown) cannot exist in only one place. Antigravity and Grok must
// read U everywhere a step renderer exists.
func TestTranscriptDesignDocTableMatchesCoverageMatrix(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "docs", "design-mobile-transcript-grouping.md"))
	if err != nil {
		t.Fatal(err)
	}
	clients := []TranscriptClient{TranscriptMacOS, TranscriptIOS, TranscriptWeb, TranscriptWindowsPreview, TranscriptAndroid, TranscriptSessionsCLI, TranscriptTUI}
	names := map[string]string{"Claude": "claude", "Codex": "codex", "Gemini": "gemini", "Local": "local", "Antigravity": "antigravity", "Grok": "grok"}
	seen := map[string]bool{}
	for _, line := range strings.Split(string(raw), "\n") {
		cells := strings.Split(strings.Trim(strings.TrimSpace(line), "|"), "|")
		if len(cells) != len(clients)+1 {
			continue
		}
		agent, ok := names[strings.TrimSpace(cells[0])]
		if !ok {
			continue
		}
		seen[agent] = true
		for i, client := range clients {
			entry, err := ResolveTranscriptClientCoverage(TranscriptCondensing, agent, client)
			if err != nil {
				t.Fatal(err)
			}
			want := map[TranscriptCoverageStatus]string{
				TranscriptFixtureDeclared: "D", TranscriptCoverageUnknown: "U", TranscriptNotApplicable: "N/A",
			}[entry.Status]
			if got := strings.TrimSpace(cells[i+1]); got != want {
				t.Errorf("doc table %s/%s = %q, matrix says %q", agent, client, got, want)
			}
		}
	}
	if len(seen) != len(names) {
		t.Fatalf("doc table rows found for %v, want all six agents", seen)
	}
}
