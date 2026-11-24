package pushrelay

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestAPNsConfigValidate(t *testing.T) {
	good := APNsConfig{KeyID: "ABC123DEFG", TeamID: "9XY8ZW7VU6", Topic: AppBundleID}
	if err := good.Validate(AppBundleID); err != nil {
		t.Fatalf("valid config refused: %v", err)
	}
	cases := []struct {
		name string
		edit func(*APNsConfig)
		want string
	}{
		{"old bundle id as topic", func(c *APNsConfig) { c.Topic = "app.commandem.ios" }, "topic"},
		{"empty topic", func(c *APNsConfig) { c.Topic = "" }, "topic"},
		{"topic with a suffix", func(c *APNsConfig) { c.Topic = AppBundleID + ".voip" }, "topic"},
		{"empty team id", func(c *APNsConfig) { c.TeamID = "" }, "team_id"},
		{"lowercase team id", func(c *APNsConfig) { c.TeamID = "9xy8zw7vu6" }, "team_id"},
		{"short team id", func(c *APNsConfig) { c.TeamID = "9XY8ZW7VU" }, "team_id"},
		{"long team id", func(c *APNsConfig) { c.TeamID = "9XY8ZW7VU6A" }, "team_id"},
		{"team id with trailing newline", func(c *APNsConfig) { c.TeamID = "9XY8ZW7VU6\n" }, "team_id"},
		{"pasted project line as team id", func(c *APNsConfig) {
			c.TeamID = `DEVELOPMENT_TEAM: ""             # set once the $99 membership is active`
		}, "team_id"},
		{"malformed key id", func(c *APNsConfig) { c.KeyID = "abc" }, "key_id"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := good
			tc.edit(&c)
			err := c.Validate(AppBundleID)
			if err == nil {
				t.Fatalf("accepted %+v", c)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not name %s", err, tc.want)
			}
		})
	}
}

// The shape the audit found on disk (2026-11-24): the pre-rename topic and a
// pasted line where the Team ID belongs. Both problems must be reported in
// one error, and the pasted text must not be echoed.
func TestParseAPNsConfigRefusesTheAuditedShape(t *testing.T) {
	raw := `{"schema_version":1,"key_id":"ABC123DEFG","key_file":"AuthKey.p8",` +
		`"team_id":"DEVELOPMENT_TEAM: \"\"  # set once the membership is active",` +
		`"topic":"app.commandem.ios","environments":["development"]}`
	_, err := ParseAPNsConfig([]byte(raw), AppBundleID)
	if err == nil {
		t.Fatal("the audited config was accepted")
	}
	for _, want := range []string{"topic", "team_id"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name %s", err, want)
		}
	}
	if strings.Contains(err.Error(), "membership") {
		t.Errorf("error echoes the team_id value: %q", err)
	}
	if _, err := ParseAPNsConfig([]byte(`{`), AppBundleID); err == nil {
		t.Error("malformed JSON was accepted")
	}
}

// AppBundleID must track the app: a bundle id change that leaves the topic
// behind is exactly the failure this validator exists to catch.
func TestAppBundleIDMatchesTheIOSProject(t *testing.T) {
	spec, err := os.ReadFile(filepath.Join("..", "..", "ios", "project.yml"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^\s*PRODUCT_BUNDLE_IDENTIFIER:\s*(\S+)\s*$`).FindAllStringSubmatch(string(spec), -1)
	if len(m) == 0 {
		t.Fatal("no PRODUCT_BUNDLE_IDENTIFIER in ios/project.yml")
	}
	// The first entry is the app target; the test bundles follow it.
	if got := m[0][1]; got != AppBundleID {
		t.Fatalf("AppBundleID = %q, ios/project.yml app target = %q", AppBundleID, got)
	}
}
