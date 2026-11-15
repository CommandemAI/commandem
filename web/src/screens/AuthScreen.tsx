import React, { useState } from "react";
import { ApiClient, ApiError, pairExchange, storeToken } from "../api/client";
import { ConnectivityDiagnostics } from "../components/ConnectivityDiagnostics";
import { BrandWordmark } from "../components/BrandWordmark";
import { friendlyPairingError, pairedSummary } from "../state/pairing";
import { showToast } from "../state/toast";

/** The pre-token gate. Pairing-code entry is the DEFAULT and primary path
 * (docs/design-web-client.md section 4.2/4.3's whole point: no long token
 * to paste) -- type the short code `commandem pair` prints and this device
 * mints its own revocable token via the same POST /api/pair exchange the
 * magic-link flow (PairScreen) uses. The bearer-token field is kept as the
 * secondary/advanced fallback for the existing static --token-file
 * workflow, which still works unchanged. */
export function AuthScreen(props: { onAuthenticated: (token: string) => void }): React.ReactElement {
  const [mode, setMode] = useState<"code" | "token">("code");
  const [code, setCode] = useState("");
  const [token, setTokenInput] = useState("");
  const [error, setError] = useState("");
  const [checking, setChecking] = useState(false);
  const [showDiagnostics, setShowDiagnostics] = useState(false);

  async function handlePairWithCode() {
    const trimmed = code.trim();
    if (!trimmed) return;
    setChecking(true);
    setError("");
    try {
      const resp = await pairExchange(trimmed);
      storeToken(resp.token);
      showToast(pairedSummary(resp.name, resp.scope));
      props.onAuthenticated(resp.token);
    } catch (err) {
      setError(err instanceof ApiError ? friendlyPairingError(err.message) : "Could not reach the server.");
    } finally {
      setChecking(false);
    }
  }

  async function handleConnect() {
    const trimmed = token.trim();
    if (!trimmed) return;
    setChecking(true);
    setError("");
    try {
      await new ApiClient(trimmed).getStatus();
      storeToken(trimmed);
      props.onAuthenticated(trimmed);
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) {
        setError("Invalid token.");
      } else {
        setError("Could not reach the server.");
      }
    } finally {
      setChecking(false);
    }
  }

  return (
    <div className="auth-screen">
      <h1><BrandWordmark /></h1>
      <div className="auth-toggle" role="tablist" aria-label="Pairing method">
        <button
          type="button"
          role="tab"
          aria-pressed={mode === "code"}
          aria-selected={mode === "code"}
          onClick={() => {
            setMode("code");
            setError("");
          }}
        >
          Pairing code
        </button>
        <button
          type="button"
          role="tab"
          aria-pressed={mode === "token"}
          aria-selected={mode === "token"}
          onClick={() => {
            setMode("token");
            setError("");
          }}
        >
          Bearer token
        </button>
      </div>
      {mode === "code" ? (
        <>
          <p>
            On your Mac, run <strong>commandem pair</strong>, then type the 9-digit code it prints.
          </p>
          <label htmlFor="code-input" className="sr-only">
            Pairing code
          </label>
          <input
            id="code-input"
            type="text"
            inputMode="numeric"
            autoComplete="off"
            placeholder="123456789"
            value={code}
            onChange={(e) => setCode(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter") void handlePairWithCode();
            }}
          />
          <button
            type="button"
            className="auth-submit-btn"
            disabled={checking || !code.trim()}
            onClick={() => void handlePairWithCode()}
          >
            {checking ? "Pairing..." : "Pair"}
          </button>
        </>
      ) : (
        <>
          <p>Enter your bearer token to continue.</p>
          <label htmlFor="token-input" className="sr-only">
            Bearer token
          </label>
          <input
            id="token-input"
            type="password"
            placeholder="Bearer token"
            autoComplete="off"
            value={token}
            onChange={(e) => setTokenInput(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter") void handleConnect();
            }}
          />
          <button
            type="button"
            className="auth-submit-btn"
            disabled={checking || !token.trim()}
            onClick={() => void handleConnect()}
          >
            {checking ? "Connecting..." : "Connect"}
          </button>
        </>
      )}
      <div className="auth-error" role="alert">
        {error}
      </div>
      {error && (
        <button type="button" className="back-btn" onClick={() => setShowDiagnostics((v) => !v)}>
          {showDiagnostics ? "Hide connection check" : "Connection check"}
        </button>
      )}
      {error && showDiagnostics && <ConnectivityDiagnostics />}
    </div>
  );
}
