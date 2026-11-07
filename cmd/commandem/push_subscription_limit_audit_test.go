package main

import (
	"fmt"
	webpush "github.com/SherClockHolmes/webpush-go"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func TestAuditPushSubscriptionsAreBoundedWithoutEviction(t *testing.T) {
	roleFixture(t, "")
	pm := newPushManager()
	for i := 0; i < 1024; i++ {
		pm.subs = append(pm.subs, testSub(fmt.Sprintf("https://push/%d", i)))
	}
	before := append([]webpush.Subscription(nil), pm.subs...)
	if !pm.Subscribe(before[0]) {
		t.Error("deduplicated existing owner subscription must still succeed at capacity")
	}
	if pm.Subscribe(testSub("https://push/overflow")) {
		t.Error("unbounded new subscription accepted")
	}
	if !reflect.DeepEqual(pm.subs, before) {
		t.Error("capacity guard evicted or added an owner subscription")
	}
}

func TestAuditPushSubscriptionLimitExplainsRefusal(t *testing.T) {
	roleFixture(t, "")
	s := newTestWebServer(t)
	for i := 0; i < 1024; i++ {
		s.push.subs = append(s.push.subs, testSub(fmt.Sprintf("https://push/%d", i)))
	}
	w := webReq(t, s, http.MethodPost, "/api/push/subscribe", "test-web-token", `{"endpoint":"https://push/overflow","keys":{"p256dh":"p","auth":"a"}}`)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "limit") {
		t.Errorf("capacity refusal hidden: %d %s", w.Code, w.Body.String())
	}
}

func TestAuditPushLegacyOverCapacityStoreRemainsIntact(t *testing.T) {
	roleFixture(t, "")
	pm := newPushManager()
	for i := 0; i < 1025; i++ {
		pm.subs = append(pm.subs, testSub(fmt.Sprintf("https://push/legacy-%d", i)))
	}
	before := append([]webpush.Subscription(nil), pm.subs...)
	pm.saveSubs()
	pm = newPushManager()
	if !pm.Subscribe(before[0]) {
		t.Error("existing subscription refused in legacy oversized store")
	}
	if pm.Subscribe(testSub("https://push/new")) {
		t.Error("new subscription admitted beyond cap")
	}
	if !reflect.DeepEqual(pm.subs, before) {
		t.Error("legacy owner subscriptions changed")
	}
}
