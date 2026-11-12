package agentaccount

import "testing"

func TestMuseStatusClassification(t *testing.T) {
	cases := []struct {
		name   string
		code   int
		out    string
		errOut string
		key    bool
		want   string // "true" | "false" | "nil"
		secret string
	}{
		{"signed out (verified wording)", 1, "", "muse usage: not logged in: run `muse login` first\n", false, "false", ""},
		{"signed in object", 0, `{"plan":"x","allowance":{"used":1}}`, "", false, "true", "allowance"},
		{"exit zero non-json", 0, "ok", "", false, "nil", ""},
		{"exit zero json array", 0, `[1]`, "", false, "nil", ""},
		{"unknown failure", 2, "", "network unreachable", false, "nil", ""},
		{"api key env beats login reading", 1, "", "not logged in", true, "nil", ""},
	}
	for _, tc := range cases {
		got := MuseStatus(tc.code, []byte(tc.out), []byte(tc.errOut), tc.key)
		state := "nil"
		if got.LoggedIn != nil {
			state = map[bool]string{true: "true", false: "false"}[*got.LoggedIn]
		}
		if state != tc.want {
			t.Errorf("%s: logged_in=%s want %s (%+v)", tc.name, state, tc.want, got)
		}
		report := got.Report("muse", "")
		for _, v := range report {
			if s, ok := v.(string); ok && tc.secret != "" && s == tc.secret {
				t.Errorf("%s: response body leaked into report", tc.name)
			}
		}
	}
}
