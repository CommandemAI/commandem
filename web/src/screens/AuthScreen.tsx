import React, { useState } from "react";
import { ApiClient, ApiError, storeToken } from "../api/client";

export function AuthScreen(props: { onAuthenticated: (token: string) => void }): React.ReactElement {
  const [token, setToken] = useState("");
  const [error, setError] = useState("");
  const [checking, setChecking] = useState(false);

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
      <h1>Commandem</h1>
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
        onChange={(e) => setToken(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter") void handleConnect();
        }}
      />
      <button type="button" disabled={checking} onClick={() => void handleConnect()}>
        {checking ? "Connecting..." : "Connect"}
      </button>
      <div className="auth-error" role="alert">
        {error}
      </div>
    </div>
  );
}
