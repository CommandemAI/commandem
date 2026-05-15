package tui

import (
	"context"
	"errors"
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
