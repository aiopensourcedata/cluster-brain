import { useEffect, useRef, useState } from "react";
import { Button, Spinner, TextField } from "@radix-ui/themes";
import { BrainCircuit, ArrowUpRight, ShieldCheck } from "lucide-react";
import { APIError, request, type Status } from "../api";

export function Login({
  onConnect,
  message = "",
}: {
  onConnect: (token: string, status: Status) => void;
  message?: string;
}) {
  const [draft, setDraft] = useState(""),
    [error, setError] = useState(message),
    [busy, setBusy] = useState(false),
    [invalid, setInvalid] = useState(false);
  const pending = useRef<AbortController | undefined>(undefined);
  useEffect(() => () => pending.current?.abort(), []);
  async function connect() {
    const candidate = draft.trim();
    if (!candidate || busy) return;
    const controller = new AbortController();
    pending.current = controller;
    const timeout = setTimeout(() => controller.abort(), 10000);
    setBusy(true);
    setError("");
    setInvalid(false);
    try {
      const status = await request<Status>(
        "status",
        candidate,
        controller.signal,
      );
      if (
        typeof status.version !== "string" ||
        typeof status.synced !== "boolean"
      )
        throw new Error("Invalid server response");
      if (!controller.signal.aborted) {
        setDraft("");
        onConnect(candidate, status);
      }
    } catch (e) {
      if (e instanceof APIError && (e.status === 401 || e.status === 403)) {
        setError("Invalid access token. Check your token and try again.");
        setInvalid(true);
        setDraft("");
      } else {
        setError(
          "Could not verify access. Check the server connection and try again.",
        );
      }
    } finally {
      clearTimeout(timeout);
      setBusy(false);
    }
  }
  return (
    <div className="login">
      <div className="login-card">
        <div className="brand-mark">
          <BrainCircuit size={32} />
        </div>
        <h1>Cluster Brain</h1>
        <p>Sign in to inspect your Kubernetes cluster.</p>
        <form
          onSubmit={(e) => {
            e.preventDefault();
            void connect();
          }}
          aria-busy={busy}
        >
          <label htmlFor="token">Operator access token</label>
          <TextField.Root
            id="token"
            size="3"
            type="password"
            autoComplete="off"
            value={draft}
            disabled={busy}
            onChange={(e) => {
              setDraft(e.target.value);
              setInvalid(false);
            }}
            required
            aria-invalid={invalid}
            aria-describedby={error ? "login-error" : "login-privacy"}
          />
          {error && (
            <p className="form-error" id="login-error" role="alert">
              {error}
            </p>
          )}
          <Button size="3" type="submit" disabled={busy || !draft.trim()}>
            {busy ? (
              <>
                <Spinner /> Verifying access…
              </>
            ) : (
              <>
                Connect to cluster <ArrowUpRight size={16} />
              </>
            )}
          </Button>
        </form>
        <small id="login-privacy">
          <ShieldCheck size={15} /> Your token is stored in memory for this tab.
        </small>
      </div>
    </div>
  );
}
