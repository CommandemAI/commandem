package brief

import (
	"errors"
	"strings"
	"testing"
)

func TestGuidanceFreshnessSeparatesLessonsFromDirectives(t *testing.T) {
	directives := Compose(ComposeInput{Directives: "Keep the source current."})
	old := Compose(ComposeInput{Directives: directives, Lessons: []string{"old historical observation"}})
	fresh := Compose(ComposeInput{Directives: directives, Lessons: []string{"new historical observation"}})
	existing := "User prefix.\n\n" + RenderBlock(old) + "\n\nUser suffix.\n"
	preserved, err := ComposeWithExistingLessons(existing, directives)
	if err != nil || preserved != old {
		t.Fatalf("preserved composition differs: %v", err)
	}
	next, action := Merge(existing, RenderBlock(preserved))
	if next != existing || action != ActionInSync {
		t.Fatal("memory-only automatic composition must preserve the complete file")
	}
	if action, lessonsOnly := GuidanceFreshness(existing, directives, fresh); action != ActionInSync || !lessonsOnly {
		t.Fatalf("freshness = %s/%v, want current directives with stale lessons", action, lessonsOnly)
	}
	changedDirectives := directives + "\n\nA real new source directive."
	changedFull := Compose(ComposeInput{Directives: changedDirectives, Lessons: []string{"new historical observation"}})
	if action, lessonsOnly := GuidanceFreshness(existing, changedDirectives, changedFull); action != ActionUpdate || lessonsOnly {
		t.Fatalf("real directive drift hidden: %s/%v", action, lessonsOnly)
	}
	changed, err := ComposeWithExistingLessons(existing, changedDirectives)
	if err != nil || !strings.Contains(changed, "A real new source directive.") || !strings.Contains(changed, "old historical observation") || strings.Contains(changed, "new historical observation") {
		t.Fatal("directive update must retain the previous lesson snapshot")
	}
	_, explicit := Merge(existing, RenderBlock(fresh))
	if explicit != ActionUpdate {
		t.Fatal("explicit refresh must still detect current memory")
	}
}

func TestGuidanceLessonsAbsentDoesNotImportCurrentMemory(t *testing.T) {
	composed := "A source directive."
	existing := RenderBlock(composed) + "\n"
	preserved, err := ComposeWithExistingLessons(existing, composed)
	if err != nil || preserved != composed {
		t.Fatal("automatic composition introduced history")
	}
	full := Compose(ComposeInput{Directives: composed, Lessons: []string{"new memory"}})
	if action, stale := GuidanceFreshness(existing, composed, full); action != ActionInSync || !stale {
		t.Fatal("absent history should be an explicit-refresh note, not directive drift")
	}
}

func TestGuidanceLessonBoundaryHonorsManagedOwnership(t *testing.T) {
	canonical := renderLessons([]string{"historical observation"})
	for _, outside := range []string{canonical + "\n\n", "## Lessons from your own history\nOwner prose.\n\n"} {
		existing := outside + RenderBlock("source directive") + "\n\n" + outside
		got, err := ComposeWithExistingLessons(existing, "source directive")
		if err != nil || got != "source directive" {
			t.Fatal("outside prose was mistaken for generated history")
		}
		next, _ := Merge(existing, RenderBlock(got))
		if next != existing {
			t.Fatal("outside prose changed")
		}
	}
	ordinarySource := "Source.\n\n" + LessonsHeading + "\n\nAn authored explanation, not the reserved renderer format."
	got, err := ComposeWithExistingLessons(RenderBlock(ordinarySource), ordinarySource)
	if err != nil || got != ordinarySource {
		t.Fatal("an ordinary authored heading was stripped")
	}
	if _, err := ComposeWithExistingLessons(RenderBlock("source"), "new source\n\n"+canonical); !errors.Is(err, ErrAmbiguousLessonBoundary) {
		t.Fatal("reserved-format authored collision must defer to explicit refresh")
	}
	for _, body := range []string{
		"source\n\n" + canonical + "\n\n## Another real directive\nDo not discard this.",
		"source\n\n" + canonical + "\n\n" + canonical,
	} {
		if _, err := ComposeWithExistingLessons(RenderBlock(body), "new source"); !errors.Is(err, ErrAmbiguousLessonBoundary) {
			t.Fatal("ambiguous generated tail must refuse instead of swallowing source")
		}
	}
}

func TestGuidanceFreshnessKeepsMalformedMarkerRefusal(t *testing.T) {
	for _, existing := range []string{StartMarker + "\nmissing end", EndMarker + "\n" + StartMarker, RenderBlock("one") + RenderBlock("two")} {
		if action, stale := GuidanceFreshness(existing, "source", "source"); action != ActionSkip || stale {
			t.Fatal("malformed managed markers became a freshness-only pass")
		}
	}
	old := Compose(ComposeInput{Directives: "source", Lessons: []string{"historical observation"}})
	legacy := strings.ReplaceAll(strings.ReplaceAll(RenderBlock(old), StartMarker, legacyStartMarker), EndMarker, legacyEndMarker)
	preserved, err := ComposeWithExistingLessons(legacy, "source")
	if err != nil || preserved != old {
		t.Fatal("legacy marker migration lost its history snapshot")
	}
}
