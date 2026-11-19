package e2e

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/interactionevents"
)

func TestVoiceAppProducerMetricsKeepIncompleteAndReleaseBoundaries(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	root := filepath.Join(c.home, "producer-events")
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	stamp := time.Now().UTC()
	row := func(id, family, stage, source, surface, outcome string, ms int64) interactionevents.Event {
		return interactionevents.Event{SchemaVersion: 1, ID: id, Family: family, Stage: stage,
			Source: source, Surface: surface, Outcome: outcome, ElapsedMS: ms,
			Attempt: 1, ObservedAt: stamp.Add(time.Duration(ms) * time.Millisecond), PrivacyMode: "standard", Producer: "macos_app", Redaction: "content-free"}
	}
	app := func(id, stage, source, surface, outcome, build string, ms int64) interactionevents.Event {
		e := row(id, "app", stage, source, surface, outcome, ms)
		e.AppVersion, e.AppBuild, e.AppRevision = "7.0.0", build, "fixture-revision"
		return e
	}
	rows := []interactionevents.Event{
		row("capture-complete", "voice", "capture_started", "microphone", "composer", "started", 0),
		row("capture-complete", "voice", "recognized", "speech_recognizer", "composer", "completed", 120),
		row("capture-incomplete", "voice", "capture_started", "microphone", "composer", "started", 0),
		row("orphan-capture", "voice", "recognized", "speech_recognizer", "composer", "completed", 1),
		row("preview-complete", "voice", "previewed", "preview", "composer", "shown", 0),
		row("preview-complete", "voice", "executed", "command", "composer", "succeeded", 25),
		row("preview-incomplete", "voice", "previewed", "preview", "composer", "shown", 0),
		row("play-complete", "voice", "playback_started", "playback", "response", "started", 0),
		row("play-complete", "voice", "playback_completed", "playback", "response", "completed", 40),
		row("play-incomplete", "voice", "playback_started", "playback", "response", "started", 0),
		row("orphan-play", "voice", "playback_completed", "playback", "response", "completed", 1),
		app("launch-complete", "launched", "process", "app", "started", "71", 0),
		app("launch-complete", "launch_ready", "process", "app", "ready", "71", 80),
		app("launch-complete", "first_usable", "process", "chat", "ready", "71", 240),
		app("launch-incomplete", "launched", "process", "app", "started", "71", 0),
		app("orphan-launch", "first_usable", "process", "chat", "ready", "71", 1),
		app("launch-incomplete", "first_usable", "process", "chat", "ready", "72", 1),
	}
	rows[5].ActionClass = "queue"
	unknown := app("unknown-launch", "launched", "process", "app", "started", "0", 0)
	unknown.AppVersion, unknown.AppRevision = "0.0.0", "unknown"
	rows = append(rows, unknown)
	var before []byte
	for _, e := range rows {
		if err := e.Validate(); err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		before = append(before, append(b, '\n')...)
	}
	journal := filepath.Join(root, "interaction_events.jsonl")
	if err := os.WriteFile(journal, before, 0600); err != nil {
		t.Fatal(err)
	}
	for _, family := range []string{"voice", "app"} {
		t.Run(family, func(t *testing.T) {
			out, stderr, code := c.runEnv([]string{"COMMANDEM_HOME=" + root}, "metrics", "--family", family, "--json")
			if code != 0 {
				t.Fatalf("metrics refused: %s", stderr)
			}
			var wire struct {
				Metrics interactionevents.Report `json:"metrics"`
			}
			if err := json.Unmarshal([]byte(out), &wire); err != nil {
				t.Fatal(err)
			}
			if family == "voice" {
				v := wire.Metrics.Voice
				if v == nil || v.Captures != 2 || v.RecognitionRate != .5 || v.PreviewToExecution != .5 || v.PlaybackCompletion != .5 {
					t.Fatalf("orphan/incomplete fixture inflated success: %+v", v)
				}
			} else {
				a := wire.Metrics.App
				if a == nil || len(a.Releases) != 3 {
					t.Fatalf("lost release cohort: %+v", a)
				}
				for _, r := range a.Releases {
					switch r.Build {
					case "71":
						if r.Launches != 2 || r.LaunchReady != 1 || r.FirstUsable != 1 || r.FirstUsableP50MS != 240 {
							t.Fatalf("incomplete/orphan inflated cohort: %+v", r)
						}
					case "72":
						if r.Launches != 0 || r.FirstUsable != 0 {
							t.Fatalf("wrong-release completion joined: %+v", r)
						}
					case "0":
						if r.Version != "0.0.0" || r.Revision != "unknown" || r.Launches != 1 || r.FirstUsable != 0 {
							t.Fatalf("unknown release invented: %+v", r)
						}
					default:
						t.Fatalf("unexpected release: %+v", r)
					}
				}
			}
			after, err := os.ReadFile(journal)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(before, after) {
				t.Fatal("metrics rewrote retained producer rows")
			}
		})
	}
}
