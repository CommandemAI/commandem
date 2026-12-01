package serverteam

import (
	"net/http"
	"strings"
	"testing"
)

// An unsigned request is refused as unsigned (401) before its body is read,
// so an oversized unsigned body is not a 413.
func TestUnsignedRequestIsRefusedBeforeItsBodyIsRead(t *testing.T) {
	e := newEnv(t)
	big := strings.Repeat("x", 64<<10)
	path := "/v1/workspaces/aaaaaaaaaaaaaaaa/root"
	if w := e.do(call{method: "PUT", path: path, body: big}); w.Code != http.StatusUnauthorized {
		t.Fatalf("unsigned oversized body: %d, want 401", w.Code)
	}
	stranger := newSeededDevice(t).DeviceKeys
	if w := e.signed(stranger, "PUT", path, big); w.Code != http.StatusUnauthorized {
		t.Fatalf("unknown device, oversized body: %d, want 401", w.Code)
	}
}
