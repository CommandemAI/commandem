package agentaccount

import (
	"os"
	"path/filepath"
	"testing"
)

// Beta bug (owner, 2026-12-06): a restarted Antigravity tab resumed with no
// --account ran under the default HOME and failed "conversation ... not
// found", while the conversation lived in a named profile. A resume with no
// account must find the profile that owns brain/<id>.
func TestAntigravityConversationOwnerFindsNamedProfile(t *testing.T) {
	root := t.TempDir()
	t.Setenv("COMMANDEM_HOME", root)
	t.Setenv("COMMANDEM_SUPPORT_DIR", root)
	t.Setenv("HOME", filepath.Join(root, "user-home"))
	a, err := Add("antigravity", "profile-a")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Add("antigravity", "profile-b"); err != nil {
		t.Fatal(err)
	}
	const id = "5b83430b-0000-4000-8000-000000000001"
	if err := os.MkdirAll(filepath.Join(a.Home, ".gemini", "antigravity-cli", "brain", id), 0o700); err != nil {
		t.Fatal(err)
	}
	owner, ok, err := AntigravityConversationOwner(id)
	if err != nil || !ok || owner.Name != "profile-a" || owner.RuntimeHome("antigravity") != a.Home {
		t.Fatalf("owner=%+v ok=%v err=%v; want profile-a with its HOME", owner.Name, ok, err)
	}
	// Control: an unknown id has no owner; a path-shaped id is rejected.
	if _, ok, _ := AntigravityConversationOwner("6c000000-0000-4000-8000-000000000002"); ok {
		t.Fatal("an unknown conversation must have no owner")
	}
	if _, ok, _ := AntigravityConversationOwner("../" + id); ok {
		t.Fatal("a path-shaped id must not resolve")
	}
}
