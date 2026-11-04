package deployalert

import "testing"

func TestTrackerAlertsOncePerNewFailureAndBaselinesStartup(t *testing.T) {
	old := Receipt{TS: "2026-11-01T00:00:00Z", Project: "p", OK: false}
	var tr Tracker
	if got := tr.Observe([]Receipt{old}); len(got) != 0 {
		t.Fatalf("a failure already in history at startup must stay quiet: %v", got)
	}
	if got := tr.Observe([]Receipt{old}); len(got) != 0 {
		t.Fatalf("old failure must not alert later: %v", got)
	}
	ok := Receipt{TS: "2026-11-04T00:00:00Z", Project: "p", OK: true}
	if got := tr.Observe([]Receipt{old, ok}); len(got) != 0 {
		t.Fatalf("a success must not alert: %v", got)
	}
	bad := Receipt{TS: "2026-11-04T01:00:00Z", Project: "p", OK: false, Forced: true}
	got := tr.Observe([]Receipt{old, ok, bad})
	if len(got) != 1 || got[0].Key() != bad.Key() {
		t.Fatalf("a new (forced) failure must alert once: %v", got)
	}
	if got := tr.Observe([]Receipt{old, ok, bad}); len(got) != 0 {
		t.Fatalf("the same failure must not alert twice: %v", got)
	}
	// Same timestamp in another environment is a different receipt.
	prod := Receipt{TS: bad.TS, Project: "p", Environment: "production", OK: false}
	if got := tr.Observe([]Receipt{bad, prod}); len(got) != 1 {
		t.Fatalf("environment is part of identity: %v", got)
	}
}

func TestParseSkipsMalformed(t *testing.T) {
	got := Parse([]byte("{\"ts\":\"t\",\"project\":\"p\",\"ok\":false}\nnot json\n{\"project\":\"\"}\n"))
	if len(got) != 1 || got[0].OK {
		t.Fatalf("got %+v", got)
	}
}
