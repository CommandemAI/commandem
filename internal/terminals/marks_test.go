package terminals

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseMarksSkipsMalformedAndDecodes(t *testing.T) {
	in := "#commandem-marks\t1\n" +
		"A\t100\nB\t101\n" +
		"C\t102\t/tmp/a%20b\techo%09hi%0Athere%25\n" +
		"D\t300\t7\n" +
		"X\t1\n" + "A\tnotanumber\n" + "D\t400\n" + "C\t5\tcwd\n" + "\n"
	marks := ParseMarks(strings.NewReader(in))
	if len(marks) != 4 {
		t.Fatalf("want 4 valid rows, got %+v", marks)
	}
	if marks[2].Cmd != "echo\thi\nthere%" || marks[2].Cwd != "/tmp/a%20b" {
		t.Fatalf("decode: %+v", marks[2])
	}
	blocks := BuildBlocks(marks)
	if len(blocks) != 1 || blocks[0].Exit == nil || *blocks[0].Exit != 7 || blocks[0].DurationMs != 198 || blocks[0].Running {
		t.Fatalf("blocks: %+v", blocks)
	}
}

func TestBuildBlocksRunningAndInterrupted(t *testing.T) {
	marks := []Mark{{Kind: "C", TimeMs: 1, Cmd: "a"}, {Kind: "C", TimeMs: 5, Cmd: "b"}, {Kind: "D", TimeMs: 9, Exit: 0}, {Kind: "C", TimeMs: 20, Cmd: "c"}}
	b := BuildBlocks(marks)
	if len(b) != 3 || b[0].Exit != nil || b[0].Running || b[1].Exit == nil || !b[2].Running {
		t.Fatalf("blocks: %+v", b)
	}
}

func TestReadMarksCompactsLargeFile(t *testing.T) {
	m := Manager{Root: t.TempDir()}
	id := strings.Repeat("a", 24)
	p, _ := m.MarksPath(id)
	var sb strings.Builder
	sb.WriteString(marksHeader + "\n")
	for i := 0; i < 8000; i++ {
		sb.WriteString("C\t" + itoa(1000+i) + "\t/x\t" + strings.Repeat("c", 60) + "\nD\t" + itoa(1001+i) + "\t0\n")
	}
	if err := os.WriteFile(p, []byte(sb.String()), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	if _, err := m.ReadMarks(id); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	rows := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(rows) != marksKeepRows+1 || rows[0] != marksHeader {
		t.Fatalf("compacted to %d rows (header %q)", len(rows), rows[0])
	}
	if st, _ := os.Stat(p); st.Mode().Perm() != 0600 {
		t.Fatalf("mode %v", st.Mode())
	}
}

func TestCreateWithRecordsMetadataAndRemovesSidecars(t *testing.T) {
	m, root := screenFixture(t)
	t.Setenv("COMMANDEM_SUPPORT_DIR", root)
	work := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	s, err := m.CreateWith(ctx, "P", work, "/bin/zsh", []string{"-l"}, StartOptions{Label: "build", Origin: "agent", Agent: "claude", Lane: "claude-4", RequestID: "tr-1"})
	if err != nil {
		t.Fatal(err)
	}
	if s.Integration != "zsh" || s.Origin != "agent" || s.Label != "build" || s.SchemaVersion != 2 {
		t.Fatalf("session %+v", s)
	}
	raw, _ := os.ReadFile(filepath.Join(m.Root, s.ID+".json"))
	nonce, _ := os.ReadFile(m.noncePath(s.ID))
	if len(nonce) != 16 || strings.Contains(string(raw), string(nonce)) {
		t.Fatalf("nonce must be a 16-hex sidecar and absent from the record (%q)", nonce)
	}
	for _, p := range []string{m.marksPath(s.ID), m.noncePath(s.ID)} {
		if st, err := os.Stat(p); err != nil || st.Mode().Perm() != 0600 {
			t.Fatalf("%s: %v %v", p, st, err)
		}
	}
	if err := m.Close(ctx, "P", work, s.ID); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{m.marksPath(s.ID), m.noncePath(s.ID)} {
		if _, err := os.Stat(p); err == nil {
			t.Fatalf("%s survived Close", p)
		}
	}
	// CloseAll removes them too.
	s2, err := m.CreateWith(ctx, "P", work, "/bin/bash", []string{"-l"}, StartOptions{})
	if err != nil || s2.Integration != "bash" || s2.BracketedPaste {
		t.Fatalf("bash 3.2 tab: %+v %v", s2, err)
	}
	if closed, _, err := m.CloseAll(ctx); err != nil || closed != 1 {
		t.Fatalf("closeall %d %v", closed, err)
	}
	if _, err := os.Stat(m.marksPath(s2.ID)); err == nil {
		t.Fatal("marks survived CloseAll")
	}
	// No integration: no marks, recorded as disabled.
	s3, err := m.CreateWith(ctx, "P", work, "/bin/zsh", []string{"-l"}, StartOptions{NoIntegration: true})
	if err != nil || s3.Integration != "disabled" {
		t.Fatalf("%+v %v", s3, err)
	}
	defer m.Close(ctx, "P", work, s3.ID)
	if _, err := os.Stat(m.marksPath(s3.ID)); err == nil {
		t.Fatal("a disabled tab must not have a marks file")
	}
}

func TestSaveRefusesNewerSchema(t *testing.T) {
	m := Manager{Root: t.TempDir()}
	id := strings.Repeat("b", 24)
	p := filepath.Join(m.Root, id+".json")
	b, _ := json.Marshal(map[string]any{"id": id, "schema_version": 99})
	os.WriteFile(p, b, 0600)
	if err := m.save(Session{ID: id, Project: "P", Root: "/x"}); err == nil {
		t.Fatal("rewrote a record stamped with a newer schema")
	}
}

// The ArgvPrefix seam: the shell runs under the prefix, and only when set.
func TestArgvPrefixSeamWrapsTheShell(t *testing.T) {
	m, root := screenFixture(t)
	t.Setenv("COMMANDEM_SUPPORT_DIR", root)
	work := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	marker := filepath.Join(t.TempDir(), "ran")
	wrapper := filepath.Join(t.TempDir(), "wrap.sh")
	os.WriteFile(wrapper, []byte("#!/bin/sh\necho \"$@\" > "+marker+"\nexec \"$@\"\n"), 0700)
	s, err := m.CreateWith(ctx, "P", work, "/bin/sh", []string{"-c", "sleep 20"}, StartOptions{ArgvPrefix: []string{wrapper}})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close(ctx, "P", work, s.ID)
	attached := attachCapture(t, m, "P", work, s.ID, 24, 80, 2*time.Second, "", nil)
	// The wrapper writes the marker asynchronously; under load it can land
	// after the 2s capture window, so wait for it (bounded) before judging.
	var got []byte
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if got, _ = os.ReadFile(marker); len(got) > 0 {
			break
		}
	}
	if strings.TrimSpace(string(got)) != "/bin/sh -c sleep 20" {
		t.Fatalf("prefix not applied: %q\n%s", got, argvPrefixDiagnosis(m, s.ID, wrapper, attached))
	}
	if _, err := m.CreateWith(ctx, "P", work, "/bin/sh", nil, StartOptions{ArgvPrefix: []string{"arch"}}); err == nil {
		t.Fatal("relative prefix admitted")
	}
}

func TestNoStuffCommandAnywhere(t *testing.T) {
	for _, dir := range []string{".", "../termreq", "../../cmd/commandem"} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
				continue
			}
			b, _ := os.ReadFile(filepath.Join(dir, e.Name()))
			if strings.Contains(string(b), `"stuff"`) || strings.Contains(string(b), "-X stuff") {
				t.Fatalf("%s/%s injects with screen stuff; use the attached PTY path", dir, e.Name())
			}
		}
	}
}

// L4: only the documented escapes decode, and a decoded control byte never
// reaches a consumer raw.
func TestParseMarksNeverYieldsRawControlBytes(t *testing.T) {
	in := "C\t1\t/tmp\t" + "a%1B]52;c;Zm9v%07b%7Fc%C2%9Bd%20e%2G%\n" + "D\t2\t0\n"
	marks := ParseMarks(strings.NewReader(in))
	if len(marks) != 2 {
		t.Fatalf("rows: %+v", marks)
	}
	cmd := marks[0].Cmd
	for _, r := range cmd {
		if r < 0x20 && r != '\t' && r != '\n' || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
			t.Fatalf("raw control rune %U in %q", r, cmd)
		}
	}
	// %20 and malformed escapes are not documented encodings: kept literally.
	if !strings.Contains(cmd, "%20e%2G%") {
		t.Fatalf("undocumented escapes must stay literal: %q", cmd)
	}
}

// L13: one over-long row must not hide the rows after it, and compaction
// drops it.
func TestParseMarksSkipsOversizedRowAndKeepsLaterRows(t *testing.T) {
	in := "C\t1\t/x\t" + strings.Repeat("a", 2<<20) + "\nC\t2\t/x\tafter\nD\t3\t0\n"
	marks := ParseMarks(strings.NewReader(in))
	if len(marks) != 2 || marks[0].Cmd != "after" {
		t.Fatalf("rows after an oversized one were lost: %+v", marks)
	}
}

func TestCompactionDropsOversizedRows(t *testing.T) {
	m := Manager{Root: t.TempDir()}
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	id := strings.Repeat("c", 24)
	p, _ := m.MarksPath(id)
	var sb strings.Builder
	sb.WriteString(marksHeader + "\n")
	for i := 0; i < 90000; i++ {
		sb.WriteString("A\t" + itoa(1000+i) + "\n")
	}
	// Within the last 1000 rows a compaction keeps.
	sb.WriteString("C\t1\t/x\t" + strings.Repeat("a", 40<<10) + "\n")
	for i := 0; i < 10; i++ {
		sb.WriteString("A\t" + itoa(2000+i) + "\n")
	}
	os.WriteFile(p, []byte(sb.String()), 0600)
	if _, err := m.ReadMarks(id); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	t.Logf("file size after: %d", len(b))
	if strings.Contains(string(b), "aaaaaaaaaa") {
		t.Fatal("compaction kept the oversized row")
	}
}

// argvPrefixDiagnosis names why the wrapper never ran. The launcher holds the
// shell until a display shows as (Attached) in screen -ls, and starts it anyway
// only after a 20s cap, so an empty marker means either the attach never
// registered in the launcher's polls or the holder never started.
func argvPrefixDiagnosis(m Manager, id, wrapper string, attached []byte) string {
	var b strings.Builder
	run := func(name string, args ...string) string {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.Env = m.env()
		cmd.WaitDelay = time.Second
		out, err := cmd.CombinedOutput()
		return strings.TrimSpace(string(out)) + " (err=" + fmt.Sprint(err) + ")"
	}
	// 206 bytes was screen's "(Dead ???) ... no screen to be attached" text
	// for this socket name length (push 26): quote it so it reads directly.
	shown := attached
	if len(shown) > 400 {
		shown = shown[:400]
	}
	fmt.Fprintf(&b, "attach display bytes received: %d %q\n", len(attached), shown)
	_, markerErr := os.Stat(m.attachMarkerPath(id))
	fmt.Fprintf(&b, "attach marker present: %v\n", markerErr == nil)
	fmt.Fprintf(&b, "screen -ls: %s\n", run(m.Screen, "-c", "/dev/null", "-ls"))
	fi, err := os.Stat(wrapper)
	fmt.Fprintf(&b, "wrapper executable: %v err=%v\n", fi != nil && fi.Mode()&0100 != 0, err)
	rec, _ := os.ReadFile(filepath.Join(m.Root, id+".json"))
	fmt.Fprintf(&b, "session record: %s\n", rec)
	fmt.Fprintf(&b, "ps for session: %s\n", run("/bin/sh", "-c", "ps -axo pid,etime,command | grep -F "+id+" | grep -v grep"))
	// The holder's window program (the launcher, or the shell it became):
	// the SCREEN line above does not show whether the launcher still waits.
	fmt.Fprintf(&b, "holder children: %s\n", run("/bin/sh", "-c", "ps -axo pid,ppid,etime,stat,command | awk -v roots=\"$(pgrep -f cmterm-"+id+" | tr '\\n' ' ')\" 'BEGIN{n=split(roots,r,\" \");for(i=1;i<=n;i++)keep[r[i]]=1} {row[NR]=$0;pp[NR]=$2;pd[NR]=$1} END{for(k=0;k<4;k++)for(i=1;i<=NR;i++)if(pp[i] in keep)keep[pd[i]]=1;for(i=1;i<=NR;i++)if(pp[i] in keep)print row[i]}'"))
	fmt.Fprintf(&b, "ttys in /dev: %s\n", run("/bin/sh", "-c", "ls /dev/ttys* | wc -l"))
	fmt.Fprintf(&b, "load: %s", run("/usr/bin/uptime"))
	return b.String()
}

// TestLauncherStartsShellAfterBriefAttach: a display that attaches and detaches
// between two launcher polls must still release the shell. The test detaches
// the moment the attach shows (socket ctime moves), so the "(Attached)" window
// is as short as it gets; polling for it alone held the shell for the 20 s cap
// (seen as TestArgvPrefixSeamWrapsTheShell failing under load).
func TestLauncherStartsShellAfterBriefAttach(t *testing.T) {
	m, _ := screenFixture(t)
	work := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	marker := filepath.Join(t.TempDir(), "ran")
	wrapper := filepath.Join(t.TempDir(), "wrap.sh")
	os.WriteFile(wrapper, []byte("#!/bin/sh\necho x > "+marker+"\nexec \"$@\"\n"), 0700)
	s, err := m.CreateWith(ctx, "P", work, "/bin/sh", []string{"-c", "sleep 20"}, StartOptions{ArgvPrefix: []string{wrapper}})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close(ctx, "P", work, s.ID)
	sock := filepath.Join(m.Sockets, s.Socket)
	base, err := os.Stat(sock)
	if err != nil {
		t.Fatal(err)
	}
	argv, env, err := m.Attach("P", work, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	cctx, ccancel := context.WithTimeout(ctx, 10*time.Second)
	defer ccancel()
	cmd := exec.CommandContext(cctx, "/usr/bin/script", "-q", "/dev/null", "/bin/sh", "-c", "stty rows 24 cols 80; exec "+shq(argv))
	cmd.Env = append(env, "TERM=xterm-256color")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { _ = cmd.Wait() }()
	for deadline := time.Now().Add(8 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if st, e := os.Stat(sock); e == nil && st.Mode() != base.Mode() {
			break
		}
	}
	d := exec.Command(m.Screen, "-c", "/dev/null", "-S", s.Socket, "-X", "detach")
	d.Env = m.env()
	_ = d.Run()
	for deadline := time.Now().Add(8 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if b, _ := os.ReadFile(marker); len(b) > 0 {
			return
		}
	}
	t.Fatalf("shell never started after a brief attach\n%s", argvPrefixDiagnosis(m, s.ID, wrapper, nil))
}

// TestCloseBeforeAttachLeavesNoLauncher: closing a tab nobody attached to must
// not leave its login and launcher running. login starts the launcher with
// SIGHUP ignored, so screen's quit hangup never reached it and it (plus its
// login parent) lived on until the 20 s cap, then became an orphan shell: the
// "close-all reports closed but processes survive" leak (24 found on one Mac).
func TestCloseBeforeAttachLeavesNoLauncher(t *testing.T) {
	m, root := screenFixture(t)
	work := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	s, err := m.Create(ctx, "P", work, "/bin/sh", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Close(ctx, "P", work, s.ID); err != nil {
		t.Fatal(err)
	}
	var out []byte
	for deadline := time.Now().Add(6 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		out, _ = exec.Command("/bin/sh", "-c", "ps -axo pid,ppid,command | grep -F "+filepath.Base(root)+" | grep -v grep").Output()
		if len(out) == 0 {
			return
		}
	}
	_ = exec.Command("/usr/bin/pkill", "-f", filepath.Base(root)).Run()
	t.Fatalf("processes survived a close before any attach:\n%s", out)
}
