package brief

import (
	"errors"
	"strings"
	"unicode/utf8"
)

var ErrAmbiguousLessonBoundary = errors.New("ambiguous_lesson_boundary")

const lessonsNotice = "Historical notes, not standing directives. Dates identify when notes were recorded; explicit supersessions are excluded."

// ComposeWithExistingLessons accepts DIRECTIVE-ONLY composition, never a full
// composition whose authored tail would have to be guessed and removed. Old
// guidance has no provenance marker for lessons: recognize only its reserved,
// canonical terminal renderer format inside one valid managed marker pair.
// Ambiguous reserved-format text requires explicit brief refresh instead.
func ComposeWithExistingLessons(existing, directiveComposed string) (string, error) {
	prefix := LessonsHeading + "\n\n" + lessonsNotice + "\n\n"
	if strings.Contains(directiveComposed, prefix) {
		return "", ErrAmbiguousLessonBoundary
	}
	body, valid := guidanceManagedBody(existing)
	if !valid || !strings.Contains(body, prefix) {
		return directiveComposed, nil
	}
	if strings.Count(body, prefix) != 1 || strings.Count(body, LessonsHeading) != 1 {
		return "", ErrAmbiguousLessonBoundary
	}
	index := strings.Index(body, prefix)
	if index > 0 && !strings.HasSuffix(body[:index], "\n\n") {
		return "", ErrAmbiguousLessonBoundary
	}
	tail := strings.TrimRight(body[index:], "\n")
	lines := strings.Split(strings.TrimPrefix(tail, prefix), "\n")
	if len(lines) == 0 || len(lines) > MaxLessons {
		return "", ErrAmbiguousLessonBoundary
	}
	for _, line := range lines {
		if !strings.HasPrefix(line, "- ") {
			return "", ErrAmbiguousLessonBoundary
		}
		text := strings.TrimPrefix(line, "- ")
		if text == "" || strings.Join(strings.Fields(text), " ") != text ||
			!utf8.ValidString(text) || utf8.RuneCountInString(text) > maxLessonChars+4 {
			return "", ErrAmbiguousLessonBoundary
		}
	}
	if directiveComposed == "" {
		return tail, nil
	}
	return strings.TrimRight(directiveComposed, "\n") + "\n\n" + tail, nil
}

// GuidanceFreshness separates directive drift from a stale history snapshot.
// The full composition is used only to report lessons freshness, never to
// determine the bytes an automatic writer should replace.
func GuidanceFreshness(existing, directiveComposed, fullComposed string) (Action, bool) {
	_, fullAction := Merge(existing, RenderBlock(fullComposed))
	if fullAction == ActionSkip {
		return ActionSkip, false
	}
	preserved, err := ComposeWithExistingLessons(existing, directiveComposed)
	if err != nil {
		return ActionSkip, false
	}
	_, action := Merge(existing, RenderBlock(preserved))
	return action, action == ActionInSync && fullAction != ActionInSync
}

func guidanceManagedBody(existing string) (string, bool) {
	start, end := StartMarker, EndMarker
	if !strings.Contains(existing, start) && strings.Contains(existing, legacyStartMarker) {
		start, end = legacyStartMarker, legacyEndMarker
	}
	si, ei := strings.Index(existing, start), strings.Index(existing, end)
	if si < 0 || ei < si || strings.Count(existing, start) != 1 || strings.Count(existing, end) != 1 {
		return "", false
	}
	return existing[si+len(start) : ei], true
}
