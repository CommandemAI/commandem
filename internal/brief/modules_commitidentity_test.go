package brief

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/commitidentity"
)

// The Commit identity setting is the one source of truth for the privacy
// module's hide_email and pseudonym once a mode is chosen.
func TestCommitIdentityOwnsThePrivacyDirective(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())

	// Stored directive: hide_email off, a pseudonym of its own.
	stored := DefaultModuleConfig()
	stored.Privacy.HideEmail = false
	stored.Privacy.Pseudonym = "Directive Name"
	if err := SaveModuleConfig(stored); err != nil {
		t.Fatal(err)
	}

	// Mode leave (no setting saved): the stored values stand.
	if c := LoadModuleConfig(); c.Privacy.HideEmail || c.Privacy.Pseudonym != "Directive Name" {
		t.Fatalf("leave must not change the directive: %+v", c.Privacy)
	}

	// github-noreply with an author name: hide_email is forced on and the
	// name is the pseudonym, whatever the stored file says.
	ci := commitidentity.Config{Mode: commitidentity.ModeGitHubNoreply, GitHubLogin: "octo-owner", GitHubID: 4242, Name: "Pen Name"}
	if err := commitidentity.Save(ci); err != nil {
		t.Fatal(err)
	}
	c := LoadModuleConfig()
	if !c.Privacy.HideEmail || c.Privacy.Pseudonym != "Pen Name" {
		t.Fatalf("github-noreply must own the directive: %+v", c.Privacy)
	}
	out := c.Render()
	if !strings.Contains(out, `Author commits as "Pen Name" with a GitHub noreply email`) {
		t.Fatalf("rendered directive does not follow the setting:\n%s", out)
	}

	// No author name in the setting means no pseudonym in the directive.
	ci.Name = ""
	if err := commitidentity.Save(ci); err != nil {
		t.Fatal(err)
	}
	if c := LoadModuleConfig(); !c.Privacy.HideEmail || c.Privacy.Pseudonym != "" {
		t.Fatalf("an empty author name must clear the pseudonym: %+v", c.Privacy)
	}

	// custom: the name maps, hide_email keeps its stored value.
	if err := commitidentity.Save(commitidentity.Config{Mode: commitidentity.ModeCustom, Email: "me@example.com", Name: "Work Name"}); err != nil {
		t.Fatal(err)
	}
	if c := LoadModuleConfig(); c.Privacy.HideEmail || c.Privacy.Pseudonym != "Work Name" {
		t.Fatalf("custom: %+v", c.Privacy)
	}

	// Back to leave: the stored directive values return untouched.
	if err := commitidentity.Save(commitidentity.Default()); err != nil {
		t.Fatal(err)
	}
	if c := LoadModuleConfig(); c.Privacy.HideEmail || c.Privacy.Pseudonym != "Directive Name" {
		t.Fatalf("returning to leave must restore the stored directive: %+v", c.Privacy)
	}
}
