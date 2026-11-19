package agents

import "testing"

func TestApprovalSocketPeerLineage(t *testing.T) {
	const proxy = 10
	for _, tc := range []struct {
		name    string
		parents map[int]int
		want    string
	}{
		{"descendant", map[int]int{30: 20, 20: proxy, proxy: 1}, approvalPeerDescendant},
		{"independent caller", map[int]int{30: 12, 12: 1, proxy: 1}, ""},
		{"missing caller", map[int]int{proxy: 1}, approvalPeerUnknown},
		{"missing parent", map[int]int{30: 20, proxy: 1}, approvalPeerUnknown},
		{"cycle", map[int]int{30: 20, 20: 30, proxy: 1}, approvalPeerUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := approvalPeerLineageRefusal(30, proxy, tc.parents); got != tc.want {
				t.Fatalf("decision refusal = %q, want %q", got, tc.want)
			}
		})
	}
}
