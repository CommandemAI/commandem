package e2e

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/planningsync/githubadapter"
	"github.com/CommandemAI/commandem/internal/registry"
)

func TestMissionPollCLIRealTransportAcceptedOwnerAndStrictNoWriteControls(t *testing.T) {
	c := newCLI(t)
	dir := c.gitRepo("PollDemo")
	manifestPath := filepath.Join(dir, registry.ManifestName)
	manifest := `name = "PollDemo"
[[mission]]
id = "m-1234abcd"
title = "Accepted baseline title"
status = "now"
issue = 42
`
	if err := os.WriteFile(manifestPath, []byte(manifest), 0600); err != nil {
		t.Fatal(err)
	}
	provider := t.TempDir()
	logPath := filepath.Join(provider, "calls")
	tripwire := filepath.Join(provider, "forbidden")
	script := `#!/bin/sh
printf '%s\n' "$*" >> "$POLL_FIXTURE/calls"
case "$1:$2:$3:$4:$5:$6" in
  api:--hostname:github.com:--method:GET:user) printf 'fixture-login\n' ;;
  api:--hostname:github.com:--method:GET:repos/fixture/private) printf '{"full_name":"fixture/private","private":true,"fork":false,"has_issues":true}' ;;
  api:--hostname:github.com:--method:GET:repos/fixture/private/issues/42) cat "$POLL_FIXTURE/issue.json" ;;
  repo:view:--json:nameWithOwner,url::) printf '{"nameWithOwner":"fixture/private","url":"https://github.com/fixture/private"}' ;;
  issue:view:42:--json:state,title,body:) printf '{"title":"Accepted baseline title","state":"OPEN","body":""}' ;;
  issue:edit:42:--title:*) if [ "$POLL_FAIL_EDIT" = 1 ]; then exit 1; fi ;;
  *) printf 'rejected' > "$POLL_FIXTURE/forbidden"; exit 99 ;;
esac
`
	if err := os.WriteFile(filepath.Join(provider, "gh"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	issue := []byte(`{"number":42,"node_id":"I_poll_fixture","url":"https://api.github.com/repos/fixture/private/issues/42","title":"Accepted baseline title","state":"open","updated_at":"2026-10-09T14:00:00Z","is_pull_request":false}`)
	if err := os.WriteFile(filepath.Join(provider, "issue.json"), issue, 0600); err != nil {
		t.Fatal(err)
	}
	env := []string{"PATH=" + provider + ":" + os.Getenv("PATH"), "POLL_FIXTURE=" + provider, "COMMANDEM_NO_ROADMAP_AUTOSYNC=1"}
	// Deliver a forbidden mutation to the actual transport tripwire first.
	control := exec.Command(filepath.Join(provider, "gh"), "api", "--method", "PATCH", "repos/fixture/private/issues/42")
	control.Env = append(os.Environ(), "POLL_FIXTURE="+provider)
	if control.Run() == nil {
		t.Fatal("transport tripwire never went red")
	}
	if raw, err := os.ReadFile(tripwire); err != nil || string(raw) != "rejected" {
		t.Fatal("forbidden mutation was not recorded")
	}
	_ = os.Remove(tripwire)
	_ = os.Remove(logPath)
	binding := planningsync.Binding{ID: "poll-fixture", LocalProject: "PollDemo", RemoteContainer: "fixture/private",
		Connection: planningsync.ConnectionRef{Provider: githubadapter.Provider, Account: "fixture-login", Profile: "work"},
		Direction:  planningsync.DirectionBidirectional, Authority: planningsync.AuthorityLocalPrimary,
		RemoteObject: &planningsync.RemoteObjectRef{Source: planningsync.ObjectRef{Project: "PollDemo", Kind: planningsync.KindMission, ID: "m-1234abcd"}, RemoteKind: "issue", RemoteID: "42"},
		Mapping: planningsync.MappingProfile{Version: "poll-v1", Kinds: map[planningsync.ObjectKind]planningsync.KindMapping{
			planningsync.KindMission: {RemoteKind: "issue", ProjectionMode: planningsync.ProjectionObject,
				Fields:        map[planningsync.Field]string{planningsync.FieldTitle: "title", planningsync.FieldStatus: "state"},
				ValueMappings: map[planningsync.Field]map[string]string{planningsync.FieldStatus: {"now": "open", "next": "open", "done": "closed"}}}}}}
	raw, _ := json.Marshal(binding)
	store := collabsync.NewOperationsStore(filepath.Join(c.home, "Library", "Application Support", "commandem", "collaboration-operations.json"), nil)
	if err := store.SaveCapabilityBinding(collabsync.CapabilityBinding{ID: binding.ID, Capability: planningsync.RuntimeCapability, Provider: githubadapter.Provider,
		Account: binding.Connection.Account, Profile: binding.Connection.Profile, LocalProject: binding.LocalProject, RemoteContainer: binding.RemoteContainer,
		Direction: string(binding.Direction), Authority: string(binding.Authority), PushEnabled: true, PullEnabled: true, MappingVersion: binding.Mapping.Version,
		CapabilityRevision: "fixture-v1", Credential: collabsync.CredentialReference{Profile: "work"}, Contract: raw}); err != nil {
		t.Fatal(err)
	}
	if _, stderr, code := c.runEnv(env, "roadmap", "PollDemo", "--sync"); code != 0 || stderr != "" {
		t.Fatalf("accepted owner sync: exit=%d %s", code, stderr)
	}
	state, _, err := collabsync.InspectOperationsState(store)
	var accepted githubadapter.MissionReconciliationContract
	if err != nil || json.Unmarshal(state.CapabilityBindings[0].Contract, &accepted) != nil || accepted.Stamp == nil || accepted.Stamp.NodeID != "I_poll_fixture" {
		t.Fatal("real accepted owner path did not record the verified baseline")
	}
	baseline, _ := os.ReadFile(store.Path())
	// A failed existing-owner write must leave the field stamp untouched.
	localEdit := strings.Replace(manifest, "Accepted baseline title", "Local divergent title", 1)
	if err := os.WriteFile(manifestPath, []byte(localEdit), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, code := c.runEnv(append(env, "POLL_FAIL_EDIT=1"), "roadmap", "PollDemo", "--sync"); code != 0 {
		t.Fatal("legacy offline-tolerant sync changed its exit contract")
	}
	afterFailedWrite, _ := os.ReadFile(store.Path())
	if !bytes.Equal(baseline, afterFailedWrite) {
		t.Fatal("failed owner write advanced the field baseline")
	}
	// Read-only preview sees a discriminating concurrent title conflict.
	issue = bytes.Replace(issue, []byte("Accepted baseline title"), []byte("Remote divergent title"), 1)
	if err := os.WriteFile(filepath.Join(provider, "issue.json"), issue, 0600); err != nil {
		t.Fatal(err)
	}
	help, _, code := c.run("sync", "--help")
	if code != 0 {
		t.Fatal("sync flag inventory unavailable")
	}
	// An abandoned incognito directory would be purged by ordinary startup.
	incognito := filepath.Join(filepath.Dir(store.Path()), "incognito", "poll-sentinel")
	if err := os.MkdirAll(incognito, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(incognito, "tombstone.json"), []byte(`{"schema_version":1,"pid":2147483647}`), 0600); err != nil {
		t.Fatal(err)
	}
	before := collaborationFileModesTree(t, c.home)
	_ = os.Remove(logPath)
	request := `{"schema_version":1,"local_project":"PollDemo","binding_ids":["poll-fixture"],"expected_github_login":"fixture-login"}`
	// runStdin passes only HOME/PATH; the provider fixture location is supplied
	// by a test-only wrapper, not by any real auth/credential environment.
	wrapper := "#!/bin/sh\nexport POLL_FIXTURE=" + pollFixtureShellQuote(provider) + "\nexec " + pollFixtureShellQuote(filepath.Join(provider, "gh")) + " \"$@\"\n"
	pathDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(pathDir, "gh"), []byte(wrapper), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", pathDir+":"+os.Getenv("PATH"))
	out, stderr, code := c.runStdin(request, "sync", "planning", "--preview-mission-poll", "-", "--dry-run", "--json")
	var response struct {
		Preview githubadapter.MissionPollPreview `json:"preview"`
	}
	if code != 0 || stderr != "" || json.Unmarshal([]byte(out), &response) != nil || response.Preview.Polled != 1 || !response.Preview.Entries[0].HasConflicts {
		t.Fatalf("real dry-run conflict: exit=%d stderr=%s output=%s", code, stderr, out)
	}
	if strings.Contains(out, "Local divergent title") || strings.Contains(out, "Remote divergent title") {
		t.Fatal("preview emitted private field values")
	}
	// Prefix-flag syntax is invalid here, but it must be refused through the
	// same no-startup boundary rather than purging state before rejection.
	out, stderr, code = c.runStdin(request, "--json", "sync", "planning", "--preview-mission-poll", "-", "--dry-run")
	if code != 2 || out != "" || strings.Contains(stderr, "purged") {
		t.Fatalf("prefix-flag refusal crossed startup: exit=%d stderr=%s", code, stderr)
	}
	calls, _ := os.ReadFile(logPath)
	if strings.Count(string(calls), "api --hostname github.com --method GET") != 3 || strings.Contains(string(calls), "issue edit") || strings.Contains(string(calls), "PATCH") {
		t.Fatal("preview did not deliver exactly the fixed GET transport")
	}
	if !reflect.DeepEqual(before, collaborationFileModesTree(t, c.home)) {
		t.Fatal("dry-run wrote local state or ran startup cleanup")
	}
	if _, err := os.Stat(tripwire); !os.IsNotExist(err) {
		t.Fatal("preview hit the forbidden-command tripwire")
	}
	// Every irrelevant real flag is refused before private input or gh access.
	pattern := regexp.MustCompile(`(?m)^\s+(?:-[a-zA-Z],\s+)?--([a-z0-9-]+)\s+(\S+)`)
	for _, match := range pattern.FindAllStringSubmatch(help, -1) {
		name := match[1]
		if name == "preview-mission-poll" || name == "dry-run" || name == "json" || name == "help" {
			continue
		}
		value := "false"
		if match[2] == "string" {
			value = ""
		}
		_, stderr, code := c.runStdin("private-input-canary", "sync", "planning", "--preview-mission-poll", "-", "--dry-run", "--json", "--"+name+"="+value)
		if code != 2 || strings.Contains(stderr, "canary") || strings.Contains(stderr, "unreadable") {
			t.Fatalf("irrelevant %s was not refused before input: exit=%d %s", name, code, stderr)
		}
	}
	if !reflect.DeepEqual(before, collaborationFileModesTree(t, c.home)) {
		t.Fatal("invalid dry-run flags wrote local state")
	}
	afterCalls, _ := os.ReadFile(logPath)
	if !bytes.Equal(calls, afterCalls) {
		t.Fatal("invalid flag combinations contacted gh")
	}
	// Validate that the retained sentinel would actually discriminate normal
	// startup, rather than merely living in a directory cleanup never visits.
	if _, _, code := c.run("sync", "--help"); code != 0 {
		t.Fatal("normal-startup control failed")
	}
	if _, err := os.Stat(incognito); !os.IsNotExist(err) {
		t.Fatal("normal-startup control did not purge the abandoned sentinel")
	}
}

func pollFixtureShellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}
