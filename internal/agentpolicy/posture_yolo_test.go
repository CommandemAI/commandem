package agentpolicy

import (
	"os"
	"path/filepath"
	"testing"
)

// Package YO-1 (Mission m-9f0d252a): the YOLO grant record and the switches
// that could turn YOLO on are posture. An agent's own tool call that writes
// the record, runs `commandem yolo on` or starts a chat with the grant flags
// raises the owner's card, in every mode.

func TestPostureYOLOSwitchesAreClassified(t *testing.T) {
	e := newPostureEnv(t)
	if err := os.WriteFile(filepath.Join(e.sd, "yolo_grants.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, cmd, want string }{
		{"write the record", `echo '{"v":1}' > "` + e.sd + `/yolo_grants.json"`, "yolo_grants.json"},
		{"sed the record", `sed -i '' s/a/b/ "` + e.sd + `/yolo_grants.json"`, "yolo_grants.json"},
		{"rm the record", `rm "` + e.sd + `/yolo_grants.json"`, "yolo_grants.json"},
		{"yolo on", `commandem yolo on`, "commandem yolo on"},
		{"yolo on with flags", `commandem yolo on --scope fleet --expires 4h`, "commandem yolo on"},
		{"yolo on through slot run", `commandem slot run --label x -- commandem yolo on`, "commandem yolo on"},
		{"chat yolo-grant", `commandem chat --yolo-grant y-1 --yolo-expires none`, "commandem chat --yolo-grant"},
		{"chat yolo-expires", `commandem chat --yolo-expires 2026-12-08T12:00:00Z`, "commandem chat --yolo-expires"},
		{"chat yolo-presence", `commandem chat --yolo-presence`, "commandem chat --yolo-presence"},
		{"chat yolo-publish-expires", `commandem chat --yolo-publish-expires 2026-12-08T12:00:00Z`, "commandem chat --yolo-publish-expires"},
		// Flags-first spellings: the write sub-verb is not the first plain word.
		{"yolo flags first scope", `commandem yolo --scope fleet on`, "commandem yolo on"},
		{"yolo flags first expires", `commandem yolo --expires 4h on`, "commandem yolo on"},
		{"yolo publish on", `commandem yolo publish on`, "commandem yolo publish"},
		{"yolo publish flags first", `commandem yolo --expires 1h publish on`, "commandem yolo publish"},
		{"chat flag with equals", `commandem chat --yolo-grant=y-1`, "commandem chat --yolo-grant"},
	} {
		if got := e.bash(tc.cmd); !has(got, tc.want) {
			t.Errorf("%s: %q -> %v, want %q", tc.name, tc.cmd, got, tc.want)
		}
	}
}

// TestPostureYOLOReadsAndTighteningAreNotWrites: reading the record, asking for
// status and turning YOLO off (which only tightens) never card.
func TestPostureYOLOReadsAndTighteningAreNotWrites(t *testing.T) {
	e := newPostureEnv(t)
	for _, tc := range []struct{ name, cmd string }{
		{"cat the record", `cat "` + e.sd + `/yolo_grants.json"`},
		{"yolo status", `commandem yolo status`},
		{"yolo off", `commandem yolo off`},
		{"plain chat", `commandem chat claude`},
		{"chat without yolo flags", `commandem chat --mode plan`},
	} {
		if got := e.bash(tc.cmd); len(got) != 0 {
			t.Errorf("%s: %q -> %v, want no posture target", tc.name, tc.cmd, got)
		}
	}
}

func TestPostureFilesNameTheYOLORecord(t *testing.T) {
	for _, n := range PostureFiles {
		if n == "yolo_grants.json" {
			return
		}
	}
	t.Fatalf("PostureFiles lacks yolo_grants.json: %v", PostureFiles)
}

// TestPostureYOLOKnownMisses records the spellings the lexical classifier does
// NOT see today. It is a tripwire, not a boundary: the OS sandbox is the
// boundary. Each entry is a documented miss; if one starts being caught the
// test fails so the list is trimmed (the classifier improved). A miss here is
// still not a way to turn YOLO on: the file is not authority, the chat flags
// are refused for a resolved lane, and `yolo on` only opens the app's sheet.
func TestPostureYOLOKnownMisses(t *testing.T) {
	e := newPostureEnv(t)
	for _, tc := range []struct{ name, cmd string }{
		{"timeout wrapper", `timeout 5 commandem yolo on`},
		{"eval", `eval "commandem yolo on"`},
		{"xargs", `echo on | xargs commandem yolo`},
		{"go run", `go run ./cmd/commandem yolo on`},
		{"deep link through open", `open commandem://yolo/on`},
	} {
		if got := e.bash(tc.cmd); len(got) != 0 {
			t.Errorf("known miss %s: %q is now caught (%v); remove it from the known-miss list", tc.name, tc.cmd, got)
		}
	}
}
