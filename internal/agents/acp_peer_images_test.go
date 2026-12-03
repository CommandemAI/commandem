package agents

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestACPPeerImagesAdvertiseExplicitStateAndRevokeOnce(t *testing.T) {
	for _, tc := range []struct {
		name  string
		image bool
		ended bool
		want  []bool
	}{
		{name: "supported", image: true, want: []bool{true, false}},
		{name: "unsupported", want: []bool{false}},
		{name: "closed before publication", image: true, ended: true, want: []bool{false}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var states []bool
			peer := newACPPeerImages("acp:fixture", "", func(event ChatEvent) {
				wire, err := json.Marshal(event)
				if err != nil {
					t.Fatal(err)
				}
				var decoded ChatEvent
				if err := json.Unmarshal(wire, &decoded); err != nil {
					t.Fatal(err)
				}
				if decoded.Event != "capabilities" || decoded.Provider != "acp:fixture" ||
					decoded.Account != "default" || decoded.Session != "session" || decoded.ImagesAvailable == nil {
					t.Fatalf("invalid negotiated capability event: %s", wire)
				}
				states = append(states, *decoded.ImagesAvailable)
			})
			if tc.ended {
				peer.revoke()
			}
			peer.publish("", tc.image)
			peer.publish("session", tc.image)
			peer.publish("session", tc.image)
			peer.revoke()
			peer.revoke()
			if !slices.Equal(states, tc.want) {
				t.Fatalf("capability states = %v, want %v", states, tc.want)
			}
		})
	}
}
