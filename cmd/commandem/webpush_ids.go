package main

// Ids-only Web Push for owner steps and Admiral messages (Mission m-5ff993a5,
// slice Go3). The payload crosses a third-party push relay outside the app's
// own boundary, so it carries a kind and an id and nothing else: no title, no
// note, no project, no chat text. The client authenticates, then fetches the
// content it names. The legacy attention and deploy pushes keep their own
// shape (title, body, project): their text is a fixed suggestion and a project
// name, never step or chat text.

import (
	"context"
	"encoding/json"
	"regexp"

	webpush "github.com/SherClockHolmes/webpush-go"

	"github.com/CommandemAI/commandem/internal/contract"
)

// Push kinds that carry only an id.
const (
	pushKindOwnerStep = "owner_step"
	pushKindAdmiral   = "admiral"
)

// pushIDPattern bounds an id to a short, plain token so neither a malformed id
// nor a long text can ride the payload.
var pushIDPattern = regexp.MustCompile(`^[A-Za-z0-9._#:-]{1,64}$`)

// buildIDPayload marshals the id-only payload. It refuses an unknown kind, an
// id that is not a plain token, and any payload over the byte budget.
func buildIDPayload(kind, id string) ([]byte, bool) {
	if kind != pushKindOwnerStep && kind != pushKindAdmiral {
		return nil, false
	}
	if !pushIDPattern.MatchString(id) {
		return nil, false
	}
	b, err := json.Marshal(contract.PushIDPayload{Kind: kind, ID: id})
	if err != nil || len(b) > pushPayloadByteBudget {
		return nil, false
	}
	return b, true
}

// broadcastIDs sends one id-only push to every subscription. Owner steps and
// Admiral messages wait on the owner, so they are sent at normal urgency: the
// High tier stays reserved for a blocking tool approval.
func (pm *pushManager) broadcastIDs(ctx context.Context, kind, id string) {
	payload, ok := buildIDPayload(kind, id)
	if !ok {
		return
	}
	pm.broadcastRaw(ctx, kind+":"+id, payload, webpush.UrgencyNormal)
}

// ownerStepPushPoller reports each owner step the first time it is seen. The
// first call only records what already exists, so a restart never replays old
// steps to a phone.
type ownerStepPushPoller struct {
	seen   map[string]bool
	primed bool
}

// Next returns the refs of owner-step rows not seen before.
func (p *ownerStepPushPoller) Next(items []inboxItem) []string {
	if p.seen == nil {
		p.seen = map[string]bool{}
	}
	var fresh []string
	for _, it := range items {
		if it.Kind != kindOwnerStep || it.Ref == "" || p.seen[it.Ref] {
			continue
		}
		p.seen[it.Ref] = true
		if p.primed {
			fresh = append(fresh, it.Ref)
		}
	}
	p.primed = true
	return fresh
}
