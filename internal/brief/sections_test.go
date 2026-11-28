package brief

import (
	"errors"
	"os"
	"strings"
	"testing"
)

const sectionsFixture = "<!-- guidance -->\n\n## Alpha rule\n\nKeep alpha.\n\n```md\n## not a heading\n```\n\n## Beta rule\n\nKeep beta.\n"

func seedDirectives(t *testing.T, body string) {
	t.Helper()
	isolate(t)
	if err := os.WriteFile(DirectivesPath(), []byte(body), 0o644); err != nil {
		// support dir may not exist yet
		if err2 := os.MkdirAll(strings.TrimSuffix(DirectivesPath(), "/directives.md"), 0o755); err2 != nil {
			t.Fatal(err2)
		}
		if err := os.WriteFile(DirectivesPath(), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestReadSectionsListsIdsTitlesBodiesAndHash(t *testing.T) {
	seedDirectives(t, sectionsFixture)
	doc, err := ReadSections()
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Sections) != 2 {
		t.Fatalf("sections = %+v", doc.Sections)
	}
	a := doc.Sections[0]
	if a.ID != "alpha-rule" || a.Title != "Alpha rule" || !strings.Contains(a.Body, "## not a heading") || strings.Contains(a.Body, "Alpha rule") {
		t.Errorf("alpha = %+v", a)
	}
	if len(doc.Hash) != 64 {
		t.Errorf("hash = %q", doc.Hash)
	}
	again, _ := ReadSections()
	if again.Hash != doc.Hash {
		t.Error("hash is not stable")
	}
}

// The conflict refusal: a caller that read hash H must not overwrite a file
// that changed since. Seen red first (stub returned a generic error).
func TestWriteSectionRefusesWhenFileChangedSinceRead(t *testing.T) {
	seedDirectives(t, sectionsFixture)
	doc, _ := ReadSections()
	changed := sectionsFixture + "\n## Gamma rule\n\nAdded elsewhere.\n"
	if err := os.WriteFile(DirectivesPath(), []byte(changed), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := WriteSection(doc.Hash, SectionEdit{Action: "replace", ID: "alpha-rule", Body: "New alpha."})
	if !errors.Is(err, ErrSectionConflict) {
		t.Fatalf("err = %v, want ErrSectionConflict", err)
	}
	got, _ := os.ReadFile(DirectivesPath())
	if string(got) != changed {
		t.Error("a refused write modified the file")
	}
}

func TestWriteSectionReplaceKeepsOthersByteForByteAndBacksUp(t *testing.T) {
	seedDirectives(t, sectionsFixture)
	doc, _ := ReadSections()
	res, err := WriteSection(doc.Hash, SectionEdit{Action: "replace", ID: "alpha-rule", Body: "New alpha.\n"})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(DirectivesPath())
	want := "<!-- guidance -->\n\n## Alpha rule\n\nNew alpha.\n\n## Beta rule\n\nKeep beta.\n"
	if string(got) != want {
		t.Errorf("file = %q\nwant %q", got, want)
	}
	bk, err := os.ReadFile(res.Backup)
	if err != nil || string(bk) != sectionsFixture {
		t.Errorf("backup = %q err %v", bk, err)
	}
	if res.PreviousHash != doc.Hash || res.Hash == doc.Hash {
		t.Errorf("hashes: %+v", res)
	}
	// The new hash is immediately usable for the next write.
	if _, err := WriteSection(res.Hash, SectionEdit{Action: "replace", ID: "beta-rule", Body: "B2"}); err != nil {
		t.Fatal(err)
	}
}

func TestWriteSectionAddAndDelete(t *testing.T) {
	seedDirectives(t, sectionsFixture)
	doc, _ := ReadSections()
	res, err := WriteSection(doc.Hash, SectionEdit{Action: "add", Title: "Gamma rule", Body: "Keep gamma."})
	if err != nil {
		t.Fatal(err)
	}
	if res.ID != "gamma-rule" {
		t.Errorf("id = %q", res.ID)
	}
	d2, _ := ReadSections()
	if len(d2.Sections) != 3 || d2.Sections[2].Body != "Keep gamma." {
		t.Fatalf("after add: %+v", d2.Sections)
	}
	if _, err := WriteSection(d2.Hash, SectionEdit{Action: "add", Title: "gamma RULE", Body: "dup"}); err == nil {
		t.Error("duplicate title accepted")
	}
	if _, err := WriteSection(d2.Hash, SectionEdit{Action: "delete", ID: "alpha-rule"}); err != nil {
		t.Fatal(err)
	}
	d3, _ := ReadSections()
	if len(d3.Sections) != 2 || d3.Sections[0].ID != "beta-rule" {
		t.Fatalf("after delete: %+v", d3.Sections)
	}
	if _, err := WriteSection(d3.Hash, SectionEdit{Action: "delete", ID: "nope"}); err == nil {
		t.Error("deleting an unknown id accepted")
	}
}

func TestWriteSectionRejectsBodiesThatWouldSplitTheFile(t *testing.T) {
	seedDirectives(t, sectionsFixture)
	doc, _ := ReadSections()
	for name, body := range map[string]string{
		"heading":    "text\n## Sneaky\nmore",
		"open fence": "text\n```\nunclosed",
	} {
		if _, err := WriteSection(doc.Hash, SectionEdit{Action: "replace", ID: "beta-rule", Body: body}); err == nil {
			t.Errorf("%s body accepted", name)
		}
	}
}

func TestWriteSectionRefusedInsideUnattendedRunOrPlugin(t *testing.T) {
	for _, env := range []string{"COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN"} {
		seedDirectives(t, sectionsFixture)
		doc, _ := ReadSections()
		t.Setenv(env, "1")
		_, err := WriteSection(doc.Hash, SectionEdit{Action: "replace", ID: "alpha-rule", Body: "x"})
		if !errors.Is(err, ErrSectionUnattended) {
			t.Errorf("%s: err = %v", env, err)
		}
		t.Setenv(env, "")
	}
}
