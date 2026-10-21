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
//	commandem pair [--name iPhone] [--url https://mac.tailnet.ts.net:7375]
//	commandem pair --web                      # https:// QR for any browser
//	commandem pair --list
//	commandem pair --revoke <name>

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"time"

	qrcode "github.com/skip2/go-qrcode"
	"github.com/spf13/cobra"
)

// pairingCodeTTL is how long an armed pairing code stays valid before
// devices.go's consumePairing() treats it as expired. The menubar's
// countdown/auto-refresh policy (PairingCountdown.swift) reads ttl_seconds
// from --json rather than hardcoding this value, so a future change here
// doesn't need a matching Swift edit.
const pairingCodeTTL = 5 * time.Minute

func cmdPair(cmd *cobra.Command, _ []string) int {
	list, _ := cmd.Flags().GetBool("list")
	revoke, _ := cmd.Flags().GetString("revoke")
	name, _ := cmd.Flags().GetString("name")
	url, _ := cmd.Flags().GetString("url")
	jsonOut, _ := cmd.Flags().GetBool("json")
	showURL, _ := cmd.Flags().GetBool("show-url")
	scope, _ := cmd.Flags().GetString("scope")
	web, _ := cmd.Flags().GetBool("web")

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

	if url == "" {
		url = detectWebURL()
	}

	// --show-url just reports the URL a phone should dial (Tailscale MagicDNS
	// else <hostname>.local:7375) and exits WITHOUT arming a pairing code. It
	// is the reuse seam for a GUI supervisor that advertises the bound address
	// before pairing -- one derivation (detectWebURL), no Swift-side reinvention.
	if showURL {
		fmt.Println(url)
		return 0
	}
	code, proof, err := armPairingWithPreflight(name, pairingCodeTTL, scope)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: arm pairing: %v\n", err)
		return 1
	}
	if err := verifyPairingServer(url, proof); err != nil {
		clearPairingPreflight(proof)
		fmt.Fprintf(os.Stderr, "commandem: cannot issue pairing code: %v\n", err)
		return 1
	}
	payload := fmt.Sprintf("commandem://pair?u=%s&c=%s", url, code)
	if web {
		payload = fmt.Sprintf("%s/pair?c=%s", strings.TrimRight(url, "/"), code)
	}

	// --json: a GUI renders its OWN crisp QR from the payload (the Mac pairing
	// panel), so emit the fields instead of the ANSI QR. The code is already
	// armed (single-use, TTL below); the object is the whole contract.
	if jsonOut {
		out := map[string]any{
			"schema_version": 1,
			"url":            url,
			"code":           code,
			"payload":        payload,
			"expires_at":     time.Now().Add(pairingCodeTTL).UTC().Format(time.RFC3339),
			"ttl_seconds":    int(pairingCodeTTL.Seconds()),
			"scope":          scope,
			"web":            web,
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
	fmt.Printf("Manual entry:\n  URL:  %s\n  Code: %s\n  Scope: %s\n", url, code, scope)
	fmt.Printf("\nThe server must be running (`commandem web --token-file ... [--allow-dispatch]`).\n")
	fmt.Printf("Manage devices: `commandem pair --list`, `commandem pair --revoke <name>`.\n")
	return 0
}

func verifyPairingServer(rawURL, proof string) error {
	base, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || base.Host == "" || (base.Scheme != "http" && base.Scheme != "https") {
		return fmt.Errorf("invalid server URL %q", rawURL)
	}
	endpoint := *base
	endpoint.Path = "/api/pair/preflight"
	endpoint.RawQuery = ""
	endpoint.Fragment = ""
	body, _ := json.Marshal(map[string]string{"proof": proof})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("pairing server at %s is unreachable; start Commandem's phone server and try again", base.Host)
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
// deployment), else the LAN hostname. Port is the web default.
func detectWebURL() string {
	if out, err := exec.Command("tailscale", "status", "--json").Output(); err == nil {
		var st struct {
			Self struct {
				DNSName string `json:"DNSName"`
			} `json:"Self"`
		}
		if json.Unmarshal(out, &st) == nil {
			if d := strings.TrimSuffix(st.Self.DNSName, "."); d != "" {
				return "http://" + d + ":7375"
			}
		}
	}
	host, err := os.Hostname()
	if err != nil || host == "" {
		host = "localhost"
	}
	if !strings.HasSuffix(host, ".local") && !strings.Contains(host, ".") {
		host += ".local"
	}
	return "http://" + host + ":7375"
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
