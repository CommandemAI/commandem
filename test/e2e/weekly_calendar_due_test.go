package e2e

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestWeeklyCalendarDueEditsAndUndo(t *testing.T) {
	for _, layout := range []string{"inline", "split"} {
		t.Run(layout, func(t *testing.T) {
			c := newCLI(t)
			root := c.gitRepo("alpha")
			writeF(t, filepath.Join(root, "commandem.toml"), `name = "alpha"

[[campaign]]
id = "c-00000001"
title = "Release"
status = "now"
due = "2030-04-12"

[[mission]]
id = "m-00000001"
title = "Publish the release"
status = "now"
campaign = "Release"
due = "2030-04-10"

[[mission.task]]
id = "t-00000001"
title = "Approve release"
state = "ask"
note = "Review the release before approving it."

[[mission.task]]
id = "t-00000002"
title = "Run checks"
`)
			if layout == "split" {
				if _, stderr, code := c.run("roadmap", "migrate", "alpha", "--apply"); code != 0 {
					t.Fatalf("split fixture: %s", stderr)
				}
			}

			move := func(subject, previous, due string) string {
				t.Helper()
				out, stderr, code := c.run(calendarDueArgs(subject, previous, due)...)
				if code != 0 {
					t.Fatalf("calendar due %s: exit %d: %s", subject, code, stderr)
				}
				var receipt struct {
					SubjectID   string `json:"subject_id"`
					PreviousDue string `json:"previous_due"`
					Due         string `json:"due"`
					Advisory    string `json:"advisory"`
				}
				if err := json.Unmarshal([]byte(out), &receipt); err != nil {
					t.Fatalf("decode calendar due receipt: %v", err)
				}
				if receipt.SubjectID != subject || receipt.PreviousDue != previous || receipt.Due != due {
					t.Fatalf("calendar due receipt: %+v", receipt)
				}
				return receipt.Advisory
			}
			if advisory := move("m-00000001", "2030-04-10", "2030-04-13"); !strings.Contains(advisory, "2030-04-12") {
				t.Fatalf("due move after Campaign deadline should succeed with advice, got %q", advisory)
			}
			move("t-00000001", "", "2030-04-11")
			out, stderr, code := c.run("roadmap", "alpha", "--json")
			if code != 0 {
				t.Fatalf("read edited roadmap: %s", stderr)
			}
			var road struct {
				Missions []struct {
					Due   string `json:"due"`
					Tasks []struct {
						Due string `json:"due"`
					} `json:"tasks"`
				} `json:"missions"`
			}
			if err := json.Unmarshal([]byte(out), &road); err != nil {
				t.Fatalf("decode edited roadmap: %v", err)
			}
			if len(road.Missions) != 1 || len(road.Missions[0].Tasks) != 2 ||
				road.Missions[0].Due != "2030-04-13" || road.Missions[0].Tasks[0].Due != "2030-04-11" {
				t.Fatalf("due dates did not round-trip: %+v", road)
			}
			move("c-00000001", "2030-04-12", "2030-04-16")
			move("m-00000001", "2030-04-13", "2030-04-10")
			move("t-00000001", "2030-04-11", "")

			for _, failure := range []struct {
				name string
				env  []string
				args []string
				want string
			}{
				{"stale undo", nil, calendarDueArgs("m-00000001", "2030-04-13", "2030-04-10"), "changed"},
				{"ordinary task", nil, calendarDueArgs("t-00000002", "", "2030-04-11"), "open owner step"},
				{"missing subject", nil, calendarDueArgs("m-00000002", "", "2030-04-11"), "not found"},
				{"invalid date", nil, calendarDueArgs("m-00000001", "2030-04-10", "2030-02-30"), "YYYY-MM-DD"},
				{"missing precondition", nil, []string{"roadmap", "alpha", "--due-subject", "m-00000001", "--due", "2030-04-11"}, "--expected-due"},
				{"mixed mutation", nil, append(calendarDueArgs("m-00000001", "2030-04-10", "2030-04-11"), "--set", "1"), "--set"},
				{"agent run", []string{"COMMANDEM_AGENT_RUN=1"}, calendarDueArgs("m-00000001", "2030-04-10", "2030-04-11"), "agent"},
			} {
				t.Run(failure.name, func(t *testing.T) {
					before := weeklyCalendarRoadmapFiles(t, root)
					_, stderr, code := c.runEnv(failure.env, failure.args...)
					if code == 0 || !strings.Contains(stderr, failure.want) {
						t.Fatalf("wanted refusal containing %q, exit %d: %s", failure.want, code, stderr)
					}
					if after := weeklyCalendarRoadmapFiles(t, root); !reflect.DeepEqual(before, after) {
						t.Fatal("refused calendar edit changed roadmap bytes")
					}
				})
			}
		})
	}
}

func calendarDueArgs(subject, previous, due string) []string {
	return []string{"roadmap", "alpha", "--due-subject", subject, "--expected-due", previous, "--due", due, "--json"}
}

func weeklyCalendarRoadmapFiles(t *testing.T, root string) map[string]string {
	t.Helper()
	manifest, err := os.ReadFile(filepath.Join(root, "commandem.toml"))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{"commandem.toml": string(manifest)}
	split := filepath.Join(root, ".commandem", "roadmap")
	if err := filepath.WalkDir(split, func(path string, entry fs.DirEntry, err error) error {
		if path == split && os.IsNotExist(err) {
			return nil
		}
		if err != nil || entry.IsDir() {
			return err
		}
		if filepath.Ext(path) != ".toml" {
			return nil
		}
		bytes, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		files[path] = string(bytes)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return files
}
