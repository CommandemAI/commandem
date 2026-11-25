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

// decodeField reverses the shell's percent-encoding. Malformed escapes are
// kept literally.
func decodeField(s string) string {
	if !strings.Contains(s, "%") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s)+0 {
			if v, err := strconv.ParseUint(s[i+1:i+3], 16, 8); err == nil {
				b.WriteByte(byte(v))
				i += 2
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// ParseMarks parses marks text. Rows that are malformed are skipped: the file
// is appended to by a shell and by programs running in the tab's directory
// only through that shell, but a reader must never trust it.
func ParseMarks(r io.Reader) []Mark {
	var out []Mark
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if line == "" || line[0] == '#' {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) < 2 || len(f[0]) != 1 || !strings.Contains("ABCD", f[0]) {
			continue
		}
		ts, err := strconv.ParseInt(f[1], 10, 64)
		if err != nil || ts < 0 {
			continue
		}
		mk := Mark{Kind: f[0], TimeMs: ts}
		switch mk.Kind {
		case "C":
			if len(f) < 4 {
				continue
			}
			mk.Cwd = decodeField(f[2])
			mk.Cmd = decodeField(f[3])
			if len(mk.Cmd) > marksMaxCmd*3 {
				mk.Cmd = mk.Cmd[:marksMaxCmd*3]
			}
		case "D":
			if len(f) < 3 {
				continue
			}
			code, err := strconv.Atoi(f[2])
			if err != nil {
				continue
			}
			mk.Exit = code
		}
		out = append(out, mk)
	}
	return out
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
		if l != "" && l[0] != '#' {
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
