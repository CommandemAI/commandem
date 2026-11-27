package serverteam

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// workspaceMatrix lists every /v1/workspaces route with the role it needs and
// whether it names a workspace. TestEveryRouteHasAMatrixEntry fails for a
// route that is registered but not listed here.
var workspaceMatrix = []struct {
	pattern string
	body    string
	need    Role
	scoped  bool // names {ws}: members only, everyone else gets the missing-id 404
}{
	{"POST /v1/workspaces", `{}`, RoleAdmin, false},
	{"GET /v1/workspaces", "", RoleViewer, false},
	{"GET /v1/workspaces/{ws}", "", RoleViewer, true},
	{"PUT /v1/workspaces/{ws}/members/{email}", "", RoleAdmin, true},
	{"DELETE /v1/workspaces/{ws}/members/{email}", "", RoleAdmin, true},
	{"POST /v1/workspaces/{ws}/slots", `{}`, RoleAdmin, true},
}

// otherPatterns are the routes outside the workspace matrix. Each has its own
// coverage in TestAuthorizationByRoleForEveryEndpoint or is unauthenticated.
var otherPatterns = []string{
	"POST /v1/events", "GET /auth/login", "GET /auth/callback", "POST /auth/logout", "GET /v1/me",
	"GET /v1/reviews/pending", "GET /v1/reviews/{id}", "POST /v1/reviews/{id}/notes", "POST /v1/reviews/{id}/decision",
	"GET /v1/admin/grants", "PUT /v1/admin/grants/{email}", "DELETE /v1/admin/grants/{email}", "GET /v1/admin/audit",
}

type matrixWorld struct {
	e      *env
	w1, w2 string
	users  map[Role]*user // each a member of w1 only
	root   *user          // admin, member of both
}

func newMatrixWorld(t *testing.T) *matrixWorld {
	t.Helper()
	e := newEnv(t, func(c *Config) { c.UserRate, c.IPRate = 100_000, 100_000 })
	root := e.signIn(adminEmail)
	create := func() string {
		w := e.do(call{method: "POST", path: "/v1/workspaces", body: `{}`, as: root})
		if w.Code != http.StatusCreated {
			t.Fatalf("create workspace: %d %s", w.Code, w.Body)
		}
		return decodeView(t, w.Body.Bytes()).ID
	}
	m := &matrixWorld{e: e, root: root, users: map[Role]*user{}, w1: create(), w2: create()}
	for role, email := range map[Role]string{RoleNone: "none@example.org", RoleViewer: "viewer@example.org",
		RoleCollaborator: "collab@example.org", RoleApprover: "approver@example.org", RoleAdmin: "admin2@example.org"} {
		m.users[role] = e.member(root, email, role)
		if w := e.do(call{method: "PUT", path: "/v1/workspaces/" + m.w1 + "/members/" + email, as: root}); w.Code != http.StatusNoContent {
			t.Fatalf("add %s to workspace: %d %s", email, w.Code, w.Body)
		}
	}
	return m
}

func (m *matrixWorld) path(pattern, ws string) string {
	p := strings.TrimPrefix(pattern, strings.SplitN(pattern, " ", 2)[0]+" ")
	return strings.NewReplacer("{ws}", ws, "{email}", "victim@example.org").Replace(p)
}

// violations runs every route as every role against both workspaces and
// reports each answer that breaks the rules: too weak a role is 403; a
// member is served; anyone else gets the same 404 as a missing id.
func (m *matrixWorld) violations() []string {
	var bad []string
	missing := strings.Repeat("0", 32)
	check := func(route, who, ws string, got int, want string) {
		ok := got >= 200 && got < 300
		switch want {
		case "403":
			ok = got == http.StatusForbidden
		case "404":
			ok = got == http.StatusNotFound
		}
		if !ok {
			bad = append(bad, fmt.Sprintf("%s as %s on %s: %d, want %s", route, who, ws, got, want))
		}
	}
	for _, rt := range workspaceMatrix {
		method := strings.SplitN(rt.pattern, " ", 2)[0]
		actors := map[string]*user{"root": m.root}
		for role, u := range m.users {
			actors[fmt.Sprintf("role %q", role)] = u
		}
		for name, u := range actors {
			role := m.e.srv.grants.role(u.email)
			for _, ws := range []string{m.w1, m.w2} {
				member := u == m.root || ws == m.w1
				want := "2xx"
				switch {
				case !role.atLeast(rt.need):
					want = "403"
				case rt.scoped && !member:
					want = "404"
				}
				w := m.e.do(call{method: method, path: m.path(rt.pattern, ws), body: rt.body, as: u})
				check(rt.pattern, name, map[string]string{m.w1: "w1", m.w2: "w2"}[ws], w.Code, want)
				if !rt.scoped {
					break
				}
			}
		}
		if !rt.scoped {
			continue
		}
		// A workspace the caller is not in must look exactly like an id that
		// does not exist: same status and same body.
		outsider := m.users[RoleAdmin]
		a := m.e.do(call{method: method, path: m.path(rt.pattern, m.w2), body: rt.body, as: outsider})
		b := m.e.do(call{method: method, path: m.path(rt.pattern, missing), body: rt.body, as: outsider})
		if a.Code != b.Code || a.Body.String() != b.Body.String() {
			bad = append(bad, fmt.Sprintf("%s: outsider sees %d %q for a real workspace but %d %q for a missing one",
				rt.pattern, a.Code, a.Body, b.Code, b.Body))
		}
	}
	// The list names only the caller's own workspaces.
	for role, u := range m.users {
		if m.e.srv.grants.role(u.email) == RoleNone {
			continue
		}
		w := m.e.do(call{method: "GET", path: "/v1/workspaces", as: u})
		if body := w.Body.String(); !strings.Contains(body, m.w1) || strings.Contains(body, m.w2) {
			bad = append(bad, fmt.Sprintf("GET /v1/workspaces as role %q lists the wrong workspaces: %s", role, body))
		}
	}
	return bad
}

func TestWorkspaceRouteMatrix(t *testing.T) {
	m := newMatrixWorld(t)
	if bad := m.violations(); len(bad) != 0 {
		t.Fatalf("%d violations:\n%s", len(bad), strings.Join(bad, "\n"))
	}
}

func TestEveryRouteHasAMatrixEntry(t *testing.T) {
	e := newEnv(t)
	known := map[string]bool{}
	for _, p := range otherPatterns {
		known[p] = true
	}
	for _, rt := range workspaceMatrix {
		known[rt.pattern] = true
		found := false
		for _, p := range e.srv.patterns {
			found = found || p == rt.pattern
		}
		if !found {
			t.Errorf("matrix entry %q is not a registered route", rt.pattern)
		}
	}
	for _, p := range e.srv.patterns {
		if !known[p] {
			t.Errorf("route %q is registered but has no authorization matrix entry", p)
		}
	}
}

// A matrix that cannot fail proves nothing: drop the membership check from
// each route in turn and the matrix must notice, every run.
func TestMatrixGoesRedWhenAMembershipCheckIsDropped(t *testing.T) {
	m := newMatrixWorld(t)
	for _, rt := range workspaceMatrix {
		if !rt.scoped {
			continue
		}
		m.e.srv.dropMembershipCheck = rt.pattern
		bad := m.violations()
		m.e.srv.dropMembershipCheck = ""
		if len(bad) == 0 {
			t.Errorf("%s: matrix stayed green with the membership check dropped", rt.pattern)
		}
	}
}

func TestAudiencesRouteIsReservedAndAbsent(t *testing.T) {
	m := newMatrixWorld(t)
	for _, method := range []string{"GET", "PUT", "POST", "DELETE"} {
		for _, path := range []string{"/audiences", "/audiences/anything"} {
			if w := m.e.do(call{method: method, path: "/v1/workspaces/" + m.w1 + path, as: m.root}); w.Code != http.StatusNotFound && w.Code != http.StatusMethodNotAllowed {
				t.Errorf("%s %s: %d, want 404", method, path, w.Code)
			}
		}
	}
}
