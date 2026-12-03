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
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"

	"github.com/CommandemAI/commandem/internal/deployalert"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/snapshot"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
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

// pushPayloadByteBudget bounds every push payload's marshaled size. Mission
// m-63494286 cites Paseo's own documented lesson (docs/paseo-analysis-
// 2026-10-13.md section 2 item 1 / section 5: "push payload content
// transits a third-party relay... outside the app's own E2EE boundary") --
// Commandem's self-hosted VAPID push transits Google's FCM infrastructure
// for every Android delivery exactly the same way, so the payload must stay
// small and MUST NEVER carry event/diff content, only the three named
// fields. 256 bytes is generous for "Title" + a short Suggest() string +
// a project name; a regression that starts stuffing richer content in
// would blow this budget long before it got close to a real transport
// limit.
const pushPayloadByteBudget = 256

// pushTopic derives a push-service-safe Topic header value (RFC 8030) from
// a project name, so a second attention-enter push for the SAME project
// COLLAPSES a still-pending notification at the push service rather than
// stacking a second one behind it -- the Doze-mode case Mission m-63494286
// names: a phone that's asleep when the first push arrives may not have
// delivered it yet by the time a second one is sent. RFC 8030 requires the
// header stay <=32 bytes of URL-safe ASCII, which an arbitrary project name
// cannot promise (unicode, spaces, length), so this hashes rather than
// sanitizes -- the client-side `tag` the service worker already sets
// (web.go's webServiceWorkerJS) does the human-visible "same project
// replaces" collapsing; this is the service-level sibling that also
// applies to a push still QUEUED, not yet delivered.
func pushTopic(project string) string {
	sum := sha256.Sum256([]byte(project))
	return base64.RawURLEncoding.EncodeToString(sum[:])[:22] // well under 32 bytes, URL-safe alphabet
}

// pushUrgency picks the Web Push Urgency header (RFC 8030, webpush-go's
// Options.Urgency) for a project currently in attention. Mission m-63494286:
// Android's Doze mode defers normal-priority FCM delivery until the next
// maintenance window, while a high-priority message can bypass Doze -- but
// Android silently downgrades a sender who overuses high priority, so it is
// spent ONLY on the top urgency tier (rules.ReasonApprovals, the same
// urgency-100 reason rules.Urgency already ranks highest: a chat/agent tool
// approval that is BLOCKING a turn until the human answers). Every other
// attention reason gets Normal, matching webpush-go's documented default
// weighting -- this never silently claims High for routine attention noise.
func pushUrgency(reason rules.Reason) webpush.Urgency {
	if reason == rules.ReasonApprovals {
		return webpush.UrgencyHigh
	}
	return webpush.UrgencyNormal
}

// pushMayInterrupt applies the `interrupts` preference to Web Push. A push
// always shows a notification on the phone (`silent` can still show a banner
// and iOS may ignore it), so a quiet push does not exist: with the default
// ("approvals") only a pending approval or plan awaiting approval is pushed; `prefs interrupts
// all` restores a push for every attention entry.
func pushMayInterrupt(reason rules.Reason, interruptsAll bool) bool {
	return interruptsAll || reasonMayInterrupt(reason)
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

// Existing entries are never evicted, including stores already over the cap.
const maxPushSubscriptions = 1024

var pushSubscriptionLimitMessage = fmt.Sprintf("push subscription limit reached (%d); remove an unused subscription and retry", maxPushSubscriptions)
var errPushSubscriptionLimit = errors.New(pushSubscriptionLimitMessage)

// Subscribe preserves the legacy boolean API; handlers use the causal error.
func (pm *pushManager) Subscribe(s webpush.Subscription) bool {
	return pm.subscribe(s) == nil
}

func (pm *pushManager) subscribe(s webpush.Subscription) error {
	if s.Endpoint == "" || s.Keys.P256dh == "" || s.Keys.Auth == "" {
		return errors.New("invalid subscription")
	}
	pm.mu.Lock()
	defer pm.mu.Unlock()
	for _, e := range pm.subs {
		if e.Endpoint == s.Endpoint {
			return nil
		}
	}
	if len(pm.subs) >= maxPushSubscriptions {
		return errPushSubscriptionLimit
	}
	pm.subs = append(pm.subs, s)
	pm.saveSubs()
	return nil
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
// push service reports as gone (404/410). Deduped by the caller. `urgency`
// sets the Web Push Urgency header (see pushUrgency's doc comment); every
// push for one project also carries a Topic header (pushTopic) so a pending,
// undelivered push for that project is replaced rather than stacked.
func (pm *pushManager) broadcast(ctx context.Context, project, body string, urgency webpush.Urgency) {
	payload, _ := json.Marshal(buildPushPayload(project, body))
	pm.broadcastRaw(ctx, project, payload, urgency)
}

// broadcastRaw sends an already-marshaled payload. `key` names the collapse
// group (the project for the legacy kinds, "<kind>:<id>" for id-only pushes):
// it feeds the Topic header and the flap-cooldown clock.
func (pm *pushManager) broadcastRaw(ctx context.Context, key string, payload []byte, urgency webpush.Urgency) {
	project := key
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

	var dead []string
	for i := range subs {
		sctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		resp, err := webpush.SendNotificationWithContext(sctx, payload, &subs[i], &webpush.Options{
			Subscriber:      pushSubscriberID,
			Topic:           pushTopic(project),
			TTL:             3600,
			Urgency:         urgency,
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
	// A failed deploy is allowed to interrupt (owner decision 2026-11-04).
	// The first Observe records history so old failures are not pushed.
	deploys := &deployalert.Poller{Channel: deployalert.ChannelPhone}
	ownerSteps := &ownerStepPushPoller{}
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if !pm.hasSubs() {
			continue // nothing to send to; skip the fetch entirely
		}
		// Claimed only while someone is subscribed, so a failure is never
		// consumed with nobody to push it to.
		for _, r := range deploys.Next(time.Now()) {
			pm.broadcast(ctx, r.Project, deployFailedBody(r), webpush.UrgencyHigh)
		}
		// Owner steps push as {kind, id} only (Mission m-5ff993a5): the step
		// text is fetched by the client after it authenticates.
		for _, id := range ownerSteps.Next(inboxOwnerSteps(time.Now())) {
			pm.broadcastIDs(ctx, pushKindOwnerStep, id)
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
			prefs, _ := support.LoadPreferences()
			if !pushMayInterrupt(rules.AttentionReason(p), support.InterruptsAll(prefs.Interrupts)) {
				continue // quiet by owner decision: not pushed (interrupts=approvals)
			}
			if pm.shouldNotify(p.Name, now) {
				pm.broadcast(ctx, p.Name, rules.Suggest(p), pushUrgency(rules.AttentionReason(p)))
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
	if json.Unmarshal(body, &s) != nil {
		webJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid subscription"})
		return
	}
	if err := pm.subscribe(s); err != nil {
		status, message := http.StatusBadRequest, "invalid subscription"
		if errors.Is(err, errPushSubscriptionLimit) {
			status, message = http.StatusConflict, pushSubscriptionLimitMessage
		}
		webJSON(w, status, map[string]string{"error": message})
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
	pm.broadcast(r.Context(), "Commandem", "Test notification -- push is working.", webpush.UrgencyNormal)
	webJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
