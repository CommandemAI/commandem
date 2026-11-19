package tokens

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// AntigravitySummary is what Antigravity's own step log says one account used
// since a time. Counts are per MODEL step (not cumulative: output_tokens falls
// from step to step in real logs), summed here. Antigravity reports no quota
// percentage or reset, so this is activity, never headroom.
type AntigravitySummary struct {
	Evidence        string // observed | unavailable
	Gap             string // why unavailable, or a partial-read note
	Steps           int
	Conversations   int
	InputTokens     int64 // uncached prompt tokens
	CacheReadTokens int64
	OutputTokens    int64
}

const (
	agyMaxTranscriptBytes = 64 << 20
	agyMaxLineBytes       = 8 << 20
	agyMaxTranscripts     = 2000
)

// AntigravityUsage reads <home>/.gemini/antigravity-cli/brain/*/.system_generated/logs/transcript.jsonl
// read-only. A transcript untouched since `since` cannot hold newer steps and
// is skipped by mtime. With no readable transcript the result is
// "unavailable" with a reason, never zero.
func AntigravityUsage(home string, since time.Time) AntigravitySummary {
	pattern := filepath.Join(home, ".gemini", "antigravity-cli", "brain", "*", ".system_generated", "logs", "transcript.jsonl")
	files, _ := filepath.Glob(pattern)
	if len(files) == 0 {
		return AntigravitySummary{Evidence: "unavailable", Gap: "no Antigravity transcripts found for this account"}
	}
	out := AntigravitySummary{Evidence: "observed"}
	skipped := 0
	for i, path := range files {
		if i >= agyMaxTranscripts {
			out.Gap = "more transcripts than the read limit; older ones were not counted"
			break
		}
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if info.ModTime().Before(since) {
			continue
		}
		if info.Size() > agyMaxTranscriptBytes {
			skipped++
			continue
		}
		steps, in, cache, outTok, ok := scanAgyTranscript(path, since)
		if !ok {
			skipped++
			continue
		}
		if steps > 0 {
			out.Conversations++
			out.Steps += steps
			out.InputTokens += in
			out.CacheReadTokens += cache
			out.OutputTokens += outTok
		}
	}
	if skipped > 0 {
		out.Gap = "some transcripts were too large or unreadable and were not counted"
	}
	return out
}

func scanAgyTranscript(path string, since time.Time) (steps int, in, cache, out int64, ok bool) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, 0, 0, false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), agyMaxLineBytes)
	for sc.Scan() {
		var r struct {
			Type    string `json:"type"`
			Created string `json:"created_at"`
			In      *int64 `json:"input_tokens"`
			Cache   *int64 `json:"cache_read_tokens"`
			Out     *int64 `json:"output_tokens"`
		}
		if !unmarshalAgyLine(sc.Bytes(), &r) || r.Type != "PLANNER_RESPONSE" || r.Out == nil {
			continue
		}
		at, err := time.Parse(time.RFC3339, r.Created)
		if err != nil || at.Before(since) {
			continue
		}
		steps++
		out += *r.Out
		if r.In != nil {
			in += *r.In
		}
		if r.Cache != nil {
			cache += *r.Cache
		}
	}
	return steps, in, cache, out, sc.Err() == nil
}

func unmarshalAgyLine(line []byte, v any) bool {
	return len(line) > 0 && line[0] == '{' && json.Unmarshal(line, v) == nil
}
