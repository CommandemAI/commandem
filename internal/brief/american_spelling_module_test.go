package brief

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Owner decision 2026-11-16: every project's generated guidance block carries
// an American-spelling directive, in every agent file type.
func TestAmericanSpellingDirectiveInEveryGuidanceFile(t *testing.T) {
	root := guidanceCoreFixture(t, false) // sets HOME and COMMANDEM_HOME to temp dirs
	composed := Compose(ComposeInput{Modules: LoadModuleConfig()})
	plan, err := PlanGuidance(root, composed, true, false)
	if err != nil {
		t.Fatal("plan:", err)
	}
	if _, err := plan.Apply(WriteOrigin{Writer: "brief_apply", Trigger: "explicit"}); err != nil {
		t.Fatal("apply:", err)
	}
	for _, name := range guidanceNames {
		b, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		s := string(b)
		for _, want := range []string{
			"## Use American spelling",
			"color, behavior, center, license, organize, favorite, gray, canceled",
			"those are frozen",
			"Why: mixed British and American spelling",
		} {
			if !strings.Contains(s, want) {
				t.Errorf("%s missing %q", name, want)
			}
		}
	}
}
