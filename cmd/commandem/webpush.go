package main

// Web Push for the `commandem web` PWA: attention-bucket alerts delivered to a
// phone's lock screen with NO Apple Developer account (iOS 16.4+ supports Web
// Push for home-screen-installed web apps). This is the follow-on the PWA
// install path was built for.
//
// Shape:
//   - VAPID keys are generated once and persisted under the support dir; the
//     public key is handed to the browser so it can subscribe.
//   - Subscriptions (the browser's PushSubscription: endpoint + p256dh + auth)
//     are POSTed to /api/push/subscribe and stored.
//   - A background watcher (started by `commandem web`) polls the attention
//     bucket and, when a project ENTERS attention, sends an encrypted push to
//     every subscription (deduped per episode; dead subscriptions pruned).
//
// The encrypted Web Push protocol (RFC 8291 aes128gcm + RFC 8292 VAPID JWT) is
// the one place stdlib genuinely doesn't fit, so webpush-go is a deliberate,
// documented dependency (recorded in CLAUDE.md's dependency section).

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"

	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/snapshot"
	"github.com/CommandemAI/commandem/internal/store"
)

const (
	// pushSubscriberID is the VAPID `sub` claim: a stable URL identifying this
	// application server to the push service (a mailto: or https: is required).
	pushSubscriberID = "https://github.com/CommandemAI/commandem"
	// pushCooldown suppresses re-notifying the same project within this window,
	// so an attention<->active flapping job doesn't spam the lock screen.
	pushCooldown = 15 * time.Minute
	// pushWatchInterval is how often the watcher re-evaluates attention. Alerts
	// don't need the dashboard's sub-second cadence.
	pushWatchInterval = 30 * time.Second
)

type vapidKeys struct {
	Private string `json:"private"`
	Public  string `json:"public"`
}

// pushPayload is the JSON the service worker's `push` handler decodes.
type pushPayload struct {
	Title   string `json:"title"`
	Body    string `json:"body"`
	Project string `json:"project"`
}

// pushNotificationTitle is every push notification's displayed title.
// Mission 360 found and fixed "Polaris" surviving the rename at six other
// sites (the PWA shell, manifest, iOS home-screen title, push fallback);
// this was a SEVENTH, previously-unrecorded site that slipped through --
// every push this code sends to every subscribed phone displayed the dead
// product name, found only by reading this file's source, not by a test.
const pushNotificationTitle = "Commandem"

// buildPushPayload is the pure payload builder, pulled out of broadcast so
// the title fix above is unit-testable without a VAPID keypair or a network
// call.
func buildPushPayload(project, body string) pushPayload {
	return pushPayload{Title: pushNotificationTitle, Body: body, Project: project}
}

// pushManager owns the VAPID keys, the subscription set, and the dedup state.
// All mutable state is mutex-guarded (HTTP handlers + the watcher goroutine
// touch it concurrently).
type pushManager struct {
	mu       sync.Mutex
	vapid    vapidKeys
	subs     []webpush.Subscription
	lastSent map[string]time.Time // project -> last push (flap cooldown)
}

// newPushManager does NO disk writes (it's constructed by every web server and
// test): it only reads any existing subscriptions. VAPID keys are created
// lazily on first push use via ensureVAPID.
func newPushManager() *pushManager {
	return &pushManager{lastSent: map[string]time.Time{}, subs: loadSubs()}
}

// ensureVAPID lazily loads or creates the keypair on first use, caching it.
func (pm *pushManager) ensureVAPID() (vapidKeys, bool) {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	if pm.vapid.Public != "" {
		return pm.vapid, true
	}
	v, err := loadOrCreateVAPID()
	if err != nil {
		return vapidKeys{}, false
	}
	pm.vapid = v
	return v, true
}

// --- persistence ---

func vapidPath() string { return filepath.Join(stateDir(), "webpush_vapid.json") }
func subsPath() string  { return filepath.Join(stateDir(), "webpush_subs.json") }

func loadOrCreateVAPID() (vapidKeys, error) {
	if b, err := os.ReadFile(vapidPath()); err == nil {
		var v vapidKeys
		if json.Unmarshal(b, &v) == nil && v.Private != "" && v.Public != "" {
			return v, nil
		}
	}
	priv, pub, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		return vapidKeys{}, fmt.Errorf("generate VAPID keys: %w", err)
	}
	v := vapidKeys{Private: priv, Public: pub}
	if b, mErr := json.Marshal(v); mErr == nil {
		_ = store.WriteAtomic(vapidPath(), b, 0o600)
	}
	return v, nil
}

type subsFile struct {
	SchemaVersion int                    `json:"schema_version"`
	Subscriptions []webpush.Subscription `json:"subscriptions"`
}

func loadSubs() []webpush.Subscription {
	b, err := os.ReadFile(subsPath())
	if err != nil {
		return nil
	}
	var f subsFile
	if json.Unmarshal(b, &f) != nil {
		return nil
	}
	return f.Subscriptions
}

// saveSubs persists the current set; caller holds pm.mu.
func (pm *pushManager) saveSubs() {
	b, err := json.Marshal(subsFile{SchemaVersion: 1, Subscriptions: pm.subs})
	if err != nil {
		return
	}
	_ = store.WriteAtomic(subsPath(), b, 0o600)
}

// --- subscription management ---

// Subscribe adds a subscription (deduped by endpoint). Returns false if the
// subscription is malformed.
func (pm *pushManager) Subscribe(s webpush.Subscription) bool {
	if s.Endpoint == "" || s.Keys.P256dh == "" || s.Keys.Auth == "" {
		return false
	}
	pm.mu.Lock()
	defer pm.mu.Unlock()
	for _, e := range pm.subs {
		if e.Endpoint == s.Endpoint {
			return true // already subscribed
		}
	}
	pm.subs = append(pm.subs, s)
	pm.saveSubs()
	return true
}

func (pm *pushManager) Unsubscribe(endpoint string) {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	pm.removeLocked(endpoint)
	pm.saveSubs()
}

// removeLocked drops any subscription with the given endpoint; caller holds mu.
func (pm *pushManager) removeLocked(endpoint string) {
	out := pm.subs[:0]
	for _, e := range pm.subs {
		if e.Endpoint != endpoint {
			out = append(out, e)
		}
	}
	pm.subs = out
}

// --- sending ---

// broadcast sends one notification to every subscription, pruning any that the
// push service reports as gone (404/410). Deduped by the caller.
func (pm *pushManager) broadcast(ctx context.Context, project, body string) {
	vapid, ok := pm.ensureVAPID()
	if !ok {
		return
	}
	pm.mu.Lock()
	if len(pm.subs) == 0 {
		pm.mu.Unlock()
		return
	}
	subs := append([]webpush.Subscription(nil), pm.subs...)
	pm.lastSent[project] = time.Now()
	pm.mu.Unlock()

	payload, _ := json.Marshal(buildPushPayload(project, body))
	var dead []string
	for i := range subs {
		sctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		resp, err := webpush.SendNotificationWithContext(sctx, payload, &subs[i], &webpush.Options{
			Subscriber:      pushSubscriberID,
			TTL:             3600,
			VAPIDPublicKey:  vapid.Public,
			VAPIDPrivateKey: vapid.Private,
		})
		cancel()
		if err != nil {
			continue
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone {
			dead = append(dead, subs[i].Endpoint)
		}
	}
	if len(dead) > 0 {
		pm.mu.Lock()
		for _, e := range dead {
			pm.removeLocked(e)
		}
		pm.saveSubs()
		pm.mu.Unlock()
	}
}

// shouldNotify reports whether project is outside its flap-cooldown window.
func (pm *pushManager) shouldNotify(project string, now time.Time) bool {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	last, ok := pm.lastSent[project]
	return !ok || now.Sub(last) >= pushCooldown
}

func (pm *pushManager) hasSubs() bool {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	return len(pm.subs) > 0
}

// Watch polls the attention bucket and pushes on attention-ENTER (a project
// that wasn't in attention last tick). Runs until ctx is cancelled. No-ops
// cheaply when nobody is subscribed.
func (pm *pushManager) Watch(ctx context.Context) {
	ticker := time.NewTicker(pushWatchInterval)
	defer ticker.Stop()
	prev := map[string]bool{}
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if !pm.hasSubs() {
			continue // nothing to send to; skip the fetch entirely
		}
		snap, err := snapshot.Fetch(ctx)
		if err != nil {
			continue
		}
		st, _ := loadState()
		if st == nil {
			st = &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}
		}
		attention, _, _, _, _ := bucket(snap.Projects, st, time.Now())
		cur := make(map[string]bool, len(attention))
		now := time.Now()
		for _, p := range attention {
			cur[p.Name] = true
			if prev[p.Name] {
				continue // still in attention -> not a new episode
			}
			if pm.shouldNotify(p.Name, now) {
				pm.broadcast(ctx, p.Name, rules.Suggest(p))
			}
		}
		prev = cur
	}
}

// --- HTTP handlers (registered on the authenticated web routes) ---

func (pm *pushManager) handleKey(w http.ResponseWriter, _ *http.Request) {
	v, ok := pm.ensureVAPID()
	if !ok {
		webJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "web push unavailable"})
		return
	}
	webJSON(w, http.StatusOK, map[string]string{"key": v.Public})
}

func (pm *pushManager) handleSubscribe(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 16*1024))
	if err != nil {
		webJSON(w, http.StatusBadRequest, map[string]string{"error": "bad body"})
		return
	}
	var s webpush.Subscription
	if json.Unmarshal(body, &s) != nil || !pm.Subscribe(s) {
		webJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid subscription"})
		return
	}
	webJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (pm *pushManager) handleUnsubscribe(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 16*1024))
	var req struct {
		Endpoint string `json:"endpoint"`
	}
	if json.Unmarshal(body, &req) != nil || req.Endpoint == "" {
		webJSON(w, http.StatusBadRequest, map[string]string{"error": "endpoint required"})
		return
	}
	pm.Unsubscribe(req.Endpoint)
	webJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleTest sends a test notification to every subscription -- lets the user
// confirm the whole chain (permission, subscription, delivery) works.
func (pm *pushManager) handleTest(w http.ResponseWriter, r *http.Request) {
	if !pm.hasSubs() {
		webJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "no subscriptions yet"})
		return
	}
	pm.broadcast(r.Context(), "Commandem", "Test notification -- push is working.")
	webJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
