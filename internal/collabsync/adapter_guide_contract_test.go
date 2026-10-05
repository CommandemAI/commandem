package collabsync

import (
	"bytes"
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestAdapterGuideDocumentContract(t *testing.T) {
	docPath := filepath.Join("..", "..", "docs", "collaboration-adapter-authoring.md")
	data, err := os.ReadFile(docPath)
	if err != nil {
		t.Fatal(err)
	}
	doc := string(data)
	for _, required := range []string{
		"ConformanceDriver", "ConformanceFixture", "RunConformance", "CapabilityOperationsAdapter",
		"CapabilityPushRequest", "CapabilityPullPage", "ReviewOutbound", "EnqueueReviewed",
		"EvidenceRevision", "IdempotencyKey", "live_provider_round_trip", "queue-driven",
		"not a dynamic plugin", "48 planned", "mode-0600", "Incognito",
		"not encryption", "not proof of a provider's training settings", "no SDK stability promise",
		"no runtime", "Support and upgrade policy", "Availability", "status=reference", "status=test_only",
	} {
		if !strings.Contains(doc, required) {
			t.Errorf("adapter guide omits %q", required)
		}
	}
	links := regexp.MustCompile(`\]\(([^)#]+)(?:#[^)]*)?\)`).FindAllStringSubmatch(doc, -1)
	for _, link := range links {
		if strings.Contains(link[1], "://") {
			t.Errorf("guide evidence must be repository-local: %s", link[1])
			continue
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(docPath), link[1])); err != nil {
			t.Errorf("broken source link %q: %v", link[1], err)
		}
	}
	// Catalog examples are exact read-only commands; test snippets select
	// known hermetic tests. Neither an unreviewed command nor an empty/stale
	// regex may masquerade as successful documentation verification.
	commands := regexp.MustCompile("(?s)```sh\\n(.*?)\\n```").FindAllStringSubmatch(doc, -1)
	if len(commands) != 3 {
		t.Fatalf("expected one catalog and two hermetic executable blocks, got %d", len(commands))
	}
	sources, err := filepath.Glob("*_test.go")
	if err != nil {
		t.Fatal(err)
	}
	testNames := map[string]bool{}
	for _, path := range sources {
		source, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, declaration := range source.Decls {
			if fn, ok := declaration.(*ast.FuncDecl); ok && fn.Recv == nil {
				testNames[fn.Name.Name] = true
			}
		}
	}
	kinds := map[string]int{}
	for _, command := range commands {
		kind, err := validateAdapterGuideCommand(command[1], testNames)
		if err != nil {
			t.Errorf("documented command: %v", err)
			continue
		}
		kinds[kind]++
	}
	if kinds["catalog"] != 1 || kinds["hermetic"] != 2 {
		t.Errorf("expected one reviewed catalog and two hermetic blocks, got %v", kinds)
	}
}

func validateAdapterGuideCommand(command string, names map[string]bool) (string, error) {
	if command == "commandem sync collaboration\ncommandem sync collaboration --json" {
		return "catalog", nil
	}
	lines := strings.Split(command, "\n")
	const prefix = "GOMAXPROCS=2 go test -p 2 -count=1 ./internal/collabsync -run '"
	if len(lines) != 2 || lines[0] != "unset GEMINI_API_KEY OPENAI_API_KEY ANTHROPIC_API_KEY" || !strings.HasPrefix(lines[1], prefix) || !strings.HasSuffix(lines[1], "'") {
		return "", fmt.Errorf("unreviewed executable command: %q", command)
	}
	if err := validateAdapterGuideSelector(lines[1][len(prefix):len(lines[1])-1], names); err != nil {
		return "", fmt.Errorf("documented command selection: %w", err)
	}
	return "hermetic", nil
}

func TestAdapterGuideCommandsRefuseUnreviewedExecution(t *testing.T) {
	names := map[string]bool{"TestGuideOne": true}
	hermetic := "unset GEMINI_API_KEY OPENAI_API_KEY ANTHROPIC_API_KEY\nGOMAXPROCS=2 go test -p 2 -count=1 ./internal/collabsync -run '^(TestGuideOne)$'"
	for command, want := range map[string]string{
		"commandem sync collaboration\ncommandem sync collaboration --json": "catalog",
		hermetic: "hermetic",
	} {
		if kind, err := validateAdapterGuideCommand(command, names); err != nil || kind != want {
			t.Fatalf("reviewed %s block refused: kind=%s err=%v", want, kind, err)
		}
	}
	for _, command := range []string{
		"commandem sync collaboration --apply\ncommandem sync collaboration --json",
		"commandem sync collaboration\ncommandem sync collaboration --json --apply",
		"commandem sync collaboration\ncommandem sync collaboration --json\ncommandem sync collaboration --apply",
		"commandem sync collaboration\ncommandem sync collaboration --json && commandem sync collaboration --apply",
		strings.Replace(hermetic, "-p 2", "-p 8", 1),
		strings.Replace(hermetic, "^(TestGuideOne)$", "^TestGuide.*$", 1),
		strings.Replace(hermetic, "TestGuideOne", "TestMissing", 1),
		strings.TrimSuffix(hermetic, "'"),
		"",
	} {
		if kind, err := validateAdapterGuideCommand(command, names); err == nil || kind != "" {
			t.Errorf("unreviewed block accepted: kind=%s command=%q", kind, command)
		}
	}
}

func TestAdapterGuideCapabilityMatrixMatchesSource(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "docs", "collaboration-adapter-authoring.md"))
	if err != nil {
		t.Fatal(err)
	}
	doc := string(data)
	order := []Operation{OperationRead, OperationCreate, OperationEdit, OperationDelete, OperationReply, OperationReact, OperationResolve}
	for _, capabilities := range []Capabilities{LocalMarkdownCapabilities(), ForgeGitHubCapabilities(), AdversarialFakeCapabilities()} {
		for kind, resource := range capabilities.Resources {
			var operations []string
			for _, operation := range order {
				if support, exists := resource.Operations[operation]; exists && support.Support == SupportSupported {
					operations = append(operations, "`"+string(operation)+"`")
				}
			}
			row := fmt.Sprintf("| `%s/%s` | %s | `%s` |", capabilities.Provider, kind, strings.Join(operations, ", "), capabilities.EvidenceRevision)
			if !strings.Contains(doc, row) {
				t.Errorf("capability matrix drift: expected source-derived row %s", row)
			}
		}
	}
}

func validateAdapterGuideSelector(selector string, names map[string]bool) error {
	if !regexp.MustCompile(`^\^\((?:Test|Example)[A-Za-z0-9_]+(?:\|(?:Test|Example)[A-Za-z0-9_]+)*\)\$$`).MatchString(selector) {
		return fmt.Errorf("selector must list exact anchored test/example names")
	}
	seen := map[string]bool{}
	for _, name := range strings.Split(strings.TrimSuffix(strings.TrimPrefix(selector, "^("), ")$"), "|") {
		if !names[name] || seen[name] {
			return fmt.Errorf("missing or duplicate selected test %s", name)
		}
		seen[name] = true
	}
	return nil
}

func TestAdapterGuideSelectorRejectsVacuousEvidence(t *testing.T) {
	names := map[string]bool{"TestGuideOne": true, "ExampleGuideTwo": true}
	if err := validateAdapterGuideSelector("^(TestGuideOne|ExampleGuideTwo)$", names); err != nil {
		t.Fatal(err)
	}
	for _, selector := range []string{
		"^(TestGuideOne|TestMissing)$", "^(TestGuideOne|TestGuideOne)$",
		"^TestGuide.*$", "^()$",
	} {
		if err := validateAdapterGuideSelector(selector, names); err == nil {
			t.Errorf("non-evidence selector accepted: %s", selector)
		}
	}
}

func TestAdapterGuideReviewControls(t *testing.T) {
	t.Run("dishonest capability creates no state", func(t *testing.T) {
		fixture := collaborationConformanceFixture(t)
		fixture.Adapter.(*AdversarialFakeAdapter).Capabilities.EvidenceRevision = "unreviewed-evidence"
		report := RunConformance(context.Background(), fixture)
		if report.Passed() || conformancePassed(report, "capability_discovery_matches_behavioral_fixture") {
			t.Fatal("dishonest capability passed the real suite")
		}
		_, loaded, err := fixture.Store.Load()
		if err != nil || !loaded.Missing {
			t.Fatalf("dishonest discovery mutated state: %+v %v", loaded, err)
		}
	})
	t.Run("approval drift is byte preserving", func(t *testing.T) {
		store, _, binding, capabilities := newOperationsFixture(t, DirectionBoth)
		preview := previewFixture(t, store, binding, capabilities, OperationCreate)
		review, err := ReviewOutbound(preview, capabilities.EvidenceRevision, allowedPrivacyInput(preview.Egress.Visibility))
		if err != nil || !review.Allowed {
			t.Fatalf("valid review failed: %+v %v", review, err)
		}
		before, err := os.ReadFile(store.path)
		if err != nil {
			t.Fatal(err)
		}
		changedApproval := review.Digest[:len(review.Digest)-1] + "0"
		if changedApproval == review.Digest {
			changedApproval = review.Digest[:len(review.Digest)-1] + "1"
		}
		if _, _, err := store.EnqueueReviewed(preview, capabilities.EvidenceRevision, review, changedApproval); err == nil {
			t.Fatal("changed approval digest accepted")
		}
		driftedSource := testCommentSource()
		driftedSource.Revision += "-changed"
		drifted, err := store.Preview(driftedSource, binding.ID, capabilities, OperationCreate)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := store.EnqueueReviewed(drifted, capabilities.EvidenceRevision, review, review.Digest); err == nil {
			t.Fatal("changed source accepted under old review")
		}
		after, err := os.ReadFile(store.path)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatalf("refused review changed durable bytes: %v", err)
		}
		first, created, err := store.EnqueueReviewed(preview, capabilities.EvidenceRevision, review, review.Digest)
		if err != nil || !created {
			t.Fatalf("exact approval refused: created=%v err=%v", created, err)
		}
		second, created, err := store.EnqueueReviewed(preview, capabilities.EvidenceRevision, review, review.Digest)
		if err != nil || created || second.ID != first.ID || second.IdempotencyKey != first.IdempotencyKey {
			t.Fatalf("same approved operation duplicated: created=%v err=%v", created, err)
		}
	})
}
