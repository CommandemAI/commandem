package serverteam

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/CommandemAI/commandem/internal/teamkeys"
)

// newWorkspaceBy creates a workspace as user and returns its id.
func (e *env) newWorkspaceBy(u *user) string {
	e.t.Helper()
	w := e.do(call{method: "POST", path: "/v1/workspaces", body: "{}", as: u})
	var ws struct {
		ID string `json:"id"`
	}
	if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &ws) != nil {
		e.t.Fatalf("create workspace: %d %s", w.Code, w.Body)
	}
	return ws.ID
}

// Only the workspace's owner puts the recovery kit: a second Admin with a
// confirmed device in the workspace must not overwrite it.
func TestOnlyTheWorkspaceOwnerPutsTheRecoveryKit(t *testing.T) {
	e := newEnv(t)
	admin := e.signIn(adminEmail)
	boss := e.member(admin, "boss@example.org", RoleAdmin)
	ownerDev, bossDev := e.enrollDevice(admin), e.enrollDevice(boss)
	ws := e.newWorkspaceBy(admin)
	if w := e.do(call{method: "PUT", path: "/v1/workspaces/" + ws + "/members/boss@example.org", as: admin}); w.Code != http.StatusNoContent {
		t.Fatalf("add member: %d %s", w.Code, w.Body)
	}
	root, err := teamkeys.GenerateRoot()
	if err != nil {
		t.Fatal(err)
	}
	pin, _ := json.Marshal(map[string]any{"root_pub": root.Public()})
	if w := e.signed(ownerDev, "PUT", "/v1/workspaces/"+ws+"/root", string(pin)); w.Code != http.StatusNoContent {
		t.Fatalf("pin root: %d %s", w.Code, w.Body)
	}
	code, _ := teamkeys.NewRecoveryCode()
	kit, err := root.SealRecoveryKit(ws, code)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(kit)
	if w := e.signed(bossDev, "PUT", "/v1/workspaces/"+ws+"/recovery-kit", string(raw)); w.Code != http.StatusForbidden {
		t.Fatalf("a second Admin put the recovery kit: %d, want 403", w.Code)
	}
	if w := e.signed(ownerDev, "PUT", "/v1/workspaces/"+ws+"/recovery-kit", string(raw)); w.Code != http.StatusNoContent {
		t.Fatalf("the owner put the recovery kit: %d %s", w.Code, w.Body)
	}
}
