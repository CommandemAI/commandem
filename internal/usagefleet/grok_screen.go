package usagefleet

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// grokScreen is a minimal terminal-screen emulator, enough to read the text
// the Grok TUI paints: cursor moves, erases, tabs and line feeds. Colors and
// modes are parsed and dropped. It is not a general terminal, and it never
// scrolls: a write past the last row is clamped there.
type grokScreen struct {
	rows, cols int
	cells      [][]rune
	r, c       int
	// parser state
	state   int
	params  []byte
	partial []byte
}

const (
	scrGround = iota
	scrEsc
	scrCSI
	scrOSC // OSC, DCS, APC, PM, SOS: skipped to a string terminator
	scrOSCEsc
	scrCharset
)

func newGrokScreen(rows, cols int) *grokScreen {
	s := &grokScreen{rows: rows, cols: cols}
	s.cells = make([][]rune, rows)
	for i := range s.cells {
		s.cells[i] = s.blankRow()
	}
	return s
}

func (s *grokScreen) blankRow() []rune {
	row := make([]rune, s.cols)
	for i := range row {
		row[i] = ' '
	}
	return row
}

// Feed paints bytes onto the screen. A multi-byte rune split across two reads
// is held until its tail arrives.
func (s *grokScreen) Feed(b []byte) {
	if len(s.partial) > 0 {
		b = append(s.partial, b...)
		s.partial = nil
	}
	for i := 0; i < len(b); {
		ch := b[i]
		if s.state == scrGround && ch >= 0x80 {
			if !utf8.FullRune(b[i:]) {
				s.partial = append([]byte(nil), b[i:]...)
				return
			}
			r, n := utf8.DecodeRune(b[i:])
			s.put(r)
			i += n
			continue
		}
		s.step(ch)
		i++
	}
}

func (s *grokScreen) step(ch byte) {
	switch s.state {
	case scrGround:
		switch ch {
		case 0x1b:
			s.state = scrEsc
		case '\r':
			s.c = 0
		case '\n':
			if s.r < s.rows-1 {
				s.r++
			}
		case '\b':
			if s.c > 0 {
				s.c--
			}
		case '\t':
			s.c = min((s.c/8+1)*8, s.cols-1)
		default:
			if ch >= 0x20 && ch < 0x7f {
				s.put(rune(ch))
			}
		}
	case scrEsc:
		switch ch {
		case '[':
			s.state, s.params = scrCSI, s.params[:0]
		case ']', 'P', '_', '^', 'X':
			s.state = scrOSC
		case '(', ')', '*', '+', '#':
			s.state = scrCharset
		default:
			s.state = scrGround // ESC 7, ESC 8, ESC =, ESC > and friends
		}
	case scrCharset:
		s.state = scrGround
	case scrOSC:
		switch ch {
		case 0x07:
			s.state = scrGround
		case 0x1b:
			s.state = scrOSCEsc
		}
	case scrOSCEsc:
		if ch == '\\' {
			s.state = scrGround
		} else {
			s.state = scrOSC
		}
	case scrCSI:
		if ch >= 0x40 && ch <= 0x7e {
			s.csi(ch, string(s.params))
			s.state = scrGround
			return
		}
		s.params = append(s.params, ch)
	}
}

func (s *grokScreen) put(r rune) {
	if s.c >= s.cols { // deferred wrap
		s.c = 0
		if s.r < s.rows-1 {
			s.r++
		}
	}
	s.cells[s.r][s.c] = r
	s.c++
}

func csiNums(p string) []int {
	p = strings.TrimLeft(p, "?>=!")
	if p == "" {
		return nil
	}
	parts := strings.Split(p, ";")
	out := make([]int, len(parts))
	for i, part := range parts {
		out[i], _ = strconv.Atoi(strings.SplitN(part, ":", 2)[0])
	}
	return out
}

func arg(n []int, i, def int) int {
	if i < len(n) && n[i] > 0 {
		return n[i]
	}
	return def
}

func (s *grokScreen) csi(final byte, params string) {
	if strings.ContainsAny(params, "?>=!") || strings.ContainsAny(params, " \"$'") {
		return // modes, queries and intermediates paint nothing
	}
	n := csiNums(params)
	clampR := func(v int) int { return max(0, min(v, s.rows-1)) }
	clampC := func(v int) int { return max(0, min(v, s.cols-1)) }
	switch final {
	case 'H', 'f':
		s.r, s.c = clampR(arg(n, 0, 1)-1), clampC(arg(n, 1, 1)-1)
	case 'A':
		s.r = clampR(s.r - arg(n, 0, 1))
	case 'B', 'e':
		s.r = clampR(s.r + arg(n, 0, 1))
	case 'C', 'a':
		s.c = clampC(s.c + arg(n, 0, 1))
	case 'D':
		s.c = clampC(s.c - arg(n, 0, 1))
	case 'E':
		s.r, s.c = clampR(s.r+arg(n, 0, 1)), 0
	case 'F':
		s.r, s.c = clampR(s.r-arg(n, 0, 1)), 0
	case 'G', '`':
		s.c = clampC(arg(n, 0, 1) - 1)
	case 'd':
		s.r = clampR(arg(n, 0, 1) - 1)
	case 'J':
		mode := 0
		if len(n) > 0 {
			mode = n[0]
		}
		switch mode {
		case 0:
			s.blank(s.r, s.c, s.cols)
			for r := s.r + 1; r < s.rows; r++ {
				s.blank(r, 0, s.cols)
			}
		case 1:
			for r := 0; r < s.r; r++ {
				s.blank(r, 0, s.cols)
			}
			s.blank(s.r, 0, s.c+1)
		case 2, 3:
			for r := 0; r < s.rows; r++ {
				s.blank(r, 0, s.cols)
			}
		}
	case 'K':
		mode := 0
		if len(n) > 0 {
			mode = n[0]
		}
		switch mode {
		case 0:
			s.blank(s.r, s.c, s.cols)
		case 1:
			s.blank(s.r, 0, s.c+1)
		case 2:
			s.blank(s.r, 0, s.cols)
		}
	case 'X':
		s.blank(s.r, s.c, s.c+arg(n, 0, 1))
	case 'P':
		k := min(arg(n, 0, 1), s.cols-s.c)
		row := s.cells[s.r]
		copy(row[s.c:], row[s.c+k:])
		s.blank(s.r, s.cols-k, s.cols)
	case '@':
		k := min(arg(n, 0, 1), s.cols-s.c)
		row := s.cells[s.r]
		copy(row[s.c+k:], row[s.c:s.cols-k])
		s.blank(s.r, s.c, s.c+k)
	}
	// m (colors), h/l (modes), r, s/u (cursor save) and the rest paint nothing.
}

func (s *grokScreen) blank(r, from, to int) {
	to = min(to, s.cols)
	for c := max(from, 0); c < to; c++ {
		s.cells[r][c] = ' '
	}
}

// Lines returns the screen rows with trailing blanks trimmed.
func (s *grokScreen) Lines() []string {
	out := make([]string, s.rows)
	for i, row := range s.cells {
		out[i] = strings.TrimRight(string(row), " ")
	}
	return out
}

// Text is the whole screen, one line per row.
func (s *grokScreen) Text() string { return strings.Join(s.Lines(), "\n") }
