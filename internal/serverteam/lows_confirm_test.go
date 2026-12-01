package serverteam

import (
	"fmt"
	"net/http"
	"testing"
)

// A cross-site page can make the signed-in person's browser GET the confirm
// URL (the session cookie is SameSite=Lax). Those requests must not count
// as wrong guesses, or ten of them lock the person out of their real code.
func TestCrossSiteConfirmGetsDoNotLockOutTheRealCode(t *testing.T) {
	e := newEnv(t)
	admin := e.signIn(adminEmail)
	for i := 0; i < maxCodeFailures+2; i++ {
		w := e.do(call{method: "GET", path: fmt.Sprintf("/devices/confirm?code=WRONG-%05d", i), as: admin,
			header: map[string]string{"Sec-Fetch-Site": "cross-site"}})
		if w.Code == http.StatusTooManyRequests {
			t.Fatalf("cross-site GET %d was throttled: it counted as a failed guess", i)
		}
	}
	d := newSeededDevice(t).DeviceKeys
	code := e.startEnroll(d, adminEmail)
	w := e.do(call{method: "POST", path: "/v1/devices", body: fmt.Sprintf(`{"code":%q}`, code), as: admin})
	if w.Code != http.StatusCreated {
		t.Fatalf("the real code after cross-site GETs: %d %s, want 201", w.Code, w.Body)
	}
}
