package interactionevents

import (
	"errors"
	"fmt"
)

var (
	voiceStageSet = stringSet([]string{
		"authorization", "capture_started", "recognized", "cancelled", "wake_checked",
		"mapped", "previewed", "decision", "executed", "playback_started",
		"playback_completed", "playback_cancelled", "failed",
	})
	voiceSourceSet = stringSet([]string{
		"microphone", "speech_recognizer", "deterministic", "apple_model", "preview",
		"command", "playback", "manual", "spoken",
	})
	voiceSurfaceSet = stringSet([]string{
		"composer", "confirmation", "response", "settings",
	})
	voiceOutcomeSet = stringSet([]string{
		"requested", "granted", "denied", "unavailable", "started", "completed",
		"partial", "empty", "cancelled", "matched", "unmatched", "mapped", "missed",
		"shown", "confirmed", "unrecognized", "succeeded", "failed",
	})
	voiceActionSet = stringSet([]string{
		"attention", "queue", "projectStatus", "openProject", "snoozeProject",
		"stopEverything", "read_aloud", "auto_read", "spoken_loop", "settings_preview",
		"confirmation_prompt", "command_result",
	})
	voiceFailureSet = stringSet([]string{
		"microphone_denied", "speech_denied", "recognizer_unavailable",
		"on_device_unavailable", "input_route", "input_format", "engine_start",
		"recognition", "command",
	})
)

func validateVoiceEvent(event Event) error {
	if !voiceStageSet[event.Stage] {
		return fmt.Errorf("unknown voice stage %q", event.Stage)
	}
	if !voiceSourceSet[event.Source] {
		return fmt.Errorf("unknown voice source %q", event.Source)
	}
	if !voiceSurfaceSet[event.Surface] {
		return fmt.Errorf("unknown voice surface %q", event.Surface)
	}
	if !voiceOutcomeSet[event.Outcome] {
		return fmt.Errorf("unknown voice outcome %q", event.Outcome)
	}
	if event.ActionClass != "" && !voiceActionSet[event.ActionClass] {
		return fmt.Errorf("unknown voice action_class %q", event.ActionClass)
	}
	if event.FailureClass != "" && !voiceFailureSet[event.FailureClass] {
		return fmt.Errorf("unknown voice failure_class %q", event.FailureClass)
	}
	if event.Stage == "failed" && event.FailureClass == "" {
		return errors.New("failed voice event requires failure_class")
	}
	if event.Stage == "executed" && event.ActionClass == "" {
		return errors.New("executed voice event requires action_class")
	}
	return nil
}

type VoiceMetrics struct {
	AuthorizationGranted int            `json:"authorization_granted"`
	AuthorizationDenied  int            `json:"authorization_denied"`
	Captures             int            `json:"captures"`
	Recognized           int            `json:"recognized"`
	WakeMatched          int            `json:"wake_matched"`
	Previews             int            `json:"previews"`
	Confirmed            int            `json:"confirmed"`
	Cancelled            int            `json:"cancelled"`
	Executed             int            `json:"executed"`
	ExecutionFailed      int            `json:"execution_failed"`
	PlaybackStarted      int            `json:"playback_started"`
	PlaybackCompleted    int            `json:"playback_completed"`
	PlaybackCancelled    int            `json:"playback_cancelled"`
	Failures             int            `json:"failures"`
	RecognitionRate      float64        `json:"recognition_rate"`
	PreviewToExecution   float64        `json:"preview_to_execution_rate"`
	PlaybackCompletion   float64        `json:"playback_completion_rate"`
	Actions              map[string]int `json:"actions"`
	FailureClasses       map[string]int `json:"failure_classes"`
}

func buildVoiceMetrics(events []Event) *VoiceMetrics {
	if len(events) == 0 {
		return nil
	}
	metrics := &VoiceMetrics{Actions: map[string]int{}, FailureClasses: map[string]int{}}
	seen := map[string]bool{}
	captureIDs := map[string]bool{}
	recognizedIDs := map[string]bool{}
	previewIDs := map[string]bool{}
	executedIDs := map[string]bool{}
	playbackIDs := map[string]bool{}
	completedPlaybackIDs := map[string]bool{}
	for _, event := range events {
		key := event.ID + "\x00" + event.Stage + "\x00" + fmt.Sprint(event.Attempt)
		if seen[key] {
			continue
		}
		seen[key] = true
		switch event.Stage {
		case "authorization":
			if event.Outcome == "granted" {
				metrics.AuthorizationGranted++
			} else if event.Outcome == "denied" {
				metrics.AuthorizationDenied++
			}
		case "capture_started":
			metrics.Captures++
			captureIDs[event.ID] = true
		case "recognized":
			metrics.Recognized++
			recognizedIDs[event.ID] = true
		case "wake_checked":
			if event.Outcome == "matched" {
				metrics.WakeMatched++
			}
		case "previewed":
			metrics.Previews++
			previewIDs[event.ID] = true
		case "decision":
			if event.Outcome == "confirmed" {
				metrics.Confirmed++
			} else if event.Outcome == "cancelled" {
				metrics.Cancelled++
			}
		case "executed":
			metrics.Executed++
			executedIDs[event.ID] = true
			metrics.Actions[event.ActionClass]++
			if event.Outcome == "failed" {
				metrics.ExecutionFailed++
			}
		case "playback_started":
			metrics.PlaybackStarted++
			playbackIDs[event.ID] = true
		case "playback_completed":
			metrics.PlaybackCompleted++
			completedPlaybackIDs[event.ID] = true
		case "playback_cancelled":
			metrics.PlaybackCancelled++
		case "failed":
			metrics.Failures++
			metrics.FailureClasses[event.FailureClass]++
		}
	}
	metrics.RecognitionRate = joinedRate(captureIDs, recognizedIDs)
	metrics.PreviewToExecution = joinedRate(previewIDs, executedIDs)
	metrics.PlaybackCompletion = joinedRate(playbackIDs, completedPlaybackIDs)
	return metrics
}

func joinedRate(denominator, numerator map[string]bool) float64 {
	if len(denominator) == 0 {
		return 0
	}
	joined := 0
	for id := range numerator {
		if denominator[id] {
			joined++
		}
	}
	return float64(joined) / float64(len(denominator))
}
