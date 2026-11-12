package agentspec

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestRegistryHasUniqueExactIdentitiesAndExplicitEmptyMetadata(t *testing.T) {
	seen := map[string]bool{}
	for _, spec := range Registry() {
		if spec.Name == "" || spec.Label == "" || seen[spec.Name] {
			t.Fatalf("invalid or duplicate identity: %+v", spec)
		}
		seen[spec.Name] = true
		if spec.Models.Static == nil || spec.Models.DiscoverCmd == nil || spec.Models.EffortLevels == nil {
			t.Errorf("%s: absent model metadata must be explicit empty slices", spec.Name)
		}
		got, ok := Lookup(spec.Name)
		if !ok || !reflect.DeepEqual(got, spec) {
			t.Errorf("%s: lookup disagrees with registry", spec.Name)
		}
	}
	// "grok" is deliberately absent here (unlike "copilot"/"aider"): Mission
	// m-0dbd288f registered it as a real LookupTurnAgent dispatch target
	// (internal/agents/agentproxy.go), so it IS now a built-in -- the
	// negative check below would wrongly fail on it, and
	// TestRegistryCoversCurrentBuiltinChatDispatch is what actually proves
	// Registry() stays exactly in sync with the dispatcher's real switch.
	for _, name := range []string{"", "Claude", " claude ", "copilot", "aider", "api:fixture", "acp:fixture"} {
		if got, ok := Lookup(name); ok || !reflect.DeepEqual(got, Spec{}) {
			t.Errorf("%q: unknown or dynamic profile must not become a built-in", name)
		}
	}
}

func TestRegistryAndLookupReturnDeepCopies(t *testing.T) {
	want := Registry()
	got := Registry()
	got[0].Name = "changed"
	got[0].Label = "changed"
	got[0].Models.Static[0].ID = "changed"
	got[0].Models.Static[0].Label = "changed"
	got[0].Models.EffortLevels[0] = "changed"
	got[1].Models.DiscoverCmd[0] = "changed"
	for _, spec := range want {
		item, _ := Lookup(spec.Name)
		if len(item.Models.Static) > 0 {
			item.Models.Static[0].ID = "changed"
			item.Models.Static[0].Label = "changed"
		}
		if len(item.Models.DiscoverCmd) > 0 {
			item.Models.DiscoverCmd[0] = "changed"
		}
		if len(item.Models.EffortLevels) > 0 {
			item.Models.EffortLevels[0] = "changed"
		}
		item.Models.Static = append(item.Models.Static, ModelOption{ID: "extra"})
		item.Models.DiscoverCmd = append(item.Models.DiscoverCmd, "extra")
		item.Models.EffortLevels = append(item.Models.EffortLevels, "extra")
	}
	if !reflect.DeepEqual(Registry(), want) {
		t.Fatal("caller mutations changed the shared declarations")
	}
}

func TestRegistryCoversCurrentBuiltinChatDispatch(t *testing.T) {
	// Read the actual dispatcher without importing adapters or probing a vendor.
	want := switchStrings(t, sourceFunction(t, "internal/agents/agentproxy.go", "LookupTurnAgent"))
	want = append(want, "claude") // cmdChat's separate persistent proxy.
	chat := sourceFunction(t, "cmd/commandem/chat.go", "cmdChat")
	claudeProxy := false
	ast.Inspect(chat, func(node ast.Node) bool {
		if expr, ok := node.(*ast.BinaryExpr); ok && expr.Op == token.NEQ {
			name, named := expr.X.(*ast.Ident)
			value, literal := expr.Y.(*ast.BasicLit)
			if named && literal && name.Name == "agentName" && value.Value == `"claude"` {
				claudeProxy = true
			}
		}
		return true
	})
	if !claudeProxy {
		t.Fatal("Claude's separate chat dispatch changed; review declaration coverage")
	}
	var got []string
	for _, spec := range Registry() {
		got = append(got, spec.Name)
	}
	slices.Sort(want)
	slices.Sort(got)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("declarations %v do not match actual built-in chat dispatch %v", got, want)
	}
}

func TestDeclaredDiscoveryMatchesExistingModelRoutes(t *testing.T) {
	routes := switchStrings(t, sourceFunction(t, "cmd/commandem/model.go", "cmdModelAgent"))
	var declared []string
	for _, spec := range Registry() {
		if len(spec.Models.DiscoverCmd) == 0 {
			continue
		}
		declared = append(declared, spec.Name)
		want := []string{"model", "--agent", spec.Name, "--json"}
		if !reflect.DeepEqual(spec.Models.DiscoverCmd, want) {
			t.Errorf("%s: discovery argv %v, want existing route %v", spec.Name, spec.Models.DiscoverCmd, want)
		}
	}
	slices.Sort(routes)
	slices.Sort(declared)
	if !reflect.DeepEqual(declared, routes) {
		t.Fatalf("declared discovery %v does not match existing model routes %v", declared, routes)
	}
	antigravity, _ := Lookup("antigravity")
	if len(antigravity.Models.Static) != 0 {
		t.Fatal("Antigravity selectors must come from its vendor adapter, not guessed defaults")
	}
}

func TestClaudeMetadataMatchesExistingGoFallbacks(t *testing.T) {
	file := sourceFile(t, "cmd/commandem/web_chat.go")
	claude, _ := Lookup("claude")
	var got []string
	for _, model := range claude.Models.Static {
		if strings.HasPrefix(model.ID, "claude-") {
			continue // exact pins, checked in TestClaudeExactPinsAndEfforts
		}
		if model.ID != model.Label {
			t.Fatal("raw Go fallback IDs must not invent versioned display labels")
		}
		got = append(got, model.ID)
	}
	if want := variableStrings(t, file, "claudeFallbackModels"); !reflect.DeepEqual(got, want) {
		t.Fatalf("Claude fallback models %v, actual Go floor %v", got, want)
	}
	if want := variableStrings(t, file, "claudeFallbackEfforts"); !reflect.DeepEqual(claude.Models.EffortLevels, want) {
		t.Fatalf("Claude effort metadata %v, actual Go floor %v", claude.Models.EffortLevels, want)
	}
}

func TestEffortMetadataMatchesExistingGoOptions(t *testing.T) {
	function := sourceFunction(t, "cmd/commandem/web_chat.go", "handleChatOptions")
	seen := map[string]bool{}
	ast.Inspect(function, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok || len(call.Args) != 5 {
			return true
		}
		name, ok := call.Fun.(*ast.Ident)
		if !ok || name.Name != "option" {
			return true
		}
		id := stringLiteral(t, call.Args[0])
		if id == "claude" { // Its dynamic list has a separately checked floor.
			return true
		}
		spec, ok := Lookup(id)
		if !ok {
			t.Fatalf("Go options declares %q without shared model metadata", id)
		}
		seen[id] = true
		if spec.Label != stringLiteral(t, call.Args[1]) {
			t.Errorf("%s: label differs from current Go options", id)
		}
		values := literalStrings(t, call.Args[3])
		if len(values) == 0 || values[0] != "default" {
			t.Fatalf("%s: Go option default sentinel changed", id)
		}
		if !slices.Equal(spec.Models.EffortLevels, values[1:]) {
			t.Errorf("%s: effort metadata %v differs from Go options %v", id, spec.Models.EffortLevels, values[1:])
		}
		return true
	})
	if len(seen) != 4 {
		t.Fatalf("checked %d literal option entries, want current four non-Claude providers", len(seen))
	}
}

func sourceFile(t *testing.T, relative string) *ast.File {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), filepath.Join("..", "..", relative), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	return file
}

func sourceFunction(t *testing.T, relative, name string) *ast.FuncDecl {
	t.Helper()
	for _, declaration := range sourceFile(t, relative).Decls {
		if function, ok := declaration.(*ast.FuncDecl); ok && function.Name.Name == name {
			return function
		}
	}
	t.Fatalf("%s: function %s missing", relative, name)
	return nil
}

func switchStrings(t *testing.T, function *ast.FuncDecl) []string {
	t.Helper()
	for _, statement := range function.Body.List {
		if block, ok := statement.(*ast.SwitchStmt); ok {
			var values []string
			for _, statement := range block.Body.List {
				for _, value := range statement.(*ast.CaseClause).List {
					values = append(values, stringLiteral(t, value))
				}
			}
			return values
		}
	}
	t.Fatalf("%s: top-level routing switch missing", function.Name.Name)
	return nil
}

func variableStrings(t *testing.T, file *ast.File, name string) []string {
	t.Helper()
	for _, declaration := range file.Decls {
		general, ok := declaration.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, spec := range general.Specs {
			if value, ok := spec.(*ast.ValueSpec); ok {
				for i, identifier := range value.Names {
					if identifier.Name == name && i < len(value.Values) {
						return literalStrings(t, value.Values[i])
					}
				}
			}
		}
	}
	t.Fatalf("model metadata variable %s missing", name)
	return nil
}

func literalStrings(t *testing.T, expression ast.Expr) []string {
	t.Helper()
	literal, ok := expression.(*ast.CompositeLit)
	if !ok {
		t.Fatalf("expected literal model metadata, got %T", expression)
	}
	var values []string
	for _, expression := range literal.Elts {
		values = append(values, stringLiteral(t, expression))
	}
	return values
}

func stringLiteral(t *testing.T, expression ast.Expr) string {
	t.Helper()
	literal, ok := expression.(*ast.BasicLit)
	if !ok || literal.Kind != token.STRING {
		t.Fatalf("expected string metadata, got %T", expression)
	}
	value, err := strconv.Unquote(literal.Value)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func TestClaudeExactPinsAndEfforts(t *testing.T) {
	claude, _ := Lookup("claude")
	ids := map[string]string{}
	for _, m := range claude.Models.Static {
		ids[m.ID] = m.Label
	}
	for _, alias := range []string{"sonnet", "opus", "haiku"} { // fable is catalog-conditional (claude model catalog), not a static alias
		if _, ok := ids[alias]; !ok {
			t.Fatalf("alias %q missing", alias)
		}
	}
	if ids["claude-fable-5-1"] != "Fable 5.1" || ids["claude-haiku-4-5-20251001"] != "Haiku 4.5" {
		t.Fatalf("exact pins missing or mislabeled: %v", ids)
	}
	if !slices.Equal(claude.Models.DiscoverCmd, []string{"model", "--agent", "claude", "--json"}) {
		t.Fatalf("claude discovery argv %v", claude.Models.DiscoverCmd)
	}
	if slices.Contains(claude.Models.EffortLevels, "ultra") {
		t.Fatal("claude 2.1.317 --effort accepts low..max only; ultra is not supported")
	}
}
