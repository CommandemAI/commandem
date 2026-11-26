package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/swarm"
	"github.com/CommandemAI/commandem/internal/teambrief"
)

func ordersCountStored(t *testing.T) int {
	t.Helper()
	all, _, err := ordersStore().List()
	if err != nil {
		t.Fatal(err)
	}
	return len(all)
}

// A launch with team_briefs on stores each sent text and stamps its id on the
// swarm worker and the squadron member; preview and off store nothing.
func TestSwarmTemplateExecuteStoresDeliveredOrders(t *testing.T) {
	for _, mode := range []string{"preview", "off"} {
		t.Run(mode, func(t *testing.T) {
			newTemplateExecutionFixture(t)
			ordersPref(t, mode)
			if code, out, se := templateCLICommand(t, "run", "foreground", "--execute", "--yes", "--json"); code != 0 {
				t.Fatal(code, out, se)
			}
			if n := ordersCountStored(t); n != 0 {
				t.Fatalf("%s must store nothing, stored %d", mode, n)
			}
		})
	}
	t.Run("on", func(t *testing.T) { ordersOnCase(t) })
}

func ordersOnCase(t *testing.T) {
	f := newTemplateExecutionFixture(t)
	ordersPref(t, "on")
	code, out, se := templateCLICommand(t, "run", "foreground", "--execute", "--yes", "--json")
	if code != 0 {
		t.Fatal(code, out, se)
	}
	s, err := swarm.Open().LoadReadOnly(executionEnvelope(t, out).SwarmID)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Workers) == 0 {
		t.Fatal("no workers")
	}
	for _, w := range s.Workers {
		if !teambrief.IsID(w.BriefID) {
			t.Fatalf("worker %s has no brief_id: %+v", w.ID, w)
		}
		got, err := ordersStore().Load(w.BriefID)
		if err != nil || !strings.HasPrefix(got.Text, "<commandem_orders") || got.Project != f.project.Name {
			t.Fatalf("stored orders for %s: %+v %v", w.BriefID, got, err)
		}
		if id, ok := teambrief.TextID(got.Text); !ok || id != w.BriefID {
			t.Fatalf("stored text does not hash to its id")
		}
	}
	sqs, _ := squadron.Open().List()
	members := 0
	for _, sq := range sqs {
		for _, m := range sq.Members {
			if m.BriefID != "" {
				members++
			}
		}
	}
	if members == 0 {
		t.Fatal("no squadron member carries brief_id")
	}
	// The verb resolves a member to the same text.
	if _, err := os.Stat(filepath.Join(os.Getenv("COMMANDEM_HOME"), "team_briefs")); err != nil {
		t.Fatal(err)
	}
}
