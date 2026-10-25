import { useEffect, useRef, useState } from "react";
import { Button, Spinner, TextField } from "@radix-ui/themes";
import {
  BrainCircuit,
  ArrowUpRight,
  ShieldCheck,
  Boxes,
  GitBranch,
} from "lucide-react";
import { ThemeToggle, type Appearance } from "./Appearance";
import { APIError, request, type Status } from "../api";

const features = [
  {
    icon: Boxes,
    title: "Live inventory",
    text: "Nodes, workloads, and events in one place.",
  },
  {
    icon: GitBranch,
    title: "Resource topology",
    text: "Follow the relationships behind your applications.",
  },
  {
    icon: ShieldCheck,
    title: "Read-only access",
    text: "Inspect your cluster without changing its state.",
  },
];
export function Login({
  onConnect,
  message = "",
  appearance,
  onToggle,
}: {
  onConnect: (token: string, status: Status) => void;
  message?: string;
  appearance: Appearance;
  onToggle: () => void;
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
      <div className="login-topbar">
        <a href="/" className="login-brand">
          <span className="brand-mark">
            <BrainCircuit size={22} />
          </span>
          Cluster Brain
        </a>
        <ThemeToggle appearance={appearance} onToggle={onToggle} />
      </div>
      <div className="login-shell">
        <section className="login-intro">
          <span className="eyebrow">Kubernetes operations</span>
          <h1>Cluster Brain</h1>
          <p className="login-lead">A clearer view of your cluster.</p>
          <p>
            Explore resources, trace relationships, and investigate issues with
            evidence from Kubernetes.
          </p>
          <div className="login-features">
            {features.map(({ icon: Icon, title, text }) => (
              <div key={title}>
                <span>
                  <Icon size={20} />
                </span>
                <div>
                  <strong>{title}</strong>
                  <p>{text}</p>
                </div>
              </div>
            ))}
          </div>
        </section>
        <div className="login-card">
          <span className="login-card-icon">
            <ShieldCheck size={24} />
          </span>
          <h2>Connect to your cluster</h2>
          <p>
            Enter the operator token for this installation. Access is verified
            before the workspace opens.
          </p>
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
            <ShieldCheck size={15} /> Your token is stored in memory for this
            tab.
          </small>
        </div>
      </div>
      <div className="login-footer">
        Self-hosted · Open source · Kubernetes native
      </div>
    </div>
  );
}
