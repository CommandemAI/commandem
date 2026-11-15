package policy

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// This observes the private implementation shared with the public wrapper.
// It does not claim to observe a public call whose callback is always nil.
func TestFilteredGrantRevalidatesAfterObservedInitialMatch(t *testing.T) {
	for _, mode := range []string{"removed_after_first_match", "replacement_ineligible_after_first_match", "healthy_match_under_lock"} {
		t.Run(mode, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
			t.Setenv("COMMANDEM_TEST_FAIL_ATOMIC_WRITE", "")
			actions := []GrantAction{{Kind: "command", Resource: "printf observed-grant", Directory: "."}}
			if err := AddGrant("project-a", "conversation-a", "synthetic", "session", actions); err != nil {
				t.Fatal(err)
			}
			seedDoc, err := ReadGrants()
			if err != nil || len(seedDoc.Grants) != 1 || seedDoc.Grants[0].LastUsedAt != nil || !reflect.DeepEqual(seedDoc.Grants[0].Actions, actions) {
				t.Fatalf("INSTRUMENT_INVALID: exact unused initial row not delivered: %+v %v", seedDoc, err)
			}
			seed := seedDoc.Grants[0]
			// This synthetic immutable eligibility key tests revalidation without
			// copying the agents classifier into policy or introducing an import cycle.
			eligible := func(record Grant) bool { return record.ID == seed.ID }
			observed, release := make(chan struct{}), make(chan struct{})
			var releaseOnce sync.Once
			unblock := func() { releaseOnce.Do(func() { close(release) }) }
			type outcome struct {
				result GrantMatchResult
				err    error
			}
			done := make(chan outcome, 1)
			joined := false
			mutationDone := make(chan error, 1)
			mutationStarted, mutationJoined := false, false
			t.Cleanup(func() {
				// Release first even on invalid observer placement so an owned
				// mutation waiting for the grant lock can finish and be joined.
				unblock()
				if mutationStarted && !mutationJoined {
					select {
					case err := <-mutationDone:
						mutationJoined = true
						if err != nil {
							t.Errorf("INSTRUMENT_INVALID: owned public mutation failed during cleanup: %v", err)
						}
					case <-time.After(5 * time.Second):
						t.Error("INSTRUMENT_INVALID: owned public mutation did not join after observer release")
					}
				}
				if !joined {
					select {
					case <-done:
					case <-time.After(5 * time.Second):
						t.Error("INSTRUMENT_INVALID: owned matcher did not join")
					}
				}
			})
			go func() {
				result, err := grantsAllowFiltered("project-a", "conversation-a", actions, false, eligible, func() {
					close(observed)
					<-release
				})
				done <- outcome{result: result, err: err}
			}()
			select {
			case <-observed:
			case early := <-done:
				joined = true
				t.Fatalf("INSTRUMENT_INVALID: matcher terminated before initial-match observation: %+v", early)
			case <-time.After(5 * time.Second):
				t.Fatal("INSTRUMENT_INVALID: initial-match observation was not reached")
			}
			if mode != "healthy_match_under_lock" {
				// Successful public mutation while the matcher is held proves the
				// observer is before, rather than inside, the exclusive transaction.
				// Own and bound this worker too: a misplaced observer must not
				// strand the test goroutine behind its own held lock.
				mutationStarted = true
				go func() {
					err := RevokeGrant(seed.ID)
					if err == nil && mode == "replacement_ineligible_after_first_match" {
						err = AddGrant("project-a", "conversation-a", "synthetic-replacement", "session", actions)
					}
					mutationDone <- err
				}()
				select {
				case err := <-mutationDone:
					mutationJoined = true
					if err != nil {
						t.Fatalf("INSTRUMENT_INVALID: actual public mutation failed: %v", err)
					}
				case <-time.After(5 * time.Second):
					t.Fatal("INSTRUMENT_INVALID: public mutation did not finish while observer was held")
				}
			}
			beforeDoc, err := ReadGrants()
			if err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(GrantsPath())
			if err != nil {
				t.Fatal(err)
			}
			beforeInfo, err := os.Stat(GrantsPath())
			if err != nil {
				t.Fatal(err)
			}
			if mode == "removed_after_first_match" && len(beforeDoc.Grants) != 0 {
				t.Fatal("INSTRUMENT_INVALID: revoked row remained before release")
			}
			if mode == "replacement_ineligible_after_first_match" && (len(beforeDoc.Grants) != 1 || beforeDoc.Grants[0].ID == seed.ID || eligible(beforeDoc.Grants[0]) || beforeDoc.Grants[0].LastUsedAt != nil || !reflect.DeepEqual(beforeDoc.Grants[0].Actions, actions)) {
				t.Fatal("INSTRUMENT_INVALID: exact ineligible replacement not delivered")
			}
			if mode != "healthy_match_under_lock" {
				// This existing seam makes even a byte-identical serialization
				// observable. The correct lost-match path never reaches it.
				t.Setenv("COMMANDEM_TEST_FAIL_ATOMIC_WRITE", filepath.Base(GrantsPath()))
			}
			unblock()
			var got outcome
			select {
			case got = <-done:
				joined = true
			case <-time.After(5 * time.Second):
				t.Fatal("INSTRUMENT_INVALID: matcher did not finish after owned release")
			}
			afterDoc, err := ReadGrants()
			if err != nil {
				t.Fatal(err)
			}
			after, err := os.ReadFile(GrantsPath())
			if err != nil {
				t.Fatal(err)
			}
			afterInfo, err := os.Stat(GrantsPath())
			if err != nil {
				t.Fatal(err)
			}
			if mode == "healthy_match_under_lock" {
				if got.err != nil || !got.result.Allowed || got.result.IgnoredMatchingRecord || len(afterDoc.Grants) != 1 || afterDoc.Grants[0].LastUsedAt == nil {
					t.Fatalf("HEALTHY_OBSERVED_MATCH_NOT_GRANTED_AND_STAMPED: %+v err=%v doc=%+v", got.result, got.err, afterDoc)
				}
				afterDoc.Grants[0].LastUsedAt = nil
				if !reflect.DeepEqual(afterDoc.Grants[0], seed) {
					t.Error("HEALTHY_OBSERVED_MATCH_CHANGED_AUTHORITY")
				}
				return
			}
			wantIgnored := mode == "replacement_ineligible_after_first_match"
			if got.err != nil || got.result.Allowed || got.result.IgnoredMatchingRecord != wantIgnored {
				t.Errorf("LOST_MATCH_NOT_REVALIDATED_WITHOUT_WRITE: result=%+v err=%v wantIgnored=%v", got.result, got.err, wantIgnored)
			}
			if !bytes.Equal(before, after) || !reflect.DeepEqual(beforeDoc, afterDoc) || !os.SameFile(beforeInfo, afterInfo) {
				t.Error("LOST_MATCH_REWROTE_POST_MUTATION_STATE")
			}
		})
	}
}

// Any production reference to this unexported seam must be the sole public
// wrapper's direct nil call. Referencing the function as a value is refused,
// so a package/local alias cannot hide a nonnil observer behind another name.
type filteredGrantObservationInventory struct {
	definitions int
	forwarders  int
	issues      []string
}

func filteredGrantObservationSource(filename string, source []byte) (filteredGrantObservationInventory, error) {
	var result filteredGrantObservationInventory
	positions := token.NewFileSet()
	file, err := parser.ParseFile(positions, filename, source, 0)
	if err != nil {
		return result, err
	}
	allowed := map[*ast.Ident]bool{}
	qualifiedFile := filepath.ToSlash(filename) == "internal/policy/grants.go" && file.Name.Name == "policy"
	for _, declaration := range file.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if !ok {
			continue
		}
		if qualifiedFile && function.Recv == nil && function.Name.Name == "grantsAllowFiltered" {
			allowed[function.Name] = true
			result.definitions++
		}
		if !qualifiedFile || function.Recv != nil || function.Name.Name != "GrantsAllowFiltered" || function.Body == nil || len(function.Body.List) != 1 {
			continue
		}
		returned, ok := function.Body.List[0].(*ast.ReturnStmt)
		if !ok || len(returned.Results) != 1 {
			continue
		}
		call, ok := returned.Results[0].(*ast.CallExpr)
		if !ok || len(call.Args) != 6 || call.Ellipsis.IsValid() {
			continue
		}
		callee, ok := call.Fun.(*ast.Ident)
		if !ok || callee.Name != "grantsAllowFiltered" {
			continue
		}
		callback, ok := call.Args[5].(*ast.Ident)
		if !ok || callback.Name != "nil" {
			continue
		}
		// A shadowed nil is a variable, not the predeclared nil literal.
		// Likewise this call must resolve to the package helper declaration.
		if callback.Obj != nil || callee.Obj == nil || callee.Obj.Kind != ast.Fun {
			continue
		}
		allowed[callee] = true
		result.forwarders++
	}
	ast.Inspect(file, func(node ast.Node) bool {
		identifier, ok := node.(*ast.Ident)
		if ok && identifier.Name == "grantsAllowFiltered" && !allowed[identifier] {
			result.issues = append(result.issues, fmt.Sprintf("%s: private observer reference is not the public nil forwarder (aliases are refused)", positions.Position(identifier.Pos())))
		}
		return true
	})
	return result, nil
}

func TestFilteredGrantObservationHasOnlyPublicNilProductionForwarder(t *testing.T) {
	_, source, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("INSTRUMENT_INVALID: cannot locate source root")
	}
	repo := filepath.Clean(filepath.Join(filepath.Dir(source), "..", ".."))
	var inventory filteredGrantObservationInventory
	err := filepath.WalkDir(repo, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			// Generated products/dependencies are not repository source. Keep
			// every other directory, including testdata and hidden source dirs.
			switch entry.Name() {
			case ".git", ".build", "node_modules", "vendor":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			return nil
		}
		relative, err := filepath.Rel(repo, path)
		if err != nil {
			return err
		}
		bytes, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		current, err := filteredGrantObservationSource(filepath.ToSlash(relative), bytes)
		if err != nil {
			return fmt.Errorf("parse %s: %w", relative, err)
		}
		inventory.definitions += current.definitions
		inventory.forwarders += current.forwarders
		inventory.issues = append(inventory.issues, current.issues...)
		return nil
	})
	if err != nil {
		t.Fatalf("INSTRUMENT_INVALID: non-test Go source inventory: %v", err)
	}
	if inventory.definitions != 1 || inventory.forwarders != 1 || len(inventory.issues) != 0 {
		t.Fatalf("PRODUCTION_OBSERVER_NOT_EXCLUSIVELY_NIL: definitions=%d forwarders=%d issues=%v", inventory.definitions, inventory.forwarders, inventory.issues)
	}
}

func TestFilteredGrantObservationGuardRejectsCallbacksAndAliases(t *testing.T) {
	const declaration = "\nfunc grantsAllowFiltered(a,b,c,d,e any, observer func()) any { return nil }\n"
	for _, tc := range []struct {
		name, wrapper string
		allowed       bool
	}{
		{"nil_forwarder", "func GrantsAllowFiltered(a,b,c,d,e any) any { return grantsAllowFiltered(a,b,c,d,e,nil) }", true},
		{"direct_callback", "func GrantsAllowFiltered(a,b,c,d,e any) any { return grantsAllowFiltered(a,b,c,d,e,func(){}) }", false},
		{"local_function_alias", "func GrantsAllowFiltered(a,b,c,d,e any) any { alias := grantsAllowFiltered; return alias(a,b,c,d,e,func(){}) }", false},
		{"package_function_alias", "var alias = grantsAllowFiltered\nfunc GrantsAllowFiltered(a,b,c,d,e any) any { return grantsAllowFiltered(a,b,c,d,e,nil) }", false},
		{"parenthesized_function_alias", "var alias = (grantsAllowFiltered)\nfunc GrantsAllowFiltered(a,b,c,d,e any) any { return grantsAllowFiltered(a,b,c,d,e,nil) }", false},
		{"shadowed_nil", "func GrantsAllowFiltered(a,b,c,d,e any) any { nil := func(){}; return grantsAllowFiltered(a,b,c,d,e,nil) }", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := filteredGrantObservationSource("internal/policy/grants.go", []byte("package policy\n"+tc.wrapper+declaration))
			if err != nil {
				t.Fatalf("INSTRUMENT_INVALID: synthetic source failed to parse: %v", err)
			}
			allowed := got.definitions == 1 && got.forwarders == 1 && len(got.issues) == 0
			if allowed != tc.allowed {
				t.Errorf("OBSERVER_INVENTORY_DID_NOT_DISCRIMINATE: allowed=%v want=%v inventory=%+v", allowed, tc.allowed, got)
			}
		})
	}
}
