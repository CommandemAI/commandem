package policy_test

import (
	"bytes"
	"os"
	"reflect"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/policy"
)

func filteredGrantCommand(command string) policy.GrantAction {
	return policy.GrantAction{Kind: "command", Resource: command, Directory: "."}
}

func filteredGrantSeed(t *testing.T, scope string, actions []policy.GrantAction) policy.Grant {
	t.Helper()
	if err := policy.AddGrant("project-a", "conversation-a", "synthetic", scope, actions); err != nil {
		t.Fatal(err)
	}
	doc, err := policy.ReadGrants()
	if err != nil || len(doc.Grants) == 0 {
		t.Fatalf("INSTRUMENT_INVALID: persisted seed: %+v %v", doc, err)
	}
	return doc.Grants[len(doc.Grants)-1]
}

func filteredGrantBytes(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(policy.GrantsPath())
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// These call the proposed real library API, with the actual exported runtime
// record predicate. Missing API compilation is NOT a RED result. The harmful
// control must remove the predicate after this API exists and compiles.
func TestFilteredGrantRejectsStoredFloorWithoutTouch(t *testing.T) {
	ordinary := filteredGrantCommand("printf synthetic")
	floor := filteredGrantCommand("ssh fixture-host")
	for _, scope := range []string{"session", "project", "global"} {
		for _, mixed := range []bool{false, true} {
			name := scope + "/floor"
			if mixed {
				name = scope + "/mixed_record_ordinary_query"
			}
			t.Run(name, func(t *testing.T) {
				t.Setenv("COMMANDEM_HOME", t.TempDir())
				actions, query := []policy.GrantAction{floor}, []policy.GrantAction{floor}
				if mixed {
					actions, query = []policy.GrantAction{ordinary, floor}, []policy.GrantAction{ordinary}
				}
				seed := filteredGrantSeed(t, scope, actions)
				if seed.LastUsedAt != nil || agents.SharedGrantReusable(seed) {
					t.Fatal("INSTRUMENT_INVALID: actual persisted floor seed is not inactive and unused")
				}
				before := filteredGrantBytes(t)
				got, err := policy.GrantsAllowFiltered("project-a", "conversation-a", query, true, agents.SharedGrantReusable)
				if err != nil || got.Allowed || !got.IgnoredMatchingRecord {
					t.Errorf("STORED_FLOOR_RECORD_NOT_IGNORED: result=%+v err=%v", got, err)
				}
				after, err := policy.ReadGrants()
				if err != nil || len(after.Grants) != 1 || !reflect.DeepEqual(after.Grants[0], seed) || !bytes.Equal(filteredGrantBytes(t), before) {
					t.Errorf("IGNORED_FLOOR_RECORD_TOUCHED: doc=%+v err=%v", after, err)
				}
			})
		}
	}
}

func TestFilteredGrantRequiresIdentityAndActualCoverageBeforeIgnoredMetadata(t *testing.T) {
	ssh := filteredGrantCommand("ssh fixture-host")
	for _, tc := range []struct {
		name, scope, project, conversation string
		query                              policy.GrantAction
	}{
		{"other_project", "project", "project-b", "conversation-a", ssh},
		{"other_session_project", "session", "project-b", "conversation-a", ssh},
		{"other_conversation", "session", "project-a", "conversation-b", ssh},
		{"missing_conversation", "session", "project-a", "", ssh},
		{"unrelated_action", "project", "project-a", "conversation-a", filteredGrantCommand("printf unrelated")},
		{"other_directory", "project", "project-a", "conversation-a", policy.GrantAction{Kind: "command", Resource: ssh.Resource, Directory: "other"}},
		{"different_kind", "project", "project-a", "conversation-a", policy.GrantAction{Kind: "file.write", Resource: ssh.Resource}},
		{"not_token_prefix", "project", "project-a", "conversation-a", filteredGrantCommand("ssh-fixture")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			seed := filteredGrantSeed(t, tc.scope, []policy.GrantAction{ssh})
			before := filteredGrantBytes(t)
			got, err := policy.GrantsAllowFiltered(tc.project, tc.conversation, []policy.GrantAction{tc.query}, false, agents.SharedGrantReusable)
			if err != nil || got.Allowed || got.IgnoredMatchingRecord {
				t.Errorf("UNRELATED_RECORD_BECAME_AUTHORITY_OR_WARNING: %+v %v", got, err)
			}
			doc, err := policy.ReadGrants()
			if err != nil || len(doc.Grants) != 1 || !reflect.DeepEqual(doc.Grants[0], seed) || !bytes.Equal(before, filteredGrantBytes(t)) {
				t.Errorf("UNRELATED_RECORD_TOUCHED: %v", err)
			}
		})
	}
}

func TestFilteredGrantHealthyReuseAndConversationOnlyOpposites(t *testing.T) {
	for _, tc := range []struct {
		name, scope, command   string
		conversationOnly, want bool
	}{
		{"ordinary_session", "session", "printf synthetic", false, true},
		{"ordinary_project", "project", "printf synthetic", false, true},
		{"ordinary_global_other_project", "global", "printf synthetic", false, true},
		{"elevated_session", "session", "git push origin main", true, true},
		{"elevated_project_not_conversation", "project", "git push origin main", true, false},
		{"elevated_global_not_conversation", "global", "git push origin main", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			actions := []policy.GrantAction{filteredGrantCommand(tc.command)}
			seed := filteredGrantSeed(t, tc.scope, actions)
			if !agents.SharedGrantReusable(seed) {
				t.Fatal("INSTRUMENT_INVALID: healthy ordinary/elevated record declared inactive")
			}
			before := filteredGrantBytes(t)
			project := "project-a"
			if tc.scope == "global" {
				project = "project-b"
			}
			got, err := policy.GrantsAllowFiltered(project, "conversation-a", actions, tc.conversationOnly, agents.SharedGrantReusable)
			if err != nil || got.Allowed != tc.want || got.IgnoredMatchingRecord {
				t.Errorf("HEALTHY_ELIGIBILITY_OR_SCOPE_CHANGED: %+v err=%v wantAllow=%v", got, err, tc.want)
			}
			doc, err := policy.ReadGrants()
			if err != nil || len(doc.Grants) != 1 {
				t.Fatalf("readback: %+v %v", doc, err)
			}
			if tc.want {
				if doc.Grants[0].LastUsedAt == nil {
					t.Error("HEALTHY_MATCH_DID_NOT_STAMP_LAST_USED")
				}
				doc.Grants[0].LastUsedAt = nil
				if !reflect.DeepEqual(doc.Grants[0], seed) {
					t.Error("HEALTHY_REUSE_CHANGED_SAVED_AUTHORITY")
				}
			} else if !reflect.DeepEqual(doc.Grants[0], seed) || !bytes.Equal(before, filteredGrantBytes(t)) {
				t.Error("CONVERSATION_ONLY_MISS_REWROTE_STORE")
			}
		})
	}
}

func TestFilteredGrantSuccessfulAlternativeSuppressesIgnoredNoise(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	ordinary := filteredGrantCommand("printf synthetic")
	ignored := filteredGrantSeed(t, "project", []policy.GrantAction{ordinary, filteredGrantCommand("ssh fixture-host")})
	good := filteredGrantSeed(t, "project", []policy.GrantAction{ordinary})
	got, err := policy.GrantsAllowFiltered("project-a", "conversation-a", []policy.GrantAction{ordinary}, false, agents.SharedGrantReusable)
	if err != nil || !got.Allowed || got.IgnoredMatchingRecord {
		t.Errorf("HEALTHY_ALTERNATIVE_NOT_USED_QUIETLY: %+v %v", got, err)
	}
	doc, err := policy.ReadGrants()
	if err != nil || len(doc.Grants) != 2 || !reflect.DeepEqual(doc.Grants[0], ignored) || doc.Grants[1].ID != good.ID || doc.Grants[1].LastUsedAt == nil {
		t.Errorf("ALTERNATIVE_REUSE_TOUCHED_IGNORED_RECORD: %+v %v", doc, err)
	} else {
		doc.Grants[1].LastUsedAt = nil
		if !reflect.DeepEqual(doc.Grants[1], good) {
			t.Error("ALTERNATIVE_REUSE_CHANGED_ELIGIBLE_AUTHORITY")
		}
	}
}

func TestFilteredGrantAllActionsNeedCoverageAndFileNamesStayData(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	command := filteredGrantCommand("printf synthetic")
	file := policy.GrantAction{Kind: "file.write", Resource: "ssh fixture-host"}
	first := filteredGrantSeed(t, "project", []policy.GrantAction{command})
	second := filteredGrantSeed(t, "project", []policy.GrantAction{file})
	if !agents.SharedGrantReusable(second) {
		t.Fatal("INSTRUMENT_INVALID: a file name was classified as a shell command")
	}
	got, err := policy.GrantsAllowFiltered("project-a", "conversation-a", []policy.GrantAction{command, file}, false, agents.SharedGrantReusable)
	doc, readErr := policy.ReadGrants()
	if err != nil || readErr != nil || !got.Allowed || got.IgnoredMatchingRecord || len(doc.Grants) != 2 {
		t.Fatalf("HEALTHY_MULTI_RECORD_COVERAGE_FAILED: %+v match=%v read=%v", got, err, readErr)
	}
	for i, seed := range []policy.Grant{first, second} {
		if doc.Grants[i].LastUsedAt == nil {
			t.Error("HEALTHY_MULTI_RECORD_MATCH_NOT_STAMPED")
		}
		doc.Grants[i].LastUsedAt = nil
		if !reflect.DeepEqual(doc.Grants[i], seed) {
			t.Error("HEALTHY_MULTI_RECORD_MATCH_CHANGED_AUTHORITY")
		}
	}
}

func TestFilteredGrantPartialCoverageNeverStampsAnEligibleSubset(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	a := filteredGrantCommand("printf available")
	filteredGrantSeed(t, "project", []policy.GrantAction{a})
	before := filteredGrantBytes(t)
	got, err := policy.GrantsAllowFiltered("project-a", "conversation-a", []policy.GrantAction{a, filteredGrantCommand("printf missing")}, false, agents.SharedGrantReusable)
	if err != nil || got.Allowed || got.IgnoredMatchingRecord || !bytes.Equal(before, filteredGrantBytes(t)) {
		t.Errorf("PARTIAL_REQUEST_GRANTED_OR_TOUCHED: %+v %v", got, err)
	}
}

// This is the library's query predicate contract, not evidence that an engine
// invoked the wrapper. The real-gate broad-shell-prefix control must separately
// prove query classification. Listing labels describe only the stored record.
func TestFilteredGrantQueryRestrictionDoesNotAnnotateOrdinaryRecord(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	seed := filteredGrantSeed(t, "session", []policy.GrantAction{filteredGrantCommand("sh")})
	if !agents.SharedGrantReusable(seed) {
		t.Fatal("ordinary shell-prefix record falsely annotated as containing a floor action")
	}
	before := filteredGrantBytes(t)
	queryClassifiedHardFloor := true
	eligible := func(g policy.Grant) bool { return !queryClassifiedHardFloor && agents.SharedGrantReusable(g) }
	got, err := policy.GrantsAllowFiltered("project-a", "conversation-a", []policy.GrantAction{filteredGrantCommand("sh -c 'ssh fixture-host'")}, true, eligible)
	if err != nil || got.Allowed || !got.IgnoredMatchingRecord || !bytes.Equal(before, filteredGrantBytes(t)) {
		t.Errorf("QUERY_RESTRICTION_NOT_APPLIED_WITHOUT_CHANGING_RECORD: %+v %v", got, err)
	}
}
