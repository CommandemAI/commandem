//go:build !windows

package webverify

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"

	"github.com/CommandemAI/commandem/internal/tempclean"
	"github.com/CommandemAI/commandem/internal/webshot"
)

func inspectChrome(ctx context.Context, chrome, raw, shot string, opts Options) ([]Diagnostic, int, bool, error) {
	profile, err := os.MkdirTemp("", "commandem-browser-verify-")
	if err != nil {
		return nil, 0, false, fmt.Errorf("browser verify: temp profile: %w", err)
	}
	defer os.RemoveAll(profile)

	toChildR, toChildW, err := os.Pipe()
	if err != nil {
		return nil, 0, false, fmt.Errorf("browser verify: open DevTools input: %w", err)
	}
	fromChildR, fromChildW, err := os.Pipe()
	if err != nil {
		_ = toChildR.Close()
		_ = toChildW.Close()
		return nil, 0, false, fmt.Errorf("browser verify: open DevTools output: %w", err)
	}
	defer toChildW.Close()
	defer fromChildR.Close()

	args := webshot.AdaptArgs(chrome, chromeArguments(profile, opts))
	cloneDir := tempclean.CloneDir()
	cloneBefore := tempclean.Snapshot(cloneDir)
	cmd := exec.CommandContext(ctx, chrome, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.ExtraFiles = []*os.File{toChildR, fromChildW} // child fd 3 reads, fd 4 writes
	stderr := &boundedBuffer{limit: 4 << 10}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		return nil, 0, false, fmt.Errorf("browser verify: start Chrome: %w", err)
	}
	_ = toChildR.Close()
	_ = fromChildW.Close()
	defer func() {
		// Chrome fans out helper processes, so signal the whole process
		// group. SIGTERM first lets Chrome remove its code_sign_clone; SIGKILL
		// follows only after the grace period so a hang cannot leave an
		// untracked renderer or network process behind.
		pgid := cmd.Process.Pid
		webshot.Stop(cmd, webshot.StopGrace,
			func() error { return syscall.Kill(-pgid, syscall.SIGTERM) },
			func() error { return syscall.Kill(-pgid, syscall.SIGKILL) })
		_ = syscall.Kill(-pgid, syscall.SIGKILL) // stragglers of the group
		if webshot.MakesCodeSignClone(chrome) {
			tempclean.RemoveNew(cloneDir, cloneBefore)
		}
	}()

	messages := make(chan protocolMessage, 32)
	readErrors := make(chan error, 1)
	go readProtocol(ctx, fromChildR, messages, readErrors)

	var diagnostics []Diagnostic
	omitted := 0
	loaded := make(map[string]bool)
	collect := false
	handle := func(msg protocolMessage) {
		if msg.Method == "Page.lifecycleEvent" {
			var lifecycle struct {
				Name     string `json:"name"`
				LoaderID string `json:"loaderId"`
			}
			if json.Unmarshal(msg.Params, &lifecycle) == nil && lifecycle.Name == "load" {
				loaded[lifecycle.LoaderID] = true
			}
		}
		if !collect {
			return
		}
		if d, ok := diagnosticFromMessage(msg); ok {
			if len(diagnostics) < maxDiagnostics {
				diagnostics = append(diagnostics, d)
			} else {
				omitted++
			}
		}
	}
	client := &protocolClient{ctx: ctx, toChrome: toChildW, messages: messages, errors: readErrors, handle: handle}
	var created struct {
		TargetID string `json:"targetId"`
	}
	if err := client.call("", "Target.createTarget", map[string]any{"url": "about:blank"}, &created); err != nil {
		return nil, 0, false, withChromeLog(err, stderr.String())
	}
	var attached struct {
		SessionID string `json:"sessionId"`
	}
	if err := client.call("", "Target.attachToTarget", map[string]any{"targetId": created.TargetID, "flatten": true}, &attached); err != nil {
		return nil, 0, false, withChromeLog(err, stderr.String())
	}
	for _, method := range []string{"Runtime.enable", "Page.enable"} {
		if err := client.call(attached.SessionID, method, nil, nil); err != nil {
			return nil, 0, false, withChromeLog(err, stderr.String())
		}
	}
	if err := client.call(attached.SessionID, "Page.setLifecycleEventsEnabled", map[string]any{"enabled": true}, nil); err != nil {
		return nil, 0, false, withChromeLog(err, stderr.String())
	}
	w, h := opts.Width, opts.Height
	if w <= 0 {
		w = 1280
	}
	if h <= 0 {
		h = 900
	}
	if err := client.call(attached.SessionID, "Emulation.setDeviceMetricsOverride", map[string]any{
		"width": w, "height": h, "deviceScaleFactor": 1, "mobile": false,
	}, nil); err != nil {
		return nil, 0, false, withChromeLog(err, stderr.String())
	}
	collect = true
	var navigation struct {
		ErrorText string `json:"errorText"`
		LoaderID  string `json:"loaderId"`
	}
	if err := client.call(attached.SessionID, "Page.navigate", map[string]any{"url": raw}, &navigation); err != nil {
		return diagnostics, omitted, false, withChromeLog(err, stderr.String())
	}
	if navigation.ErrorText != "" {
		return diagnostics, omitted, false, fmt.Errorf("browser verify: Chrome navigation failed: %s", clip(navigation.ErrorText, maxDiagnosticLen))
	}
	if navigation.LoaderID == "" {
		return diagnostics, omitted, false, errors.New("browser verify: Chrome navigation returned no document loader")
	}
	if err := waitForLoad(client, navigation.LoaderID, loaded); err != nil {
		return diagnostics, omitted, false, withChromeLog(err, stderr.String())
	}
	settle := opts.Settle
	if settle <= 0 {
		settle = defaultSettle
	}
	if err := collectFor(client, settle); err != nil {
		return diagnostics, omitted, false, withChromeLog(err, stderr.String())
	}
	var content struct {
		Result struct {
			Value bool `json:"value"`
		} `json:"result"`
	}
	const meaningfulExpression = `(() => { const b = document.body; if (!b) return false; if ((b.innerText || '').trim().length > 0) return true; return !!b.querySelector('img,svg,canvas,video,audio,input,button,select,textarea'); })()`
	if err := client.call(attached.SessionID, "Runtime.evaluate", map[string]any{
		"expression": meaningfulExpression, "returnByValue": true,
	}, &content); err != nil {
		return diagnostics, omitted, false, withChromeLog(err, stderr.String())
	}
	meaningful := content.Result.Value
	var capture struct {
		Data string `json:"data"`
	}
	if err := client.call(attached.SessionID, "Page.captureScreenshot", map[string]any{
		"format": "png", "fromSurface": true, "captureBeyondViewport": false,
	}, &capture); err != nil {
		return diagnostics, omitted, meaningful, withChromeLog(err, stderr.String())
	}
	data, err := base64.StdEncoding.DecodeString(capture.Data)
	if err != nil {
		return diagnostics, omitted, meaningful, fmt.Errorf("browser verify: decode screenshot: %w", err)
	}
	if len(data) == 0 || len(data) > maxScreenshotSize || !bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) {
		return diagnostics, omitted, meaningful, fmt.Errorf("browser verify: invalid screenshot payload (%d bytes)", len(data))
	}
	if err := os.WriteFile(shot, data, 0o600); err != nil {
		return diagnostics, omitted, meaningful, fmt.Errorf("browser verify: write screenshot: %w", err)
	}
	return diagnostics, omitted, meaningful, nil
}
