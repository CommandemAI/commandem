package roadmapsource

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/registry"
)

func TestProjectCampaignPreservesAuthoredFieldsAndOmissions(t *testing.T) {
	c := registry.Campaign{Id: "c-1234abcd", Title: "Release", Why: "Audited release",
		Status: "next", Due: "2026-10-09", Design: "docs/design.md",
		Comments: []registry.CampaignComment{{Text: "thread-only-content", At: "2026-10-03T10:00:00Z"}}}
	p, err := ProjectCampaign("Demo", c)
	if err != nil {
		t.Fatal(err)
	}
	if p.Source.Ref != (planningsync.ObjectRef{Project: "Demo", Kind: planningsync.KindCampaign, ID: c.Id}) || p.Source.Parent != nil || len(p.Source.Relations) != 0 {
		t.Fatalf("invented or wrong identity: %+v", p)
	}
	for field, want := range map[planningsync.Field]string{
		planningsync.FieldTitle: c.Title, planningsync.FieldDescription: c.Why,
		planningsync.FieldStatus: c.Status, planningsync.FieldDue: c.Due, planningsync.FieldDesign: c.Design,
	} {
		if p.Source.Fields[field] != want {
			t.Fatalf("lost authored field %s", field)
		}
	}
	if len(p.Omissions) != 1 || p.Omissions[0].Kind != OmissionCampaignComments || p.Omissions[0].Count != 1 || p.Omissions[0].Reason == "" {
		t.Fatalf("hidden comment omission: %+v", p)
	}
	raw, _ := json.Marshal(p)
	if strings.Contains(string(raw), c.Comments[0].Text) || strings.Contains(string(raw), c.Comments[0].At) {
		t.Fatal("thread content escaped into Planning preview")
	}
	replay, _ := ProjectCampaign("Demo", c)
	if replay.Source.Revision != p.Source.Revision {
		t.Fatal("same authored tuple produced a different revision")
	}
	for _, edit := range []func(*registry.Campaign){
		func(c *registry.Campaign) { c.Title += " amended" },
		func(c *registry.Campaign) { c.Comments[0].Text += " amended" },
		func(c *registry.Campaign) { c.Comments[0].At = "2026-10-03T11:00:00Z" },
		func(c *registry.Campaign) { c.Design += " amended" },
	} {
		copy := c
		copy.Comments = append([]registry.CampaignComment(nil), c.Comments...)
		edit(&copy)
		changed, _ := ProjectCampaign("Demo", copy)
		if changed.Source.Revision == p.Source.Revision {
			t.Fatal("authored or omitted edit did not change revision")
		}
	}
}

func TestProjectCampaignRefusesInventedIdentity(t *testing.T) {
	for _, id := range []string{"", "1", "Release", "c-1234ABCD", "m-1234abcd", "c-1234abcd "} {
		if _, err := ProjectCampaign("Demo", registry.Campaign{Id: id}); err == nil {
			t.Fatalf("accepted non-durable id %q", id)
		}
	}
	for _, project := range []string{"", " Demo", "Demo "} {
		if _, err := ProjectCampaign(project, registry.Campaign{Id: "c-1234abcd"}); err == nil {
			t.Fatal("accepted inexact project identity")
		}
	}
	p, err := ProjectCampaign("Demo", registry.Campaign{Id: "c-1234abcd"})
	if err != nil || p.Omissions == nil || len(p.Source.Fields) != 0 {
		t.Fatal("empty authored fields were invented or omissions encode null")
	}
}
