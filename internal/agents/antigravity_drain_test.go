package agents

import (
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

// Antigravity replies before its handler appends the audit row. EOF is the
// completion boundary; a parsed reply alone must not release the test root.
func readAntigravityDecision(t *testing.T, c net.Conn) permDecision {
	t.Helper()
	d := readDecision(t, c)
	drainAntigravityAudit(t, c)
	return d
}

func drainAntigravityAudit(t *testing.T, c net.Conn) {
	t.Helper()
	// The reply precedes recordApproval; the handler closes only after that
	// append/enqueue returns. Existing caller deadlines bound this drain.
	if _, err := io.Copy(io.Discard, c); err != nil {
		t.Fatalf("Antigravity gate did not finish after reply: %v", err)
	}
}

type auditAfterReplyConn struct {
	net.Conn
	reply         *strings.Reader
	auditComplete bool
}

func (c *auditAfterReplyConn) SetReadDeadline(time.Time) error { return nil }
func (c *auditAfterReplyConn) Read(p []byte) (int, error) {
	if c.reply.Len() > 0 {
		return c.reply.Read(p)
	}
	c.auditComplete = true
	return 0, io.EOF
}

func TestAntigravityDecisionWaitsForPostReplyAudit(t *testing.T) {
	c := &auditAfterReplyConn{reply: strings.NewReader("{\"decision\":\"allow\"}\n")}
	d := readAntigravityDecision(t, c)
	if d.Decision != "allow" {
		t.Fatalf("lost reply: %+v", d)
	}
	if !c.auditComplete {
		t.Fatal("returned on reply before post-reply audit completed")
	}
}
