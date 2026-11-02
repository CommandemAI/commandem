package sessiongraph

import "strings"

// ActivityDetail is saved display evidence, separate from searchable ConvTurn
// text and from model request context. Zero StepCount retains the legacy one
// step shape; only an explicitly observed unreadable record creates a counter.
type ActivityDetail struct {
	Kind          string `json:"kind"`
	CorrelationID string `json:"correlationID,omitempty"`
	Title         string `json:"title"`
	Text          string `json:"text"`
	Output        string `json:"output,omitempty"`
	FilePath      string `json:"filePath,omitempty"`
	Failed        bool   `json:"failed"`
	StepCount     int    `json:"stepCount,omitempty"`
}

// ActivityWindow retains newest content without letting unreadable reasoning
// displace tools. Output is attached to its exact newest retained call, never
// counted as another step. This is not a provider encryption classification.
type ActivityWindow struct {
	Details      []ActivityDetail
	EarlierSteps int
	Truncated    bool
}

func (w *ActivityWindow) cap(text string) string {
	r := []rune(text)
	if len(r) > 8000 {
		w.Truncated = true
		return string(r[:8000]) + "\n[Activity truncated for display]"
	}
	return text
}

func (w *ActivityWindow) Add(d ActivityDetail) {
	if d.Kind != "thinking" && d.Kind != "tool" {
		return
	}
	d.Text, d.Output, d.Title, d.FilePath = w.cap(d.Text), w.cap(d.Output), w.cap(d.Title), w.cap(d.FilePath)
	if d.Kind == "thinking" && strings.TrimSpace(d.Text) == "" {
		count := max(1, d.StepCount)
		for i := range w.Details {
			if w.Details[i].Kind == "thinking" && strings.TrimSpace(w.Details[i].Text) == "" {
				w.Details[i].StepCount = max(1, w.Details[i].StepCount) + count
				return
			}
		}
		d.StepCount = count
	} else {
		d.StepCount = 0
	}
	w.Details = append(w.Details, d)
	content := 0
	for _, item := range w.Details {
		if item.Kind != "thinking" || strings.TrimSpace(item.Text) != "" {
			content++
		}
	}
	if content > 120 {
		for i, item := range w.Details {
			if item.Kind != "thinking" || strings.TrimSpace(item.Text) != "" {
				w.Details = append(w.Details[:i], w.Details[i+1:]...)
				w.EarlierSteps++
				w.Truncated = true
				break
			}
		}
	}
}

func (w *ActivityWindow) ToolOutput(id, text string, failed bool) {
	if id == "" {
		return
	}
	for i := len(w.Details) - 1; i >= 0; i-- {
		if w.Details[i].Kind == "tool" && w.Details[i].CorrelationID == id {
			w.Details[i].Output = w.cap(text)
			w.Details[i].Failed = failed
			return
		}
	}
}
