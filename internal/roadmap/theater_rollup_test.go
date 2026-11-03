package roadmap

import "testing"

// TestTheaterRollupAcrossProjects covers a theater spanning 2+ projects:
// Mission/Campaign counts must SUM across every member project, and a
// project's own non-theater-tagged Mission still counts toward its whole
// Mission rollup (matching the "groups Rollup()'s existing per-project
// rows" design -- the theater row never disagrees with what the plain
// per-project rollup already shows beside it).
func TestTheaterRollupAcrossProjects(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	mkProject(t, "Alpha", `
[[campaign]]
id = "c-alpha1"
title = "Launch"
status = "now"
theater = "Web"

[[campaign]]
id = "c-alpha2"
title = "Polish"
status = "done"
theater = "Web"

[[mission]]
id = "m-alpha1"
title = "Build landing"
status = "done"
campaign = "Launch"

[[mission]]
id = "m-alpha2"
title = "Ship landing"
status = "now"
campaign = "Launch"
`)
	mkProject(t, "Beta", `
[[campaign]]
id = "c-beta1"
title = "Docs"
status = "now"
theater = "web"

[[mission]]
id = "m-beta1"
title = "Write docs"
status = "done"
campaign = "Docs"

[[mission]]
id = "m-beta2"
title = "Review docs"
status = "now"
campaign = "Docs"

[[mission]]
title = "Unrelated"
status = "later"
`)

	rows, err := TheaterRollup()
	if err != nil {
		t.Fatalf("TheaterRollup: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1 (case-insensitive merge of Web/web): %+v", len(rows), rows)
	}
	row := rows[0]
	// First-seen casing wins (matches registry.TheaterOfProject's own
	// convention), here "Web" from Alpha since projects are walked in
	// registry.Load order.
	if row.Theater == "" {
		t.Fatal("theater name empty")
	}
	if len(row.Projects) != 2 || row.Projects[0] != "Alpha" || row.Projects[1] != "Beta" {
		t.Errorf("projects = %+v, want [Alpha Beta] sorted", row.Projects)
	}
	// Alpha: 1/2 Missions done. Beta: 1/3 Missions done (the Unrelated
	// mission, with no campaign at all, still counts toward Beta's own
	// whole-project total).
	if row.MissionsDone != 2 || row.MissionsTotal != 5 {
		t.Errorf("missions = %d/%d, want 2/5", row.MissionsDone, row.MissionsTotal)
	}
	// Alpha's theater campaigns: Launch (now) + Polish (done) = 2 total, 1
	// done. Beta's: Docs (now) = 1 total, 0 done. Combined 3 total, 1 done.
	if row.CampaignsDone != 1 || row.CampaignsTotal != 3 {
		t.Errorf("campaigns = %d/%d, want 1/3", row.CampaignsDone, row.CampaignsTotal)
	}
}

// TestTheaterRollupNoTheaters covers the "no theaters anywhere" case: a
// project with Missions and Campaigns but no Campaign.Theater declared
// anywhere must produce an empty rollup, not an error and not a row for
// an empty-string theater.
func TestTheaterRollupNoTheaters(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	mkProject(t, "Gamma", `
[[campaign]]
id = "c-gamma1"
title = "Internal"
status = "now"

[[mission]]
title = "Solo work"
status = "now"
campaign = "Internal"
`)

	rows, err := TheaterRollup()
	if err != nil {
		t.Fatalf("TheaterRollup: %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("rows = %+v, want none", rows)
	}
}

// TestTheaterRollupDisclosesMultiTheaterMembership covers a project whose
// own Campaigns span two theaters: the design is explicit that this must be
// DISCLOSED by contributing the project's full rollup to BOTH theater rows,
// never deduped or split proportionally between them -- partial theater
// membership is real information a consumer must see, not have hidden.
func TestTheaterRollupDisclosesMultiTheaterMembership(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	mkProject(t, "Delta", `
[[campaign]]
id = "c-delta-web"
title = "WebCamp"
status = "now"
theater = "web"

[[campaign]]
id = "c-delta-mobile"
title = "MobileCamp"
status = "done"
theater = "mobile"

[[mission]]
title = "Delta task"
status = "done"
campaign = "WebCamp"

[[mission]]
title = "Delta task2"
status = "now"
campaign = "MobileCamp"
`)

	rows, err := TheaterRollup()
	if err != nil {
		t.Fatalf("TheaterRollup: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2 (one per theater, disclosed not deduped): %+v", len(rows), rows)
	}
	// Sorted by theater name: mobile, web.
	mobile, web := rows[0], rows[1]
	if mobile.Theater != "mobile" || web.Theater != "web" {
		t.Fatalf("theater order = %q, %q, want mobile, web", mobile.Theater, web.Theater)
	}
	for _, r := range []TheaterRollupRow{mobile, web} {
		if len(r.Projects) != 1 || r.Projects[0] != "Delta" {
			t.Errorf("%s projects = %+v, want [Delta]", r.Theater, r.Projects)
		}
		// Delta's FULL project rollup (1/2 Missions done) must appear
		// under BOTH theaters -- not split, not halved.
		if r.MissionsDone != 1 || r.MissionsTotal != 2 {
			t.Errorf("%s missions = %d/%d, want 1/2 (full project rollup disclosed under each theater)", r.Theater, r.MissionsDone, r.MissionsTotal)
		}
	}
	// Campaign counts ARE theater-scoped (unlike Missions): mobile's one
	// Campaign (MobileCamp) is done; web's one Campaign (WebCamp) is not.
	if mobile.CampaignsDone != 1 || mobile.CampaignsTotal != 1 {
		t.Errorf("mobile campaigns = %d/%d, want 1/1", mobile.CampaignsDone, mobile.CampaignsTotal)
	}
	if web.CampaignsDone != 0 || web.CampaignsTotal != 1 {
		t.Errorf("web campaigns = %d/%d, want 0/1", web.CampaignsDone, web.CampaignsTotal)
	}
}

// TestTheaterRollupLabelsItsCountScopes: Mission counts are whole member
// projects, Campaign counts are theater-declaring only. The row must carry
// labels saying so, and a workspace-restricted rollup must say that too.
func TestTheaterRollupLabelsItsCountScopes(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	mkProject(t, "Alpha", "[[campaign]]\nid = \"c-a\"\ntitle = \"L\"\nstatus = \"now\"\ntheater = \"Web\"\n\n[[mission]]\nid = \"m-a\"\ntitle = \"x\"\nstatus = \"done\"\ncampaign = \"L\"\n")
	rows, err := TheaterRollup()
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows=%v err=%v", rows, err)
	}
	r := rows[0]
	if r.MissionScope != TheaterMissionScope || r.CampaignScope != TheaterCampaignScope || r.ProjectScope != TheaterProjectsAll {
		t.Fatalf("labels = %+v", r)
	}
	ws, err := TheaterRollupWithOptions(Options{ProjectNames: map[string]bool{"Alpha": true}})
	if err != nil || len(ws) != 1 || ws[0].ProjectScope != TheaterProjectsWS {
		t.Fatalf("workspace rollup labels = %+v err=%v", ws, err)
	}
	if r.MissionsDone != 1 || r.MissionsTotal != 1 || r.CampaignsTotal != 1 {
		t.Fatalf("counts changed: %+v", r)
	}
}
