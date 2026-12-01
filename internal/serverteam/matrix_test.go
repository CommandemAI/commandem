package serverteam

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/teamkeys"
)

// matrixEntry is one /v1/workspaces route with the role it needs, whether it
// names a workspace, and how it authenticates: a session cookie, a device
// signature, or either. prep, when set, builds the path and a body that
// succeeds for an actor allowed on the route.
type matrixEntry struct {
	pattern string
	body    string
	need    Role
	scoped  bool // names {ws}: members only, everyone else gets the missing-id 404
	auth    string
	prep    func(m *matrixWorld, actor *user, ws string) (path, body string)
	// rootOnly: beyond the role, only the workspace owner's device is served
	// (a root_holders device for the pending-freeze route, the workspace's
	// creator for the recovery kit).
	rootOnly bool
	// form: sent as the browser sends the confirmation form.
	form bool
}

const (
	authSession = ""
	authDevice  = "device"
	authEither  = "either"
)

// workspaceMatrix lists every /v1/workspaces route. TestEveryRouteHasAMatrixEntry
// fails for a route that is registered but not listed here.
var workspaceMatrix = []matrixEntry{
	// C1's routes: the web UI's session path and the CLI's device path, with
	// the same expectations (one rule set, two ways in).
	{pattern: "POST /v1/workspaces", body: `{}`, need: RoleAdmin, auth: authEither},
	{pattern: "GET /v1/workspaces", need: RoleViewer, auth: authEither},
	{pattern: "GET /v1/workspaces/{ws}", need: RoleViewer, scoped: true, auth: authEither},
	{pattern: "PUT /v1/workspaces/{ws}/members/{email}", need: RoleAdmin, scoped: true, auth: authEither},
	{pattern: "DELETE /v1/workspaces/{ws}/members/{email}", need: RoleAdmin, scoped: true, auth: authEither},
	{pattern: "POST /v1/workspaces/{ws}/slots", body: `{}`, need: RoleAdmin, scoped: true, auth: authEither},

	// The one browser step, and device revocation (server-wide).
	{pattern: "GET /devices/confirm", need: RoleViewer, prep: prepConfirmPage},
	{pattern: "POST /v1/devices", need: RoleViewer, prep: prepConfirm},
	{pattern: "POST /devices/confirm", need: RoleViewer, form: true, prep: func(m *matrixWorld, actor *user, _ string) (string, string) {
		code := m.e.startEnroll(newSeededDevice(m.e.t).DeviceKeys, actor.email)
		return ConfirmPath, url.Values{"code": {code}, "csrf_token": {actor.csrf}}.Encode()
	}},
	{pattern: "DELETE /v1/devices/{device}", need: RoleAdmin, prep: prepRevoke},
	{pattern: "GET /v1/workspaces/{ws}/devices", need: RoleViewer, scoped: true, auth: authEither},
	{pattern: "PUT /v1/workspaces/{ws}/root", need: RoleAdmin, scoped: true, auth: authDevice, prep: prepPin},
	{pattern: "GET /v1/workspaces/{ws}/root", need: RoleViewer, scoped: true, auth: authEither},
	{pattern: "PUT /v1/workspaces/{ws}/roster", need: RoleCollaborator, scoped: true, auth: authDevice, prep: prepRoster},
	{pattern: "GET /v1/workspaces/{ws}/roster", need: RoleViewer, scoped: true, auth: authEither},
	{pattern: "PUT /v1/workspaces/{ws}/keypackets", need: RoleCollaborator, scoped: true, auth: authDevice, prep: prepPacket},
	{pattern: "GET /v1/workspaces/{ws}/keypackets", need: RoleViewer, scoped: true, auth: authEither},
	{pattern: "GET /v1/workspaces/{ws}/keypackets/{epoch}", need: RoleViewer, scoped: true, auth: authEither,
		prep: func(m *matrixWorld, _ *user, ws string) (string, string) {
			return "/v1/workspaces/" + ws + "/keypackets/0", ""
		}},
	{pattern: "PUT /v1/workspaces/{ws}/rewraps/{device}", need: RoleCollaborator, scoped: true, auth: authDevice,
		prep: func(m *matrixWorld, actor *user, ws string) (string, string) {
			ts := m.team[ws]
			target := m.newcomer(ts)
			return m.rewrapPath(ts, target), m.rewrapBody(ts, m.deviceOf(actor), target)
		}},
	{pattern: "GET /v1/workspaces/{ws}/rewraps", need: RoleViewer, scoped: true, auth: authDevice},
	{pattern: "PUT /v1/workspaces/{ws}/recovery-kit", need: RoleAdmin, scoped: true, auth: authDevice, rootOnly: true,
		prep: func(m *matrixWorld, _ *user, ws string) (string, string) {
			return "/v1/workspaces/" + ws + "/recovery-kit", m.team[ws].kit
		}},
	{pattern: "GET /v1/workspaces/{ws}/recovery-kit", need: RoleAdmin, scoped: true, auth: authEither},
	{pattern: "GET /v1/workspaces/{ws}/boards", need: RoleViewer, scoped: true, auth: authEither},
	{pattern: "GET /v1/workspaces/{ws}/boards/{slot}/{device}", need: RoleViewer, scoped: true, auth: authEither,
		prep: func(m *matrixWorld, _ *user, ws string) (string, string) {
			return m.boardPath(m.team[ws], m.team[ws].owner), ""
		}},
	{pattern: "PUT /v1/workspaces/{ws}/boards/{slot}/{device}", need: RoleCollaborator, scoped: true, auth: authDevice, prep: prepBoard},
	{pattern: "DELETE /v1/workspaces/{ws}/boards/{slot}/{device}", need: RoleCollaborator, scoped: true, auth: authDevice, prep: prepDeleteBoard},
	{pattern: "PUT /v1/workspaces/{ws}/freezes/{slot}/{device}", need: RoleCollaborator, scoped: true, auth: authDevice,
		prep: func(m *matrixWorld, _ *user, ws string) (string, string) {
			return m.freezePath(m.team[ws]), m.team[ws].freeze
		}},
	{pattern: "GET /v1/workspaces/{ws}/freezes/{slot}/{device}", need: RoleViewer, scoped: true, auth: authEither,
		prep: func(m *matrixWorld, _ *user, ws string) (string, string) { return m.freezePath(m.team[ws]), "" }},
	{pattern: "GET /v1/workspaces/{ws}/freezes/{slot}/{device}/pending", need: RoleCollaborator, scoped: true, auth: authDevice, rootOnly: true,
		prep: func(m *matrixWorld, _ *user, ws string) (string, string) {
			return m.freezePath(m.team[ws]) + "/pending", ""
		}},
}

func prepConfirm(m *matrixWorld, actor *user, _ string) (string, string) {
	code := m.e.startEnroll(newSeededDevice(m.e.t).DeviceKeys, actor.email)
	return "/v1/devices", fmt.Sprintf(`{"code":%q}`, code)
}

func prepConfirmPage(m *matrixWorld, actor *user, _ string) (string, string) {
	return "/devices/confirm?code=" + m.e.startEnroll(newSeededDevice(m.e.t).DeviceKeys, actor.email), ""
}

func prepRevoke(m *matrixWorld, _ *user, _ string) (string, string) {
	m.victims++
	return "/v1/devices/" + m.e.addDeviceDirect(fmt.Sprintf("victim%d@example.org", m.victims)).ID(), ""
}

func prepPin(m *matrixWorld, _ *user, ws string) (string, string) {
	pin, _ := json.Marshal(map[string]any{"root_pub": m.team[ws].root.Public()})
	return "/v1/workspaces/" + ws + "/root", string(pin)
}

func prepRoster(m *matrixWorld, _ *user, ws string) (string, string) {
	ts := m.team[ws]
	ts.roster.Version++
	return "/v1/workspaces/" + ws + "/roster", m.signedRoster(ts)
}

func prepPacket(m *matrixWorld, _ *user, ws string) (string, string) {
	ts := m.team[ws]
	m.bumpRoster(ts)
	return "/v1/workspaces/" + ws + "/keypackets", m.packetFor(ts, nil)
}

func prepBoard(m *matrixWorld, actor *user, ws string) (string, string) {
	body, d := m.boardBody(m.team[ws], actor.email, "matrix board")
	return m.boardPath(m.team[ws], d), body
}

func prepDeleteBoard(m *matrixWorld, actor *user, ws string) (string, string) {
	ts := m.team[ws]
	member := actor == m.root || ws == m.w1
	if member && m.e.srv.grants.role(actor.email).atLeast(RoleCollaborator) {
		m.expect(m.publish(ts, actor.email, "to delete"), http.StatusNoContent, "publish before delete")
	}
	return m.boardPath(ts, m.deviceOf(actor)), ""
}

// otherPatterns are the routes outside the workspace matrix. Each has its own
// coverage in TestAuthorizationByRoleForEveryEndpoint or is unauthenticated
// (POST /v1/enroll: TestEnrollmentNeedsAMemberToConfirm).
var otherPatterns = []string{
	"POST /v1/events", "GET /auth/login", "GET /auth/callback", "POST /auth/logout", "GET /v1/me",
	"GET /v1/reviews/pending", "GET /v1/reviews/{id}", "POST /v1/reviews/{id}/notes", "POST /v1/reviews/{id}/decision",
	"GET /v1/admin/grants", "PUT /v1/admin/grants/{email}", "DELETE /v1/admin/grants/{email}", "GET /v1/admin/audit",
	"POST /v1/enroll", "GET /v1/me/devices", "DELETE /v1/me/devices/{device}",
}

type matrixWorld struct {
	e      *env
	w1, w2 string
	users  map[Role]*user // each a member of w1 only
	root   *user          // admin, member of both
	// team holds each workspace's keys and objects once setupTeam ran;
	// without it the device routes are not exercised.
	team      map[string]*teamSpace
	lastBoard *teamkeys.Signed
	devs      map[string]*teamkeys.DeviceKeys // each person's confirmed device
	leaver    *user
	victims   int
	newcomers int
}

// newTeamMatrixWorld is newMatrixWorld with both workspaces' team objects
// set up, so every route in workspaceMatrix can succeed.
func newTeamMatrixWorld(t *testing.T) *matrixWorld {
	t.Helper()
	m := newMatrixWorld(t)
	m.team = map[string]*teamSpace{}
	var w1Members []*user
	for _, u := range m.users {
		w1Members = append(w1Members, u)
	}
	m.team[m.w1] = m.setupTeam(m.w1, w1Members)
	m.team[m.w2] = m.setupTeam(m.w2, nil)
	return m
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
// violations checks every route, or only the route named by only.
func (m *matrixWorld) violations(only ...string) []string {
	var bad []string
	missing := strings.Repeat("0", 32)
	notFound := errWorkspaceNotFound.msg + "\n"
	check := func(route, who, ws string, got *httptest.ResponseRecorder, want string) {
		ok := got.Code >= 200 && got.Code < 300
		switch want {
		case "403":
			ok = got.Code == http.StatusForbidden
		case "404":
			// The exact missing-workspace answer, not any 404.
			ok = got.Code == http.StatusNotFound && got.Body.String() == notFound
		}
		if !ok {
			bad = append(bad, fmt.Sprintf("%s as %s on %s: %d %q, want %s", route, who, ws, got.Code, strings.TrimSpace(got.Body.String()), want))
		}
	}
	for _, rt := range workspaceMatrix {
		if len(only) != 0 && rt.pattern != only[0] {
			continue
		}
		method := strings.SplitN(rt.pattern, " ", 2)[0]
		modes := []string{authSession}
		switch rt.auth {
		case authDevice:
			modes = []string{authDevice}
		case authEither:
			modes = []string{authSession, authDevice}
		}
		if rt.prep != nil && m.team == nil {
			continue // team routes need newTeamMatrixWorld
		}
		if rt.auth != authSession && m.team == nil {
			continue
		}
		send := func(mode string, u *user, ws string) *httptest.ResponseRecorder {
			path, body := m.path(rt.pattern, ws), rt.body
			if rt.prep != nil {
				path, body = rt.prep(m, u, ws)
			}
			if mode == authDevice {
				return m.e.signed(m.deviceOf(u), method, path, body)
			}
			if rt.form {
				return m.e.do(call{method: method, path: path, body: body, as: u,
					header: map[string]string{"Content-Type": "application/x-www-form-urlencoded", csrfHeader: ""}})
			}
			return m.e.do(call{method: method, path: path, body: body, as: u})
		}
		actors := map[string]*user{"root": m.root}
		for role, u := range m.users {
			actors[fmt.Sprintf("role %q", role)] = u
		}
		for _, mode := range modes {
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
					case rt.rootOnly && u != m.root:
						want = "403"
					}
					check(rt.pattern+" ["+modeName(mode)+"]", name, map[string]string{m.w1: "w1", m.w2: "w2"}[ws], send(mode, u, ws), want)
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
			a := send(mode, outsider, m.w2)
			path := strings.Replace(m.path(rt.pattern, missing), "{", "", -1)
			if rt.prep != nil {
				p, _ := rt.prep(m, outsider, m.w2)
				path = strings.Replace(p, m.w2, missing, 1)
			}
			var b *httptest.ResponseRecorder
			if mode == authDevice {
				b = m.e.signed(m.deviceOf(outsider), method, path, rt.body)
			} else {
				b = m.e.do(call{method: method, path: path, body: rt.body, as: outsider})
			}
			if a.Code != b.Code || a.Body.String() != b.Body.String() {
				bad = append(bad, fmt.Sprintf("%s [%s]: outsider sees %d %q for a real workspace but %d %q for a missing one",
					rt.pattern, modeName(mode), a.Code, a.Body, b.Code, b.Body))
			}
		}
	}
	if len(only) != 0 {
		return bad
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

func modeName(mode string) string {
	if mode == authSession {
		return "session"
	}
	return mode
}

func TestWorkspaceRouteMatrix(t *testing.T) {
	m := newTeamMatrixWorld(t)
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
	m := newTeamMatrixWorld(t)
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
