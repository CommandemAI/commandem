package laneid

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/chatlanes"
)

func TestControlCallerUsesProcessAncestryAndRecordedParent(t *testing.T) {
	pid, app := int64(40), int64(20)
	birth, appBirth := "chat birth", "app birth"
	key, address := "Example\x01tab:47", "claude@02a12834-3ab4-7392-93ee-eee2a1774aa9"
	lane := chatlanes.Entry{PID: &pid, Lstart: &birth, OwnerPID: &app, OwnerLstart: &appBirth, PreferenceKey: &key, Address: &address}
	makeRows := func() map[int]processRow {
		return map[int]processRow{
			60: {ppid: 50, birth: "caller birth", name: "commandem"},
			50: {ppid: 40, birth: "shell birth", name: "zsh"},
			40: {ppid: 20, birth: birth, name: "commandem"},
			20: {ppid: 1, birth: appBirth, name: "Commandem"},
		}
	}
	t.Run("exact caller and owner", func(t *testing.T) {
		got, err := controlCallerFrom(makeRows(), []chatlanes.Entry{lane}, 60)
		if err != nil || got.Lane == nil || !got.RecordedParentVerified || got.UntrackedCommandem {
			t.Fatalf("caller proof = %+v, %v", got, err)
		}
		if live, ok := got.ResolveLiveKey(key); !ok || *live.PID != pid {
			t.Fatalf("current lane = %+v, %v", live, ok)
		}
	})
	t.Run("replacement app birth", func(t *testing.T) {
		rows := makeRows()
		rows[20] = processRow{ppid: 1, birth: "replacement", name: "Commandem"}
		got, err := controlCallerFrom(rows, []chatlanes.Entry{lane}, 60)
		if err != nil || got.Lane == nil || got.RecordedParentVerified {
			t.Fatalf("replacement app unexpectedly certified: %+v, %v", got, err)
		}
	})
	t.Run("untracked proxy before exact Admiral", func(t *testing.T) {
		rows := makeRows()
		rows[50] = processRow{ppid: 40, birth: "nested proxy birth", name: "commandem"}
		got, err := controlCallerFrom(rows, []chatlanes.Entry{lane}, 60)
		if err != nil || got.Lane == nil || !got.UntrackedCommandem {
			t.Fatalf("untracked proxy not detected: %+v, %v", got, err)
		}
	})
	t.Run("untracked proxy with no registered lane", func(t *testing.T) {
		got, err := controlCallerFrom(makeRows(), nil, 60)
		if err != nil || got.Lane != nil || !got.UntrackedCommandem {
			t.Fatalf("untracked proxy not detected: %+v, %v", got, err)
		}
	})
	t.Run("ambiguous ancestor", func(t *testing.T) {
		_, err := controlCallerFrom(makeRows(), []chatlanes.Entry{lane, lane}, 60)
		if err == nil || !strings.Contains(err.Error(), "ambiguous") {
			t.Fatalf("duplicate records accepted: %v", err)
		}
	})
	t.Run("incomplete ancestry", func(t *testing.T) {
		rows := makeRows()
		delete(rows, 50)
		_, err := controlCallerFrom(rows, []chatlanes.Entry{lane}, 60)
		if err == nil || !strings.Contains(err.Error(), "ancestry") {
			t.Fatalf("incomplete chain accepted: %v", err)
		}
	})
}
