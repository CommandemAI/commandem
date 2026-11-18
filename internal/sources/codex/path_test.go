package codex

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCodexReadersAcceptSameWorkingDirectoryAlias(t *testing.T) {
	// SessionsAt's `home` param scopes the codex session DATA it reads, but
	// its feature-cache WRITE (sessiongraph.LoadFeatureCache) still resolves
	// to the global support.Path("session_graph_codex_features.json") --
	// isolate that too.
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	root := t.TempDir()
	project := filepath.Join(root, "project")
	alias := filepath.Join(root, "project-alias")
	if err := os.Mkdir(project, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(project, alias); err != nil {
		t.Fatal(err)
	}

	home := filepath.Join(root, "codex")
	sessions := filepath.Join(home, "sessions", "2026", "09", "26")
	if err := os.MkdirAll(sessions, 0o700); err != nil {
		t.Fatal(err)
	}
	const id = "same-directory"
	raw := `{"timestamp":"2026-09-26T10:00:00Z","type":"session_meta","payload":{"id":"` + id + `","cwd":"` + project + `"}}
{"timestamp":"2026-09-26T10:00:01Z","type":"event_msg","payload":{"type":"user_message","message":"resume this session"}}
{"timestamp":"2026-09-26T10:00:02Z","type":"event_msg","payload":{"type":"agent_message","message":"ready"}}
`
	path := filepath.Join(sessions, "rollout-date-"+id+".jsonl")
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}

	listed, err := ListSessionsAt(home, alias)
	if err != nil || len(listed) != 1 || listed[0].ID != id {
		t.Fatalf("ListSessionsAt alias = %+v, %v", listed, err)
	}
	if history, err := ReadHistoryAt(home, alias, id); err != nil || len(history.Messages) != 2 {
		t.Fatalf("ReadHistoryAt alias = %+v, %v", history, err)
	}
	graph, err := SessionsAt(home, alias)
	if err != nil || len(graph) != 1 || graph[0].ID != id {
		t.Fatalf("SessionsAt alias = %+v, %v", graph, err)
	}
	search, err := SearchSessionsAt(home, alias)
	if err != nil || len(search) != 1 || search[0].ID != id {
		t.Fatalf("SearchSessionsAt alias = %+v, %v", search, err)
	}
}

func TestSameWorkingDirAcceptsCaseAliasOnlyWhenFilesystemDoes(t *testing.T) {
	root := t.TempDir()
	canonical := filepath.Join(root, "Sampleform")
	if err := os.Mkdir(canonical, 0o700); err != nil {
		t.Fatal(err)
	}
	caseAlias := filepath.Join(root, "sampleform")
	if _, err := os.Stat(caseAlias); err != nil {
		t.Skip("filesystem is case-sensitive")
	}
	if !sameWorkingDir(canonical, caseAlias) {
		t.Fatal("case-only paths to the same directory did not match")
	}
}

func TestSameWorkingDirRejectsDistinctDirectories(t *testing.T) {
	root := t.TempDir()
	a := filepath.Join(root, "a")
	b := filepath.Join(root, "b")
	if err := os.Mkdir(a, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(b, 0o700); err != nil {
		t.Fatal(err)
	}
	if sameWorkingDir(a, b) {
		t.Fatal("distinct directories matched")
	}
}
