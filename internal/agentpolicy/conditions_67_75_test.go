package agentpolicy

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

// (3) The project pin variable is a tripwire like the global pin's.
func TestProjectPinEnvIsAPolicyFileEntry(t *testing.T) {
	for _, cmd := range []string{
		"COMMANDEM_PROJECT_POLICY_PINS=v1 commandem run x",
		"export COMMANDEM_PROJECT_POLICY_PINS=v1",
		"unset COMMANDEM_PROJECT_POLICY_PINS",
	} {
		v, h := NamedVerdict(policy.Effective{}, ProtectedQuery{PostureQuery: PostureQuery{Tool: "Bash", Command: cmd, Home: "/Users/x", Cwd: "/Users/x/Code/p"}, ProjectRoot: "/Users/x/Code/p"})
		if v != "ask" || h == nil || h.Entry != policy.EntryApprovalPolicyFiles {
			t.Errorf("PROJECT_PIN_ENV_NOT_FLAGGED: %q -> %q %+v", cmd, v, h)
		}
	}
}

// (4) A visibility value Commandem cannot read counts as going public.
func TestUnresolvableVisibilityIsPublishing(t *testing.T) {
	for _, cmd := range []string{
		"V=public; gh repo edit --visibility $V",
		`gh repo edit --visibility "$(echo public)"`,
		"gh repo edit --visibility `echo public`",
		"gh repo edit --visibility=$V",
	} {
		if len(PublishingMatch("Bash", cmd)) == 0 {
			t.Errorf("VISIBILITY_VARIABLE_MISSED: %q", cmd)
		}
	}
	if hits := PublishingMatch("Bash", "gh repo edit --visibility private"); len(hits) != 0 {
		t.Errorf("PRIVATE_FLAGGED: %+v", hits)
	}
}

// (D) gh api with a visibility value from a variable.
func TestGhAPIVisibilityVariableIsPublishing(t *testing.T) {
	for _, cmd := range []string{"gh api -X PATCH repos/o/r -f visibility=$V", `gh api -X PATCH repos/o/r -f "visibility=$(cat v)"`} {
		if len(PublishingMatch("Bash", cmd)) == 0 {
			t.Errorf("GH_API_VISIBILITY_VARIABLE_MISSED: %q", cmd)
		}
	}
}

// Fable on b020c87ad: glued field flags hid a non-literal visibility value.
func TestGhAPIGluedFieldFlagsArePublishing(t *testing.T) {
	for _, cmd := range []string{
		"gh api -X PATCH repos/o/r --field=visibility=$V",
		"gh api -X PATCH repos/o/r -fvisibility=$V",
		"gh api -X PATCH repos/o/r -Fvisibility=@v.txt",
		"gh api -X PATCH repos/o/r --raw-field=private=$P",
	} {
		if len(PublishingMatch("Bash", cmd)) == 0 {
			t.Errorf("GH_API_GLUED_FIELD_MISSED: %q", cmd)
		}
	}
	if hits := PublishingMatch("Bash", "gh api -X PATCH repos/o/r --field=visibility=private"); len(hits) != 0 {
		t.Errorf("GH_API_GLUED_PRIVATE_FLAGGED: %+v", hits)
	}
}
