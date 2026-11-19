package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/planningsync/roadmapsource"
	"github.com/CommandemAI/commandem/internal/registry"
)

func TestPlanningCampaignPreviewCLIReadsExactSourceWithoutEffects(t *testing.T) {
	c := newCLI(t)
	dir := c.gitRepo("CampaignDemo")
	manifestPath := filepath.Join(dir, registry.ManifestName)
	manifest := []byte(`name = "CampaignDemo"
[[campaign]]
id = "c-1234abcd"
title = "Release"
why = "Audited release"
status = "next"
due = "2026-10-09"
[[campaign.comment]]
text = "thread-only-content"
[[campaign]]
id = "c-11111111"
title = "Release"
why = "not-selected"
`)
	if err := os.WriteFile(manifestPath, manifest, 0600); err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	marker := filepath.Join(bin, "provider-called")
	for _, name := range []string{"gh", "claude", "codex", "gemini"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(fmt.Sprintf("#!/bin/sh\nprintf called > %q\nexit 99\n", marker)), 0700); err != nil {
			t.Fatal(err)
		}
	}
	// Prove the tripwire detects a call. runStdin deliberately passes only
	// HOME/PATH, so a marker supplied via an ambient env var would be vacuous.
	if err := exec.Command(filepath.Join(bin, "gh")).Run(); err == nil {
		t.Fatal("provider tripwire did not refuse")
	}
	if raw, err := os.ReadFile(marker); err != nil || string(raw) != "called" {
		t.Fatal("provider tripwire did not record the positive control")
	}
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	binding := planningsync.Binding{
		ID: "campaign-binding", LocalProject: "CampaignDemo", RemoteContainer: "fixture/private",
		Connection: planningsync.ConnectionRef{Provider: "fixture", Account: "demo", Profile: "work"},
		Direction:  planningsync.DirectionBidirectional, Authority: planningsync.AuthorityLocalPrimary,
		RemoteObject: &planningsync.RemoteObjectRef{Source: planningsync.ObjectRef{Project: "CampaignDemo", Kind: planningsync.KindCampaign, ID: "c-1234abcd"}, RemoteKind: "milestone", RemoteID: "42"},
		Mapping: planningsync.MappingProfile{Version: "fixture-v1", Kinds: map[planningsync.ObjectKind]planningsync.KindMapping{
			planningsync.KindCampaign: {RemoteKind: "milestone", ProjectionMode: planningsync.ProjectionObject,
				Fields: map[planningsync.Field]string{planningsync.FieldTitle: "title", planningsync.FieldStatus: "state"}},
		}},
	}
	caps := planningsync.Capabilities{Provider: "fixture", EvidenceRevision: "fixture-only", Kinds: map[planningsync.ObjectKind]planningsync.KindCapability{
		planningsync.KindCampaign: {RemoteKinds: []string{"milestone"}, ProjectionModes: []planningsync.ProjectionMode{planningsync.ProjectionObject},
			Operations: []planningsync.Operation{planningsync.OperationUpdate}, WritableFields: []string{"title", "state"},
			PrivateResources: collabsync.Capability{Support: collabsync.SupportUnsupported, Reason: "fixture does not certify private delivery"}},
	}}
	request := map[string]any{"schema_version": 1, "local_project": "CampaignDemo", "campaign_id": "c-1234abcd",
		"binding": binding, "capabilities": caps, "operation": planningsync.OperationUpdate}
	run := func(request any, args ...string) (string, string, int) {
		t.Helper()
		raw, err := json.Marshal(request)
		if err != nil {
			t.Fatal(err)
		}
		return c.runStdin(string(raw), args...)
	}
	args := []string{"sync", "planning", "--preview-campaign", "-", "--json"}
	out, stderr, code := run(request, args...)
	if code != 0 {
		t.Fatalf("preview failed: %s", stderr)
	}
	var response struct {
		Preview planningsync.Preview             `json:"preview"`
		Source  roadmapsource.CampaignProjection `json:"campaign_source"`
	}
	if err := json.Unmarshal([]byte(out), &response); err != nil {
		t.Fatal(err)
	}
	if response.Source.Source.Ref.ID != "c-1234abcd" || len(response.Source.Omissions) != 1 || len(response.Preview.Losses) == 0 || strings.Contains(out, "thread-only-content") || strings.Contains(out, "not-selected") {
		t.Fatalf("source isolation/omission/loss contract wrong: %s", out)
	}
	common, stderr, code := run(planningsync.PreviewRequest{SchemaVersion: 1, Source: response.Source.Source, Binding: binding, Capabilities: caps, Operation: planningsync.OperationUpdate}, "sync", "planning", "--preview", "-", "--json")
	if code != 0 {
		t.Fatal(stderr)
	}
	var commonResponse struct {
		Preview planningsync.Preview `json:"preview"`
	}
	if err := json.Unmarshal([]byte(common), &commonResponse); err != nil || commonResponse.Preview.Digest != response.Preview.Digest {
		t.Fatal("real Campaign CLI bypassed common preview")
	}
	if replay, _, code := run(request, args...); code != 0 || replay != out {
		t.Fatal("real CLI output was not byte-stable")
	}
	for _, invalid := range []struct {
		field string
		value any
	}{
		{"local_project", "Campaign"}, {"campaign_id", "Release"}, {"campaign_id", "1"},
		{"campaign_id", "c-ffffffff"}, {"schema_version", 2}, {"expected_source_revision", "stale"},
	} {
		old, existed := request[invalid.field]
		request[invalid.field] = invalid.value
		if stdout, stderr, code := run(request, args...); code == 0 || stdout != "" || stderr == "" {
			t.Fatalf("invalid input did not fail cleanly: %s exit=%d stdout=%s", invalid.field, code, stdout)
		}
		if existed {
			request[invalid.field] = old
		} else {
			delete(request, invalid.field)
		}
	}
	for _, conflicting := range [][]string{
		{"sync", "notion", "--preview-campaign", "-", "--json"},
		{"sync", "collaboration", "--preview-campaign", "-", "--json"},
		{"sync", "planning", "--preview-campaign", "-", "--preview-mission", "-", "--json"},
		{"sync", "planning", "--preview-campaign", "", "--json"},
	} {
		if stdout, _, code := run(request, conflicting...); code != 2 || stdout != "" {
			t.Fatalf("scope/mode error not clean: %v code=%d stdout=%s", conflicting, code, stdout)
		}
	}
	after, err := os.ReadFile(manifestPath)
	if err != nil || !bytes.Equal(after, manifest) {
		t.Fatal("preview rewrote roadmap")
	}
	request["expected_source_revision"] = response.Source.Source.Revision
	changed := bytes.Replace(manifest, []byte("thread-only-content"), []byte("amended-thread-only-content"), 1)
	if err := os.WriteFile(manifestPath, changed, 0600); err != nil {
		t.Fatal(err)
	}
	if stdout, _, code := run(request, args...); code == 0 || stdout != "" {
		t.Fatal("stale omitted-comment edit accepted")
	}
	delete(request, "expected_source_revision")
	for _, invalid := range [][]byte{
		append(append([]byte(nil), manifest...), []byte("\n[[campaign]]\nid = \"c-1234abcd\"\ntitle = \"Duplicate\"\n")...),
		[]byte("broken = ["),
	} {
		if err := os.WriteFile(manifestPath, invalid, 0600); err != nil {
			t.Fatal(err)
		}
		if stdout, _, code := run(request, args...); code == 0 || stdout != "" {
			t.Fatal("duplicate or broken source accepted")
		}
	}
	for _, file := range []string{marker, filepath.Join(c.home, "Library", "Application Support", "commandem", "collaboration-operations.json")} {
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Fatalf("read-only preview produced side effect: %s", file)
		}
	}
}
