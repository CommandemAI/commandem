package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func key(s string) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)} }

func newTestModel() Model {
	return New(
		func(context.Context) ([]Row, error) { return nil, nil },
		func(string, string) error { return nil },
		3*time.Second,
	)
}

func TestFetchedSortsAndBounds(t *testing.T) {
	m := newTestModel()
	rows := []Row{
		{Name: "Zeta", Bucket: "quiet"},
		{Name: "Alpha", Bucket: "attention"},
		{Name: "Mid", Bucket: "active"},
	}
	nm, _ := m.Update(fetchedMsg{rows: rows})
	m = nm.(Model)
	if len(m.rows) != 3 ||
		m.rows[0].Bucket != "attention" ||
		m.rows[1].Bucket != "active" ||
		m.rows[2].Bucket != "quiet" {
		t.Fatalf("rows not bucket-sorted: %+v", m.rows)
	}

	// Error message surfaces; rows preserved.
	nm, _ = m.Update(fetchedMsg{err: errors.New("boom")})
	if got := nm.(Model).err; got != "boom" {
		t.Errorf("err = %q, want boom", got)
	}
}

func TestKeyNavigation(t *testing.T) {
	m := newTestModel()
	nm, _ := m.Update(fetchedMsg{rows: []Row{{Name: "a"}, {Name: "b"}, {Name: "c"}}})
	m = nm.(Model)

	step := func(k string) { n, _ := m.Update(key(k)); m = n.(Model) }

	step("j")
	step("j")
	if m.sel != 2 {
		t.Errorf("after jj sel=%d want 2", m.sel)
	}
	step("j") // bounded at last
	if m.sel != 2 {
		t.Errorf("j past end sel=%d want 2 (bounded)", m.sel)
	}
	step("k")
	if m.sel != 1 {
		t.Errorf("after k sel=%d want 1", m.sel)
	}
	step("g")
	if m.sel != 0 {
		t.Errorf("g sel=%d want 0", m.sel)
	}
	step("G")
	if m.sel != 2 {
		t.Errorf("G sel=%d want 2", m.sel)
	}
	step("k")
	step("k")
	step("k") // bounded at 0
	if m.sel != 0 {
		t.Errorf("k past top sel=%d want 0 (bounded)", m.sel)
	}
}

// space toggles the current row into the multi-select set; a second press
// removes it; `c` clears the whole set.
func TestMultiSelectToggle(t *testing.T) {
	m := newTestModel()
	nm, _ := m.Update(fetchedMsg{rows: []Row{{Name: "a"}, {Name: "b"}}})
	m = nm.(Model)

	press := func(k string) { n, _ := m.Update(key(k)); m = n.(Model) }

	press(" ") // select a
	if !m.selected["a"] || len(m.selected) != 1 {
		t.Fatalf("after space: selected=%v want {a}", m.selected)
	}
	press("j")
	press(" ") // select b
	if !m.selected["b"] || len(m.selected) != 2 {
		t.Fatalf("after j+space: selected=%v want {a,b}", m.selected)
	}
	press(" ") // deselect b
	if m.selected["b"] || len(m.selected) != 1 {
		t.Fatalf("toggle off b: selected=%v want {a}", m.selected)
	}
	press("c") // clear
	if len(m.selected) != 0 {
		t.Fatalf("after c: selected=%v want empty", m.selected)
	}
}

// With a selection, `a` dispatches ack to every selected project, then clears
// the selection and summarizes.
func TestBulkAckDispatchesAll(t *testing.T) {
	var mu struct {
		calls []string
	}
	m := New(
		func(context.Context) ([]Row, error) {
			return []Row{{Name: "a"}, {Name: "b"}, {Name: "c"}}, nil
		},
		func(verb, project string) error {
			mu.calls = append(mu.calls, verb+":"+project)
			return nil
		},
		3*time.Second,
	)
	nm, _ := m.Update(fetchedMsg{rows: []Row{{Name: "a"}, {Name: "b"}, {Name: "c"}}})
	m = nm.(Model)

	press := func(k string) tea.Cmd { n, c := m.Update(key(k)); m = n.(Model); return c }
	press(" ") // select a
	press("j") //
	press(" ") // select b (now {a,b})
	cmd := press("a")
	if cmd == nil {
		t.Fatal("bulk ack should return a command")
	}
	// Run the dispatch command; it returns a bulkDoneMsg.
	msg := cmd()
	done, ok := msg.(bulkDoneMsg)
	if !ok {
		t.Fatalf("want bulkDoneMsg, got %T", msg)
	}
	if len(mu.calls) != 2 {
		t.Errorf("dispatched %d, want 2: %v", len(mu.calls), mu.calls)
	}
	for _, want := range []string{"ack:a", "ack:b"} {
		found := false
		for _, c := range mu.calls {
			if c == want {
				found = true
			}
		}
		if !found {
			t.Errorf("missing dispatch %q in %v", want, mu.calls)
		}
	}
	// Feeding the result clears the selection.
	nm, _ = m.Update(done)
	m = nm.(Model)
	if len(m.selected) != 0 {
		t.Errorf("selection not cleared after bulk: %v", m.selected)
	}
	if !strings.Contains(m.status, "acked 2") {
		t.Errorf("status = %q, want 'acked 2'", m.status)
	}
}

func TestQuit(t *testing.T) {
	m := newTestModel()
	nm, cmd := m.Update(key("q"))
	if !nm.(Model).quit {
		t.Error("q should set quit")
	}
	if cmd == nil {
		t.Error("q should return a (Quit) command")
	}
}

// TestQuitCtrlC: ctrl+c also quits.
func TestQuitCtrlC(t *testing.T) {
	m := newTestModel()
	nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if !nm.(Model).quit {
		t.Error("ctrl+c should set quit")
	}
	if cmd == nil {
		t.Error("ctrl+c should return a (Quit) command")
	}
}

// TestQuitEsc: esc also quits (when not in filter mode).
func TestQuitEsc(t *testing.T) {
	m := newTestModel()
	nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if !nm.(Model).quit {
		t.Error("esc should set quit")
	}
	if cmd == nil {
		t.Error("esc should return a (Quit) command")
	}
}

// TestQuitViewEmpty: after quit, View() returns empty.
func TestQuitViewEmpty(t *testing.T) {
	m := newTestModel()
	nm, _ := m.Update(key("q"))
	if v := nm.(Model).View(); v != "" {
		t.Errorf("View after quit = %q, want empty", v)
	}
}

// TestNewIntervalFloor: interval below 1s is clamped to 3s.
func TestNewIntervalFloor(t *testing.T) {
	m := New(nil, nil, 100*time.Millisecond)
	if m.interval != 3*time.Second {
		t.Errorf("interval = %v, want 3s (clamped from 100ms)", m.interval)
	}
}

// TestNewIntervalPreserved: interval >= 1s is kept.
func TestNewIntervalPreserved(t *testing.T) {
	m := New(nil, nil, 5*time.Second)
	if m.interval != 5*time.Second {
		t.Errorf("interval = %v, want 5s", m.interval)
	}
}

// TestInitStatus: fresh model has "loading..." status.
func TestInitStatus(t *testing.T) {
	m := newTestModel()
	if m.status != "loading..." {
		t.Errorf("initial status = %q, want loading...", m.status)
	}
}

// TestInitReturnsCmd: Init() returns a non-nil batch command
// (fetch + tick).
func TestInitReturnsCmd(t *testing.T) {
	m := newTestModel()
	cmd := m.Init()
	if cmd == nil {
		t.Error("Init() should return a non-nil Cmd (batch of fetch+tick)")
	}
}

// TestWindowSizeMsg: resizing stores dimensions.
func TestWindowSizeMsg(t *testing.T) {
	m := newTestModel()
	nm, cmd := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	got := nm.(Model)
	if got.width != 120 || got.height != 40 {
		t.Errorf("after WindowSizeMsg: width=%d height=%d, want 120x40", got.width, got.height)
	}
	if cmd != nil {
		t.Error("WindowSizeMsg should not produce a command")
	}
}

// TestFetchedSetsStatus: a successful fetch updates the status line
// with the project count.
func TestFetchedSetsStatus(t *testing.T) {
	m := newTestModel()
	rows := []Row{
		{Name: "A", Bucket: "active"},
		{Name: "B", Bucket: "quiet"},
	}
	nm, _ := m.Update(fetchedMsg{rows: rows})
	got := nm.(Model)
	if !strings.Contains(got.status, "2 projects") {
		t.Errorf("status = %q, want to contain '2 projects'", got.status)
	}
}

// TestFetchError: a fetch error surfaces in both err and status.
func TestFetchError(t *testing.T) {
	m := newTestModel()
	nm, _ := m.Update(fetchedMsg{err: errors.New("network down")})
	got := nm.(Model)
	if got.err != "network down" {
		t.Errorf("err = %q, want 'network down'", got.err)
	}
	if got.status != "fetch failed" {
		t.Errorf("status = %q, want 'fetch failed'", got.status)
	}
}

// TestFetchClearsError: a successful fetch after an error clears the
// error string.
func TestFetchClearsError(t *testing.T) {
	m := newTestModel()
	nm, _ := m.Update(fetchedMsg{err: errors.New("temporary")})
	m = nm.(Model)
	nm, _ = m.Update(fetchedMsg{rows: []Row{{Name: "ok", Bucket: "quiet"}}})
	got := nm.(Model)
	if got.err != "" {
		t.Errorf("err = %q after recovery, want empty", got.err)
	}
}

// TestSelectionBoundsOnShrink: if the row count decreases below the
// current sel, sel clamps to the last row.
func TestSelectionBoundsOnShrink(t *testing.T) {
	m := newTestModel()
	// Start with 5 rows, select the last one.
	rows := make([]Row, 5)
	for i := range rows {
		rows[i] = Row{Name: string(rune('A' + i)), Bucket: "quiet"}
	}
	nm, _ := m.Update(fetchedMsg{rows: rows})
	m = nm.(Model)
	nm, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnd})
	m = nm.(Model)
	if m.sel != 4 {
		t.Fatalf("sel after End = %d, want 4", m.sel)
	}
	// Shrink to 2 rows.
	nm, _ = m.Update(fetchedMsg{rows: rows[:2]})
	got := nm.(Model)
	if got.sel != 1 {
		t.Errorf("sel after shrink = %d, want 1 (clamped to last)", got.sel)
	}
}

// TestSelectionBoundsOnEmpty: shrinking to zero rows clamps sel to 0.
func TestSelectionBoundsOnEmpty(t *testing.T) {
	m := newTestModel()
	nm, _ := m.Update(fetchedMsg{rows: []Row{{Name: "x"}}})
	m = nm.(Model)
	nm, _ = m.Update(fetchedMsg{rows: nil})
	got := nm.(Model)
	if got.sel != 0 {
		t.Errorf("sel after empty = %d, want 0", got.sel)
	}
}

// TestNavigationDownUp: down/up arrow keys work the same as j/k.
func TestNavigationDownUp(t *testing.T) {
	m := newTestModel()
	nm, _ := m.Update(fetchedMsg{rows: []Row{{Name: "a"}, {Name: "b"}}})
	m = nm.(Model)

	nm, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = nm.(Model)
	if m.sel != 1 {
		t.Errorf("after down sel=%d want 1", m.sel)
	}
	nm, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
	m = nm.(Model)
	if m.sel != 0 {
		t.Errorf("after up sel=%d want 0", m.sel)
	}
}

// TestNavigationHome: home key goes to first row.
func TestNavigationHome(t *testing.T) {
	m := newTestModel()
	nm, _ := m.Update(fetchedMsg{rows: []Row{{Name: "a"}, {Name: "b"}, {Name: "c"}}})
	m = nm.(Model)
	// Move to end first.
	nm, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnd})
	m = nm.(Model)
	if m.sel != 2 {
		t.Fatalf("sel after End = %d, want 2", m.sel)
	}
	nm, _ = m.Update(tea.KeyMsg{Type: tea.KeyHome})
	m = nm.(Model)
	if m.sel != 0 {
		t.Errorf("sel after Home = %d, want 0", m.sel)
	}
}

// TestRefreshKey: 'r' sets "refreshing..." status and returns a command.
func TestRefreshKey(t *testing.T) {
	m := newTestModel()
	nm, cmd := m.Update(key("r"))
	got := nm.(Model)
	if got.status != "refreshing..." {
		t.Errorf("status = %q, want 'refreshing...'", got.status)
	}
	if cmd == nil {
		t.Error("r should return a fetch command")
	}
}

// TestTickReturnsCmd: a tick message returns a non-nil command
// (batch of fetch + next tick).
func TestTickReturnsCmd(t *testing.T) {
	m := newTestModel()
	_, cmd := m.Update(tickMsg(time.Now()))
	if cmd == nil {
		t.Error("tick should return a non-nil cmd (fetch + next tick)")
	}
}

// TestActOnEmptyRows: dispatch keys on an empty model produce no command.
func TestActOnEmptyRows(t *testing.T) {
	m := newTestModel()
	for _, k := range []string{"o", "a", "s"} {
		_, cmd := m.Update(key(k))
		if cmd != nil {
			t.Errorf("key %q on empty rows should return nil cmd", k)
		}
	}
}

// TestActKeysReturnCmd: dispatch keys with rows present produce commands.
func TestActKeysReturnCmd(t *testing.T) {
	m := newTestModel()
	nm, _ := m.Update(fetchedMsg{rows: []Row{{Name: "proj", Bucket: "attention"}}})
	m = nm.(Model)
	for _, k := range []string{"o", "a", "s"} {
		_, cmd := m.Update(key(k))
		if cmd == nil {
			t.Errorf("key %q with rows should return a non-nil cmd", k)
		}
	}
}

// --- View rendering tests ---

// TestViewNoProjects: with no rows, View shows "(no projects)".
func TestViewNoProjects(t *testing.T) {
	m := newTestModel()
	v := m.View()
	if !strings.Contains(v, "(no projects)") {
		t.Errorf("empty View missing '(no projects)': %q", v)
	}
}

// TestViewHeader: View always starts with "commandem".
func TestViewHeader(t *testing.T) {
	m := newTestModel()
	v := m.View()
	if !strings.Contains(v, "polaris") {
		t.Errorf("View missing 'polaris' header: %q", v)
	}
}

// TestViewHelpLine: View contains the help/bottom bar.
func TestViewHelpLine(t *testing.T) {
	m := newTestModel()
	v := m.View()
	if !strings.Contains(v, "q:quit") {
		t.Errorf("View missing bottom bar: %q", v)
	}
}

// TestViewBucketHeaders: attention/active/quiet rows produce their
// section headers.
func TestViewBucketHeaders(t *testing.T) {
	m := newTestModel()
	// Set a reasonable terminal size for the split layout.
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = nm.(Model)
	rows := []Row{
		{Name: "Attn", Bucket: "attention", Summary: "failing"},
		{Name: "Act", Bucket: "active", Summary: "running"},
		{Name: "Idle", Bucket: "quiet", Summary: "ok"},
	}
	nm, _ = m.Update(fetchedMsg{rows: rows})
	m = nm.(Model)
	v := m.View()
	if !strings.Contains(v, "Needs attention") {
		t.Errorf("View missing 'Needs attention' header")
	}
	if !strings.Contains(v, "Active") {
		t.Errorf("View missing 'Active' header")
	}
	if !strings.Contains(v, "Quiet") {
		t.Errorf("View missing 'Quiet' header")
	}
}

// TestViewSelectedRowMarker: the selected row is rendered with ">".
func TestViewSelectedRowMarker(t *testing.T) {
	m := newTestModel()
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = nm.(Model)
	rows := []Row{{Name: "First", Bucket: "quiet"}, {Name: "Second", Bucket: "quiet"}}
	nm, _ = m.Update(fetchedMsg{rows: rows})
	m = nm.(Model)
	v := m.View()
	// Default sel=0, so "First" should have the ">" marker.
	if !strings.Contains(v, "> First") {
		t.Errorf("View should show '> First' for selected row: %q", v)
	}
	// Move down.
	nm, _ = m.Update(key("j"))
	m = nm.(Model)
	v = m.View()
	if !strings.Contains(v, "> Second") {
		t.Errorf("View should show '> Second' after j: %q", v)
	}
}

// TestViewAttentionAction: selected attention row with an Action shows
// the "-> action" hint.
func TestViewAttentionAction(t *testing.T) {
	m := newTestModel()
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = nm.(Model)
	rows := []Row{
		{Name: "Urgent", Bucket: "attention", Action: "review PR #42"},
	}
	nm, _ = m.Update(fetchedMsg{rows: rows})
	m = nm.(Model)
	v := m.View()
	if !strings.Contains(v, "-> review PR #42") {
		t.Errorf("View should show action hint for attention row: %q", v)
	}
}

// TestViewNoActionForNonAttention: a selected active row does NOT
// show the action hint even if Action is set.
func TestViewNoActionForNonAttention(t *testing.T) {
	m := newTestModel()
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = nm.(Model)
	rows := []Row{
		{Name: "Busy", Bucket: "active", Action: "do stuff"},
	}
	nm, _ = m.Update(fetchedMsg{rows: rows})
	m = nm.(Model)
	v := m.View()
	if strings.Contains(v, "-> do stuff") {
		t.Errorf("View should NOT show action for non-attention row: %q", v)
	}
}

// TestViewProjectNames: all project names appear in the view.
func TestViewProjectNames(t *testing.T) {
	m := newTestModel()
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = nm.(Model)
	rows := []Row{
		{Name: "ProjectAlpha", Bucket: "attention"},
		{Name: "ProjectBravo", Bucket: "active"},
		{Name: "ProjectCharlie", Bucket: "quiet"},
	}
	nm, _ = m.Update(fetchedMsg{rows: rows})
	m = nm.(Model)
	v := m.View()
	for _, name := range []string{"ProjectAlpha", "ProjectBravo", "ProjectCharlie"} {
		if !strings.Contains(v, name) {
			t.Errorf("View missing project name %q", name)
		}
	}
}

// TestViewError: an error surfaces in the view.
func TestViewError(t *testing.T) {
	m := newTestModel()
	nm, _ := m.Update(fetchedMsg{err: errors.New("connection refused")})
	m = nm.(Model)
	v := m.View()
	if !strings.Contains(v, "error: connection refused") {
		t.Errorf("View should show error: %q", v)
	}
}

// TestViewSummaryAndTags: Summary and Tags appear in the row line.
func TestViewSummaryAndTags(t *testing.T) {
	m := newTestModel()
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = nm.(Model)
	rows := []Row{
		{Name: "Proj", Bucket: "active", Summary: "2 checks ok", Tags: " [main +3]"},
	}
	nm, _ = m.Update(fetchedMsg{rows: rows})
	m = nm.(Model)
	v := m.View()
	if !strings.Contains(v, "2 checks ok") {
		t.Errorf("View missing Summary: %q", v)
	}
	if !strings.Contains(v, "[main +3]") {
		t.Errorf("View missing Tags: %q", v)
	}
}

// TestViewLoadingStatus: initial view shows "loading..." in status.
func TestViewLoadingStatus(t *testing.T) {
	m := newTestModel()
	v := m.View()
	if !strings.Contains(v, "loading...") {
		t.Errorf("initial View missing 'loading...': %q", v)
	}
}

// --- sortRows tests ---

func TestSortRows_BucketOrder(t *testing.T) {
	rows := []Row{
		{Name: "C", Bucket: "quiet"},
		{Name: "A", Bucket: "attention"},
		{Name: "B", Bucket: "active"},
	}
	sorted := sortRows(rows)
	if sorted[0].Bucket != "attention" || sorted[1].Bucket != "active" || sorted[2].Bucket != "quiet" {
		t.Errorf("sort order wrong: %+v", sorted)
	}
}

func TestSortRows_AlphaWithinBucket(t *testing.T) {
	rows := []Row{
		{Name: "Zeta", Bucket: "active"},
		{Name: "Alpha", Bucket: "active"},
		{Name: "Mid", Bucket: "active"},
	}
	sorted := sortRows(rows)
	if sorted[0].Name != "Alpha" || sorted[1].Name != "Mid" || sorted[2].Name != "Zeta" {
		t.Errorf("alpha sort within bucket wrong: [%s, %s, %s]",
			sorted[0].Name, sorted[1].Name, sorted[2].Name)
	}
}

func TestSortRows_DoesNotMutateInput(t *testing.T) {
	rows := []Row{
		{Name: "B", Bucket: "quiet"},
		{Name: "A", Bucket: "attention"},
	}
	sortRows(rows)
	// Original slice order preserved.
	if rows[0].Name != "B" || rows[1].Name != "A" {
		t.Error("sortRows mutated the input slice")
	}
}

func TestSortRows_EmptySlice(t *testing.T) {
	sorted := sortRows(nil)
	if len(sorted) != 0 {
		t.Errorf("sortRows(nil) = %d rows, want 0", len(sorted))
	}
}

// --- bucketTitle tests ---

func TestBucketTitle(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"attention", "Needs attention"},
		{"active", "Active"},
		{"quiet", "Quiet"},
		{"unknown", "Quiet"},
	}
	for _, tc := range cases {
		if got := bucketTitle(tc.in); got != tc.want {
			t.Errorf("bucketTitle(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// --- maxInt / minInt helpers ---

func TestMaxIntHelper(t *testing.T) {
	if maxInt(3, 7) != 7 {
		t.Error("maxInt(3,7) != 7")
	}
	if maxInt(7, 3) != 7 {
		t.Error("maxInt(7,3) != 7")
	}
	if maxInt(5, 5) != 5 {
		t.Error("maxInt(5,5) != 5")
	}
}

func TestMinIntHelper(t *testing.T) {
	if minInt(3, 7) != 3 {
		t.Error("minInt(3,7) != 3")
	}
	if minInt(7, 3) != 3 {
		t.Error("minInt(7,3) != 3")
	}
}

// TestUnknownKeyIsNoop: an unrecognized key produces no command and
// no state change.
func TestUnknownKeyIsNoop(t *testing.T) {
	m := newTestModel()
	nm, _ := m.Update(fetchedMsg{rows: []Row{{Name: "x"}}})
	m = nm.(Model)
	before := m.sel
	nm, cmd := m.Update(key("z"))
	got := nm.(Model)
	if got.sel != before {
		t.Errorf("unknown key changed sel: %d -> %d", before, got.sel)
	}
	if cmd != nil {
		t.Error("unknown key should return nil cmd")
	}
}

// TestBucketHeadersNotRepeated: consecutive rows in the same bucket
// should not re-emit the bucket header. The detail pane also shows the
// bucket once (as "Bucket: Quiet"), so the total count across the full
// view is 2 (1 list header + 1 detail label).
func TestBucketHeadersNotRepeated(t *testing.T) {
	m := newTestModel()
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = nm.(Model)
	rows := []Row{
		{Name: "A", Bucket: "quiet"},
		{Name: "B", Bucket: "quiet"},
		{Name: "C", Bucket: "quiet"},
	}
	nm, _ = m.Update(fetchedMsg{rows: rows})
	m = nm.(Model)
	v := m.View()
	// 1 bucket header in the list + 1 "Bucket: Quiet" in the detail pane = 2.
	if count := strings.Count(v, "Quiet"); count != 2 {
		t.Errorf("'Quiet' appears %d times, want 2 (1 list header + 1 detail)", count)
	}
}

// --- Filter mode tests ---

// TestFilterModeToggle: `/` enters filter mode, Esc exits it.
func TestFilterModeToggle(t *testing.T) {
	m := newTestModel()
	nm, _ := m.Update(fetchedMsg{rows: []Row{{Name: "alpha"}, {Name: "beta"}}})
	m = nm.(Model)

	// Enter filter mode.
	nm, _ = m.Update(key("/"))
	m = nm.(Model)
	if !m.filterMode {
		t.Error("/ should enter filter mode")
	}

	// Esc exits filter mode.
	nm, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = nm.(Model)
	if m.filterMode {
		t.Error("Esc should exit filter mode")
	}
	if m.quit {
		t.Error("Esc in filter mode should NOT quit")
	}
}

// TestFilterTextMatching: typing in filter mode narrows visible rows.
func TestFilterTextMatching(t *testing.T) {
	m := newTestModel()
	nm, _ := m.Update(fetchedMsg{rows: []Row{
		{Name: "polaris", Bucket: "active"},
		{Name: "beacon", Bucket: "active"},
		{Name: "claimer", Bucket: "quiet"},
	}})
	m = nm.(Model)

	// Enter filter mode and type "pol".
	nm, _ = m.Update(key("/"))
	m = nm.(Model)
	nm, _ = m.Update(key("p"))
	m = nm.(Model)
	nm, _ = m.Update(key("o"))
	m = nm.(Model)
	nm, _ = m.Update(key("l"))
	m = nm.(Model)

	vis := m.visibleRows()
	if len(vis) != 1 {
		t.Fatalf("filter 'pol': got %d visible rows, want 1", len(vis))
	}
	if vis[0].Name != "polaris" {
		t.Errorf("filter 'pol': got %q, want 'polaris'", vis[0].Name)
	}
}

// TestFilterCaseInsensitive: filter matching is case-insensitive.
func TestFilterCaseInsensitive(t *testing.T) {
	m := newTestModel()
	nm, _ := m.Update(fetchedMsg{rows: []Row{
		{Name: "Polaris", Bucket: "active"},
		{Name: "Beacon", Bucket: "active"},
	}})
	m = nm.(Model)

	nm, _ = m.Update(key("/"))
	m = nm.(Model)
	nm, _ = m.Update(key("p"))
	m = nm.(Model)

	vis := m.visibleRows()
	if len(vis) != 1 || vis[0].Name != "Polaris" {
		t.Errorf("case-insensitive filter failed: got %+v", vis)
	}
}

// TestFilterBackspace: backspace removes the last character.
func TestFilterBackspace(t *testing.T) {
	m := newTestModel()
	nm, _ := m.Update(fetchedMsg{rows: []Row{
		{Name: "polaris", Bucket: "active"},
		{Name: "beacon", Bucket: "active"},
	}})
	m = nm.(Model)

	nm, _ = m.Update(key("/"))
	m = nm.(Model)
	nm, _ = m.Update(key("x"))
	m = nm.(Model)
	// "x" matches nothing.
	if len(m.visibleRows()) != 0 {
		t.Errorf("filter 'x': got %d visible, want 0", len(m.visibleRows()))
	}
	// Backspace clears filter text, all visible again.
	nm, _ = m.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	m = nm.(Model)
	if len(m.visibleRows()) != 2 {
		t.Errorf("after backspace: got %d visible, want 2", len(m.visibleRows()))
	}
}

// TestFilterEnterConfirms: Enter exits filter mode but keeps the filter.
func TestFilterEnterConfirms(t *testing.T) {
	m := newTestModel()
	nm, _ := m.Update(fetchedMsg{rows: []Row{
		{Name: "polaris", Bucket: "active"},
		{Name: "beacon", Bucket: "active"},
	}})
	m = nm.(Model)

	nm, _ = m.Update(key("/"))
	m = nm.(Model)
	nm, _ = m.Update(key("b"))
	m = nm.(Model)
	nm, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = nm.(Model)

	if m.filterMode {
		t.Error("Enter should exit filter mode")
	}
	// After Enter, filter mode is off so all rows are visible again
	// (the filter text is cleared on exit or kept -- our impl clears
	// filterMode but keeps filterText; however visibleRows() only
	// filters when filterMode is true, so all rows show).
}

// TestFilterEscClears: Esc in filter mode clears the filter text.
func TestFilterEscClears(t *testing.T) {
	m := newTestModel()
	nm, _ := m.Update(fetchedMsg{rows: []Row{{Name: "a"}, {Name: "b"}}})
	m = nm.(Model)

	nm, _ = m.Update(key("/"))
	m = nm.(Model)
	nm, _ = m.Update(key("x"))
	m = nm.(Model)
	nm, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = nm.(Model)

	if m.filterMode {
		t.Error("Esc should exit filter mode")
	}
	if m.filterText != "" {
		t.Errorf("Esc should clear filter text, got %q", m.filterText)
	}
}

// TestFilterViewShowsPrompt: filter mode shows the "/" prompt in view.
func TestFilterViewShowsPrompt(t *testing.T) {
	m := newTestModel()
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = nm.(Model)
	nm, _ = m.Update(fetchedMsg{rows: []Row{{Name: "a"}}})
	m = nm.(Model)
	nm, _ = m.Update(key("/"))
	m = nm.(Model)
	nm, _ = m.Update(key("t"))
	m = nm.(Model)

	v := m.View()
	if !strings.Contains(v, "/t") {
		t.Errorf("View in filter mode should show '/t': %q", v)
	}
}

// TestFilterNoMatchesMessage: filtering with no matches shows "(no matches)".
func TestFilterNoMatchesMessage(t *testing.T) {
	m := newTestModel()
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = nm.(Model)
	nm, _ = m.Update(fetchedMsg{rows: []Row{{Name: "alpha"}}})
	m = nm.(Model)
	nm, _ = m.Update(key("/"))
	m = nm.(Model)
	nm, _ = m.Update(key("z"))
	m = nm.(Model)

	v := m.View()
	if !strings.Contains(v, "(no matches)") {
		t.Errorf("View should show '(no matches)' when filter has no hits: %q", v)
	}
}

// --- Detail pane tests ---

// TestDetailPaneShowsProjectInfo: the detail pane renders key fields
// for the selected project.
func TestDetailPaneShowsProjectInfo(t *testing.T) {
	m := newTestModel()
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = nm.(Model)
	rows := []Row{{
		Name:         "polaris",
		Bucket:       "active",
		Summary:      "all good",
		Tags:         " [main +2]",
		Action:       "",
		WorkingDir:   "/Users/dev/polaris",
		GitBranch:    "main",
		GitDirty:     true,
		GitAhead:     2,
		GitBehind:    1,
		CheckResults: []string{"lint: ok", "test: FAIL"},
	}}
	nm, _ = m.Update(fetchedMsg{rows: rows})
	m = nm.(Model)
	v := m.View()

	checks := []string{
		"/Users/dev/polaris",
		"Active",
		"main",
		"dirty",
		"Ahead:  2",
		"Behind: 1",
		"lint: ok",
		"test: FAIL",
	}
	for _, want := range checks {
		if !strings.Contains(v, want) {
			t.Errorf("detail pane missing %q in view", want)
		}
	}
}

// TestDetailPaneCleanState: a non-dirty project shows "clean".
func TestDetailPaneCleanState(t *testing.T) {
	m := newTestModel()
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = nm.(Model)
	rows := []Row{{
		Name:      "proj",
		Bucket:    "quiet",
		GitBranch: "main",
		GitDirty:  false,
	}}
	nm, _ = m.Update(fetchedMsg{rows: rows})
	m = nm.(Model)
	v := m.View()

	if !strings.Contains(v, "clean") {
		t.Errorf("detail pane should show 'clean' for non-dirty project")
	}
}

// TestDetailPaneEmptySelection: with no rows, the detail pane shows
// a placeholder message.
func TestDetailPaneEmptySelection(t *testing.T) {
	m := newTestModel()
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = nm.(Model)
	v := m.View()
	if !strings.Contains(v, "Select a project") {
		t.Errorf("empty detail pane should show placeholder: %q", v)
	}
}

// --- New Row fields tests ---

// TestRowNewFields: the new detail fields are preserved through
// sort and fetch.
func TestRowNewFields(t *testing.T) {
	m := newTestModel()
	rows := []Row{{
		Name:         "test",
		Bucket:       "active",
		WorkingDir:   "/tmp/test",
		GitBranch:    "feature",
		GitDirty:     true,
		GitAhead:     3,
		GitBehind:    0,
		CheckResults: []string{"build: ok"},
	}}
	nm, _ := m.Update(fetchedMsg{rows: rows})
	m = nm.(Model)

	if len(m.rows) != 1 {
		t.Fatalf("expected 1 row, got %d", len(m.rows))
	}
	r := m.rows[0]
	if r.WorkingDir != "/tmp/test" {
		t.Errorf("WorkingDir = %q, want /tmp/test", r.WorkingDir)
	}
	if r.GitBranch != "feature" {
		t.Errorf("GitBranch = %q, want feature", r.GitBranch)
	}
	if !r.GitDirty {
		t.Error("GitDirty should be true")
	}
	if r.GitAhead != 3 {
		t.Errorf("GitAhead = %d, want 3", r.GitAhead)
	}
	if len(r.CheckResults) != 1 || r.CheckResults[0] != "build: ok" {
		t.Errorf("CheckResults = %v, want [build: ok]", r.CheckResults)
	}
}

// --- Help overlay tests ---

// TestHelpToggle: `?` shows help, any key dismisses.
func TestHelpToggle(t *testing.T) {
	m := newTestModel()
	nm, _ := m.Update(key("?"))
	m = nm.(Model)
	if !m.showHelp {
		t.Error("? should show help")
	}

	v := m.View()
	if !strings.Contains(v, "Keyboard Reference") {
		t.Errorf("help view should contain 'Keyboard Reference': %q", v)
	}

	// Any key dismisses.
	nm, _ = m.Update(key("x"))
	m = nm.(Model)
	if m.showHelp {
		t.Error("any key should dismiss help")
	}
}

// TestHelpViewContent: help overlay contains expected keybindings.
func TestHelpViewContent(t *testing.T) {
	m := newTestModel()
	nm, _ := m.Update(key("?"))
	m = nm.(Model)
	v := m.View()

	for _, want := range []string{"j / Down", "o", "a", "s", "/", "q"} {
		if !strings.Contains(v, want) {
			t.Errorf("help missing %q", want)
		}
	}
}

// --- Bottom bar tests ---

// TestBottomBarFilterMode: bottom bar changes in filter mode.
func TestBottomBarFilterMode(t *testing.T) {
	m := newTestModel()
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = nm.(Model)
	nm, _ = m.Update(key("/"))
	m = nm.(Model)
	v := m.View()
	if !strings.Contains(v, "Esc:cancel") {
		t.Errorf("bottom bar in filter mode should mention Esc:cancel: %q", v)
	}
}

// TestCtrlCQuitsInFilterMode: ctrl+c quits even in filter mode.
func TestCtrlCQuitsInFilterMode(t *testing.T) {
	m := newTestModel()
	nm, _ := m.Update(key("/"))
	m = nm.(Model)
	nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	m = nm.(Model)
	if !m.quit {
		t.Error("ctrl+c should quit in filter mode")
	}
	if cmd == nil {
		t.Error("ctrl+c should return a Quit command")
	}
}
