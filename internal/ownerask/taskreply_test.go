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
