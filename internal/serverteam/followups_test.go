package serverteam

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// auditOf returns the audit log's entries for the given actions.
func auditOf(t *testing.T, e *env, actions ...string) []AuditEntry {
	t.Helper()
	data, _ := os.ReadFile(filepath.Join(e.cfg.DataDir, "audit", "audit.jsonl"))
	var out []AuditEntry
	for _, line := range bytes.Split(data, []byte("\n")) {
		var a AuditEntry
		if json.Unmarshal(line, &a) != nil {
			continue
		}
		for _, want := range actions {
			if a.Action == want {
				out = append(out, a)
			}
		}
	}
	return out
}

// (a) Member removal and device revocation are audited distinctly, and each
// board either one freezes gets its own board.freeze line.
func TestRemovalAndRevocationAreAuditedDistinctly(t *testing.T) {
	m, ts := newC2World(t)
	e := m.e
	collab, approver := m.users[RoleCollaborator], m.users[RoleApprover]
	m.expect(m.publish(ts, collab.email, "c"), http.StatusNoContent, "publish")
	m.expect(m.publish(ts, approver.email, "a"), http.StatusNoContent, "publish")
	cBoard := ts.id + " " + ts.slot + " " + m.devs[collab.email].ID()
	aBoard := ts.id + " " + ts.slot + " " + m.devs[approver.email].ID()
	before := len(auditOf(t, e, "workspace.member.remove", "device.revoke", "board.freeze"))

	m.expect(e.signed(ts.owner, "DELETE", wsPath(ts, "/members/"+collab.email), ""), http.StatusNoContent, "remove")
	got := auditOf(t, e, "workspace.member.remove", "device.revoke", "board.freeze")[before:]
	if len(got) != 2 || got[0].Action != "workspace.member.remove" || got[0].Object != ts.id+" "+collab.email ||
		got[1].Action != "board.freeze" || got[1].Object != cBoard || got[1].Actor != adminEmail {
		t.Fatalf("member removal audit: %+v", got)
	}

	before += len(got)
	m.expect(e.do(call{method: "DELETE", path: "/v1/devices/" + m.devs[approver.email].ID(), as: m.root}), http.StatusNoContent, "revoke")
	got = auditOf(t, e, "workspace.member.remove", "device.revoke", "board.freeze")[before:]
	if len(got) != 2 || got[0].Action != "device.revoke" || got[0].Object != m.devs[approver.email].ID() ||
		got[1].Action != "board.freeze" || got[1].Object != aBoard {
		t.Fatalf("device revocation audit: %+v", got)
	}
	// Storing the owner's freeze record is its own action, not a freeze.
	if lines := auditOf(t, e, "freeze.record.put"); len(lines) == 0 || !strings.Contains(lines[0].Object, ts.slot) {
		t.Errorf("freeze record uploads are not audited as freeze.record.put: %+v", lines)
	}
}
