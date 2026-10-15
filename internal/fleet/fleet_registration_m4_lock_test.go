package fleet

import (
	"os"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
)

// store.Lock is documented as blocking, not a busy-error API. This fixture
// therefore observes no completion/no write while held, then releases and
// requires success. A lock-acquisition/setup failure invalidates the fixture.
func m4FleetObserveWriterLock(t *testing.T, write func() error) {
	t.Helper()
	before, err := os.ReadFile(Path())
	if err != nil {
		t.Fatal(err)
	}
	release, err := store.Lock(Path())
	if err != nil {
		t.Fatalf("INVALID fixture: cannot acquire existing store lock: %v", err)
	}
	started, done := make(chan struct{}), make(chan error, 1)
	joined := false
	// Release and join even when a read/assertion aborts the observation.
	defer func() {
		if release != nil {
			release()
			release = nil
		}
		if !joined {
			select {
			case <-done:
				joined = true
			case <-time.After(3 * time.Second):
				t.Error("INVALID fixture: writer did not join after cleanup released lock")
			}
		}
	}()
	go func() { close(started); done <- write() }()
	<-started
	early := false
	var result error
	select {
	case result = <-done:
		early = true
		joined = true
	case <-time.After(200 * time.Millisecond):
	}
	during, err := os.ReadFile(Path())
	if err != nil {
		t.Fatal(err)
	}
	release()
	release = nil
	if !joined {
		select {
		case result = <-done:
			joined = true
		case <-time.After(3 * time.Second):
			t.Fatal("INVALID fixture: writer did not complete after lock release")
		}
	}
	changed := string(during) != string(before)
	t.Logf("M4_FLEET_LOCK_CONTROL writer_started=true completed_while_held=%t bytes_changed_while_held=%t joined=%t", early, changed, joined)
	if result != nil {
		t.Fatalf("INVALID healthy writer failure (not the lock discriminator): %v", result)
	}
	if early {
		t.Error("writer completed while the nodes.json store lock was held")
	}
	if changed {
		t.Error("writer changed nodes.json bytes while the store lock was held")
	}
}

// Existing APIs only. These are safety criteria for the NEW linking path,
// not a claim that a historic concurrent-write defect has been measured.
func TestManagedM4RegistrationWritersHonorStoreLock(t *testing.T) {
	for _, name := range []string{"add", "remove"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			node := Node{Name: "hosted", Kind: KindManaged, CredentialRef: "M4_SYNTHETIC_API_KEY", EnvironmentID: "environment-fixture", AgentID: "agent-existing"}
			if err := Add(node); err != nil {
				t.Fatalf("INVALID healthy registration setup: %v", err)
			}
			m4FleetObserveWriterLock(t, func() error {
				if name == "add" {
					next := node
					next.Name = "next-hosted"
					return Add(next)
				}
				_, err := Remove(node.Name)
				return err
			})
			nodes, err := List()
			if err != nil {
				t.Fatal(err)
			}
			want := 2
			if name == "remove" {
				want = 0
			}
			if len(nodes) != want {
				t.Errorf("released writer result: nodes=%d want=%d", len(nodes), want)
			}
		})
	}
}
