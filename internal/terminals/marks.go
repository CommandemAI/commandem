package terminals

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/CommandemAI/commandem/internal/store"
)

// The marks file is a TSV side channel the shell integration appends to:
//
//	#commandem-marks\t1
//	A\t<unix_ms>                      prompt start
//	B\t<unix_ms>                      input start
//	C\t<unix_ms>\t<cwd>\t<cmd>        command start
//	D\t<unix_ms>\t<exit>              command end
//
// cwd and cmd are percent-encoded (%, TAB, CR, LF and bytes below 0x20).
const (
	marksHeader     = "#commandem-marks\t1"
	marksCompactAt  = 512 << 10 // compact when the file grows past this
	marksKeepRows   = 1000
	marksReadWindow = 4 << 20 // never read more than the last 4 MiB
	marksMaxCmd     = 2048
	marksMaxRow     = 16 << 10 // a valid row is far shorter; longer ones are skipped
)

// Mark is one parsed row.
type Mark struct {
	Kind   string // A, B, C or D
	TimeMs int64
	Cwd    string // C only
	Cmd    string // C only
	Exit   int    // D only
}

// Block is one command: its C mark paired with the D mark that ended it.
type Block struct {
	StartedMs  int64  `json:"started_ms"`
	EndedMs    int64  `json:"ended_ms,omitempty"`
	DurationMs int64  `json:"duration_ms"`
	Cwd        string `json:"cwd"`
	Command    string `json:"command"`
	Exit       *int   `json:"exit"`
	Running    bool   `json:"running"`
}

func (m Manager) marksPath(id string) string {
	return filepath.Join(m.Root, id+".marks")
}

// createMarks makes the marks file 0600 with its header before the shell
// starts, so the shell's appends never create it with a looser mode.
func createMarks(path string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(marksHeader + "\n")
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// MarksPath returns the validated marks file path of a session id.
func (m Manager) MarksPath(id string) (string, error) {
	if !idPattern.MatchString(id) {
		return "", errors.New("invalid terminal id")
	}
	return m.marksPath(id), nil
}

// decodeField reverses the shell's percent-encoding. Only the documented
// escapes decode: %25 and the bytes below 0x20 the shells encode. Anything
// else (including %20 or a malformed escape) stays literal, so a row cannot
// smuggle in bytes the encoder never produces. A decoded control byte other
// than TAB and LF becomes U+FFFD: marks text is data, never terminal input.
func decodeField(s string) string {
	if !strings.Contains(s, "%") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s)+0 {
			if v, err := strconv.ParseUint(s[i+1:i+3], 16, 8); err == nil && (v == 0x25 || v < 0x20) {
				switch {
				case v == 0x25 || v == '\t' || v == '\n':
					b.WriteByte(byte(v))
				default:
					b.WriteRune('\uFFFD')
				}
				i += 2
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return cleanText(b.String())
}

// cleanText replaces raw control bytes (C0 except TAB and LF, DEL, and C1
// code points) with U+FFFD.
func cleanText(s string) string {
	clean := true
	for _, r := range s {
		if isControl(r) {
			clean = false
			break
		}
	}
	if clean {
		return s
	}
	return strings.Map(func(r rune) rune {
		if isControl(r) {
			return '\uFFFD'
		}
		return r
	}, s)
}

func isControl(r rune) bool {
	return (r < 0x20 && r != '\t' && r != '\n') || r == 0x7f || (r >= 0x80 && r <= 0x9f)
}

// ParseMarks parses marks text. Rows that are malformed or longer than
// marksMaxRow are skipped without stopping the parse: the file can be
// appended to by any same-user process, so a reader never trusts it.
func ParseMarks(r io.Reader) []Mark {
	var out []Mark
	br := bufio.NewReaderSize(r, 64<<10)
	for {
		line, err := br.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			// Longer than the buffer: discard the rest of this row.
			for errors.Is(err, bufio.ErrBufferFull) {
				_, err = br.ReadSlice('\n')
			}
			if err != nil {
				break
			}
			continue
		}
		if len(line) > 0 && len(line) <= marksMaxRow+1 {
			if mk, ok := parseMarkRow(strings.TrimRight(string(line), "\r\n")); ok {
				out = append(out, mk)
			}
		}
		if err != nil {
			break
		}
	}
	return out
}

func parseMarkRow(line string) (Mark, bool) {
	if line == "" || line[0] == '#' {
		return Mark{}, false
	}
	f := strings.Split(line, "\t")
	if len(f) < 2 || len(f[0]) != 1 || !strings.Contains("ABCD", f[0]) {
		return Mark{}, false
	}
	ts, err := strconv.ParseInt(f[1], 10, 64)
	if err != nil || ts < 0 {
		return Mark{}, false
	}
	mk := Mark{Kind: f[0], TimeMs: ts}
	switch mk.Kind {
	case "C":
		if len(f) < 4 {
			return Mark{}, false
		}
		mk.Cwd = decodeField(f[2])
		mk.Cmd = decodeField(f[3])
		if len(mk.Cmd) > marksMaxCmd*3 {
			mk.Cmd = strings.ToValidUTF8(mk.Cmd[:marksMaxCmd*3], "\uFFFD")
		}
	case "D":
		if len(f) < 3 {
			return Mark{}, false
		}
		code, err := strconv.Atoi(f[2])
		if err != nil {
			return Mark{}, false
		}
		mk.Exit = code
	}
	return mk, true
}

// ReadMarks reads a session's marks (at most the last 4 MiB) and compacts the
// file to its last 1000 rows when it has grown past 512 KiB. A concurrent
// append during compaction can be lost; that is documented and acceptable.
func (m Manager) ReadMarks(id string) ([]Mark, error) {
	p, err := m.MarksPath(id)
	if err != nil {
		return nil, err
	}
	st, err := os.Lstat(p)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || !owned(st) {
		return nil, errors.New("invalid terminal marks shape")
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	size := st.Size()
	if size > marksReadWindow {
		if _, err := f.Seek(size-marksReadWindow, io.SeekStart); err != nil {
			return nil, err
		}
	}
	data, err := io.ReadAll(io.LimitReader(f, marksReadWindow))
	if err != nil {
		return nil, err
	}
	if size > marksReadWindow {
		// Drop the partial first line.
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			data = data[i+1:]
		}
	}
	marks := ParseMarks(bytes.NewReader(data))
	if size > marksCompactAt {
		m.compactMarks(p, data)
	}
	return marks, nil
}

func (m Manager) compactMarks(path string, data []byte) {
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	var rows []string
	for _, l := range lines {
		if l != "" && l[0] != '#' && len(l) <= marksMaxRow {
			rows = append(rows, l)
		}
	}
	if len(rows) > marksKeepRows {
		rows = rows[len(rows)-marksKeepRows:]
	}
	body := marksHeader + "\n" + strings.Join(rows, "\n")
	if len(rows) > 0 {
		body += "\n"
	}
	_ = store.WriteAtomic(path, []byte(body), 0600)
}

// BuildBlocks pairs each C mark with the D mark that ended it. A C followed
// by another C (the shell was replaced or interrupted) closes the first as
// not running with an unknown exit.
func BuildBlocks(marks []Mark) []Block {
	var out []Block
	var open *Block
	flush := func() {
		if open != nil {
			open.Running = false
			out = append(out, *open)
			open = nil
		}
	}
	for _, mk := range marks {
		switch mk.Kind {
		case "C":
			flush()
			open = &Block{StartedMs: mk.TimeMs, Cwd: mk.Cwd, Command: mk.Cmd, Running: true}
		case "D":
			if open == nil {
				continue
			}
			code := mk.Exit
			open.Exit = &code
			open.EndedMs = mk.TimeMs
			if mk.TimeMs >= open.StartedMs {
				open.DurationMs = mk.TimeMs - open.StartedMs
			}
			open.Running = false
			out = append(out, *open)
			open = nil
		}
	}
	if open != nil {
		out = append(out, *open) // still running
	}
	return out
}
