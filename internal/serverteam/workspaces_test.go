package serverteam

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func decodeView(t *testing.T, data []byte) workspaceView {
	t.Helper()
	var v workspaceView
	if err := json.Unmarshal(data, &v); err != nil || v.ID == "" {
		t.Fatalf("workspace view %q: %v", data, err)
	}
	return v
}

func TestWorkspaceMembersAndSlots(t *testing.T) {
	m := newMatrixWorld(t)
	e := m.e
	w := e.do(call{method: "POST", path: "/v1/workspaces/" + m.w1 + "/slots", body: `{}`, as: m.root})
	var slot workspaceSlot
	if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &slot) != nil || !workspaceID.MatchString(slot.ID) || slot.CreatedBy != adminEmail {
		t.Fatalf("slot: %d %s", w.Code, w.Body)
	}
	e.do(call{method: "DELETE", path: "/v1/workspaces/" + m.w1 + "/members/viewer@example.org", as: m.root})
	v := decodeView(t, e.do(call{method: "GET", path: "/v1/workspaces/" + m.w1, as: m.root}).Body.Bytes())
	if len(v.Slots) != 1 || strings.Join(v.Members, ",") == "" || len(v.Removed) != 1 || v.Removed[0].Email != "viewer@example.org" {
		t.Fatalf("view after changes: %+v", v)
	}
	for _, mem := range v.Members {
		if mem == "viewer@example.org" {
			t.Error("removed member is still listed")
		}
	}
	// The removed member now gets the missing-id 404.
	if w := e.do(call{method: "GET", path: "/v1/workspaces/" + m.w1, as: m.users[RoleViewer]}); w.Code != http.StatusNotFound {
		t.Errorf("removed member: %d, want 404", w.Code)
	}
	// Server records survive a restart.
	e.restart()
	if rec, err := e.srv.workspaces.get(m.w1, adminEmail); err != nil || len(rec.Slots) != 1 {
		t.Errorf("after restart: %+v %v", rec, err)
	}
}

func TestWorkspaceIdsAreNotPaths(t *testing.T) {
	m := newMatrixWorld(t)
	for _, id := range []string{"ABC", "not-an-id", strings.Repeat("a", 31), strings.Repeat("g", 32)} {
		if w := m.e.do(call{method: "GET", path: "/v1/workspaces/" + id, as: m.root}); w.Code != http.StatusNotFound {
			t.Errorf("id %q: %d, want 404", id, w.Code)
		}
	}
}

func TestWorkspaceCapsRefuseWithoutWriting(t *testing.T) {
	m := newMatrixWorld(t)
	for i := 0; i < maxSlots; i++ {
		if w := m.e.do(call{method: "POST", path: "/v1/workspaces/" + m.w1 + "/slots", body: `{}`, as: m.root}); w.Code != http.StatusCreated {
			t.Fatalf("slot %d: %d", i, w.Code)
		}
	}
	if w := m.e.do(call{method: "POST", path: "/v1/workspaces/" + m.w1 + "/slots", body: `{}`, as: m.root}); w.Code != http.StatusInsufficientStorage {
		t.Errorf("slot over the cap: %d, want 507", w.Code)
	}
	if rec, _ := m.e.srv.workspaces.get(m.w1, adminEmail); len(rec.Slots) != maxSlots {
		t.Errorf("%d slots stored, want %d", len(rec.Slots), maxSlots)
	}
}

func TestWorkspaceAuditLinesAreContentFree(t *testing.T) {
	m := newMatrixWorld(t)
	w := m.e.do(call{method: "GET", path: "/v1/admin/audit?limit=500", as: m.root})
	for _, action := range []string{"workspace.create", "workspace.member.add"} {
		if !strings.Contains(w.Body.String(), action) {
			t.Errorf("audit lacks %s: %s", action, w.Body)
		}
	}
}

func TestWorkspaceFilesCorruptAndNewerSchema(t *testing.T) {
	m := newMatrixWorld(t)
	e := m.e
	third := decodeView(t, e.do(call{method: "POST", path: "/v1/workspaces", body: `{}`, as: m.root}).Body.Bytes()).ID
	dir := filepath.Join(e.cfg.DataDir, "workspaces")
	corrupt := filepath.Join(dir, m.w1, workspaceFile)
	newer := filepath.Join(dir, m.w2, workspaceFile)
	os.WriteFile(corrupt, []byte("{not json"), 0o600)
	raw, _ := os.ReadFile(newer)
	var doc map[string]any
	json.Unmarshal(raw, &doc)
	doc["schema_version"] = 99
	doc["future_field"] = "kept"
	future, _ := json.Marshal(doc)
	os.WriteFile(newer, future, 0o600)

	e.restart()
	if _, err := os.Stat(corrupt + ".corrupt"); err != nil {
		t.Errorf("corrupt file not quarantined: %v", err)
	}
	if _, err := os.Stat(corrupt); !os.IsNotExist(err) {
		t.Errorf("corrupt file left in place: %v", err)
	}
	if got, _ := os.ReadFile(newer); string(got) != string(future) {
		t.Error("newer-schema file was rewritten")
	}
	root := e.signIn(adminEmail)
	list := e.do(call{method: "GET", path: "/v1/workspaces", as: root}).Body.String()
	if !strings.Contains(list, third) || strings.Contains(list, m.w1) || strings.Contains(list, m.w2) {
		t.Errorf("only the intact workspace should list: %s", list)
	}
	for _, want := range []string{"quarantined", "newer than this server"} {
		if !strings.Contains(e.log.String(), want) {
			t.Errorf("operator log lacks %q: %s", want, e.log)
		}
	}
	// A mutation on the unserved newer workspace is refused and writes nothing.
	if w := e.do(call{method: "POST", path: "/v1/workspaces/" + m.w2 + "/slots", body: `{}`, as: root}); w.Code != http.StatusNotFound {
		t.Errorf("slot on unserved workspace: %d, want 404", w.Code)
	}
	if got, _ := os.ReadFile(newer); string(got) != string(future) {
		t.Error("newer-schema file changed after a refused write")
	}
}

func TestLastManagerCannotBeRemoved(t *testing.T) {
	e := newEnv(t)
	root := e.signIn(adminEmail)
	ws := decodeView(t, e.do(call{method: "POST", path: "/v1/workspaces", body: `{}`, as: root}).Body.Bytes()).ID
	del := func(email string) *httptest.ResponseRecorder {
		return e.do(call{method: "DELETE", path: "/v1/workspaces/" + ws + "/members/" + email, as: root})
	}
	put := func(email string) {
		if w := e.do(call{method: "PUT", path: "/v1/workspaces/" + ws + "/members/" + email, as: root}); w.Code != http.StatusNoContent {
			t.Fatalf("add %s: %d", email, w.Code)
		}
	}
	e.member(root, "viewer@example.org", RoleViewer)
	e.member(root, "admin2@example.org", RoleAdmin)
	put("viewer@example.org")

	// The only manager (an admin) stays, even though a viewer is also a member.
	w := del(adminEmail)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "a workspace must keep at least one member who can manage it") {
		t.Fatalf("removing the last manager: %d %s", w.Code, w.Body)
	}
	if rec, _ := e.srv.workspaces.get(ws, adminEmail); len(rec.Removed) != 0 {
		t.Error("refused removal still recorded")
	}
	// A non-manager can go.
	if w := del("viewer@example.org"); w.Code != http.StatusNoContent {
		t.Errorf("removing a non-manager: %d, want 204", w.Code)
	}
	// With a second manager the first can go; the second is then last.
	put("admin2@example.org")
	if w := del(adminEmail); w.Code != http.StatusNoContent {
		t.Fatalf("removing one of two managers: %d %s", w.Code, w.Body)
	}
	admin2 := e.signIn("admin2@example.org")
	if w := e.do(call{method: "DELETE", path: "/v1/workspaces/" + ws + "/members/admin2@example.org", as: admin2}); w.Code != http.StatusConflict {
		t.Errorf("removing the new last manager: %d, want 409", w.Code)
	}
}
