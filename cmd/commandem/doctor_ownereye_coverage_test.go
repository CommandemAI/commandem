package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/ownereye"
)

// The actual gatherer self-execs os.Executable. A marked test child substitutes
// only those read commands, before TestMain can inspect any real local state.
// The parent test process starts with -test flags and never enters this arm.
func init() {
	if os.Getenv("COMMANDEM_TEST_OWNER_EYE_WIRE_CHILD") != "1" || len(os.Args) < 2 || strings.HasPrefix(os.Args[1], "-") {
		return
	}
	name := os.Args[1]
	want := map[string][]string{
		"status": {"status", "--json"}, "inbox": {"inbox", "--no-prs", "--json"},
		"queue": {"queue", "--json"}, "activity": {"activity", "-n", "500", "--json"},
		"roadmap": {"roadmap", "--json"}, "week": {"week", "--json"},
	}
	if args, ok := want[name]; !ok || !reflect.DeepEqual(os.Args[1:], args) {
		fmt.Fprintln(os.Stderr, "owner-eye fake: unexpected arguments")
		os.Exit(97)
	}
	markerRoot := os.Getenv("COMMANDEM_TEST_OWNER_EYE_WIRE_MARKERS")
	if markerRoot == "" {
		os.Exit(96)
	}
	marker, _ := json.Marshal(os.Args[1:])
	if err := os.WriteFile(filepath.Join(markerRoot, name+".json"), marker, 0600); err != nil {
		os.Exit(95)
	}
	bodies := map[string]string{
		"status":   `{"summary":{"attention":0,"attention_projects":[],"review_total":0}}`,
		"inbox":    `{"total":0,"by_kind":{},"items":[]}`,
		"queue":    `{"runs":[]}`,
		"activity": `{"count":0,"events":[]}`,
		"roadmap":  `{"projects":[],"missions_done":0,"missions_total":0,"active":0}`,
		"week":     `{"schema_version":1,"week":"2026-W43","generated_at":"2026-10-20T12:00:00Z","needs_you":[],"committed":[],"carryover":[],"review":[],"candidates":[{"project":"Synthetic","title":"Review fixture","index":1,"id":"m-fixture","status":"now"}],"finished":[],"reminders":[],"usage":{"rows":[]},"digest":{"total_commits":0,"active_count":0,"projects":[]},"source_ms":{}}`,
	}
	if name == "status" && os.Getenv("COMMANDEM_TEST_OWNER_EYE_BAD_COUNT") == "1" {
		bodies[name] = `{"summary":{"attention":0,"attention_projects":[],"review_total":9}}`
	}
	if name == "week" {
		switch os.Getenv("COMMANDEM_TEST_OWNER_EYE_WEEK_MODE") {
		case "zero":
			bodies[name] = strings.Replace(bodies[name], "2026-10-20T12:00:00Z", "0001-01-01T00:00:00Z", 1)
		case "blank":
			bodies[name] = strings.Replace(bodies[name], `"title":"Review fixture"`, `"title":""`, 1)
		case "malformed":
			bodies[name] = `{"schema_version":`
		case "error":
			fmt.Fprintln(os.Stderr, "synthetic week unavailable")
			os.Exit(17)
		case "healthy":
		default:
			fmt.Fprintln(os.Stderr, "owner-eye fake: unknown week mode")
			os.Exit(94)
		}
	}
	fmt.Print(bodies[name])
	os.Exit(0)
}

func ownerEyeWeekGatherFixture(t *testing.T, mode string, badCount bool) ([]ownerEyeSurface, []string, string) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("COMMANDEM_TEST_OWNER_EYE_WIRE_CHILD", "1")
	t.Setenv("COMMANDEM_TEST_OWNER_EYE_WIRE_MARKERS", root)
	t.Setenv("COMMANDEM_TEST_OWNER_EYE_WEEK_MODE", mode)
	if badCount {
		t.Setenv("COMMANDEM_TEST_OWNER_EYE_BAD_COUNT", "1")
	} else {
		t.Setenv("COMMANDEM_TEST_OWNER_EYE_BAD_COUNT", "0")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	surfaces, errs := gatherOwnerEyeSurfaces(ctx)
	if ctx.Err() != nil {
		t.Fatalf("INVALID: gather context ended: %v", ctx.Err())
	}
	for _, name := range []string{"status", "inbox", "queue", "activity", "roadmap"} {
		b, err := os.ReadFile(filepath.Join(root, name+".json"))
		if err != nil {
			t.Fatalf("INVALID: original %s request not delivered: %v", name, err)
		}
		var args []string
		if err := json.Unmarshal(b, &args); err != nil || len(args) == 0 || args[0] != name {
			t.Fatalf("INVALID: %s witness: %q", name, b)
		}
		if findSurface(surfaces, name) == nil {
			t.Fatalf("INVALID: original %s response absent; errors=%v", name, errs)
		}
	}
	return surfaces, errs, root
}

func ownerEyeWeekFinding(t *testing.T, check ownereye.Check, name string) ownereye.Finding {
	t.Helper()
	for _, f := range check.Findings {
		if f.Name == name {
			return f
		}
	}
	t.Fatalf("missing exact finding %q in %+v", name, check.Findings)
	return ownereye.Finding{}
}

func ownerEyeWeekRequireDelivery(t *testing.T, root string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, "week.json"))
	if err != nil {
		t.Fatalf("week input omitted: actual gatherer did not request app-consumed week --json: %v", err)
	}
	var args []string
	if err := json.Unmarshal(b, &args); err != nil || !reflect.DeepEqual(args, []string{"week", "--json"}) {
		t.Fatalf("wrong week argv witness: %q", b)
	}
}

func TestOwnerEyeWeekCoverage(t *testing.T) {
	t.Run("existing_five_healthy", func(t *testing.T) {
		surfaces, errs, _ := ownerEyeWeekGatherFixture(t, "healthy", false)
		if len(errs) != 0 {
			t.Fatalf("gather errors: %v", errs)
		}
		check := ownerEyeRenderSentinels(surfaceJSONList(surfaces), gatherOwnerEyeCountClaims(surfaces), errs)
		for _, name := range []string{"status", "inbox", "queue", "activity", "roadmap"} {
			if f := ownerEyeWeekFinding(t, check, name); f.Status != ownereye.StatusPass {
				t.Fatalf("original %s failed: %+v", name, f)
			}
		}
		if check.Status != ownereye.StatusPass {
			t.Fatalf("healthy check = %+v", check)
		}
	})
	t.Run("existing_count_opposite", func(t *testing.T) {
		surfaces, errs, _ := ownerEyeWeekGatherFixture(t, "healthy", true)
		if len(errs) != 0 {
			t.Fatalf("gather errors: %v", errs)
		}
		check := ownerEyeRenderSentinels(surfaceJSONList(surfaces), gatherOwnerEyeCountClaims(surfaces), errs)
		f := ownerEyeWeekFinding(t, check, "status:summary.review_total_vs_inbox.total")
		if f.Status != ownereye.StatusFail || check.Status != ownereye.StatusFail {
			t.Fatalf("bad count not independently detected: %+v / %+v", f, check)
		}
	})
	for _, mode := range []string{"healthy", "zero", "blank", "malformed"} {
		t.Run("week_"+mode, func(t *testing.T) {
			surfaces, errs, root := ownerEyeWeekGatherFixture(t, mode, false)
			if len(errs) != 0 {
				t.Fatalf("unexpected gather errors: %v", errs)
			}
			ownerEyeWeekRequireDelivery(t, root)
			raw := findSurface(surfaces, "week")
			if raw == nil {
				t.Fatal("delivered week response not retained")
			}
			check := ownerEyeRenderSentinels(surfaceJSONList(surfaces), gatherOwnerEyeCountClaims(surfaces), errs)
			f := ownerEyeWeekFinding(t, check, "week")
			want := ownereye.StatusFail
			if mode == "healthy" {
				want = ownereye.StatusPass
			}
			if f.Status != want || check.Status != want {
				t.Fatalf("mode=%s status=%s check=%s, want%s; %+v", mode, f.Status, check.Status, want, f)
			}
			if mode == "zero" && !strings.Contains(f.Message, "generated_at") {
				t.Fatalf("missing seeded zero path: %+v", f)
			}
			if mode == "blank" && !strings.Contains(f.Message, "candidates[0].title") {
				t.Fatalf("missing seeded blank path: %+v", f)
			}
			if mode == "malformed" && !strings.Contains(f.Message, "did not parse") {
				t.Fatalf("not actual JSON refusal: %+v", f)
			}
		})
	}
	t.Run("week_gather_error", func(t *testing.T) {
		surfaces, errs, root := ownerEyeWeekGatherFixture(t, "error", false)
		ownerEyeWeekRequireDelivery(t, root)
		if findSurface(surfaces, "week") != nil {
			t.Fatal("failed week response fabricated")
		}
		if len(errs) != 1 || !strings.HasPrefix(errs[0], "week:") || !strings.Contains(errs[0], "exit status 17") {
			t.Fatalf("failed gather not named: %v", errs)
		}
		check := ownerEyeRenderSentinels(surfaceJSONList(surfaces), gatherOwnerEyeCountClaims(surfaces), errs)
		if check.Status != ownereye.StatusWarn || !strings.Contains(check.Message, "1 warning") {
			t.Fatalf("partial gather not disclosed consistently: %+v", check)
		}
		var warnNames []string
		for _, f := range check.Findings {
			if f.Status == ownereye.StatusWarn {
				warnNames = append(warnNames, f.Name)
			}
		}
		sort.Strings(warnNames)
		if len(warnNames) != 1 {
			t.Fatalf("warning count=%v", warnNames)
		}
	})
}
