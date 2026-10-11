package gemini

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

type archiveFixture struct {
	home, workingDir, path, sessionID, hash string
}

func newArchiveFixture(t *testing.T, extension, content string) archiveFixture {
	t.Helper()
	fixture := archiveFixture{home: t.TempDir(), workingDir: "/workspace/gemini-project", sessionID: "selected-session"}
	sum := sha256.Sum256([]byte(fixture.workingDir))
	fixture.hash = hex.EncodeToString(sum[:])
	for _, base := range []string{"tmp", "history"} {
		marker := filepath.Join(fixture.home, ".gemini", base, "project-key", ".project_root")
		writeArchiveFixture(t, marker, fixture.workingDir+"\n")
	}
	fixture.path = filepath.Join(fixture.home, ".gemini", "tmp", "project-key", "chats", "session-selected"+extension)
	writeArchiveFixture(t, fixture.path, content)
	return fixture
}

func writeArchiveFixture(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func (f archiveFixture) header() string {
	return fmt.Sprintf(`{"sessionId":%q,"projectHash":%q,"kind":"main"}`, f.sessionID, f.hash) + "\n"
}

func (f archiveFixture) read(t *testing.T) Archive {
	t.Helper()
	archive, err := ReadArchiveAt(f.home, f.workingDir, f.path, f.sessionID)
	if err != nil {
		t.Fatal(err)
	}
	return archive
}

func archiveMessageIDs(t *testing.T, archive Archive) []string {
	t.Helper()
	ids := []string{}
	for _, raw := range archive.Messages {
		var message struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(raw, &message); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, message.ID)
	}
	return ids
}

func TestReadArchiveAtReplacesWholeMessagesAndPreservesOrder(t *testing.T) {
	fixture := newArchiveFixture(t, ".jsonl", "")
	first := `{"id":"call","type":"gemini","content":"old","toolCalls":[{"id":"old-call","name":"old-tool"}]}`
	second := `{"id":"user","type":"user","content":"next"}`
	replacement := `{"id":"call","type":"gemini","content":"current","toolCalls":[{"id":"new-call","name":"read_file","result":[{"functionResponse":{"id":"new-call","name":"read_file","response":{"output":"retained"}}}]}]}`
	writeArchiveFixture(t, fixture.path, fixture.header()+first+"\n"+second+"\n"+replacement+"\n")
	archive := fixture.read(t)
	if archive.Degraded || len(archive.Gaps) != 0 || !reflect.DeepEqual(archiveMessageIDs(t, archive), []string{"call", "user"}) {
		t.Fatalf("unexpected current-message fold: degraded=%v gaps=%v count=%d", archive.Degraded, archive.Gaps, len(archive.Messages))
	}
	if string(archive.Messages[0]) != replacement || string(archive.Messages[1]) != second {
		t.Fatal("message update did not preserve the complete replacement and original position")
	}
}

func TestReadArchiveAtSnapshotAndTargetInclusiveRewind(t *testing.T) {
	fixture := newArchiveFixture(t, ".jsonl", "")
	content := fixture.header() + `{"id":"obsolete","type":"user","content":"old"}` + "\n" +
		`{"$set":{"messages":[{"id":"a","type":"user","content":"a"},{"id":"b","type":"gemini","content":"b"},{"id":"c","type":"user","content":"c"}]}}` + "\n" +
		`{"$rewindTo":"b"}` + "\n" + `{"id":"d","type":"gemini","content":"d"}` + "\n"
	writeArchiveFixture(t, fixture.path, content)
	archive := fixture.read(t)
	if archive.Degraded || !reflect.DeepEqual(archiveMessageIDs(t, archive), []string{"a", "d"}) {
		t.Fatalf("snapshot/rewind fold: degraded=%v ids=%v", archive.Degraded, archiveMessageIDs(t, archive))
	}
}

func TestReadArchiveAtLegacySnapshotPreservesAnonymousMessages(t *testing.T) {
	for _, extension := range []string{".json", ".jsonl"} {
		t.Run(extension, func(t *testing.T) {
			fixture := newArchiveFixture(t, extension, "")
			snapshot := `[{"type":"user","content":"legacy question"},{"type":"gemini","content":"legacy answer"}]`
			content := `{"sessionId":"selected-session","messages":` + snapshot + `}`
			if extension == ".jsonl" {
				content = `{"sessionId":"selected-session"}` + "\n" + `{"$set":{"messages":` + snapshot + `}}` + "\n"
			}
			writeArchiveFixture(t, fixture.path, content)
			archive := fixture.read(t)
			if archive.Degraded || len(archive.Messages) != 2 || len(archive.Gaps) != 1 || !strings.Contains(archive.Gaps[0], "saved markers") {
				t.Fatalf("legacy marker compatibility: degraded=%v count=%d gaps=%v", archive.Degraded, len(archive.Messages), archive.Gaps)
			}
		})
	}
}

func TestReadArchiveAtRefusesDeclaredForeignOrAmbiguousOwnership(t *testing.T) {
	cases := map[string]string{
		"foreign header session":        `{"sessionId":"foreign-session"}`,
		"foreign metadata session":      `{"$set":{"sessionId":"foreign-session"}}`,
		"foreign message session":       `{"id":"x","type":"user","sessionId":"foreign-session"}`,
		"foreign hash":                  `{"$set":{"projectHash":"foreign-hash"}}`,
		"foreign hash and duplicate":    `{"projectHash":"foreign-hash","metadata":{"x":1,"x":2}}`,
		"foreign session and duplicate": `{"sessionId":"foreign-session","metadata":{"x":1,"x":2}}`,
		"foreign set and duplicate":     `{"$set":{"sessionId":"foreign-session","metadata":{"x":1,"x":2}}}`,
		"foreign owner and hybrid":      `{"$set":{"sessionId":"foreign-session"},"$rewindTo":"selected"}`,
		"subagent header":               `{"sessionId":"selected-session","kind":"subagent"}`,
		"subagent metadata":             `{"$set":{"kind":"subagent"}}`,
		"duplicate header identity":     `{"sessionId":"foreign-session","sessionId":"selected-session"}`,
		"duplicate escaped identity":    `{"sessionId":"selected-session","session\u0049d":"selected-session"}`,
		"duplicate metadata identity":   `{"$set":{"projectHash":"foreign-hash","projectHash":"correct"}}`,
		"duplicate metadata container":  `{"$set":{"sessionId":"foreign-session"},"$set":{"sessionId":"selected-session"}}`,
	}
	for name, record := range cases {
		t.Run(name, func(t *testing.T) {
			fixture := newArchiveFixture(t, ".jsonl", "")
			writeArchiveFixture(t, fixture.path, fixture.header()+record+"\n")
			archive, err := ReadArchiveAt(fixture.home, fixture.workingDir, fixture.path, fixture.sessionID)
			if !errors.Is(err, errArchiveOwnership) || len(archive.Messages) != 0 {
				t.Fatalf("declared ownership was not refused: err=%v messages=%d", err, len(archive.Messages))
			}
			if strings.Contains(err.Error(), "foreign") {
				t.Fatal("owner error exposed saved metadata")
			}
		})
	}
}

func TestReadArchiveAtRefusesMissingAndInvalidSessionDeclaration(t *testing.T) {
	for _, content := range []string{`{"id":"a","type":"user"}`, `{"sessionId":null}`, `{"sessionId":17}`, `{"sessionId":"selected-session","kind":null}`} {
		fixture := newArchiveFixture(t, ".jsonl", content+"\n")
		if _, err := ReadArchiveAt(fixture.home, fixture.workingDir, fixture.path, fixture.sessionID); !errors.Is(err, errArchiveSchema) {
			t.Fatalf("missing/invalid declared schema was accepted: %v", err)
		}
	}
}

func TestReadArchiveAtRefusesSnapshotMessageDeclaredOwnership(t *testing.T) {
	declarations := map[string]string{
		"foreign session": `"sessionId":"foreign-session"`,
		"foreign hash":    `"projectHash":"foreign-hash"`,
		"subagent kind":   `"kind":"subagent"`,
	}
	for _, snapshot := range []string{"messages", "$set.messages"} {
		for name, declaration := range declarations {
			t.Run(snapshot+"/"+name, func(t *testing.T) {
				extension := ".json"
				if snapshot == "$set.messages" {
					extension = ".jsonl"
				}
				fixture := newArchiveFixture(t, extension, "")
				// This otherwise well-formed message has an exact call/response
				// identity pair. Snapshot folding must not bypass the declared
				// owner refusal that an identical appended message receives.
				message := `{"id":"message","type":"gemini","content":"retained",` + declaration +
					`,"toolCalls":[{"id":"call","name":"read_file","args":{"path":"sample"},"result":[{"functionResponse":{"id":"call","name":"read_file","response":{"output":"retained"}}}]}]}`
				content := fmt.Sprintf(`{"sessionId":%q,"projectHash":%q,"messages":[%s]}`, fixture.sessionID, fixture.hash, message)
				if snapshot == "$set.messages" {
					content = fixture.header() + `{"$set":{"messages":[` + message + `]}}` + "\n"
				}
				writeArchiveFixture(t, fixture.path, content)
				archive, err := ReadArchiveAt(fixture.home, fixture.workingDir, fixture.path, fixture.sessionID)
				if !errors.Is(err, errArchiveOwnership) || len(archive.Messages) != 0 {
					t.Fatalf("snapshot bypassed declared message owner refusal: err=%v messages=%d", err, len(archive.Messages))
				}
			})
		}
	}
}

func TestReadArchiveAtRefusesSnapshotOwnershipBeforeDuplicateSkip(t *testing.T) {
	declarations := map[string]func(archiveFixture) string{
		"foreign session and unrelated duplicate": func(f archiveFixture) string {
			return `"sessionId":"foreign-session","metadata":{"x":1,"x":2}`
		},
		"foreign hash and unrelated duplicate": func(f archiveFixture) string {
			return `"projectHash":"foreign-hash","metadata":{"x":1,"x":2}`
		},
		"subagent and unrelated duplicate": func(f archiveFixture) string {
			return `"kind":"subagent","metadata":{"x":1,"x":2}`
		},
		"duplicate session declaration": func(f archiveFixture) string {
			return `"sessionId":"foreign-session","sessionId":"selected-session"`
		},
		"duplicate hash declaration": func(f archiveFixture) string {
			return fmt.Sprintf(`"projectHash":"foreign-hash","projectHash":%q`, f.hash)
		},
		"duplicate kind declaration": func(f archiveFixture) string {
			return `"kind":"subagent","kind":"main"`
		},
	}
	for _, snapshot := range []string{"messages", "$set.messages"} {
		for name, declaration := range declarations {
			t.Run(snapshot+"/"+name, func(t *testing.T) {
				extension := ".json"
				if snapshot == "$set.messages" {
					extension = ".jsonl"
				}
				fixture := newArchiveFixture(t, extension, "")
				message := `{"id":"message","type":"gemini",` + declaration(fixture) + `}`
				content := fmt.Sprintf(`{"sessionId":%q,"projectHash":%q,"messages":[%s]}`, fixture.sessionID, fixture.hash, message)
				if snapshot == "$set.messages" {
					content = fixture.header() + `{"$set":{"messages":[` + message + `]}}` + "\n"
				}
				writeArchiveFixture(t, fixture.path, content)
				archive, err := ReadArchiveAt(fixture.home, fixture.workingDir, fixture.path, fixture.sessionID)
				if !errors.Is(err, errArchiveOwnership) || len(archive.Messages) != 0 {
					t.Fatalf("duplicate handling bypassed snapshot ownership refusal: err=%v messages=%d", err, len(archive.Messages))
				}
			})
		}
	}
}

func TestReadArchiveAtOpaqueResponseKeysDoNotDeclareArchiveOwnership(t *testing.T) {
	for _, snapshot := range []string{"messages", "$set.messages"} {
		for _, duplicate := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/duplicate=%v", snapshot, duplicate), func(t *testing.T) {
				extension := ".json"
				if snapshot == "$set.messages" {
					extension = ".jsonl"
				}
				fixture := newArchiveFixture(t, extension, "")
				body := `"sessionId":"foreign-session","projectHash":"foreign-hash","kind":"subagent"`
				if duplicate {
					body += `,"sessionId":"another-session","projectHash":"another-hash","kind":"main"`
				}
				message := `{"id":"message","type":"gemini","toolCalls":[{"id":"call","name":"read_file","result":[{"functionResponse":{"id":"call","name":"read_file","response":{` + body + `}}}]}]}`
				content := fmt.Sprintf(`{"sessionId":%q,"projectHash":%q,"messages":[%s]}`, fixture.sessionID, fixture.hash, message)
				if snapshot == "$set.messages" {
					content = fixture.header() + `{"$set":{"messages":[` + message + `]}}` + "\n"
				}
				writeArchiveFixture(t, fixture.path, content)
				archive := fixture.read(t)
				if archive.Degraded != duplicate {
					t.Fatalf("opaque response ownership-like fields changed owner semantics: degraded=%v duplicate=%v", archive.Degraded, duplicate)
				}
			})
		}
	}
}

func TestReadArchiveAtChecksBothMarkersAndExactInventory(t *testing.T) {
	cases := []struct {
		name   string
		change func(*testing.T, *archiveFixture)
	}{
		{"conflicting history marker", func(t *testing.T, f *archiveFixture) {
			writeArchiveFixture(t, filepath.Join(f.home, ".gemini", "history", "project-key", ".project_root"), "/workspace/foreign-project")
		}},
		{"missing authoritative markers", func(t *testing.T, f *archiveFixture) {
			for _, base := range []string{"tmp", "history"} {
				if err := os.Remove(filepath.Join(f.home, ".gemini", base, "project-key", ".project_root")); err != nil {
					t.Fatal(err)
				}
			}
		}},
		{"equivalent but not exact working directory", func(t *testing.T, f *archiveFixture) { f.workingDir += "/." }},
		{"unlisted filename", func(t *testing.T, f *archiveFixture) {
			other := filepath.Join(filepath.Dir(f.path), "not-a-session.jsonl")
			writeArchiveFixture(t, other, f.header())
			f.path = other
		}},
		{"other Profile", func(t *testing.T, f *archiveFixture) {
			other := newArchiveFixture(t, ".jsonl", f.header())
			f.home = other.home
		}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			fixture := newArchiveFixture(t, ".jsonl", "")
			writeArchiveFixture(t, fixture.path, fixture.header())
			test.change(t, &fixture)
			if _, err := ReadArchiveAt(fixture.home, fixture.workingDir, fixture.path, fixture.sessionID); !errors.Is(err, errArchiveOwnership) {
				t.Fatalf("selected owner/path mismatch was accepted: %v", err)
			}
		})
	}
	t.Run("one authoritative marker", func(t *testing.T) {
		fixture := newArchiveFixture(t, ".jsonl", "")
		writeArchiveFixture(t, fixture.path, fixture.header())
		if err := os.Remove(filepath.Join(fixture.home, ".gemini", "history", "project-key", ".project_root")); err != nil {
			t.Fatal(err)
		}
		if archive := fixture.read(t); archive.Degraded {
			t.Fatal("one exact saved marker was refused")
		}
	})
}

func TestReadArchiveAtMalformedEvidenceStaysDegradedAfterReplacement(t *testing.T) {
	cases := map[string]string{
		"malformed tail record":  `{"id":"broken"`,
		"unsupported record":     `{"unrecognized":"retained but unsupported"}`,
		"anonymous append":       `{"type":"gemini","content":"no retained ID"}`,
		"invalid snapshot":       `{"$set":{"messages":{}}}`,
		"null snapshot":          `{"$set":{"messages":null}}`,
		"invalid metadata":       `{"$set":[]}`,
		"unknown rewind":         `{"$rewindTo":"not-retained"}`,
		"duplicate snapshot ID":  `{"$set":{"messages":[{"id":"a","type":"user"},{"id":"a","type":"gemini"}]}}`,
		"duplicate message ID":   `{"id":"a","id":"b","type":"gemini"}`,
		"duplicate tool name":    `{"id":"a","type":"gemini","toolCalls":[{"id":"call","name":"first","name":"last"}]}`,
		"duplicate result ID":    `{"id":"a","type":"gemini","toolCalls":[{"id":"call","result":[{"functionResponse":{"id":"first","id":"last"}}]}]}`,
		"duplicate metadata":     `{"id":"a","type":"gemini","metadata":{"retained":1,"retained":2}}`,
		"hybrid snapshot rewind": `{"$set":{"messages":[]},"$rewindTo":"before"}`,
		"hybrid update message":  `{"$set":{"messages":[]},"id":"a","type":"gemini"}`,
		"hybrid rewind message":  `{"$rewindTo":"before","id":"a","type":"gemini"}`,
	}
	for name, record := range cases {
		t.Run(name, func(t *testing.T) {
			fixture := newArchiveFixture(t, ".jsonl", "")
			content := fixture.header() + `{"id":"before","type":"user","content":"retained"}` + "\n" + record + "\n" +
				`{"$set":{"messages":[{"id":"current","type":"gemini","content":"complete replacement"}]}}` + "\n"
			writeArchiveFixture(t, fixture.path, content)
			archive := fixture.read(t)
			if !archive.Degraded || len(archive.Gaps) == 0 || !reflect.DeepEqual(archiveMessageIDs(t, archive), []string{"current"}) {
				t.Fatalf("later replacement erased malformed evidence: degraded=%v gaps=%v ids=%v", archive.Degraded, archive.Gaps, archiveMessageIDs(t, archive))
			}
		})
	}
}

func TestReadArchiveAtUnknownRewindNeverDeletesRetainedMessages(t *testing.T) {
	fixture := newArchiveFixture(t, ".jsonl", "")
	writeArchiveFixture(t, fixture.path, fixture.header()+`{"id":"keep","type":"user","content":"retained"}`+"\n"+`{"$rewindTo":"unknown"}`+"\n")
	archive := fixture.read(t)
	if !archive.Degraded || !reflect.DeepEqual(archiveMessageIDs(t, archive), []string{"keep"}) {
		t.Fatalf("unknown rewind deleted evidence or claimed certainty: degraded=%v ids=%v", archive.Degraded, archiveMessageIDs(t, archive))
	}
}

func TestReadArchiveAtOverwrittenMessageSchemaAliasStaysDegraded(t *testing.T) {
	for _, shadow := range []string{
		`{"ID":"current","type":"gemini","content":"shadow ID"}`,
		`{"id":"current","Type":"gemini","content":"shadow type"}`,
		`{"id":"current","ID":"current","type":"gemini","content":"competing ID alias"}`,
	} {
		fixture := newArchiveFixture(t, ".jsonl", "")
		replacement := `{"id":"current","type":"gemini","content":"canonical replacement"}`
		writeArchiveFixture(t, fixture.path, fixture.header()+shadow+"\n"+replacement+"\n")
		archive := fixture.read(t)
		if !archive.Degraded || len(archive.Gaps) == 0 || len(archive.Messages) != 1 || string(archive.Messages[0]) != replacement {
			t.Fatalf("canonical replacement erased the message schema-alias witness: degraded=%v gaps=%v count=%d", archive.Degraded, archive.Gaps, len(archive.Messages))
		}
	}
}

func TestReadArchiveAtSelectedBounds(t *testing.T) {
	t.Run("selected bytes", func(t *testing.T) {
		fixture := newArchiveFixture(t, ".jsonl", "")
		writeArchiveFixture(t, fixture.path, fixture.header()+`{"id":"keep","type":"user"}`+"\n"+strings.Repeat("\n", archiveByteLimit)+`{"id":"outside","type":"user"}`+"\n")
		archive := fixture.read(t)
		if !archive.Degraded || !reflect.DeepEqual(archiveMessageIDs(t, archive), []string{"keep"}) {
			t.Fatalf("selected byte bound: degraded=%v count=%d", archive.Degraded, len(archive.Messages))
		}
	})
	t.Run("line bytes", func(t *testing.T) {
		fixture := newArchiveFixture(t, ".jsonl", "")
		line := `{"id":"outside","type":"user","content":"` + strings.Repeat("x", archiveLineLimit) + `"}`
		writeArchiveFixture(t, fixture.path, fixture.header()+line+"\n"+`{"id":"keep","type":"user"}`+"\n")
		archive := fixture.read(t)
		if !archive.Degraded || !reflect.DeepEqual(archiveMessageIDs(t, archive), []string{"keep"}) {
			t.Fatalf("line bound: degraded=%v count=%d", archive.Degraded, len(archive.Messages))
		}
	})
	t.Run("folded messages", func(t *testing.T) {
		fixture := newArchiveFixture(t, ".jsonl", "")
		var content strings.Builder
		content.WriteString(fixture.header())
		for i := 0; i <= archiveMessageLimit; i++ {
			fmt.Fprintf(&content, "{\"id\":\"message-%d\",\"type\":\"user\"}\n", i)
		}
		writeArchiveFixture(t, fixture.path, content.String())
		archive := fixture.read(t)
		if !archive.Degraded || len(archive.Messages) != archiveMessageLimit {
			t.Fatalf("folded-message bound: degraded=%v count=%d", archive.Degraded, len(archive.Messages))
		}
	})
}

func TestArchiveJSONValidationHasDepthAndValueBounds(t *testing.T) {
	for _, raw := range []string{
		strings.Repeat("[", archiveJSONDepthLimit+1) + "0" + strings.Repeat("]", archiveJSONDepthLimit+1),
		"[" + strings.Repeat("0,", archiveJSONValueLimit) + "0]",
	} {
		if _, err := validateArchiveJSON([]byte(raw)); err == nil {
			t.Fatal("JSON validator exceeded its explicit recursive/value bound")
		}
	}
	shape, err := validateArchiveJSON([]byte(`{"messages":[{"id":"one","content":{"name":"first","name":"last"}}]}`))
	if err != nil || !shape.duplicate || shape.ambiguousOwner {
		t.Fatalf("nested duplicate detection: shape=%+v err=%v", shape, err)
	}
}

func TestReadArchiveAtLeavesSelectedFilesAndMarkersUnchanged(t *testing.T) {
	fixture := newArchiveFixture(t, ".jsonl", "")
	writeArchiveFixture(t, fixture.path, fixture.header()+`{"id":"saved","type":"gemini","content":"retained"}`+"\n")
	before, err := archiveOwnershipAt(fixture.home, fixture.workingDir, fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	bytesBefore, err := os.ReadFile(fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	fixture.read(t)
	after, err := archiveOwnershipAt(fixture.home, fixture.workingDir, fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	bytesAfter, err := os.ReadFile(fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	if !before.same(after) || string(bytesBefore) != string(bytesAfter) {
		t.Fatal("selected retained read changed archive or marker bytes/size/mode/mtime/inode")
	}
}

func TestArchiveRetainedReadWitnessRejectsChangedMetadataAndMarkerBytes(t *testing.T) {
	fixture := newArchiveFixture(t, ".jsonl", "")
	writeArchiveFixture(t, fixture.path, fixture.header())
	before, err := archiveOwnershipAt(fixture.home, fixture.workingDir, fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(fixture.path, time.Now(), before.selected.ModTime().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	after, err := archiveOwnershipAt(fixture.home, fixture.workingDir, fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	if sameArchiveFile(before.selected, after.selected) || before.same(after) {
		t.Fatal("retained-read witness accepted a changed file mtime")
	}
	marker := filepath.Join(fixture.home, ".gemini", "tmp", "project-key", ".project_root")
	writeArchiveFixture(t, marker, fixture.workingDir+" \n")
	changed, err := archiveOwnershipAt(fixture.home, fixture.workingDir, fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	if after.same(changed) {
		t.Fatal("retained-read witness accepted changed exact marker snapshot bytes")
	}
}
