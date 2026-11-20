// Package tui is commandem's interactive terminal UI -- split-pane,
// keyboard-only, SSH-friendly. Project data and dispatch are injected
// as funcs so this package has no import cycle with cmd/commandem.
package tui

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/CommandemAI/commandem/internal/rules"
)

// Row is one project as the TUI needs it — pre-rendered by the caller
// from the core's snapshot + rules, so this package stays ignorant of
// project.Project, beacon, etc.
type Row struct {
	Name    string
	Bucket  string // "attention" | "active" | "quiet"
	Summary string // projectStateSummary
	Tags    string // rules.Tags (git/gh/claude/agent annotations)
	Group   string // first-class group name ("" when ungrouped)
	Action  string // rules.Suggest (shown for the selected attention row)
	// Urgency ranks an attention row within its bucket (rules.Urgency: the
	// same reason chain `commandem status`/the inbox sort by -- approvals
	// 100 down to a finished run 45). Zero for active/quiet rows, where it
	// is not meaningful; sortRows only reads it for bucket == attention.
	// Before this field existed, attention rows sorted alphabetically, so
	// a pending approval could sit below an unrelated Z-named project with
	// a stale failing check (audit 2026-09-23: "no urgency ordering").
	Urgency int

	// Detail fields for the right pane (populated by cmd/commandem).
	WorkingDir   string
	GitBranch    string
	GitDirty     bool
	GitAhead     int
	GitBehind    int
	CheckResults []string // pre-formatted "name: ok/FAIL" lines
}

// FetchFunc returns the current rows. DispatchFunc performs an action
// ("open"|"ack"|"snooze") on a project; its error (if any) is shown in
// the status line. Both are injected by cmd/commandem.
type FetchFunc func(ctx context.Context) ([]Row, error)
type DispatchFunc func(action, project string) error

// InboxItem is one thing that needs review -- a pending tool approval, an
// agent plan awaiting approve, a killed/failed/finished run, or a PR -- as
// the TUI needs it. The caller (cmd/commandem) fills it from the same
// gatherInbox aggregation `commandem inbox` and the menubar's unified inbox
// use, so all three surfaces rank the same items in the same order.
type InboxItem struct {
	Kind    string // approval | plan | killed | run | review | blocked
	Project string
	Title   string
	Detail  string
	Ref     string // approval id / run id / PR number -- what an action targets
	Node    string // remote Outpost origin, "" for local
}

// InboxFunc returns the current inbox, already sorted most-urgent-first.
type InboxFunc func(ctx context.Context) ([]InboxItem, error)

// InboxActFunc delivers a decision on one inbox item. decision is "allow" or
// "deny" for an approval, "approve" for a plan; any other kind has no
// decision and the TUI never calls this for one (checked before dispatch,
// so a mistaken keypress can't shell out for nothing).
type InboxActFunc func(item InboxItem, decision string) error

type fetchedMsg struct {
	rows []Row
	err  error
}

type inboxFetchedMsg struct {
	items []InboxItem
	err   error
}

type inboxActedMsg struct {
	verb string
	item InboxItem
	err  error
}

// bulkDoneMsg reports the result of a bulk ack/snooze so the status line can
// summarize it and the selection can be cleared.
type bulkDoneMsg struct {
	rows   []Row
	verb   string
	done   int
	failed []string
	err    error
}
type tickMsg time.Time

// Model is the bubbletea model. Exported fields/ctor kept minimal;
// Update is the unit-testable core (pure (msg)->(model,cmd)).
type Model struct {
	fetch    FetchFunc
	dispatch DispatchFunc
	interval time.Duration

	rows   []Row
	sel    int
	status string
	width  int
	height int
	err    string
	quit   bool

	// Filter mode: `/` toggles, Escape exits, typing narrows.
	filterMode bool
	filterText string
	filtered   []int // indices into rows matching the filter

	// Multi-select: Space toggles a project into the set (keyed by name so
	// it survives re-sorts/re-fetches); a bulk ack/snooze then acts on the
	// whole set. `c` clears it.
	selected map[string]bool

	// Help overlay: `?` toggles.
	showHelp bool

	// Inbox: `i` toggles a full-screen review inbox (approvals, plans
	// awaiting approve, killed/failed/finished runs, PRs) alongside the
	// project list -- audit 2026-09-23 found the TUI had "no inbox,
	// approvals or kill switch", the one thing the Mac app's core loop has
	// that the SSH surface didn't. Optional: nil funcs mean `i` is a no-op
	// (a caller that doesn't wire WithInbox still gets the plain list).
	inboxFetch InboxFunc
	inboxAct   InboxActFunc
	inboxMode  bool
	inboxItems []InboxItem
	inboxSel   int
}

// WithInbox wires the review inbox in. Separate from New (rather than
// widening its signature) so the 60-odd existing tests that construct a
// Model with New(fetch, dispatch, interval) are untouched; a caller that
// wants the inbox chains New(...).WithInbox(inboxFetch, inboxAct).
func (m Model) WithInbox(fetch InboxFunc, act InboxActFunc) Model {
	m.inboxFetch, m.inboxAct = fetch, act
	return m
}

func New(fetch FetchFunc, dispatch DispatchFunc, interval time.Duration) Model {
	if interval < time.Second {
		interval = 3 * time.Second
	}
	return Model{fetch: fetch, dispatch: dispatch, interval: interval,
		status: "loading...", selected: map[string]bool{}}
}

func (m Model) Init() tea.Cmd {
	return tea.Batch(m.fetchCmd(), m.tickCmd())
}

func (m Model) fetchCmd() tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		rows, err := m.fetch(ctx)
		return fetchedMsg{rows: rows, err: err}
	}
}

func (m Model) inboxFetchCmd() tea.Cmd {
	fetch := m.inboxFetch
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		items, err := fetch(ctx)
		return inboxFetchedMsg{items: items, err: err}
	}
}

// selectedInboxItem returns the item under the inbox cursor, or nil.
func (m Model) selectedInboxItem() *InboxItem {
	if len(m.inboxItems) == 0 || m.inboxSel >= len(m.inboxItems) {
		return nil
	}
	it := m.inboxItems[m.inboxSel]
	return &it
}

func (m Model) tickCmd() tea.Cmd {
	return tea.Tick(m.interval, func(t time.Time) tea.Msg { return tickMsg(t) })
}

// visibleRows returns the rows currently visible (filtered or all).
func (m Model) visibleRows() []Row {
	if !m.filterMode || m.filterText == "" {
		return m.rows
	}
	out := make([]Row, 0, len(m.filtered))
	for _, idx := range m.filtered {
		if idx < len(m.rows) {
			out = append(out, m.rows[idx])
		}
	}
	return out
}

// refilter rebuilds the filtered index set from filterText.
// refilter rebuilds the filtered index set from filterText, matched against
// name, group, and tags -- so `/` doubles as the group/tag filter that was
// otherwise missing (audit 2026-09-23), with no new keybinding to learn.
func (m *Model) refilter() {
	m.filtered = m.filtered[:0]
	low := strings.ToLower(m.filterText)
	for i, r := range m.rows {
		hay := strings.ToLower(r.Name + " " + r.Group + " " + r.Tags)
		if strings.Contains(hay, low) {
			m.filtered = append(m.filtered, i)
		}
	}
}

// selectedRow returns the currently selected Row (from visible rows)
// or nil if nothing is selected.
func (m Model) selectedRow() *Row {
	vis := m.visibleRows()
	if len(vis) == 0 || m.sel >= len(vis) {
		return nil
	}
	r := vis[m.sel]
	return &r
}

// Update is the pure state transition. Unit-tested directly.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil

	case tickMsg:
		// periodic refresh — re-fetch, then schedule the next tick
		return m, tea.Batch(m.fetchCmd(), m.tickCmd())

	case fetchedMsg:
		if msg.err != nil {
			m.err = msg.err.Error()
			m.status = "fetch failed"
			return m, nil
		}
		m.err = ""
		m.rows = sortRows(msg.rows)
		if m.filterMode && m.filterText != "" {
			m.refilter()
		}
		vis := m.visibleRows()
		if m.sel >= len(vis) {
			m.sel = maxInt(0, len(vis)-1)
		}
		m.status = fmt.Sprintf("%d projects | updated %s",
			len(m.rows), time.Now().Format("15:04:05"))
		return m, nil

	case bulkDoneMsg:
		if msg.err != nil {
			m.err = msg.err.Error()
			m.status = "bulk " + msg.verb + " failed"
			return m, nil
		}
		m.err = ""
		m.rows = sortRows(msg.rows)
		m.selected = map[string]bool{} // bulk action consumed the selection
		if m.filterMode && m.filterText != "" {
			m.refilter()
		}
		if vis := m.visibleRows(); m.sel >= len(vis) {
			m.sel = maxInt(0, len(vis)-1)
		}
		st := fmt.Sprintf("%sed %d project(s)", msg.verb, msg.done)
		if len(msg.failed) > 0 {
			st += fmt.Sprintf(" (%d failed: %s)", len(msg.failed), strings.Join(msg.failed, ", "))
		}
		m.status = st
		return m, nil

	case inboxFetchedMsg:
		if msg.err != nil {
			m.err = msg.err.Error()
			m.status = "inbox fetch failed"
			return m, nil
		}
		m.err = ""
		m.inboxItems = msg.items
		if m.inboxSel >= len(m.inboxItems) {
			m.inboxSel = maxInt(0, len(m.inboxItems)-1)
		}
		m.status = fmt.Sprintf("inbox: %d item(s) | updated %s",
			len(m.inboxItems), time.Now().Format("15:04:05"))
		return m, nil

	case inboxActedMsg:
		if msg.err != nil {
			m.err = msg.err.Error()
			m.status = msg.verb + " failed: " + msg.item.Project
			return m, nil
		}
		m.err = ""
		m.status = msg.verb + "ed: " + msg.item.Project
		return m, m.inboxFetchCmd() // re-fetch so the acted item drops off the list

	case tea.KeyMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

func (m Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// In filter mode, most keys go to the filter input.
	if m.filterMode {
		return m.handleFilterKey(msg)
	}
	// Help overlay: any key dismisses.
	if m.showHelp {
		m.showHelp = false
		return m, nil
	}
	// Inbox mode has its own key map (y/n/x act on the selected ITEM, not
	// the project cursor underneath it).
	if m.inboxMode {
		return m.handleInboxKey(msg)
	}

	switch msg.String() {
	case "i":
		if m.inboxFetch == nil {
			return m, nil // no inbox source wired -- silently ignore, not an error
		}
		m.inboxMode = true
		m.status = "loading inbox..."
		return m, m.inboxFetchCmd()
	case "x":
		// The kill switch: stop this project's in-flight runs. Deliberately
		// promptless (CLAUDE.md: kill is the emergency brake and must never
		// block) and single-target, unlike a/s's bulk mode -- killing N
		// projects from one keypress is not a mistake worth making easy.
		return m, m.act("x")
	case "q", "ctrl+c":
		m.quit = true
		return m, tea.Quit
	case "esc":
		// esc only quits when NOT in filter/help mode
		m.quit = true
		return m, tea.Quit
	case "j", "down":
		vis := m.visibleRows()
		if m.sel < len(vis)-1 {
			m.sel++
		}
		return m, nil
	case "k", "up":
		if m.sel > 0 {
			m.sel--
		}
		return m, nil
	case "g", "home":
		m.sel = 0
		return m, nil
	case "G", "end":
		vis := m.visibleRows()
		m.sel = maxInt(0, len(vis)-1)
		return m, nil
	case "r":
		m.status = "refreshing..."
		return m, m.fetchCmd()
	case "/":
		m.filterMode = true
		m.filterText = ""
		m.filtered = nil
		return m, nil
	case "?":
		m.showHelp = true
		return m, nil
	case " ":
		// Space toggles the current row into the multi-select set.
		if r := m.selectedRow(); r != nil {
			if m.selected == nil {
				m.selected = map[string]bool{}
			}
			if m.selected[r.Name] {
				delete(m.selected, r.Name)
			} else {
				m.selected[r.Name] = true
			}
		}
		return m, nil
	case "c":
		if len(m.selected) > 0 {
			m.selected = map[string]bool{}
			m.status = "selection cleared"
		}
		return m, nil
	case "o":
		// Open stays single (cursor row) -- opening N editors at once is
		// rarely the intent.
		return m, m.act("o")
	case "a", "s":
		// Ack/snooze act on the whole selection when one exists, else the
		// cursor row.
		if len(m.selected) > 0 {
			return m, m.bulkAct(map[string]string{"a": "ack", "s": "snooze"}[msg.String()])
		}
		return m, m.act(msg.String())
	}
	return m, nil
}

func (m Model) handleFilterKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEsc:
		m.filterMode = false
		m.filterText = ""
		m.filtered = nil
		// Restore sel bounds against full rows.
		if m.sel >= len(m.rows) {
			m.sel = maxInt(0, len(m.rows)-1)
		}
		return m, nil
	case tea.KeyEnter:
		// Confirm filter, stay on current selection, exit filter input.
		m.filterMode = false
		return m, nil
	case tea.KeyBackspace:
		if len(m.filterText) > 0 {
			m.filterText = m.filterText[:len(m.filterText)-1]
			m.refilter()
			vis := m.visibleRows()
			if m.sel >= len(vis) {
				m.sel = maxInt(0, len(vis)-1)
			}
		}
		return m, nil
	case tea.KeyRunes:
		m.filterText += string(msg.Runes)
		m.refilter()
		vis := m.visibleRows()
		if m.sel >= len(vis) {
			m.sel = maxInt(0, len(vis)-1)
		}
		return m, nil
	}
	// Navigation still works in filter mode.
	switch msg.String() {
	case "ctrl+c":
		m.quit = true
		return m, tea.Quit
	}
	return m, nil
}

// handleInboxKey is the key map while the review inbox is on screen: j/k
// navigate the item list, y/n deliver an approval decision, x kills the
// item's project, o opens it, r refetches, and Esc/i return to the project
// list. Approve/deny is checked against the item's Kind BEFORE dispatch (an
// unsupported combination sets a status message and never shells out) so a
// stray keypress on a "killed" or "review" row can't misfire a decision.
func (m Model) handleInboxKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "ctrl+c":
		m.quit = true
		return m, tea.Quit
	case "esc", "i":
		m.inboxMode = false
		return m, nil
	case "j", "down":
		if m.inboxSel < len(m.inboxItems)-1 {
			m.inboxSel++
		}
		return m, nil
	case "k", "up":
		if m.inboxSel > 0 {
			m.inboxSel--
		}
		return m, nil
	case "g", "home":
		m.inboxSel = 0
		return m, nil
	case "G", "end":
		m.inboxSel = maxInt(0, len(m.inboxItems)-1)
		return m, nil
	case "r":
		m.status = "refreshing inbox..."
		return m, m.inboxFetchCmd()
	case "?":
		m.showHelp = true
		return m, nil
	case "y":
		return m.inboxDecide("approval", "allow", "plan", "approve")
	case "n":
		return m.inboxDecide("approval", "deny")
	case "x":
		it := m.selectedInboxItem()
		if it == nil {
			return m, nil
		}
		dispatch, proj := m.dispatch, it.Project
		return m, func() tea.Msg {
			err := dispatch("kill", proj)
			return inboxActedMsg{verb: "kill", item: *it, err: err}
		}
	case "o":
		it := m.selectedInboxItem()
		if it == nil {
			return m, nil
		}
		dispatch, proj := m.dispatch, it.Project
		return m, func() tea.Msg {
			err := dispatch("open", proj)
			return inboxActedMsg{verb: "open", item: *it, err: err}
		}
	}
	return m, nil
}

// inboxDecide delivers `decision` if the selected item's Kind matches one of
// the given (kind, decision) pairs; kindDecisions is read two at a time
// (kind, decision, kind, decision, ...). A non-matching kind never touches
// the subprocess layer -- it just says so in the status line, so a stray y/n
// on a "killed" or "review" row can't misfire a decision that kind has no
// concept of.
func (m Model) inboxDecide(kindDecisions ...string) (Model, tea.Cmd) {
	it := m.selectedInboxItem()
	if it == nil {
		return m, nil
	}
	var decision string
	for i := 0; i+1 < len(kindDecisions); i += 2 {
		if kindDecisions[i] == it.Kind {
			decision = kindDecisions[i+1]
			break
		}
	}
	if decision == "" {
		m.status = fmt.Sprintf("nothing to approve/deny on a %q item", it.Kind)
		return m, nil
	}
	act, item := m.inboxAct, *it
	return m, func() tea.Msg {
		err := act(item, decision)
		return inboxActedMsg{verb: decision, item: item, err: err}
	}
}

// act runs the injected dispatch for the selected row, off the UI
// goroutine, surfacing the result in the status line on completion.
func (m Model) act(key string) tea.Cmd {
	vis := m.visibleRows()
	if len(vis) == 0 || m.sel >= len(vis) {
		return nil
	}
	verb := map[string]string{"o": "open", "a": "ack", "s": "snooze", "x": "kill"}[key]
	name := vis[m.sel].Name
	dispatch := m.dispatch
	return func() tea.Msg {
		if err := dispatch(verb, name); err != nil {
			return fetchedMsg{rows: nil, err: fmt.Errorf("%s %s: %w", verb, name, err)}
		}
		// Re-fetch so the action's effect (ack/snooze muting) shows.
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		rows, err := m.fetch(ctx)
		return fetchedMsg{rows: rows, err: err}
	}
}

// selectedNames returns the multi-select set as a sorted slice (stable order
// for deterministic dispatch + status text).
func (m Model) selectedNames() []string {
	names := make([]string, 0, len(m.selected))
	for n := range m.selected {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// bulkAct dispatches verb ("ack"|"snooze") to every selected project in turn,
// then re-fetches once. Per-project failures are collected (not fatal) and
// summarized in the status line via bulkDoneMsg.
func (m Model) bulkAct(verb string) tea.Cmd {
	names := m.selectedNames()
	if len(names) == 0 {
		return nil
	}
	dispatch := m.dispatch
	fetch := m.fetch
	return func() tea.Msg {
		var failed []string
		for _, n := range names {
			if err := dispatch(verb, n); err != nil {
				failed = append(failed, n)
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		rows, err := fetch(ctx)
		if err != nil {
			return bulkDoneMsg{err: err, verb: verb}
		}
		return bulkDoneMsg{rows: rows, verb: verb, done: len(names) - len(failed), failed: failed}
	}
}

// --- styles ---

var (
	hdr  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "27", Dark: "39"})
	selS = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "0", Dark: "15"}).
		Background(lipgloss.AdaptiveColor{Light: "254", Dark: "238"})
	dim     = lipgloss.NewStyle().Faint(true)
	selMark = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "28", Dark: "42"})
	warn    = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "124", Dark: "203"})
	border  = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.AdaptiveColor{Light: "250", Dark: "240"})
	detailLabel = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "27", Dark: "39"})
)

func (m Model) View() string {
	if m.quit {
		return ""
	}

	// Help overlay takes over the whole screen.
	if m.showHelp {
		return m.viewHelp()
	}

	w, h := m.width, m.height
	if w < 40 {
		w = 80
	}
	if h < 10 {
		h = 24
	}
	leftW := maxInt(20, w*35/100-2)
	rightW := maxInt(20, w-leftW-5)
	contentH := h - 3

	var left, right string
	if m.inboxMode {
		left = border.Width(leftW).Height(contentH).Render(m.viewInboxList(leftW, contentH))
		right = border.Width(rightW).Height(contentH).Render(m.viewInboxDetail(rightW, contentH))
	} else {
		left = border.Width(leftW).Height(contentH).Render(m.viewList(leftW, contentH))
		right = border.Width(rightW).Height(contentH).Render(m.viewDetail(rightW, contentH))
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, left, right) + "\n" + m.viewBottomBar(w)
}

// viewInboxList renders the review inbox -- kind, project, title, one item
// per line, oldest-tier-first (gatherInbox's own sort: approvals ahead of
// plans ahead of killed/review/failed/finished). Same list styling as
// viewList so switching between the two feels like the same app.
func (m Model) viewInboxList(w, h int) string {
	var b strings.Builder
	b.WriteString(hdr.Render("Review inbox") + "  " + dim.Render(m.status) + "\n")
	if m.err != "" {
		b.WriteString(warn.Render("error: "+m.err) + "\n")
	}
	b.WriteString("\n")
	if len(m.inboxItems) == 0 {
		b.WriteString(dim.Render("  (nothing waiting on you)\n"))
	}
	for i, it := range m.inboxItems {
		cursor := " "
		if i == m.inboxSel {
			cursor = ">"
		}
		proj := it.Project
		if it.Node != "" {
			proj = it.Node + ":" + proj
		}
		kind := fmt.Sprintf("%-8s", it.Kind)
		body := fmt.Sprintf("%s %-*s %s", kind, minInt(20, w-16), truncStr(proj, minInt(20, w-16)),
			truncStr(it.Title, maxInt(0, w-32)))
		if i == m.inboxSel {
			b.WriteString(selS.Render(cursor+" "+body) + "\n")
		} else {
			b.WriteString(cursor + " " + body + "\n")
		}
	}
	return b.String()
}

// viewInboxDetail shows the selected item's title/detail plus a hint for
// which of y/n/x actually apply to its Kind -- so the keys named on the
// bottom bar are never a guess.
func (m Model) viewInboxDetail(w, h int) string {
	it := m.selectedInboxItem()
	if it == nil {
		return dim.Render("Nothing selected.")
	}
	var b strings.Builder
	proj := it.Project
	if it.Node != "" {
		proj = it.Node + ":" + proj
	}
	b.WriteString(detailLabel.Render(proj) + "\n\n")
	b.WriteString(detailLabel.Render("Kind:  ") + it.Kind + "\n")
	b.WriteString(detailLabel.Render("Title: ") + it.Title + "\n")
	if it.Detail != "" {
		b.WriteString(detailLabel.Render("Detail:") + "\n  " + it.Detail + "\n")
	}
	if it.Ref != "" {
		b.WriteString(detailLabel.Render("Ref:   ") + it.Ref + "\n")
	}
	b.WriteString("\n")
	switch it.Kind {
	case "approval":
		b.WriteString(dim.Render("y approves, n denies this tool call."))
	case "plan":
		b.WriteString(dim.Render("y approves this plan to run."))
	default:
		b.WriteString(dim.Render("No approve/deny here; x kills the project's runs, o opens it."))
	}
	return b.String()
}

func (m Model) viewList(w, h int) string {
	var b strings.Builder
	b.WriteString(hdr.Render("commandem") + "  " + dim.Render(m.status) + "\n")
	if m.err != "" {
		b.WriteString(warn.Render("error: "+m.err) + "\n")
	}
	if m.filterMode {
		b.WriteString("/" + m.filterText + "_\n")
	}
	b.WriteString("\n")

	vis := m.visibleRows()
	if len(vis) == 0 {
		if m.filterMode && m.filterText != "" {
			b.WriteString(dim.Render("  (no matches)\n"))
		} else {
			b.WriteString(dim.Render("  (no projects)\n"))
		}
	}
	lastBucket := ""
	for i, r := range vis {
		if r.Bucket != lastBucket {
			lastBucket = r.Bucket
			b.WriteString("\n" + hdr.Render(bucketTitle(r.Bucket)) + "\n")
		}
		name := r.Name
		if len(name) > w-4 {
			name = name[:maxInt(0, w-7)] + "..."
		}
		// Fixed 2-char gutter [cursor][mark]: cursor is ">" on the current
		// row, mark is "*" when the row is in the multi-select set. Body
		// follows directly (no separator) so an unselected cursor row still
		// reads "> name".
		cursor := " "
		if i == m.sel {
			cursor = ">"
		}
		mark := " "
		if m.selected[r.Name] {
			mark = "*"
		}
		body := fmt.Sprintf("%-*s %s", minInt(26, w-8), name, r.Summary)
		if i == m.sel {
			b.WriteString(selS.Render(cursor+mark+body) + "\n")
			if r.Bucket == rules.BucketAttention && r.Action != "" {
				b.WriteString(dim.Render("    -> "+r.Action) + "\n")
			}
		} else if m.selected[r.Name] {
			b.WriteString(selMark.Render(cursor+mark) + body + "\n")
		} else {
			b.WriteString(cursor + mark + body + "\n")
		}
	}
	return b.String()
}

func (m Model) viewDetail(w, h int) string {
	r := m.selectedRow()
	if r == nil {
		return dim.Render("Select a project to see details.")
	}
	var b strings.Builder

	b.WriteString(detailLabel.Render(r.Name) + "\n\n")

	if r.WorkingDir != "" {
		b.WriteString(detailLabel.Render("Dir:    ") + r.WorkingDir + "\n")
	}
	b.WriteString(detailLabel.Render("Bucket: ") + bucketTitle(r.Bucket) + "\n")
	if r.Summary != "" {
		b.WriteString(detailLabel.Render("Status: ") + r.Summary + "\n")
	}
	if r.Group != "" {
		b.WriteString(detailLabel.Render("Group:  ") + r.Group + "\n")
	}
	if r.Tags != "" {
		b.WriteString(detailLabel.Render("Tags:   ") + strings.TrimSpace(r.Tags) + "\n")
	}
	if r.Action != "" {
		b.WriteString(detailLabel.Render("Action: ") + r.Action + "\n")
	}

	// Git info
	if r.GitBranch != "" {
		b.WriteString("\n" + detailLabel.Render("Git") + "\n")
		b.WriteString("  Branch: " + r.GitBranch + "\n")
		dirty := "clean"
		if r.GitDirty {
			dirty = "dirty"
		}
		b.WriteString("  State:  " + dirty + "\n")
		if r.GitAhead > 0 || r.GitBehind > 0 {
			b.WriteString(fmt.Sprintf("  Ahead:  %d  Behind: %d\n", r.GitAhead, r.GitBehind))
		}
	}

	// Check results
	if len(r.CheckResults) > 0 {
		b.WriteString("\n" + detailLabel.Render("Checks") + "\n")
		for _, cr := range r.CheckResults {
			b.WriteString("  " + cr + "\n")
		}
	}

	return b.String()
}

func (m Model) viewBottomBar(w int) string {
	bar := "q:quit  /:search  space:select  o:open  a:ack  s:snooze  x:kill  i:inbox  r:refresh  ?:help"
	switch {
	case m.inboxMode:
		bar = "y:approve  n:deny  x:kill project  o:open  r:refresh  Esc/i:back  q:quit"
	case m.filterMode:
		bar = "Enter:confirm  Esc:cancel  type to filter (name, group, or tag)"
	case len(m.selected) > 0:
		bar = fmt.Sprintf("%d selected  space:toggle  c:clear  a:ack all  s:snooze all  o:open  q:quit", len(m.selected))
	}
	return dim.Render(bar)
}

func (m Model) viewHelp() string {
	return `
  commandem TUI -- Keyboard Reference

  j / Down     Move down          o   Open project
  k / Up       Move up            a   Ack (mute until change)
  g / Home     First project      s   Snooze (mute 24h)
  G / End      Last project       x   Kill this project's runs
                                  r   Refresh

  Space   Select/deselect a project (build a set)
  a / s   With a selection: ack / snooze ALL selected
  c       Clear the selection

  /   Search/filter mode (matches name, group, or tag)
  i   Review inbox: approvals, plans, killed/failed/finished runs, PRs
  ?   This help    q / Ctrl+C   Quit

  Filter: type to narrow, Enter to confirm, Esc to cancel.

  In the review inbox:
    j/k/g/G  Move            y   Approve (a pending approval or plan)
    o        Open project    n   Deny (a pending approval)
    x        Kill project    r   Refresh          Esc / i   Back to projects

  Press any key to dismiss.
`
}

func bucketTitle(b string) string {
	switch b {
	case "attention":
		return rules.BucketLabels[rules.BucketAttention].Long
	case "active":
		return "Active"
	default:
		return "Quiet"
	}
}

// sortRows orders attention -> active -> quiet, then by name, so the
// list and the per-bucket headers render coherently.
func sortRows(rows []Row) []Row {
	rank := map[string]int{"attention": 0, "active": 1, "quiet": 2}
	out := append([]Row(nil), rows...)
	sort.SliceStable(out, func(i, j int) bool {
		ri, rj := rank[out[i].Bucket], rank[out[j].Bucket]
		if ri != rj {
			return ri < rj
		}
		// Attention orders most-urgent-first, matching `commandem status`
		// and the review inbox; active/quiet have no urgency signal and
		// stay alphabetical (a stable, predictable order to scan).
		if out[i].Bucket == rules.BucketAttention && out[i].Urgency != out[j].Urgency {
			return out[i].Urgency > out[j].Urgency
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// truncStr shortens s to at most n runes, "..." replacing the tail when it
// doesn't fit. n <= 0 is treated as "show nothing" rather than panicking on
// a negative slice bound (a narrow terminal can propose w-32 < 0).
func truncStr(s string, n int) string {
	r := []rune(s)
	if n <= 0 {
		return ""
	}
	if len(r) <= n {
		return s
	}
	if n <= 3 {
		return string(r[:n])
	}
	return string(r[:n-3]) + "..."
}

// Run starts the program with the alt-screen (restores scrollback on
// exit -- important over SSH). Callers must ensure a TTY first.
func Run(m Model) error {
	p := tea.NewProgram(m, tea.WithAltScreen())
	_, err := p.Run()
	return err
}
