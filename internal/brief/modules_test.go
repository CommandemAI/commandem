package brief

import (
	"strings"
	"testing"
)

func TestDefaultModuleConfigRender(t *testing.T) {
	c := DefaultModuleConfig()
	// Defaults: privacy + secrets + finish(local) on, commit off.
	out := c.Render()
	for _, want := range []string{"Identity & privacy", "Secrets hygiene", "Finish the work honestly", "LOCALLY"} {
		if !strings.Contains(out, want) {
			t.Errorf("default render missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Commit hygiene") {
		t.Errorf("commit hygiene is off by default but rendered:\n%s", out)
	}
	// No pseudonym by default -> no "Author commits as" clause.
	if strings.Contains(out, "Author commits as") {
		t.Errorf("no pseudonym set, but a pseudonym clause rendered:\n%s", out)
	}
}

func TestPseudonymOptional(t *testing.T) {
	c := DefaultModuleConfig()
	if err := c.SetParam("privacy", "pseudonym", "Scarcrux"); err != nil {
		t.Fatal(err)
	}
	out := c.Render()
	if !strings.Contains(out, `Author commits as "Scarcrux"`) {
		t.Errorf("pseudonym set but not rendered:\n%s", out)
	}
	// Clearing it removes the clause (author's choice to use their real name).
	if err := c.SetParam("privacy", "pseudonym", ""); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(c.Render(), "Author commits as") {
		t.Errorf("cleared pseudonym still renders the clause")
	}
}

func TestHideEmailIndependentOfPseudonym(t *testing.T) {
	c := DefaultModuleConfig()
	// hide_email on, no pseudonym -> email clause, no "commits as".
	if err := c.SetParam("privacy", "hide_email", "true"); err != nil {
		t.Fatal(err)
	}
	out := c.Render()
	if !strings.Contains(out, "GitHub noreply email") {
		t.Errorf("hide_email set but no noreply-email clause:\n%s", out)
	}
	if strings.Contains(out, "commits as") {
		t.Errorf("no pseudonym set, but a pseudonym clause rendered:\n%s", out)
	}
	// Both -> combined clause.
	if err := c.SetParam("privacy", "pseudonym", "Scarcrux"); err != nil {
		t.Fatal(err)
	}
	out = c.Render()
	if !strings.Contains(out, `commits as "Scarcrux"`) || !strings.Contains(out, "noreply email") {
		t.Errorf("both set should combine pseudonym + email:\n%s", out)
	}
	// Bad bool rejected.
	if err := c.SetParam("privacy", "hide_email", "maybe"); err == nil {
		t.Errorf("hide_email should reject a non-bool value")
	}
}

func TestFinishTestsLocalVsRemote(t *testing.T) {
	c := DefaultModuleConfig()
	if !strings.Contains(c.Render(), "LOCALLY") {
		t.Errorf("default finish should say run tests locally")
	}
	if err := c.SetParam("finish", "tests", "remote"); err != nil {
		t.Fatal(err)
	}
	out := c.Render()
	if !strings.Contains(out, "let CI run the tests") || strings.Contains(out, "LOCALLY") {
		t.Errorf("remote tests should switch to CI wording:\n%s", out)
	}
	if err := c.SetParam("finish", "tests", "cloud"); err == nil {
		t.Errorf("finish.tests should reject an invalid value")
	}
}

func TestToggleAndUnknownModule(t *testing.T) {
	c := DefaultModuleConfig()
	if err := c.SetEnabled("commit", true); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(c.Render(), "Commit hygiene") {
		t.Errorf("commit enabled but not rendered")
	}
	if err := c.SetEnabled("bogus", true); err == nil {
		t.Errorf("unknown module id should error")
	}
	// Everything off -> empty render (brief propagates only user prose).
	c = ModuleConfig{}
	if c.Render() != "" {
		t.Errorf("no modules enabled should render empty, got %q", c.Render())
	}
}
