package registry

import (
	"fmt"
	"testing"
)

func TestSplitRoadmapRepeatedInsertKeepsUnrelatedOrder(t *testing.T) {
	ids := []string{"first", "second", "third"}
	prior := map[string]int64{}
	initial := splitOrders(ids, prior)
	for i, id := range ids {
		prior[id] = initial[i]
	}
	for i := range 16 {
		next := fmt.Sprintf("insert-%02d", i)
		ids = append([]string{"first", next}, ids[1:]...)
		order := splitOrders(ids, prior)
		if order[len(order)-2] != initial[1] || order[len(order)-1] != initial[2] {
			t.Fatalf("insert %d unnecessarily renumbered unrelated records", i+1)
		}
		prior[next] = order[1]
	}
}
