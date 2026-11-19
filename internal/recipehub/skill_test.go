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
	// Moderate approve WITHOUT override: the measured gate refuses an
	// unmeasured skill (409, self-describing) -- phase 296b.
	if rec := do(h, "POST", "/v1/skills/demo-skill/moderate", "admin-secret", []byte(`{"approve":true}`)); rec.Code != http.StatusConflict {
		t.Fatalf("approving an unmeasured skill must 409, got %d %s", rec.Code, rec.Body)
	}
	// With the explicit override it approves.
	if rec := do(h, "POST", "/v1/skills/demo-skill/moderate", "admin-secret", []byte(`{"approve":true,"override_unmeasured":true}`)); rec.Code != http.StatusOK {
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

	// The install response attests the package content: sha256 over the
	// served files, so a client can refuse tampered or truncated content.
	var instBody struct {
		SkillMD string `json:"skill_md"`
		Eval    string `json:"eval"`
		SHA256  string `json:"sha256"`
	}
	if err := json.Unmarshal(inst.Body.Bytes(), &instBody); err != nil || len(instBody.SHA256) != 64 {
		t.Fatalf("install must carry a sha256: %v %s", err, inst.Body)
	}
	served := SkillEntry{SkillMD: instBody.SkillMD, Eval: instBody.Eval}
	if instBody.SHA256 != served.PackageSHA256() {
		t.Errorf("sha256 does not match the served content")
	}
	if (SkillEntry{SkillMD: instBody.SkillMD + "x", Eval: instBody.Eval}).PackageSHA256() == instBody.SHA256 {
		t.Error("sha256 must change with content")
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
		if _, err := s.ModerateSkill(name, true, true, "", t0()); err != nil {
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

// TestModerateSkillMeasuredGate pins the publish gate (phase 296b): approve
// refuses an UNMEASURED skill and a measured-HURTS skill without the explicit
// override; INERT stays approvable (the badge ranks, the gate doesn't censor);
// reject is never gated.
func TestModerateSkillMeasuredGate(t *testing.T) {
	s, _ := Open(t.TempDir())
	mk := func(name string) {
		if _, err := s.SubmitSkill(name, "---\nname: "+name+"\n---\nbody", "", "", false, t0()); err != nil {
			t.Fatal(err)
		}
	}

	mk("unmeasured")
	if _, err := s.ModerateSkill("unmeasured", true, false, "", t0()); err == nil {
		t.Fatal("approving an unmeasured skill without override must refuse")
	} else if !strings.Contains(err.Error(), "unmeasured skill") {
		t.Errorf("gate error must self-describe: %v", err)
	}
	if _, err := s.ModerateSkill("unmeasured", true, true, "", t0()); err != nil {
		t.Fatalf("override must lift the gate: %v", err)
	}

	mk("harmful")
	if _, err := s.SetSkillVerdict("harmful", SkillVerdict{Verdict: "HURTS", Delta: -40, Model: "claude"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ModerateSkill("harmful", true, false, "", t0()); err == nil {
		t.Fatal("approving a measured-HURTS skill without override must refuse")
	}

	mk("inert")
	if _, err := s.SetSkillVerdict("inert", SkillVerdict{Verdict: "INERT", Delta: 0, Model: "claude"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ModerateSkill("inert", true, false, "", t0()); err != nil {
		t.Fatalf("a measured INERT skill is approvable without override (honest gray, not censored): %v", err)
	}

	mk("rejectme")
	if _, err := s.ModerateSkill("rejectme", false, false, "spam", t0()); err != nil {
		t.Fatalf("reject must never be gated: %v", err)
	}
}
