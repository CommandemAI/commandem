package setupstate

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func permissionFixture() (*PermissionReport, PermissionContext) {
	now := time.Date(2026, time.October, 17, 12, 0, 0, 0, time.UTC)
	context := PermissionContext{Now: now, AppLaunchedAt: now.Add(-2 * time.Hour),
		SupportedSchemaVersion: 7, ExpectedAppBuild: "fixture-build", ExpectedBundleID: "fixture.permissions"}
	// Version 7 is a synthetic caller binding, not a proposed producer version.
	report := &PermissionReport{SchemaVersion: 7, WrittenAt: now.Add(-time.Minute),
		AppBuild: context.ExpectedAppBuild, BundleID: context.ExpectedBundleID,
		Observations: map[PermissionID]PermissionObservation{
			Notifications: {State: PermissionGranted, DetectedVia: "fixture-observer", CheckedAt: now.Add(-time.Minute)},
		}}
	return report, context
}

func permissionItem(t *testing.T, projection PermissionProjection, id PermissionID) PermissionItem {
	t.Helper()
	var found *PermissionItem
	for _, item := range projection.Items {
		if item.ID == id {
			if found != nil {
				t.Fatal("projection contains duplicate policy identifiers")
			}
			copy := item
			found = &copy
		}
	}
	if found == nil {
		t.Fatal("projection omitted a catalog permission")
	}
	return *found
}

func TestPermissionsFreshReportedGrantAndIndependentUnknown(t *testing.T) {
	report, context := permissionFixture()
	got := ProjectPermissions(report, context)
	if !got.ReportFresh || got.ReportReason != "current" {
		t.Fatal("delivered fresh metadata was not admitted")
	}
	if item := permissionItem(t, got, Notifications); item.State != PermissionGranted || item.Reason != "reported" {
		t.Fatal("delivered fresh reported grant was not preserved")
	}
	if item := permissionItem(t, got, Microphone); item.State != PermissionUnknown || item.Reason != "observation_missing" {
		t.Fatal("a different permission borrowed the reported grant")
	}
}

func TestPermissionsReportStaleIsUnknown(t *testing.T) {
	for _, kind := range []string{"expired", "predates_launch"} {
		t.Run(kind, func(t *testing.T) {
			report, context := permissionFixture()
			if kind == "expired" {
				context.AppLaunchedAt = context.Now.Add(-48 * time.Hour)
				report.WrittenAt = context.Now.Add(-PermissionEvidenceMaxAge - time.Nanosecond)
			} else {
				report.WrittenAt = context.AppLaunchedAt.Add(-time.Nanosecond)
			}
			observation := report.Observations[Notifications]
			observation.CheckedAt = report.WrittenAt
			report.Observations[Notifications] = observation
			got := ProjectPermissions(report, context)
			item := permissionItem(t, got, Notifications)
			if got.ReportFresh || got.ReportReason != "report_"+kind || item.State != PermissionUnknown || item.Reason != got.ReportReason {
				t.Fatal("stale/pre-launch report retained a grant or lost its fixed cause")
			}
		})
	}
}

func TestPermissionsFreshnessBoundaryDoesNotExpireExactly24Hours(t *testing.T) {
	report, context := permissionFixture()
	context.AppLaunchedAt = context.Now.Add(-48 * time.Hour)
	report.WrittenAt = context.Now.Add(-PermissionEvidenceMaxAge)
	observation := report.Observations[Notifications]
	observation.CheckedAt = report.WrittenAt
	report.Observations[Notifications] = observation
	if got := ProjectPermissions(report, context); !got.ReportFresh || permissionItem(t, got, Notifications).State != PermissionGranted {
		t.Fatal("the documented older-than-24-hours boundary became inclusive")
	}
}

func TestPermissionsMissingOrUnsettledMetadataNeverGrants(t *testing.T) {
	cases := []struct {
		name   string
		change func(*PermissionReport, *PermissionContext)
	}{
		{"future_schema", func(r *PermissionReport, c *PermissionContext) { r.SchemaVersion = c.SupportedSchemaVersion + 1 }},
		{"old_schema", func(r *PermissionReport, c *PermissionContext) { r.SchemaVersion-- }},
		{"unset_schema", func(r *PermissionReport, c *PermissionContext) { c.SupportedSchemaVersion = 0 }},
		{"unset_now", func(r *PermissionReport, c *PermissionContext) { c.Now = time.Time{} }},
		{"unset_launch", func(r *PermissionReport, c *PermissionContext) { c.AppLaunchedAt = time.Time{} }},
		{"future_launch", func(r *PermissionReport, c *PermissionContext) { c.AppLaunchedAt = c.Now.Add(time.Second) }},
		{"unset_expected_build", func(r *PermissionReport, c *PermissionContext) { c.ExpectedAppBuild = "" }},
		{"unset_expected_bundle", func(r *PermissionReport, c *PermissionContext) { c.ExpectedBundleID = "" }},
		{"different_build", func(r *PermissionReport, c *PermissionContext) { r.AppBuild = "different-fixture-build" }},
		{"different_bundle", func(r *PermissionReport, c *PermissionContext) { r.BundleID = "different.fixture" }},
		{"missing_build", func(r *PermissionReport, c *PermissionContext) { r.AppBuild = "" }},
		{"malformed_bundle", func(r *PermissionReport, c *PermissionContext) { r.BundleID = "fixture\x00identity" }},
		{"invalid_utf8", func(r *PermissionReport, c *PermissionContext) { r.AppBuild = string([]byte{0xff}) }},
		{"unbounded_identity", func(r *PermissionReport, c *PermissionContext) { r.AppBuild = strings.Repeat("a", 257) }},
		{"missing_written_at", func(r *PermissionReport, c *PermissionContext) { r.WrittenAt = time.Time{} }},
		{"future_written_at", func(r *PermissionReport, c *PermissionContext) { r.WrittenAt = c.Now.Add(time.Nanosecond) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			report, context := permissionFixture()
			tc.change(report, &context)
			got := ProjectPermissions(report, context)
			if got.ReportFresh || permissionItem(t, got, Notifications).State != PermissionUnknown {
				t.Fatal("unknown or mismatched metadata manufactured a grant")
			}
		})
	}
	_, context := permissionFixture()
	got := ProjectPermissions(nil, context)
	if got.ReportFresh || got.ReportReason != "report_missing" || permissionItem(t, got, Notifications).State != PermissionUnknown {
		t.Fatal("absent report manufactured evidence")
	}
}

func TestPermissionsFreshReportCannotRefreshOldOrMalformedObservation(t *testing.T) {
	cases := []struct {
		name   string
		change func(*PermissionObservation, *PermissionContext)
	}{
		{"missing_check", func(o *PermissionObservation, c *PermissionContext) { o.CheckedAt = time.Time{} }},
		{"future_check", func(o *PermissionObservation, c *PermissionContext) { o.CheckedAt = c.Now.Add(time.Nanosecond) }},
		{"check_after_report", func(o *PermissionObservation, c *PermissionContext) { o.CheckedAt = c.Now }},
		{"pre_launch_check", func(o *PermissionObservation, c *PermissionContext) {
			o.CheckedAt = c.AppLaunchedAt.Add(-time.Nanosecond)
		}},
		{"expired_check", func(o *PermissionObservation, c *PermissionContext) {
			c.AppLaunchedAt = c.Now.Add(-48 * time.Hour)
			o.CheckedAt = c.Now.Add(-PermissionEvidenceMaxAge - time.Nanosecond)
		}},
		{"unknown_state", func(o *PermissionObservation, c *PermissionContext) { o.State = "future_state" }},
		{"policy_override", func(o *PermissionObservation, c *PermissionContext) { o.State = PermissionNotNeeded }},
		{"missing_detection", func(o *PermissionObservation, c *PermissionContext) { o.DetectedVia = "" }},
		{"malformed_detection", func(o *PermissionObservation, c *PermissionContext) { o.DetectedVia = "fixture\ncanary" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			report, context := permissionFixture()
			observation := report.Observations[Notifications]
			tc.change(&observation, &context)
			report.Observations[Notifications] = observation
			got := ProjectPermissions(report, context)
			item := permissionItem(t, got, Notifications)
			if !got.ReportFresh || item.State != PermissionUnknown || !strings.HasPrefix(item.Reason, "observation_") {
				t.Fatal("fresh report metadata overrode invalid observation evidence")
			}
		})
	}
}

func TestPermissionsKnownReportedStatesRemainDistinct(t *testing.T) {
	for _, state := range []PermissionState{PermissionPromptOnUse, PermissionNeedsGrant, PermissionAwaitingUser,
		PermissionGranted, PermissionStale, PermissionNeedsRelaunch, PermissionDenied, PermissionTimedOut, PermissionUnknown} {
		t.Run(string(state), func(t *testing.T) {
			report, context := permissionFixture()
			observation := report.Observations[Notifications]
			observation.State = state
			report.Observations[Notifications] = observation
			if item := permissionItem(t, ProjectPermissions(report, context), Notifications); item.State != state || item.Reason != "reported" {
				t.Fatal("a known reported state was silently promoted or erased")
			}
		})
	}
}

func TestPermissionsCatalogMarksFDANotNeededAndInputMonitoringTestOnly(t *testing.T) {
	report, context := permissionFixture()
	report.Observations[FullDiskAccess] = report.Observations[Notifications]
	for _, input := range []*PermissionReport{nil, report} {
		got := ProjectPermissions(input, context)
		fda := permissionItem(t, got, FullDiskAccess)
		monitoring := permissionItem(t, got, InputMonitoring)
		if fda.Need != NeedNotNeeded || fda.State != PermissionNotNeeded || fda.Reason != "policy_not_needed" || monitoring.Need != NeedTestOnly {
			t.Fatal("supplied evidence or its absence changed permission-need policy")
		}
	}
	catalog := PermissionsCatalog()
	seen := map[PermissionID]bool{}
	for _, definition := range catalog {
		if seen[definition.ID] || definition.Label == "" || definition.NeededFor == "" {
			t.Fatal("catalog has missing or duplicate authored policy")
		}
		seen[definition.ID] = true
	}
	catalog[0].Need, catalog[0].Label = NeedNotNeeded, "fixture mutation"
	if next := PermissionsCatalog(); next[0].Need == NeedNotNeeded || next[0].Label == "fixture mutation" {
		t.Fatal("a caller mutated shared catalog policy")
	}
}

func TestPermissionsProjectionDoesNotEchoIdentityDetectionOrSigningCanaries(t *testing.T) {
	report, context := permissionFixture()
	canaries := []string{"sk-synthetic-private-canary", "Developer ID Application: synthetic signer", "Apple Development: synthetic signer"}
	report.AppBuild, context.ExpectedAppBuild = canaries[0], canaries[0]
	report.BundleID, context.ExpectedBundleID = canaries[1], canaries[1]
	observation := report.Observations[Notifications]
	observation.DetectedVia = canaries[2]
	report.Observations[Notifications] = observation
	report.Observations[PermissionID("private-unknown-permission-canary")] = observation
	got := ProjectPermissions(report, context)
	if permissionItem(t, got, Notifications).State != PermissionGranted {
		t.Fatal("canary fixture did not deliver accepted typed evidence")
	}
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal("projection did not encode")
	}
	for _, canary := range append(canaries, "private-unknown-permission-canary") {
		if strings.Contains(string(raw), canary) {
			t.Fatal("projection echoed caller-supplied private metadata")
		}
	}
}

func TestPermissionsProjectionDoesNotMutateEvidenceOrEarlierResults(t *testing.T) {
	report, context := permissionFixture()
	before, err := json.Marshal(report)
	if err != nil {
		t.Fatal("typed fixture did not encode")
	}
	first := ProjectPermissions(report, context)
	first.Items[0].Label = "fixture-mutated-view"
	second := ProjectPermissions(report, context)
	after, err := json.Marshal(report)
	if err != nil || string(before) != string(after) || second.Items[0].Label == "fixture-mutated-view" {
		t.Fatal("projection changed supplied evidence or shared prior view state")
	}
}
