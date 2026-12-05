package e2e

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRoadmapCampaignTheater(t *testing.T) {
	t.Parallel()
	for _, split := range []bool{false, true} {
		layout := "inline"
		if split {
			layout = "split"
		}
		t.Run(layout, func(t *testing.T) {
			c := newCLI(t)
			c.gitRepo("alpha")
			run := func(args ...string) string {
				t.Helper()
				out, stderr, code := c.run(append([]string{"roadmap"}, args...)...)
				if code != 0 {
					t.Fatalf("roadmap %q exit %d: %s", args, code, stderr)
				}
				return out
			}
			if split {
				run("alpha", "--add", "Split fixture")
				run("migrate", "alpha", "--apply")
			}
			read := func(want string) {
				t.Helper()
				var got struct {
					Campaigns []struct {
						Title   string `json:"title"`
						Theater string `json:"theater"`
					} `json:"campaigns"`
				}
				if err := json.Unmarshal([]byte(run("alpha", "--json")), &got); err != nil {
					t.Fatal(err)
				}
				if len(got.Campaigns) != 1 || got.Campaigns[0].Title != "Launch" || got.Campaigns[0].Theater != want {
					t.Fatalf("campaigns = %+v, want Launch with theater %q", got.Campaigns, want)
				}
			}
			run("alpha", "--add-campaign", "Launch", "--theater", " beta ")
			read("beta")
			run("alpha", "--set-campaign", "1", "--theater", "product")
			read("product")
			run("alpha", "--set-campaign", "1", "--why", "Keep the assignment")
			read("product")
			_, stderr, code := c.run("roadmap", "alpha", "--theater", "wrong")
			if code != 2 || !strings.Contains(stderr, "--add-campaign or --set-campaign") {
				t.Fatalf("bare --theater exit %d: %s", code, stderr)
			}
			read("product")
			run("alpha", "--set-campaign", "1", "--theater=")
			read("")
		})
	}
}
