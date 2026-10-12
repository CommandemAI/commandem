package e2e

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/planningsync/githubadapter"
	"github.com/CommandemAI/commandem/internal/planningsync/roadmapsource"
	"github.com/CommandemAI/commandem/internal/registry"
)

func TestMissionPollCLILifecycleReadOnlyMatrix(t *testing.T) {
	c := newCLI(t)
	dir := c.gitRepo("LifecycleDemo")
	manifestPath := filepath.Join(dir, registry.ManifestName)
	manifest := `name = "LifecycleDemo"
[[mission]]
id = "m-1234abcd"
title = "Private lifecycle title canary"
status = "now"
issue = 42
[[mission]]
id = "m-5678abcd"
title = "Private lifecycle second title canary"
status = "now"
issue = 43
`
	if err := os.WriteFile(manifestPath, []byte(manifest), 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err := registry.LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	store := collabsync.NewOperationsStore(filepath.Join(c.home, "Library", "Application Support", "commandem", "collaboration-operations.json"), nil)
	for _, mission := range loaded.Missions {
		binding := planningsync.Binding{ID: fmt.Sprintf("lifecycle-%d", mission.Issue), LocalProject: loaded.Name, RemoteContainer: "fixture/private",
			Connection: planningsync.ConnectionRef{Provider: githubadapter.Provider, Account: "fixture-login", Profile: "work"},
			Direction:  planningsync.DirectionBidirectional, Authority: planningsync.AuthorityLocalPrimary,
			RemoteObject: &planningsync.RemoteObjectRef{Source: planningsync.ObjectRef{Project: loaded.Name, Kind: planningsync.KindMission, ID: mission.Id}, RemoteKind: "issue", RemoteID: fmt.Sprint(mission.Issue)},
			Mapping: planningsync.MappingProfile{Version: "lifecycle-v1", Kinds: map[planningsync.ObjectKind]planningsync.KindMapping{planningsync.KindMission: {RemoteKind: "issue", ProjectionMode: planningsync.ProjectionObject,
				Fields: map[planningsync.Field]string{planningsync.FieldTitle: "title", planningsync.FieldStatus: "state"}, ValueMappings: map[planningsync.Field]map[string]string{planningsync.FieldStatus: {"now": "open", "done": "closed"}}}}}}
		projection, err := roadmapsource.ProjectMission(loaded.Name, mission, loaded.Campaigns)
		if err != nil {
			t.Fatal(err)
		}
		remote := githubadapter.IssueObservation{IssueReadRequest: githubadapter.IssueReadRequest{Connection: binding.Connection, Repository: binding.RemoteContainer, Object: *binding.RemoteObject},
			NodeID: fmt.Sprintf("I_lifecycle_%d", mission.Issue), Revision: "accepted-revision", Title: mission.Title, State: "open"}
		stamp, err := githubadapter.NewMissionSyncStamp(binding, projection.Source, remote)
		if err != nil {
			t.Fatal(err)
		}
		contract, err := json.Marshal(githubadapter.MissionReconciliationContract{Binding: binding, Stamp: &stamp})
		if err != nil {
			t.Fatal(err)
		}
		contract = append(bytes.TrimSuffix(contract, []byte("}")), []byte(`,"future_extension":{"retain":"private-extension-canary"}}`)...)
		if err := store.SaveCapabilityBinding(collabsync.CapabilityBinding{ID: binding.ID, Capability: planningsync.RuntimeCapability, Provider: githubadapter.Provider,
			Account: binding.Connection.Account, Profile: binding.Connection.Profile, LocalProject: binding.LocalProject, RemoteContainer: binding.RemoteContainer,
			Direction: string(binding.Direction), Authority: string(binding.Authority), PushEnabled: true, PullEnabled: true, MappingVersion: binding.Mapping.Version,
			CapabilityRevision: "lifecycle-v1", Credential: collabsync.CredentialReference{Profile: "work"}, Contract: contract}); err != nil {
			t.Fatal(err)
		}
	}
	incognito := filepath.Join(filepath.Dir(store.Path()), "incognito", "lifecycle-sentinel")
	if err := os.MkdirAll(incognito, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(incognito, "tombstone.json"), []byte(`{"schema_version":1,"pid":2147483647}`), 0600); err != nil {
		t.Fatal(err)
	}
	provider := t.TempDir()
	// This fake is the only gh executable reachable through the preview path.
	script := `#!/bin/sh
fixture=` + pollFixtureShellQuote(provider) + `
condition=$(cat "$fixture/condition")
printf '%s|%s\n' "$condition" "$*" >> "$fixture/calls"
if [ "$#" != 8 ] || [ "$1:$2:$3:$4:$5:$7" != "api:--hostname:github.com:--method:GET:--jq" ] || [ -n "$(cat)" ]; then
  printf rejected > "$fixture/forbidden"; exit 99
fi
case "$6" in
  user) printf 'fixture-login\n' ;;
  repos/fixture/private)
    if [ "$condition" = repository-not-found ]; then printf 'HTTP 404 private-provider-canary' >&2; exit 1; fi
    if [ "$condition" = repository-duplicate ]; then printf '{"full_name":"fixture/private","private":false,"private":true,"fork":false,"has_issues":true}'; exit 0; fi
    if [ "$condition" = repository-alias ]; then printf '{"full_name":"fixture/private","private":false,"Private":true,"fork":false,"has_issues":true}'; exit 0; fi
    if [ "$condition" = archived ]; then printf 'repository-archived:true\n' >> "$fixture/calls"; else printf 'repository-archived:false\n' >> "$fixture/calls"; fi
    printf '{"full_name":"fixture/private","private":true,"fork":false,"has_issues":true}' ;;
  repos/fixture/private/issues/42|repos/fixture/private/issues/43)
    if [ "$condition" = not-found ] || { [ "$condition" = later-not-found ] && [ "$6" = repos/fixture/private/issues/43 ]; }; then printf 'HTTP 404 private-provider-canary' >&2; exit 1; fi
    if [ "$condition" = gone ]; then printf 'HTTP 410 private-provider-canary' >&2; exit 1; fi
    if [ "$condition" = process-failed ] || [ "$condition" = network-failed ] || [ "$condition" = auth-failed ]; then printf '%s private-provider-canary' "$condition" >&2; exit 7; fi
    if [ "$condition" = oversize-stdout ]; then dd if=/dev/zero bs=1048577 count=1 2>/dev/null; exit 7; fi
    if [ "$condition" = oversize-stderr ]; then dd if=/dev/zero bs=1048577 count=1 2>/dev/null | cat >&2; exit 7; fi
    if [ "$condition" = malformed ]; then printf '{"title":'; exit 0; fi
    case "$6" in */42) cat "$fixture/issue42.json" ;; */43) cat "$fixture/issue43.json" ;; esac ;;
  *) printf rejected > "$fixture/forbidden"; exit 99 ;;
esac
`
	if err := os.WriteFile(filepath.Join(provider, "gh"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	write := func(name string, raw []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(provider, name), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("condition", []byte("forbidden-control"))
	control := exec.Command(filepath.Join(provider, "gh"), "api", "--method", "PATCH", "repos/fixture/private/issues/42")
	control.Env = []string{"HOME=" + c.home, "PATH=" + os.Getenv("PATH")}
	err = control.Run()
	if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 99 {
		t.Fatalf("mutation tripwire not discriminating: %v", err)
	}
	if raw, err := os.ReadFile(filepath.Join(provider, "forbidden")); err != nil || string(raw) != "rejected" {
		t.Fatal("mutation witness missing")
	}
	if err := os.Remove(filepath.Join(provider, "forbidden")); err != nil {
		t.Fatal(err)
	}
	baseline := collaborationFileModesTree(t, c.home)
	t.Setenv("PATH", provider+":"+os.Getenv("PATH"))
	for _, mode := range []string{"unchanged", "closed", "archived", "not-found", "gone", "repository-not-found", "process-failed", "network-failed", "auth-failed", "oversize-stdout", "oversize-stderr", "malformed", "retarget", "node-retarget", "missing-url", "later-not-found", "repository-duplicate", "repository-alias", "issue-duplicate", "issue-alias", "issue-extra", "later-duplicate", "unicode-high", "unicode-low", "unicode-high-nonlow", "later-unicode-high", "unicode-paired", "unicode-replacement", "unicode-escaped-backslash",
		"request-reordered", "request-escaped-name", "request-zero-limit", "request-suffix-duplicate", "request-exact-limit", "request-over-limit",
		"request-duplicate-schema", "request-duplicate-project", "request-duplicate-account", "request-duplicate-bindings", "request-duplicate-limit", "request-equal-duplicate", "request-escaped-duplicate", "request-case-alias", "request-null-limit", "request-null-suffix", "request-missing-member", "request-unknown-member", "request-wrong-type", "request-trailing", "request-malformed", "request-null-object"} {
		t.Run(mode, func(t *testing.T) {
			write("condition", []byte(mode))
			if err := os.WriteFile(filepath.Join(provider, "calls"), nil, 0600); err != nil {
				t.Fatal(err)
			}
			for _, mission := range loaded.Missions {
				value := map[string]any{"number": mission.Issue, "node_id": fmt.Sprintf("I_lifecycle_%d", mission.Issue), "url": fmt.Sprintf("https://api.github.com/repos/fixture/private/issues/%d", mission.Issue),
					"title": mission.Title, "state": "open", "updated_at": "2026-10-09T15:00:00Z", "is_pull_request": false}
				switch mode {
				case "closed":
					value["state"] = "closed"
				case "retarget":
					value["url"] = fmt.Sprintf("https://api.github.com/repos/other/private/issues/%d", mission.Issue)
				case "node-retarget":
					value["node_id"] = "I_other"
				case "missing-url":
					delete(value, "url")
				}
				if mode == "later-not-found" || mode == "later-duplicate" || mode == "later-unicode-high" {
					value["state"] = "closed"
				}
				raw, err := json.Marshal(value)
				if err != nil {
					t.Fatal(err)
				}
				if mode == "issue-duplicate" || mode == "later-duplicate" && mission.Issue == 43 {
					raw = append(bytes.TrimSuffix(raw, []byte("}")), []byte(`,"number":`+fmt.Sprint(mission.Issue)+`}`)...)
				} else if mode == "issue-alias" {
					raw = bytes.Replace(raw, []byte(`"is_pull_request":false`), []byte(`"is_pull_request":true`), 1)
					raw = append(bytes.TrimSuffix(raw, []byte("}")), []byte(`,"Is_Pull_Request":false}`)...)
				} else if mode == "issue-extra" {
					raw = append(bytes.TrimSuffix(raw, []byte("}")), []byte(`,"private-projection-canary":"never disclose"}`)...)
				}
				var encodedTitle string
				switch mode {
				case "unicode-high":
					encodedTitle = "PRIVATE_UNICODE_CANARY\\ud800"
				case "unicode-low":
					encodedTitle = "PRIVATE_UNICODE_CANARY\\udfff"
				case "unicode-high-nonlow":
					encodedTitle = "PRIVATE_UNICODE_CANARY\\ud800\\u0061"
				case "later-unicode-high":
					if mission.Issue == 43 {
						encodedTitle = "PRIVATE_UNICODE_CANARY\\ud800"
					}
				case "unicode-paired":
					encodedTitle = "\\uD83D\\uDE80"
				case "unicode-replacement":
					encodedTitle = "�"
				case "unicode-escaped-backslash":
					encodedTitle = "\\\\ud800"
				}
				if encodedTitle != "" {
					raw = bytes.Replace(raw, []byte(mission.Title), []byte(encodedTitle), 1)
				}
				write(fmt.Sprintf("issue%d.json", mission.Issue), raw)
			}
			ids := `"lifecycle-42"`
			if mode == "later-not-found" || mode == "later-duplicate" || mode == "later-unicode-high" {
				ids += `,"lifecycle-43"`
			}
			request := `{"schema_version":1,"local_project":"LifecycleDemo","binding_ids":[` + ids + `],"expected_github_login":"fixture-login"}`
			request = missionPollRequestControl(mode, request)
			out, stderr, code := c.runStdin(request, "sync", "planning", "--preview-mission-poll", "-", "--dry-run", "--json")
			calls, err := os.ReadFile(filepath.Join(provider, "calls"))
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("delivered condition=%s actual_GETs=%d exit=%d stdin_sha256=%x calls_sha256=%x", mode, strings.Count(string(calls), mode+"|api --hostname github.com --method GET"), code, sha256.Sum256([]byte(request)), sha256.Sum256(calls))
			requestMode := strings.HasPrefix(mode, "request-")
			healthyRequest := mode == "request-reordered" || mode == "request-escaped-name" || mode == "request-zero-limit" || mode == "request-suffix-duplicate" || mode == "request-exact-limit"
			positive := mode == "unchanged" || mode == "closed" || mode == "archived" ||
				mode == "unicode-paired" || mode == "unicode-replacement" || mode == "unicode-escaped-backslash" || healthyRequest
			if positive {
				var response struct {
					Preview githubadapter.MissionPollPreview `json:"preview"`
				}
				if code != 0 || stderr != "" || json.Unmarshal([]byte(out), &response) != nil || response.Preview.Polled != 1 || len(response.Preview.Entries) != 1 {
					t.Fatalf("readable Issue: exit=%d err=%s out=%s", code, stderr, out)
				}
				want := githubadapter.FieldUnchanged
				if mode == "closed" {
					want = githubadapter.FieldRemoteChanged
				}
				if response.Preview.Entries[0].Fields[1].Disposition != want {
					t.Fatalf("closed classification: %+v", response)
				}
				if strings.HasPrefix(mode, "unicode-") &&
					response.Preview.Entries[0].Fields[0].Disposition != githubadapter.FieldRemoteChanged {
					t.Fatal("valid Unicode title did not reach field reconciliation")
				}
				wantLifecycle := githubadapter.MissionLifecycleDisposition("")
				if mode == "closed" {
					wantLifecycle = githubadapter.LifecycleRemoteClosedLocalOpen
				}
				if response.Preview.Entries[0].LifecycleDisposition != wantLifecycle {
					t.Fatalf("closure label missing or assigned to open/open: %+v", response.Preview)
				}
				if mode != "closed" && strings.Contains(out, `"lifecycle_disposition"`) {
					t.Fatal("open/open emitted a lifecycle label")
				}
				if mode == "request-suffix-duplicate" && !response.Preview.HasMore {
					t.Fatal("request admission changed existing selected-prefix semantics")
				}
			} else if requestMode {
				if code != 1 || out != "" || stderr != "commandem: Mission polling request is unreadable or invalid\n" {
					t.Fatalf("ambiguous input crossed request admission: exit=%d err=%s out=%s", code, stderr, out)
				}
			} else if code != 1 || out != "" || !strings.Contains(stderr, "Mission polling refused") {
				t.Fatalf("refusal leaked success/partial: exit=%d err=%s out=%s", code, stderr, out)
			}
			wantUnavailable := mode == "not-found" || mode == "gone" || mode == "process-failed" || mode == "network-failed" || mode == "auth-failed" || mode == "later-not-found"
			if wantUnavailable {
				if stderr != "commandem: Mission polling refused: read_unavailable; deletion_or_access_unknown\n" {
					t.Fatalf("missing fixed uncertain final-GET diagnostic: %q", stderr)
				}
			} else if strings.Contains(stderr, "read_unavailable") || strings.Contains(stderr, "deletion_or_access_unknown") {
				t.Fatalf("invalid/early read mislabeled unavailable: %q", stderr)
			}
			if mode == "unicode-high" || mode == "unicode-low" || mode == "unicode-high-nonlow" || mode == "later-unicode-high" {
				if stderr != "commandem: Mission polling refused; check the exact project, binding, baseline and GitHub account/repository evidence\n" {
					t.Fatalf("invalid Unicode did not retain exact generic refusal: %q", stderr)
				}
			}
			if strings.Contains(strings.ToLower(out+stderr), "canary") || strings.Contains(out+stderr, "HTTP 404") || strings.Contains(out+stderr, "HTTP 410") {
				t.Fatal("private provider detail or field value emitted")
			}
			wantCalls := 3
			if requestMode && !healthyRequest {
				wantCalls = 0
			} else if mode == "repository-not-found" || mode == "repository-duplicate" || mode == "repository-alias" {
				wantCalls = 2
			} else if mode == "later-not-found" || mode == "later-duplicate" || mode == "later-unicode-high" {
				wantCalls = 6
			}
			if strings.Count(string(calls), mode+"|api --hostname github.com --method GET") != wantCalls || strings.Contains(string(calls), "PATCH") {
				t.Fatalf("condition not delivered: %s", calls)
			}
			if requestMode && !healthyRequest && len(calls) != 0 {
				t.Fatal("invalid raw request invoked a transport command")
			}
			var getLines []string
			for _, line := range strings.Split(strings.TrimSpace(string(calls)), "\n") {
				if strings.HasPrefix(line, mode+"|") {
					getLines = append(getLines, strings.TrimPrefix(line, mode+"|"))
				}
			}
			for i, line := range getLines {
				want := "api --hostname github.com --method GET "
				switch i % 3 {
				case 0:
					want += "user --jq .login"
				case 1:
					want += `repos/fixture/private --jq {full_name:.full_name,private:.private,fork:.fork,has_issues:.has_issues}`
				case 2:
					number := 42 + i/3
					want += fmt.Sprintf(`repos/fixture/private/issues/%d --jq {number:.number,node_id:.node_id,url:.url,title:.title,state:.state,updated_at:.updated_at,is_pull_request:has("pull_request")}`, number)
				}
				if line != want {
					t.Fatalf("unexpected GET argv/order: %s", line)
				}
			}
			if mode == "archived" && !strings.Contains(string(calls), "repository-archived:true") {
				t.Fatal("archive fixture not delivered")
			}
			if !reflect.DeepEqual(baseline, collaborationFileModesTree(t, c.home)) {
				t.Fatal("lifecycle preview changed complete home bytes/inventory/modes/mtimes")
			}
			if _, err := os.Stat(filepath.Join(provider, "forbidden")); !os.IsNotExist(err) {
				t.Fatal("preview crossed transport tripwire")
			}
			t.Logf("condition=%s GETs=%d exit=%d; exact home preserved", mode, wantCalls, code)
		})
	}
	// The sentinel's survival discriminates startup cleanup, not a dead fixture.
	if _, _, code := c.run("sync", "--help"); code != 0 {
		t.Fatal("ordinary startup control failed")
	}
	if _, err := os.Stat(incognito); !os.IsNotExist(err) {
		t.Fatal("ordinary startup did not consume the same abandoned sentinel")
	}
}

// Preserve duplicate spelling in raw stdin rather than constructing a map
// that would erase the exact request condition before the CLI receives it.
func missionPollRequestControl(mode, canonical string) string {
	appendMember := func(raw, member string) string {
		return strings.TrimSuffix(raw, "}") + "," + member + "}"
	}
	switch mode {
	case "request-reordered":
		return " \n" + `{"expected_github_login":"fixture-login","binding_ids":["lifecycle-42"],"local_project":"LifecycleDemo","schema_version":1}` + "\t\n"
	case "request-escaped-name":
		return strings.Replace(canonical, `"local_project"`, `"\u006cocal_project"`, 1)
	case "request-zero-limit":
		return appendMember(canonical, `"limit":0`)
	case "request-suffix-duplicate":
		return appendMember(strings.Replace(canonical, `["lifecycle-42"]`, `["lifecycle-42","lifecycle-42"]`, 1), `"limit":1`)
	case "request-exact-limit":
		return canonical + strings.Repeat(" ", (2<<20)-len(canonical))
	case "request-over-limit":
		return canonical + strings.Repeat(" ", (2<<20)+1-len(canonical))
	case "request-duplicate-schema":
		return appendMember(strings.Replace(canonical, `"schema_version":1`, `"schema_version":2`, 1), `"schema_version":1`)
	case "request-duplicate-project":
		return appendMember(strings.Replace(canonical, `"local_project":"LifecycleDemo"`, `"local_project":"private-input-canary"`, 1), `"local_project":"LifecycleDemo"`)
	case "request-duplicate-account":
		return appendMember(strings.Replace(canonical, `"expected_github_login":"fixture-login"`, `"expected_github_login":"private-input-canary"`, 1), `"expected_github_login":"fixture-login"`)
	case "request-duplicate-bindings":
		return appendMember(strings.Replace(canonical, `"binding_ids":["lifecycle-42"]`, `"binding_ids":["private-input-canary"]`, 1), `"binding_ids":["lifecycle-42"]`)
	case "request-duplicate-limit":
		return appendMember(appendMember(canonical, `"limit":101`), `"limit":1`)
	case "request-equal-duplicate":
		return appendMember(canonical, `"schema_version":1`)
	case "request-escaped-duplicate":
		return appendMember(canonical, `"\u006cocal_project":"LifecycleDemo"`)
	case "request-case-alias":
		return strings.Replace(canonical, `"local_project"`, `"Local_Project"`, 1)
	case "request-null-limit":
		return appendMember(canonical, `"limit":null`)
	case "request-null-suffix":
		return appendMember(strings.Replace(canonical, `["lifecycle-42"]`, `["lifecycle-42",null]`, 1), `"limit":1`)
	case "request-missing-member":
		return strings.Replace(canonical, `"schema_version":1,`, "", 1)
	case "request-unknown-member":
		return appendMember(canonical, `"private-input-canary":true`)
	case "request-wrong-type":
		return strings.Replace(canonical, `"local_project":"LifecycleDemo"`, `"local_project":42`, 1)
	case "request-trailing":
		return canonical + "{}"
	case "request-malformed":
		return strings.TrimSuffix(canonical, "}")
	case "request-null-object":
		return "null"
	default:
		return canonical
	}
}
