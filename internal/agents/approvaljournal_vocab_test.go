package agents

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// Package FA-2 (Mission m-9f0d252a): every cause a gate writes through
// journalRow must be in the pinned vocabulary, and the optional rule,
// rule_source and account fields must round-trip while old rows still parse.

// TestEveryJournalRowCauseIsInVocabulary parses every non-test file in the
// package and checks each string literal (or Cause* constant) used for the
// Cause or Causes field of a journalRow literal against AllApprovalCauses.
// A new gate branch that writes a bare literal the vocabulary lacks fails here
// instead of reaching a Swift client that cannot decode it.
func TestEveryJournalRowCauseIsInVocabulary(t *testing.T) {
	fset := token.NewFileSet()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var parsed []*ast.File
	consts := map[string]string{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		af, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		parsed = append(parsed, af)
		ast.Inspect(af, func(n ast.Node) bool {
			vs, ok := n.(*ast.ValueSpec)
			if !ok {
				return true
			}
			for i, name := range vs.Names {
				if i < len(vs.Values) {
					if bl, ok := vs.Values[i].(*ast.BasicLit); ok && bl.Kind == token.STRING {
						if s, err := strconv.Unquote(bl.Value); err == nil {
							consts[name.Name] = s
						}
					}
				}
			}
			return true
		})
	}
	vocab := map[string]bool{}
	for _, c := range AllApprovalCauses() {
		vocab[c] = true
	}
	used := map[string][]string{} // cause -> where
	for _, af := range parsed {
		ast.Inspect(af, func(n ast.Node) bool {
			cl, ok := n.(*ast.CompositeLit)
			if !ok {
				return true
			}
			id, ok := cl.Type.(*ast.Ident)
			if !ok || id.Name != "journalRow" {
				return true
			}
			for _, el := range cl.Elts {
				kv, ok := el.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				key, ok := kv.Key.(*ast.Ident)
				if !ok || (key.Name != "Cause" && key.Name != "Causes") {
					continue
				}
				ast.Inspect(kv.Value, func(m ast.Node) bool {
					switch x := m.(type) {
					case *ast.BasicLit:
						if x.Kind == token.STRING {
							if s, err := strconv.Unquote(x.Value); err == nil {
								used[s] = append(used[s], fset.Position(x.Pos()).String())
							}
						}
					case *ast.Ident:
						if strings.HasPrefix(x.Name, "Cause") {
							if s, ok := consts[x.Name]; ok {
								used[s] = append(used[s], fset.Position(x.Pos()).String())
							}
						}
					}
					return true
				})
			}
			return true
		})
	}
	if len(used) == 0 {
		t.Fatal("found no cause use in any journalRow literal; the scan reads nothing")
	}
	var bad []string
	for c, where := range used {
		if !vocab[c] {
			bad = append(bad, c+" at "+where[0])
		}
	}
	sort.Strings(bad)
	if len(bad) > 0 {
		t.Fatalf("journalRow causes missing from AllApprovalCauses (and contract/vocab.json):\n  %s", strings.Join(bad, "\n  "))
	}
}

// TestAuditEntryRuleFieldsRoundTrip: rule, rule_source and account survive a
// decode and re-encode; a pre-FA-2 row without them parses and re-encodes
// without inventing them.
func TestAuditEntryRuleFieldsRoundTrip(t *testing.T) {
	newRow := `{"ts":"2026-12-08T00:00:00Z","project":"p","tool":"Bash","kind":"gate","decision":"allow","v":2,"agent":"claude","cause":"floor_lift","rule":"Bash(ssh:*)","rule_source":"global","account":"work"}`
	var e auditEntry
	if err := json.Unmarshal([]byte(newRow), &e); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]string{"rule": "Bash(ssh:*)", "rule_source": "global", "account": "work"} {
		if got[k] != want {
			t.Errorf("round trip dropped %s: got %v want %q (row %s)", k, got[k], want, b)
		}
	}

	oldRow := `{"ts":"2026-12-04T00:00:00Z","project":"p","tool":"Bash","kind":"gate","decision":"allow","reason":"auto-approved"}`
	var o auditEntry
	if err := json.Unmarshal([]byte(oldRow), &o); err != nil {
		t.Fatalf("old row no longer parses: %v", err)
	}
	ob, _ := json.Marshal(o)
	for _, k := range []string{`"rule"`, `"rule_source"`, `"account"`} {
		if strings.Contains(string(ob), k) {
			t.Errorf("old row grew %s: %s", k, ob)
		}
	}
}

// TestApprovalJournalEntryCarriesRuleFields: a gate branch that names its rule
// reaches the written row; one that does not leaves the keys out.
func TestApprovalJournalEntryCarriesRuleFields(t *testing.T) {
	e := approvalJournalEntry(journalRow{Tool: "Bash", Decision: "allow", Cause: CauseFloorLift,
		Rule: "Bash(ssh:*)", RuleSource: "global", Account: "work"})
	if e.Rule != "Bash(ssh:*)" || e.RuleSource != "global" || e.Account != "work" {
		t.Fatalf("entry = %+v", e)
	}
	b, _ := json.Marshal(approvalJournalEntry(journalRow{Tool: "Bash", Decision: "allow", Cause: CauseModeFull}))
	for _, k := range []string{`"rule"`, `"rule_source"`, `"account"`} {
		if strings.Contains(string(b), k) {
			t.Errorf("row without a rule grew %s: %s", k, b)
		}
	}
}
