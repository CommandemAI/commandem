package manifestfix

import (
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
)

const head = "name = \"p\"\n\n[policy]\ndeny = [\"git push\"]\n\n# >>> commandem roadmap (managed: edit missions in the Commandem app or `commandem roadmap`) >>>\n"
const tail = "# <<< commandem roadmap <<<\n"

const base = "[[mission]]\nid = \"m-00000001\"\ntitle = \"old\"\nstatus = \"done\"\n"

func conflict(ours, theirs string) string {
	return head + base + "\n<<<<<<< HEAD\n" + ours + "=======\n" + theirs + ">>>>>>> feature\n" + tail
}

func mission(id, title string) string {
	return "[[mission]]\nid = \"" + id + "\"\ntitle = \"" + title + "\"\nstatus = \"now\"\n"
}

func TestDiagnoseNamesConflictLines(t *testing.T) {
	raw := conflict(mission("m-aaaaaaaa", "a"), mission("m-bbbbbbbb", "b"))
	d := Diagnose([]byte(raw))
	if d.Kind != KindConflict || len(d.Regions) != 1 {
		t.Fatalf("diagnosis = %+v", d)
	}
	lines := strings.Split(raw, "\n")
	r := d.Regions[0]
	if !strings.HasPrefix(lines[r.Start-1], "<<<<<<<") || !strings.HasPrefix(lines[r.End-1], ">>>>>>>") || lines[r.Sep-1] != "=======" {
		t.Fatalf("region lines wrong: %+v", r)
	}
	msg := d.Message("commandem.toml")
	want := "commandem.toml has git conflict markers from a merge at lines 12-22"
	if r.Start != 12 || r.End != 22 || msg != want {
		t.Fatalf("message = %q (start %d end %d), want %q", msg, r.Start, r.End, want)
	}
}

func TestDiagnoseInvalidTOMLReportsLineAndColumn(t *testing.T) {
	d := Diagnose([]byte("name = \"p\"\n[policy\ndeny = []\n"))
	if d.Kind != KindInvalid || d.Line != 2 || d.Col == 0 {
		t.Fatalf("diagnosis = %+v", d)
	}
	if !strings.Contains(d.Message("commandem.toml"), "line 2, column") {
		t.Fatalf("message = %q", d.Message("commandem.toml"))
	}
}

func TestRepairKeepsBothAppendedMissions(t *testing.T) {
	raw := conflict(mission("m-bbbbbbbb", "b"), mission("m-aaaaaaaa", "a"))
	out, n, err := RepairKeepBoth([]byte(raw))
	if err != nil || n != 1 {
		t.Fatalf("repair: n=%d err=%v", n, err)
	}
	var v struct {
		Mission []struct{ ID string }
	}
	if _, err := toml.Decode(string(out), &v); err != nil {
		t.Fatalf("repaired file does not parse: %v\n%s", err, out)
	}
	var ids []string
	for _, m := range v.Mission {
		ids = append(ids, m.ID)
	}
	if strings.Join(ids, ",") != "m-00000001,m-aaaaaaaa,m-bbbbbbbb" {
		t.Fatalf("ids = %v (want both kept, ordered by id)", ids)
	}
	if strings.Contains(string(out), "<<<<<<<") || !strings.Contains(string(out), "deny = [\"git push\"]") {
		t.Fatal("markers left or policy lost")
	}
}

func TestRepairRefusesConflictInsideAField(t *testing.T) {
	raw := head + "[[mission]]\nid = \"m-00000001\"\ntitle = \"x\"\n<<<<<<< HEAD\nstatus = \"now\"\n=======\nstatus = \"done\"\n>>>>>>> feature\n" + tail
	if _, _, err := RepairKeepBoth([]byte(raw)); err == nil || !strings.Contains(err.Error(), "field") {
		t.Fatalf("err = %v", err)
	}
}

func TestRepairRefusesPolicyConflict(t *testing.T) {
	raw := "name = \"p\"\n[policy]\n<<<<<<< HEAD\ndeny = [\"a\"]\n=======\ndeny = [\"b\"]\n>>>>>>> f\n"
	if _, _, err := RepairKeepBoth([]byte(raw)); err == nil {
		t.Fatal("policy conflict must be refused")
	}
	raw = "name = \"p\"\n[policy]\ndeny = []\n<<<<<<< HEAD\n[[mission]]\nid = \"m-1\"\n=======\n[[mission]]\nid = \"m-2\"\n>>>>>>> f\n"
	if _, _, err := RepairKeepBoth([]byte(raw)); err == nil || !strings.Contains(err.Error(), "outside the roadmap") {
		t.Fatalf("a Mission-shaped conflict under [policy] must be refused, err = %v", err)
	}
}

func TestRepairRefusesEditedBaseAndSameID(t *testing.T) {
	raw := head + "<<<<<<< HEAD\n" + mission("m-aaaaaaaa", "a") + "||||||| base\n" + base + "=======\n" + mission("m-bbbbbbbb", "b") + ">>>>>>> f\n" + tail
	if _, _, err := RepairKeepBoth([]byte(raw)); err == nil {
		t.Fatal("edited base must be refused")
	}
	raw = conflict(mission("m-aaaaaaaa", "a"), mission("m-aaaaaaaa", "other"))
	if _, _, err := RepairKeepBoth([]byte(raw)); err == nil || !strings.Contains(err.Error(), "m-aaaaaaaa") {
		t.Fatalf("same id both sides must be refused, err = %v", err)
	}
}
