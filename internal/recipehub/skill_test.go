package recipehub

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// TestSkillHandlerLoop exercises the skill kind end to end: submit -> pending
// (invisible to the public) -> moderate -> approved (listed + installable) ->
// measured verdict attached and ranked.
func TestSkillHandlerLoop(t *testing.T) {
	s, _ := Open(t.TempDir())
	h := Handler(s, "admin-secret", 100, false, nil)

	md := "---\nname: demo-skill\ndescription: >-\n  A demo skill that teaches a\n  specific commandem fact.\n---\n# Demo\nBody here.\n"
	body, _ := json.Marshal(map[string]string{
		"name": "demo-skill", "skill_md": md,
		"eval": "[[case]]\nprompt = \"x\"\nexpect_contains = [\"y\"]\n",
	})

	// Submit -> Created, lands pending.
	if rec := do(h, "POST", "/v1/skills", "", body); rec.Code != http.StatusCreated {
		t.Fatalf("submit: %d %s", rec.Code, rec.Body)
	}
	// Public list hides pending.
	if rec := do(h, "GET", "/v1/skills", "", nil); !strings.Contains(rec.Body.String(), `"count":0`) {
		t.Fatalf("pending skill must not be public: %s", rec.Body)
	}
	// Admin queue shows it; description parsed from the folded frontmatter.
	rec := do(h, "GET", "/v1/skills-queue", "admin-secret", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"count":1`) {
		t.Fatalf("queue: %d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), "teaches a specific commandem fact") {
		t.Errorf("folded description not assembled: %s", rec.Body)
	}
	// Anon can't reach the admin queue.
	if do(h, "GET", "/v1/skills-queue", "", nil).Code != http.StatusUnauthorized {
		t.Error("skills-queue must require admin")
	}
	// Install before approval fails (not approved).
	if do(h, "GET", "/v1/skills/demo-skill/install", "", nil).Code == http.StatusOK {
		t.Error("unapproved skill must not install")
	}
	// Moderate approve.
	if rec := do(h, "POST", "/v1/skills/demo-skill/moderate", "admin-secret", []byte(`{"approve":true}`)); rec.Code != http.StatusOK {
		t.Fatalf("moderate: %d %s", rec.Code, rec.Body)
	}
	// Now public + installable, and install returns the SKILL.md + eval.
	if rec := do(h, "GET", "/v1/skills", "", nil); !strings.Contains(rec.Body.String(), `"count":1`) {
		t.Fatalf("approved skill must be public: %s", rec.Body)
	}
	inst := do(h, "GET", "/v1/skills/demo-skill/install", "", nil)
	if inst.Code != http.StatusOK || !strings.Contains(inst.Body.String(), "# Demo") ||
		!strings.Contains(inst.Body.String(), "expect_contains") {
		t.Fatalf("install must carry skill_md + eval: %d %s", inst.Code, inst.Body)
	}

	// Measured verdict: admin-only, additive, and it flows into the entry.
	if do(h, "POST", "/v1/skills/demo-skill/verdict", "", []byte(`{"verdict":"HELPS"}`)).Code != http.StatusUnauthorized {
		t.Error("verdict must require admin")
	}
	vbody := []byte(`{"model":"apple","delta_pts":100,"verdict":"HELPS","pairs":9,"ctx_tokens":495}`)
	if rec := do(h, "POST", "/v1/skills/demo-skill/verdict", "admin-secret", vbody); rec.Code != http.StatusOK {
		t.Fatalf("set verdict: %d %s", rec.Code, rec.Body)
	}
	got := do(h, "GET", "/v1/skills/demo-skill", "", nil)
	if !strings.Contains(got.Body.String(), `"verdict":"HELPS"`) || !strings.Contains(got.Body.String(), `"delta_pts":100`) {
		t.Fatalf("verdict not attached: %s", got.Body)
	}
}

// TestListSkillsRanksMeasuredFirst: a confirmed HELPS outranks an unmeasured
// skill regardless of downloads -- the "measured, not piled" ordering.
func TestListSkillsRanksMeasuredFirst(t *testing.T) {
	s, _ := Open(t.TempDir())
	mk := func(name string) {
		if _, err := s.SubmitSkill(name, "---\nname: "+name+"\n---\nbody", "", "", false, t0()); err != nil {
			t.Fatal(err)
		}
		if _, err := s.ModerateSkill(name, true, "", t0()); err != nil {
			t.Fatal(err)
		}
	}
	mk("popular-but-unmeasured")
	mk("measured-helps")
	// Give the unmeasured one downloads; the measured one a HELPS verdict.
	for i := 0; i < 50; i++ {
		_, _ = s.IncSkillDownload("popular-but-unmeasured")
	}
	if _, err := s.SetSkillVerdict("measured-helps", SkillVerdict{Verdict: "HELPS", Delta: 40}); err != nil {
		t.Fatal(err)
	}
	list, err := s.ListSkills(StatusApproved, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].Slug != "measured-helps" {
		t.Fatalf("measured HELPS must rank first, got order: %v", []string{list[0].Slug, list[1].Slug})
	}
}
