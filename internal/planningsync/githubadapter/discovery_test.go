package githubadapter

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

type fakeRunner struct {
	projects     []byte
	milestones   []byte
	projectErr   error
	milestoneErr error
	calls        [][]string
}

func (f *fakeRunner) Run(_ context.Context, args ...string) ([]byte, error) {
	f.calls = append(f.calls, append([]string(nil), args...))
	if len(args) > 1 && args[1] == "user" {
		return []byte("authenticated-user\n"), nil
	}
	if len(args) > 1 && args[1] == "graphql" {
		return f.projects, f.projectErr
	}
	return f.milestones, f.milestoneErr
}

func TestDiscoverSeparatesMilestonesAndLinkedProjectsWithUnknownWrites(t *testing.T) {
	runner := &fakeRunner{
		projects:   []byte(`{"data":{"repository":{"nameWithOwner":"owner/private","isPrivate":true,"hasIssuesEnabled":true,"projectsV2":{"nodes":[{"id":"PVT_2","number":2,"title":"Roadmap","url":"https://example.invalid/p/2","public":false,"owner":{"login":"owner"}}],"pageInfo":{"hasNextPage":false}}}}}`),
		milestones: []byte(`[{"number":3,"node_id":"MI_3","title":"Release","state":"open","html_url":"https://example.invalid/m/3"}]`),
	}
	report, err := Discover(context.Background(), runner, "owner/private", "acct", "work")
	if err != nil {
		t.Fatal(err)
	}
	if report.AuthenticationSource != "gh_cli_current" || report.AuthenticatedLogin != "authenticated-user" || report.Private == nil || !*report.Private || report.Issues.Read != Supported || report.Issues.Create != Unknown || report.MilestoneOperations.Read != Supported || report.MilestoneOperations.Create != Unknown || report.ProjectV2Operations.Read != Supported || report.ProjectV2Operations.Update != Unknown {
		t.Fatalf("operations=%#v %#v %#v private=%v", report.Issues, report.MilestoneOperations, report.ProjectV2Operations, report.Private)
	}
	if len(report.CampaignDestinations) != 3 || report.CampaignDestinations[0].Kind != "local_only" || report.EvidenceRevision == "" {
		t.Fatalf("destinations=%#v evidence=%q", report.CampaignDestinations, report.EvidenceRevision)
	}
	projectMapping := CampaignMapping{CampaignID: "campaign-1", DestinationKind: "project_v2", RemoteID: "PVT_2", EvidenceRevision: report.EvidenceRevision}
	if err := ValidateCampaignMapping(report, projectMapping); err != nil {
		t.Fatal(err)
	}
	tampered := report
	tampered.ProjectsV2 = append([]ProjectV2(nil), report.ProjectsV2...)
	tampered.ProjectsV2[0].Title = "Changed"
	if err := ValidateCampaignMapping(tampered, projectMapping); err == nil || !strings.Contains(err.Error(), "exact discovery") {
		t.Fatalf("tampered mapping error=%v", err)
	}

	again, err := Discover(context.Background(), &fakeRunner{projects: runner.projects, milestones: runner.milestones}, "owner/private", "acct", "work")
	if err != nil || !reflect.DeepEqual(report, again) {
		t.Fatalf("discovery not deterministic: err=%v\n%#v\n%#v", err, report, again)
	}
}

func TestDiscoverNeverInventsProjectsWhenGraphQLIsUnavailable(t *testing.T) {
	report, err := Discover(context.Background(), &fakeRunner{
		projectErr: errors.New("forbidden"),
		milestones: []byte(`[{"number":1,"node_id":"MI_1","title":"Only milestone","state":"open"}]`),
	}, "owner/repo", "default", "default")
	if err != nil {
		t.Fatal(err)
	}
	if !report.Partial || report.ProjectV2Operations.Read != Unavailable || report.MilestoneOperations.Read != Supported || len(report.ProjectsV2) != 0 || len(report.CampaignDestinations) != 2 {
		t.Fatalf("partial discovery=%#v", report)
	}
	for _, option := range report.CampaignDestinations {
		if option.Kind == "project_v2" {
			t.Fatalf("unavailable Projects leaked as destination: %#v", option)
		}
	}
	if err := ValidateCampaignMapping(report, CampaignMapping{CampaignID: "c", DestinationKind: "project_v2", RemoteID: "invented", EvidenceRevision: report.EvidenceRevision}); err == nil {
		t.Fatal("invented Project mapping accepted")
	}
}

func TestDiscoverTreatsInvalidProviderPayloadAsPartialWithoutLeakingIt(t *testing.T) {
	report, err := Discover(context.Background(), &fakeRunner{projects: []byte(`{"token":"sensitive"}`), milestones: []byte(`not-json`)}, "owner/repo", "acct", "profile")
	if err != nil {
		t.Fatal(err)
	}
	if !report.Partial || len(report.Limits) != 2 || strings.Contains(strings.Join(report.Limits, " "), "sensitive") || len(report.CampaignDestinations) != 1 || report.CampaignDestinations[0].Kind != "local_only" {
		t.Fatalf("invalid response report=%#v", report)
	}
}

func TestDiscoverRejectsAmbiguousRepositoryAndIdentity(t *testing.T) {
	for _, repository := range []string{"repo", "owner/repo/extra", "owner/repo.git", "owner/has space"} {
		if _, err := Discover(context.Background(), &fakeRunner{}, repository, "account", "profile"); err == nil {
			t.Fatalf("repository %q accepted", repository)
		}
	}
	if _, err := Discover(context.Background(), &fakeRunner{}, "owner/repo", "", "profile"); err == nil {
		t.Fatal("empty account accepted")
	}
}

func TestDiscoverRefusesToMisattributeAnUnknownCLIIdentity(t *testing.T) {
	runner := &fakeRunner{
		projects:   []byte(`{"data":{"repository":{"nameWithOwner":"owner/repo","isPrivate":true,"hasIssuesEnabled":true,"projectsV2":{"nodes":[],"pageInfo":{"hasNextPage":false}}}}}`),
		milestones: []byte(`[]`),
	}
	runner.calls = nil
	// A purpose-built runner makes the auth probe fail while the resource
	// queries would otherwise succeed. Discovery must not label those resources
	// with a requested account/Profile it cannot tie to an authenticated login.
	_, err := Discover(context.Background(), authFailureRunner{delegate: runner}, "owner/repo", "work", "release")
	if err == nil || !strings.Contains(err.Error(), "authentication identity") {
		t.Fatalf("unknown CLI identity accepted: %v", err)
	}
}

type authFailureRunner struct{ delegate Runner }

func (r authFailureRunner) Run(ctx context.Context, args ...string) ([]byte, error) {
	if len(args) > 1 && args[1] == "user" {
		return nil, errors.New("not logged in")
	}
	return r.delegate.Run(ctx, args...)
}
