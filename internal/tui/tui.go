// Package tui is polaris's interactive terminal UI (phase 13), the
// SSH/remote-friendly counterpart to the macOS menubar. It is
// deliberately dependency-light and decoupled from the core: the
// project data and the dispatch action are injected as funcs, so this
// package imports neither cmd/polaris nor internal/actions (no import
// cycle, and the model is unit-testable without a terminal).
//
// SSH-friendly by construction: keyboard-only (no mouse), adaptive
// colors that degrade on basic terminals, alt-screen so it restores
// the scrollback on exit. Works over a plain `ssh host` session.
package tui

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// Row is one project as the TUI needs it — pre-rendered by the caller
// from the core's snapshot + rules, so this package stays ignorant of
// project.Project, beacon, etc.
type Row struct {
	Name    string
	Bucket  string // "attention" | "active" | "quiet"
	Summary string // projectStateSummary
	Tags    string // rules.Tags (git/gh/claude/agent annotations)
	Action  string // rules.Suggest (shown for the selected attention row)
}

// FetchFunc returns the current rows. DispatchFunc performs an action
// ("open"|"ack"|"snooze") on a project; its error (if any) is shown in
// the status line. Both are injected by cmd/polaris.
type FetchFunc func(ctx context.Context) ([]Row, error)
type DispatchFunc func(action, project string) error

type fetchedMsg struct {
	rows []Row
	err  error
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
}

func New(fetch FetchFunc, dispatch DispatchFunc, interval time.Duration) Model {
	if interval < time.Second {
		interval = 3 * time.Second
	}
	return Model{fetch: fetch, dispatch: dispatch, interval: interval,
		status: "loading..."}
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
		if m.sel >= len(m.rows) {
			m.sel = max(0, len(m.rows)-1)
		}
		m.status = fmt.Sprintf("%d projects | updated %s",
			len(m.rows), time.Now().Format("15:04:05"))
		return m, nil

	case tea.KeyMsg:
		switch msg.String() {
		case "q", "ctrl+c", "esc":
			m.quit = true
			return m, tea.Quit
		case "j", "down":
			if m.sel < len(m.rows)-1 {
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
			m.sel = max(0, len(m.rows)-1)
			return m, nil
		case "r":
			m.status = "refreshing..."
			return m, m.fetchCmd()
		case "o", "a", "s":
			return m, m.act(msg.String())
		}
	}
	return m, nil
}

// act runs the injected dispatch for the selected row, off the UI
// goroutine, surfacing the result in the status line on completion.
func (m Model) act(key string) tea.Cmd {
	if len(m.rows) == 0 || m.sel >= len(m.rows) {
		return nil
	}
	verb := map[string]string{"o": "open", "a": "ack", "s": "snooze"}[key]
	name := m.rows[m.sel].Name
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

var (
	hdr  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "27", Dark: "39"})
	selS = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "0", Dark: "15"}).
		Background(lipgloss.AdaptiveColor{Light: "254", Dark: "238"})
	dim  = lipgloss.NewStyle().Faint(true)
	warn = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "124", Dark: "203"})
)

func (m Model) View() string {
	if m.quit {
		return ""
	}
	var b strings.Builder
	b.WriteString(hdr.Render("polaris") + "  " + dim.Render(m.status) + "\n")
	if m.err != "" {
		b.WriteString(warn.Render("error: "+m.err) + "\n")
	}
	b.WriteString("\n")

	if len(m.rows) == 0 {
		b.WriteString(dim.Render("  (no projects)\n"))
	}
	lastBucket := ""
	for i, r := range m.rows {
		if r.Bucket != lastBucket {
			lastBucket = r.Bucket
			b.WriteString("\n" + hdr.Render(bucketTitle(r.Bucket)) + "\n")
		}
		line := fmt.Sprintf("  %-26s %s%s", r.Name, r.Summary, r.Tags)
		if i == m.sel {
			b.WriteString(selS.Render("> "+strings.TrimPrefix(line, "  ")) + "\n")
			if r.Bucket == "attention" && r.Action != "" {
				b.WriteString(dim.Render("    -> "+r.Action) + "\n")
			}
		} else {
			b.WriteString(line + "\n")
		}
	}
	b.WriteString("\n" + dim.Render(
		"j/k move | o open | a ack | s snooze | r refresh | q quit") + "\n")
	return b.String()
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

// sortRows orders attention → active → quiet, then by name, so the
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

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// Run starts the program with the alt-screen (restores scrollback on
// exit — important over SSH). Callers must ensure a TTY first.
func Run(m Model) error {
	p := tea.NewProgram(m, tea.WithAltScreen())
	_, err := p.Run()
	return err
}
