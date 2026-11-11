package agents

import (
	"encoding/json"
	"testing"
	"time"
)

func TestCodexExecResultCarriesCachedTokens(t *testing.T) {
	var a codexAgent
	evts, _ := a.MapEvent([]byte(`{"type":"turn.completed","usage":{"input_tokens":12357,"cached_input_tokens":9600,"output_tokens":5}}`), time.Now())
	if len(evts) != 1 || evts[0].CachedTokens == nil || *evts[0].CachedTokens != 9600 {
		t.Fatalf("cached tokens not carried: %+v", evts)
	}
	evts, _ = a.MapEvent([]byte(`{"type":"turn.completed","usage":{"input_tokens":10,"output_tokens":5}}`), time.Now())
	if len(evts) != 1 || evts[0].CachedTokens != nil {
		t.Fatalf("absent cached count must stay nil (unknown), got %+v", evts)
	}
}

func TestTokenTallySplitKnownOnlyWhenEveryTurnReportsIt(t *testing.T) {
	c := func(v int64) *int64 { return &v }
	var tl TokenTally
	tl.AddUsage(1000, c(900), 10)
	tl.AddUsage(500, c(0), 5)
	in, out := tl.Totals()
	cached, ok := tl.CachedTotal()
	if in != 1500 || out != 15 || !ok || cached != 900 {
		t.Fatalf("in=%d out=%d cached=%d ok=%v", in, out, cached, ok)
	}
	tl.AddUsage(200, nil, 1) // one turn without a split poisons it
	if _, ok := tl.CachedTotal(); ok {
		t.Fatal("split must become unknown once any input-bearing turn lacks it")
	}
	var none TokenTally
	none.Add(10, 1) // legacy path never knows a split
	if _, ok := none.CachedTotal(); ok {
		t.Fatal("legacy Add must not claim a split")
	}
	var empty TokenTally
	if _, ok := empty.CachedTotal(); ok {
		t.Fatal("no usage at all is not a known split")
	}
}

func TestTokenTallyActualModel(t *testing.T) {
	var tl TokenTally
	tl.SetActualModel("gpt-6.1-sol")
	tl.SetActualModel("") // never erases
	if tl.ActualModel() != "gpt-6.1-sol" {
		t.Fatal(tl.ActualModel())
	}
}

func TestReceiptCacheSplitFieldsAreAdditive(t *testing.T) {
	c := int64(900)
	b, _ := json.Marshal(Receipt{InTokens: 1000, InCachedTokens: &c, ActualModel: "gpt-6.1-sol"})
	var back Receipt
	if json.Unmarshal(b, &back) != nil || back.InCachedTokens == nil || *back.InCachedTokens != 900 || back.ActualModel != "gpt-6.1-sol" {
		t.Fatalf("%s -> %+v", b, back)
	}
	old, _ := json.Marshal(Receipt{InTokens: 1000})
	if s := string(old); json.Unmarshal(old, &back) != nil || hasSub(s, "in_cached_tokens") || hasSub(s, "actual_model") {
		t.Fatalf("absent split must be omitted, not zero: %s", s)
	}
	var legacy Receipt
	if json.Unmarshal([]byte(`{"project":"p","in_tokens":5}`), &legacy) != nil || legacy.InCachedTokens != nil {
		t.Fatal("legacy receipt must decode with unknown split")
	}
}

func hasSub(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
