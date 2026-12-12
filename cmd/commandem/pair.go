package main

// `commandem pair` -- scan-to-pair a phone/tablet with the web surface.
// Prints an ANSI QR encoding commandem://pair?u=<url>&c=<code>; the iOS app
// scans it (the commandem:// scheme is registered) and POSTs /api/pair. The
// code is one-time + 5-minute TTL (bumped from 2 min 2026-10-13: a 2-minute
// window expired mid-pairing often enough that the owner asked for more
// headroom); see devices.go for the model. Manual fallback: the URL +
// 9-digit code are printed under the QR.
//
// --web (docs/design-web-client.md section 4.2) encodes an https:// URL
// instead: a plain browser can't register a custom commandem:// scheme, and
// a browser tab also can't scan a QR shown on its own screen, so a SECOND
// device's camera (any camera app, not just the Commandem iOS app) scans
// `<url>/pair?c=<code>` and opens it directly. That path is served
// unauthenticated (webPublicAsset) like "/" -- it's the same embedded SPA
// shell, which reads `?c=` client-side (web/src/state/pairing.ts) and
// performs the exact same /api/pair exchange this package's devices.go
// already validates (single-use, 5-minute TTL, 3-strike voided,
// rate-limited). No new server credential or exchange path is added; --web
// only changes which STRING the QR encodes.
//
// Re-arming (a second `commandem pair`, or the menubar's auto-refresh below)
// supersedes any still-unused code outright: armPairingWithPreflight always
// overwrites pairing.json wholesale (devices.go), so the prior code's hash is
// gone and its failure counter cannot carry forward. No separate
// invalidation step is needed and none of pairing's checks are weakened by
// re-arming often.
//
// Transport (owner decision 2026-11-24; the pairing transport note (internal)): the URL a
// device is handed is https:// by default, and when the server at that URL
// presents this Mac's own certificate the payload also carries its public-key
// fingerprint as `pin=sha256/<base64url>`. The device pins that key instead
// of trusting a certificate authority. The parameter is additive: a client
// that does not know it ignores it. `--http` hands out an http:// URL on the
// Mac's literal Tailscale address, the only plain path server and phone accept.
//
//	commandem pair [--name iPhone] [--url https://mac.tailnet.ts.net:7375]
//	commandem pair --http                     # plain HTTP, Tailscale only
//	commandem pair --web                      # https:// QR for any browser
//	commandem pair --list
//	commandem pair --revoke <name>

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strings"
	"time"

	qrcode "github.com/skip2/go-qrcode"
	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/tlscert"
	"github.com/CommandemAI/commandem/internal/webtransport"
)

// pairingCodeTTL is how long an armed pairing code stays valid before
// devices.go's consumePairing() treats it as expired. The menubar's
// countdown/auto-refresh policy (PairingCountdown.swift) reads ttl_seconds
// from --json rather than hardcoding this value, so a future change here
// doesn't need a matching Swift edit.
const pairingCodeTTL = 5 * time.Minute

// pairGOOS is the platform pair judges; a test replaces it.
var pairGOOS = runtime.GOOS

func cmdPair(cmd *cobra.Command, _ []string) int {
	list, _ := cmd.Flags().GetBool("list")
	revoke, _ := cmd.Flags().GetString("revoke")
	name, _ := cmd.Flags().GetString("name")
	serverURL, _ := cmd.Flags().GetString("url")
	jsonOut, _ := cmd.Flags().GetBool("json")
	showURL, _ := cmd.Flags().GetBool("show-url")
	scope, _ := cmd.Flags().GetString("scope")
	web, _ := cmd.Flags().GetBool("web")
	plainHTTP, _ := cmd.Flags().GetBool("http")
	loopbackOnly, _ := cmd.Flags().GetBool("loopback-only")

	if list {
		return pairList(jsonOut)
	}
	if revoke != "" {
		return pairRevoke(revoke)
	}

	// Mission 803: new pairings default to READ (least-surprise going
	// forward -- a freshly scanned device should not silently get dispatch
	// power unless asked for). An ALREADY-paired device is unaffected by
	// this default; see Device.Scope's doc comment in devices.go for why an
	// existing device keeps whatever power it had before this flag existed.
	scope = strings.ToLower(strings.TrimSpace(scope))
	if scope == "" {
		scope = deviceScopeRead
	}
	if !validDeviceScope(scope) {
		fmt.Fprintf(os.Stderr, "commandem: --scope must be %q or %q (got %q)\n", deviceScopeRead, deviceScopeDispatch, scope)
		return 2
	}

	if serverURL == "" {
		serverURL = strings.TrimSpace(os.Getenv("COMMANDEM_NODE_PUBLIC_URL"))
	}
	// A Linux host with no Tailscale name is a node: the fallback below would
	// advertise <hostname>.local, which under Docker is the container's id.
	if serverURL == "" && pairGOOS == "linux" && webTailscaleDNSName() == "" {
		fmt.Fprintln(os.Stderr, "commandem: pair needs --url on a node with no Tailscale name (for example --url https://<address>:7375), "+
			"or set COMMANDEM_NODE_PUBLIC_URL. The default <hostname>.local does not resolve from a phone.")
		return 2
	}
	if serverURL == "" {
		scheme := "https"
		if plainHTTP {
			scheme = "http"
		}
		serverURL = detectWebURLScheme(scheme)
	}

	if loopbackOnly {
		base, err := url.Parse(serverURL)
		if err != nil || !net.ParseIP(base.Hostname()).IsLoopback() {
			fmt.Fprintln(os.Stderr, "commandem: --loopback-only requires --url with a literal loopback IP")
			return 2
		}
	}

	// --show-url just reports the URL a phone should dial (Tailscale MagicDNS
	// else <hostname>.local:7375) and exits WITHOUT arming a pairing code. It
	// is the reuse seam for a GUI supervisor that advertises the bound address
	// before pairing -- one derivation (detectWebURL), no Swift-side reinvention.
	if showURL {
		fmt.Println(serverURL)
		return 0
	}
	code, proof, err := armPairingForSource(name, pairingCodeTTL, scope, loopbackOnly)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: arm pairing: %v\n", err)
		return 1
	}
	pin, err := verifyPairingServerPin(serverURL, proof)
	if err != nil {
		clearPairingPreflight(proof)
		fmt.Fprintf(os.Stderr, "commandem: cannot issue pairing code: %v\n", err)
		return 1
	}
	payload := pairingPayload(serverURL, code, pin, web)

	// --json: a GUI renders its OWN crisp QR from the payload (the Mac pairing
	// panel), so emit the fields instead of the ANSI QR. The code is already
	// armed (single-use, TTL below); the object is the whole contract.
	if jsonOut {
		out := map[string]any{
			"schema_version": 1,
			"url":            serverURL,
			"code":           code,
			"payload":        payload,
			"expires_at":     time.Now().Add(pairingCodeTTL).UTC().Format(time.RFC3339),
			"ttl_seconds":    int(pairingCodeTTL.Seconds()),
			"scope":          scope,
			"web":            web,
		}
		// Additive: present only when the device must pin (see pairingPayload).
		if pin != "" {
			out["pin"] = pin
		}
		b, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(b))
		return 0
	}

	q, err := qrcode.New(payload, qrcode.Medium)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: qr: %v\n", err)
		return 1
	}
	fmt.Println(renderANSIQR(q.Bitmap()))
	if web {
		fmt.Printf("Scan with any phone camera -- it opens the Commandem web client (valid 5 minutes, single use).\n")
	} else {
		fmt.Printf("Scan with the Commandem iOS app (valid 5 minutes, single use).\n")
	}
	fmt.Printf("Manual entry:\n  URL:  %s\n  Code: %s\n  Scope: %s\n", serverURL, code, scope)
	if pin != "" {
		fmt.Printf("  Pin:  %s\n", pin)
	}
	if strings.HasPrefix(serverURL, "http://") {
		fmt.Printf("\nThis is a plain HTTP address. It works only over Tailscale, by Tailscale address (100.x.y.z), or on this Mac.\n")
	}
	fmt.Printf("\nThe server must be running (`commandem web --token-file ... [--allow-dispatch]`).\n")
	fmt.Printf("Manage devices: `commandem pair --list`, `commandem pair --revoke <name>`.\n")
	return 0
}

// pairingPayload is the string a QR encodes. The app form is
// commandem://pair?u=<url>&c=<code>[&pin=sha256/<base64url>] and the web form
// is <url>/pair?c=<code>[&pin=sha256/<base64url>]; neither value is
// percent-encoded (the pin's alphabet needs none). pin is set exactly when
// the URL is https:// and the server there presents this Mac's own
// certificate: a client that sees it must refuse any other key, and a client
// that does not see it uses ordinary certificate trust (https://) or the
// Tailscale-only plain path (http://).
func pairingPayload(url, code, pin string, web bool) string {
	payload := fmt.Sprintf("commandem://pair?u=%s&c=%s", url, code)
	if web {
		payload = fmt.Sprintf("%s/pair?c=%s", strings.TrimRight(url, "/"), code)
	}
	if pin != "" {
		payload += "&pin=" + pin
	}
	return payload
}

func verifyPairingServer(rawURL, proof string) error {
	_, err := verifyPairingServerPin(rawURL, proof)
	return err
}

// verifyPairingServerPin proves the server at rawURL is this Commandem (the
// preflight proof) and returns the certificate pin the device must use, or ""
// when there is nothing to pin.
func verifyPairingServerPin(rawURL, proof string) (string, error) {
	pin, err := verifyPairingServerPinAt(rawURL, proof)
	var unreachable *pairUnreachableError
	if !errors.As(err, &unreachable) {
		return pin, err
	}
	// The advertised name did not answer. Ask the local listener, so the
	// error says whether the server is down or the name does not resolve.
	if base, perr := url.Parse(strings.TrimSpace(rawURL)); perr == nil && !isLoopbackHost(base.Hostname()) {
		loop := *base
		loop.Host = net.JoinHostPort("127.0.0.1", base.Port())
		if _, lerr := verifyPairingServerPinAt(loop.String(), proof); lerr == nil {
			return "", fmt.Errorf("the phone server is running, but %s doesn't resolve on this network; check this Mac's Bonjour name (System Settings > General > Sharing > Local hostname) or pair over Tailscale", base.Host)
		}
	}
	return pin, err
}

// pairUnreachableError means nothing answered at the address.
type pairUnreachableError struct{ host string }

func (e *pairUnreachableError) Error() string {
	return fmt.Sprintf("pairing server at %s is unreachable; start Commandem's phone server and try again", e.host)
}

func isLoopbackHost(h string) bool {
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func verifyPairingServerPinAt(rawURL, proof string) (string, error) {
	base, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || base.Host == "" || (base.Scheme != "http" && base.Scheme != "https") {
		return "", fmt.Errorf("invalid server URL %q", rawURL)
	}
	if base.Scheme == "https" {
		if client, pin := pairingHTTPClient(); client != nil {
			err := pairingPreflight(client, base, proof)
			if !errors.Is(err, tlscert.ErrPinMismatch) {
				if err != nil {
					pin = ""
				}
				return pin, err
			}
			// The URL presents a different certificate: a Tailscale serve
			// front or a reverse proxy. Check it with ordinary trust and
			// hand out no pin.
		}
		return "", pairingPreflight(pairSystemClient, base, proof)
	}
	return "", pairingPreflight(http.DefaultClient, base, proof)
}

func pairingPreflight(client *http.Client, base *url.URL, proof string) error {
	endpoint := *base
	endpoint.Path = "/api/pair/preflight"
	endpoint.RawQuery = ""
	endpoint.Fragment = ""
	body, _ := json.Marshal(map[string]string{"proof": proof})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if errors.Is(err, tlscert.ErrPinMismatch) {
		return err
	}
	if err != nil {
		return &pairUnreachableError{host: base.Host}
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNoContent {
		return nil
	}
	if resp.StatusCode == http.StatusConflict {
		return fmt.Errorf("the server at %s uses different Commandem state; another service may own this address", base.Host)
	}
	return fmt.Errorf("the service at %s is not this Commandem pairing server (HTTP %d); stop the conflicting or outdated service and restart phone access",
		base.Host, resp.StatusCode)
}

func pairList(jsonOut bool) int {
	ds, err := loadDevices()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	// Best-effort merge: last_seen lives in device_lastseen.json, not
	// devices.json (see devices.go), so a missing/corrupt last-seen file just
	// means every device shows as never-seen rather than failing the list.
	ls, _ := loadLastSeen()
	lastSeenFor := func(d Device) time.Time {
		if ls != nil {
			if t, ok := ls.Seen[d.Name]; ok {
				return t
			}
		}
		return d.LastSeen // back-compat with any pre-2026-10-13 entry
	}
	if jsonOut {
		// The Mac pairing panel renders the device list; never leak the token
		// hash (device identity is name + timestamps + scope).
		type dev struct {
			Name     string `json:"name"`
			Created  string `json:"created"`
			LastSeen string `json:"last_seen,omitempty"`
			Scope    string `json:"scope"`
		}
		out := struct {
			SchemaVersion int   `json:"schema_version"`
			Devices       []dev `json:"devices"`
		}{SchemaVersion: 1, Devices: []dev{}}
		for _, d := range ds.Devices {
			e := dev{Name: d.Name, Created: d.Created.UTC().Format(time.RFC3339), Scope: deviceEffectiveScope(d.Scope)}
			if seen := lastSeenFor(d); !seen.IsZero() {
				e.LastSeen = seen.UTC().Format(time.RFC3339)
			}
			out.Devices = append(out.Devices, e)
		}
		b, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(b))
		return 0
	}
	if len(ds.Devices) == 0 {
		fmt.Println("No paired devices. Run `commandem pair` to pair one.")
		return 0
	}
	fmt.Printf("%-20s %-20s %-10s %s\n", "name", "created", "scope", "last seen")
	for _, d := range ds.Devices {
		last := "never"
		if seen := lastSeenFor(d); !seen.IsZero() {
			last = seen.Local().Format("2006-01-02 15:04")
		}
		fmt.Printf("%-20s %-20s %-10s %s\n", d.Name, d.Created.Local().Format("2006-01-02 15:04"), deviceEffectiveScope(d.Scope), last)
	}
	return 0
}

func pairRevoke(name string) int {
	ds, err := loadDevices()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	kept := ds.Devices[:0]
	found := false
	for _, d := range ds.Devices {
		if d.Name == name {
			found = true
			continue
		}
		kept = append(kept, d)
	}
	if !found {
		fmt.Fprintf(os.Stderr, "commandem: no paired device named %q (see `commandem pair --list`).\n", name)
		return 1
	}
	ds.Devices = kept
	if err := saveDevices(ds); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	fmt.Printf("commandem: revoked %q. The running web server picks this up on its next request.\n", name)
	return 0
}

// detectWebURL best-efforts the URL a phone should dial: the machine's
// Tailscale MagicDNS name if the tailscale CLI is present (the normal
// deployment), else the LAN hostname. Port is the web default. HTTPS is the
// default scheme; "http" is the Tailscale-only bridge (`pair --http`).
func detectWebURL() string { return detectWebURLScheme("https") }

func detectWebURLScheme(scheme string) string {
	// Plain HTTP is dialed by literal Tailscale address, never by name: the
	// phone refuses http:// to any name (a name can resolve anywhere), and
	// the server serves plain HTTP only on that address.
	if scheme == "http" {
		if ifs, err := webInterfaceLister(); err == nil {
			addrs := webtransport.TailscaleAddrs(ifs)
			for _, a := range addrs {
				if a.Is4() {
					return "http://" + a.String() + ":7375"
				}
			}
			if len(addrs) > 0 {
				return "http://[" + addrs[0].String() + "]:7375"
			}
		}
	}
	if d := webTailscaleDNSName(); d != "" {
		return scheme + "://" + d + ":7375"
	}
	return scheme + "://" + localWebHostname() + ":7375"
}

// renderANSIQR draws the QR bitmap with half-height block characters (two
// module rows per text line), the compact terminal QR style.
func renderANSIQR(bm [][]bool) string {
	var b strings.Builder
	for y := 0; y < len(bm); y += 2 {
		for x := 0; x < len(bm[y]); x++ {
			top := bm[y][x]
			bot := y+1 < len(bm) && bm[y+1][x]
			switch {
			case top && bot:
				b.WriteRune('█')
			case top:
				b.WriteRune('▀')
			case bot:
				b.WriteRune('▄')
			default:
				b.WriteRune(' ')
			}
		}
		b.WriteByte('\n')
	}
	return b.String()
}
