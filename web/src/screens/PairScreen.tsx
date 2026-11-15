import React, { useEffect, useState } from "react";
import { ApiError, pairExchange, storeToken } from "../api/client";
import { ConnectivityDiagnostics } from "../components/ConnectivityDiagnostics";
import { BrandWordmark } from "../components/BrandWordmark";
import { clearPairingLocation, friendlyPairingError, pairedSummary } from "../state/pairing";
import { showToast } from "../state/toast";

/** Full-screen "exchanging your pairing code" step -- the automatic half of
 * the web-native pairing flow (docs/design-web-client.md section 4.2).
 * Reached by opening the https:// URL `commandem pair --web`'s QR encodes
 * (`<server>/pair?c=<code>`): the one-time code IS the credential, so this
 * runs the SAME exchange AuthScreen's manual code-entry fallback uses --
 * triggered automatically on load instead of by a typed code.
 *
 * `code` is captured ONCE by the caller (App reads `location.search`
 * exactly once, before any navigation can change it), so this component
 * never re-reads the URL itself and the effect below runs exactly once per
 * mount -- re-running it would re-spend a code that's single-use server-side. */
export function PairScreen(props: {
  code: string;
  onPaired: (token: string) => void;
  onDismiss: () => void;
}): React.ReactElement {
  const { code, onPaired, onDismiss } = props;
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    pairExchange(code)
      .then((resp) => {
        if (cancelled) return;
        storeToken(resp.token);
        clearPairingLocation();
        showToast(pairedSummary(resp.name, resp.scope));
        onPaired(resp.token);
      })
      .catch((err: unknown) => {
        if (cancelled) return;
        clearPairingLocation();
        setError(err instanceof ApiError ? friendlyPairingError(err.message) : "Could not reach the server.");
      });
    return () => {
      cancelled = true;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps -- `code` is a
    // one-shot value by contract (see the doc comment above); this must
    // run exactly once regardless of parent re-renders.
  }, []);

  if (error) {
    return (
      <div className="auth-screen">
        <h1><BrandWordmark /></h1>
        <p role="alert" className="auth-error-message">
          {error}
        </p>
        <button type="button" className="auth-submit-btn" onClick={onDismiss}>
          Try again
        </button>
        <ConnectivityDiagnostics />
      </div>
    );
  }

  return (
    <div className="auth-screen">
      <h1><BrandWordmark /></h1>
      <p role="status">Pairing this device...</p>
    </div>
  );
}
