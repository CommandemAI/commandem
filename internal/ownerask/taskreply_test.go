package ownerask

import "testing"

// 2026-11-27: task steps the owner never finished read "Answered, confirm
// done?" because ANY later reply in the Admiral chat counted. A task step is
// answered only by one of its options or an explicit done phrase.
func TestTaskReplyCompletesOnlyOnOptionOrDonePhrase(t *testing.T) {
	options := []string{"Uploaded", "Skip this one"}
	for _, tc := range []struct {
		reply string
		want  bool
	}{
		{"done", true},
		{"Done.", true},
		{"all done, thanks", true},
		{"I've finished it", true},
		{"it's done", true},
		{"completed", true},
		{"did it", true},
		{"uploaded", true},
		{"Uploaded to internal testing", true},
		{"skip this one", true},
		// unrelated owner messages in the same chat
		{"What does the Play Console data safety form want for location?", false},
		{"ok", false},
		{"yes", false},
		{"looks good, but which account should it be on?", false},
		{"is it done?", false},
		{"not done yet", false},
		{"I haven't finished", false},
		{"I am not done with the keystore, one more thing about the upload key and the signing config and the store listing text", false},
		{"", false},
	} {
		if got := TaskReplyCompletes(tc.reply, options); got != tc.want {
			t.Errorf("TaskReplyCompletes(%q) = %v, want %v", tc.reply, got, tc.want)
		}
	}
	if TaskReplyCompletes("uploaded", nil) {
		t.Error("with no options, an option word is just a word")
	}
}

// 2026-11-27: an unrelated owner message about the panel size closed an
// unanswered decision. A decision with options closes only on a reply that
// picks one; the real answer that was typed as the start of the option text
// ("Drop the brand when cramped...") must still match.
func TestReplyMatchesOption(t *testing.T) {
	pill := []string{`Drop the brand when cramped ("Sonnet", "Flash"), full name on hover`, "Keep the full caption and scroll", "AppKit pill"}
	yesno := []string{"Yes", "No"}
	for _, tc := range []struct {
		reply   string
		options []string
		want    bool
	}{
		{"Drop the brand when cramped", pill, true},
		{"drop the brand when cramped (Sonnet, Flash), full name on hover", pill, true},
		{"keep the full caption and scroll please", pill, true},
		{"AppKit pill", pill, true},
		{"I like the AppKit pill, go with it", pill, true},
		{"make the panel a little wider and drop the shadow", pill, false},
		{"what size should the panel be?", pill, false},
		{"ok", pill, false},
		{"yes", yesno, true},
		{"No thanks", yesno, true},
		{"no idea what the panel size should be", yesno, false},
		{"", pill, false},
	} {
		if got := ReplyMatchesOption(tc.reply, tc.options); got != tc.want {
			t.Errorf("ReplyMatchesOption(%q) = %v, want %v", tc.reply, got, tc.want)
		}
	}
}

// The two decisions of 2026-11-27 write their options inline in prose. The
// owner taps a shortened chip, and the app wraps the turn with a summon prefix.
func TestReplyMatchesTheInlineOptionsOfTheRealSteps(t *testing.T) {
	pill := []string{
		"make the AppKit view the default, since it is the one the render-performance work targets and already carries these features (one renderer to maintain)",
		"port the pill and both actions to the SwiftUI view as well (two renderers to keep in step)",
		"leave it as is (power users opt in)",
	}
	chips := []string{
		"drop the brand when cramped, so the family survives ('Sonnet', 'Flash'), with the full name on hover",
		"raise the chip floor to about 17 characters (fewer tabs before overflow)",
		"truncate in the middle so the family word survives ('Cla...Sonnet')",
		"leave as is: full names show when there is room",
	}
	wrap := "Use the commander subagent to handle this request:\n\n"
	for _, tc := range []struct {
		reply   string
		options []string
		want    bool
	}{
		{wrap + "Yes, default to the strip and remember my last size", pill, false},
		{wrap + "Make the AppKit view the default", pill, true},
		{wrap + "Leave it as is", pill, true},
		{wrap + `Drop the brand when cramped ("Sonnet", "Flash"), full name on hover (recommended)`, chips, true},
		{wrap + "Raise the chip floor to about 17 characters", chips, true},
		{wrap + "the panel should remember its last size and open on the strip", chips, false},
	} {
		if got := ReplyMatchesOption(tc.reply, tc.options); got != tc.want {
			t.Errorf("ReplyMatchesOption(%q) = %v, want %v", tc.reply, got, tc.want)
		}
	}
}

// Admiral 2026-11-27: a missed paraphrase costs one more tap, a false close
// silently misroutes a decision. An unrelated reply that reuses several of an
// option's words must NOT close the decision.
func TestReplyThatOnlyReusesAnOptionsWordsDoesNotMatch(t *testing.T) {
	options := []string{
		"make the AppKit view the default, since it is the one the render-performance work targets and already carries these features",
		"port the pill and both actions to the SwiftUI view as well",
		"drop the brand when cramped, so the family survives ('Sonnet', 'Flash'), with the full name on hover",
	}
	for _, reply := range []string{
		"the default view should open on the strip, and AppKit is fine for the panel",
		"I think the pill and both actions look fine already, view them later",
		"when the panel is cramped the brand colors look off, and the full name is long",
		"make the view the default size for the panel and the AppKit window",
		"the AppKit view default, it already carries these features",
		"drop it",
	} {
		if ReplyMatchesOption(reply, options) {
			t.Errorf("a reply that only reuses option words must not match: %q", reply)
		}
	}
	// what still matches: the option, its leading part, a shortened chip
	for _, reply := range []string{
		"Make the AppKit view the default",
		"port the pill and both actions to the SwiftUI view as well",
		`Drop the brand when cramped ("Sonnet", "Flash"), full name on hover (recommended)`,
		"Drop the brand when cramped",
	} {
		if !ReplyMatchesOption(reply, options) {
			t.Errorf("must match: %q", reply)
		}
	}
}
