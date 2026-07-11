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

type fetchedMsg struct {
	rows []Row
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
func (m *Model) refilter() {
	m.filtered = m.filtered[:0]
	low := strings.ToLower(m.filterText)
	for i, r := range m.rows {
		if strings.Contains(strings.ToLower(r.Name), low) {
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

	switch msg.String() {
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

// act runs the injected dispatch for the selected row, off the UI
// goroutine, surfacing the result in the status line on completion.
func (m Model) act(key string) tea.Cmd {
	vis := m.visibleRows()
	if len(vis) == 0 || m.sel >= len(vis) {
		return nil
	}
	verb := map[string]string{"o": "open", "a": "ack", "s": "snooze"}[key]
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

	left := border.Width(leftW).Height(contentH).Render(m.viewList(leftW, contentH))
	right := border.Width(rightW).Height(contentH).Render(m.viewDetail(rightW, contentH))
	return lipgloss.JoinHorizontal(lipgloss.Top, left, right) + "\n" + m.viewBottomBar(w)
}

func (m Model) viewList(w, h int) string {
	var b strings.Builder
	b.WriteString(hdr.Render("polaris") + "  " + dim.Render(m.status) + "\n")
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
	bar := "q:quit  /:search  space:select  o:open  a:ack  s:snooze  r:refresh  ?:help"
	if m.filterMode {
		bar = "Enter:confirm  Esc:cancel  type to filter"
	} else if n := len(m.selected); n > 0 {
		bar = fmt.Sprintf("%d selected  space:toggle  c:clear  a:ack all  s:snooze all  o:open  q:quit", n)
	}
	return dim.Render(bar)
}

func (m Model) viewHelp() string {
	return `
  commandem TUI -- Keyboard Reference

  j / Down     Move down          o   Open project
  k / Up       Move up            a   Ack (mute until change)
  g / Home     First project      s   Snooze (mute 24h)
  G / End      Last project       r   Refresh

  Space   Select/deselect a project (build a set)
  a / s   With a selection: ack / snooze ALL selected
  c       Clear the selection

  /   Search/filter mode    ?   This help    q / Ctrl+C   Quit

  Filter: type to narrow, Enter to confirm, Esc to cancel.

  Press any key to dismiss.
`
}

func bucketTitle(b string) string {
	switch b {
	case "attention":
		return "Needs attention"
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

// Run starts the program with the alt-screen (restores scrollback on
// exit -- important over SSH). Callers must ensure a TTY first.
func Run(m Model) error {
	p := tea.NewProgram(m, tea.WithAltScreen())
	_, err := p.Run()
	return err
}
