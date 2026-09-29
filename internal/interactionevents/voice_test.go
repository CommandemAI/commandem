package interactionevents

import (
	"testing"
	"time"
)

func voiceEvent(id, stage, source, surface, outcome, action, failure string) Event {
	return Event{
		SchemaVersion: SchemaVersion, ID: id, Family: "voice", Stage: stage,
		ObservedAt: time.Unix(10, 0), Source: source, Surface: surface,
		Outcome: outcome, ActionClass: action, FailureClass: failure,
		PrivacyMode: "standard", Producer: "macos_app", Redaction: "content-free",
	}
}

func TestVoiceContractRejectsContentAndUnboundedCategories(t *testing.T) {
	valid := voiceEvent("voice-1", "executed", "command", "composer", "succeeded", "queue", "")
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid voice event: %v", err)
	}
	for name, mutate := range map[string]func(*Event){
		"stage":   func(e *Event) { e.Stage = "transcript" },
		"source":  func(e *Event) { e.Source = "private microphone name" },
		"surface": func(e *Event) { e.Surface = "unknown" },
		"outcome": func(e *Event) { e.Outcome = "spoken words" },
		"action":  func(e *Event) { e.ActionClass = "rm project" },
		"failure": func(e *Event) { e.Stage, e.FailureClass = "failed", "private error" },
	} {
		t.Run(name, func(t *testing.T) {
			candidate := valid
			mutate(&candidate)
			if err := candidate.Validate(); err == nil {
				t.Fatal("expected validation failure")
			}
		})
	}
}

func TestVoiceMetricsJoinLifecycleRates(t *testing.T) {
	events := []Event{
		voiceEvent("capture-good", "capture_started", "microphone", "composer", "started", "", ""),
		voiceEvent("capture-good", "recognized", "speech_recognizer", "composer", "completed", "", ""),
		voiceEvent("capture-empty", "capture_started", "microphone", "composer", "started", "", ""),
		voiceEvent("command-good", "previewed", "preview", "composer", "shown", "queue", ""),
		voiceEvent("command-good", "executed", "command", "composer", "succeeded", "queue", ""),
		voiceEvent("command-cancel", "previewed", "preview", "composer", "shown", "attention", ""),
		voiceEvent("orphan-command", "executed", "command", "composer", "failed", "queue", ""),
		voiceEvent("play-good", "playback_started", "playback", "response", "started", "read_aloud", ""),
		voiceEvent("play-good", "playback_completed", "playback", "response", "completed", "read_aloud", ""),
		voiceEvent("play-open", "playback_started", "playback", "response", "started", "auto_read", ""),
		voiceEvent("orphan-play", "playback_completed", "playback", "response", "completed", "auto_read", ""),
	}
	metrics := buildVoiceMetrics(events)
	if metrics.RecognitionRate != 0.5 || metrics.PreviewToExecution != 0.5 || metrics.PlaybackCompletion != 0.5 {
		t.Fatalf("orphan lifecycle inflated rates: %+v", metrics)
	}
	if metrics.Executed != 2 || metrics.ExecutionFailed != 1 || metrics.Actions["queue"] != 2 {
		t.Fatalf("unexpected execution metrics: %+v", metrics)
	}
}
