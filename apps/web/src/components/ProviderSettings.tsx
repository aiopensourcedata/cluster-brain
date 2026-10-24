import { useEffect, useState } from "react";
import { Badge, Button, Checkbox, Select, TextField } from "@radix-ui/themes";
import { request, type AIConfig } from "../api";

export function ProviderSettings({ token }: { token: string }) {
  const [config, setConfig] = useState<AIConfig>(),
    [enabled, setEnabled] = useState(false),
    [endpoint, setEndpoint] = useState(""),
    [model, setModel] = useState(""),
    [contextTokens, setContextTokens] = useState(4096),
    [key, setKey] = useState(""),
    [models, setModels] = useState<string[]>([]),
    [error, setError] = useState(""),
    [message, setMessage] = useState(""),
    [busy, setBusy] = useState(false);
  useEffect(() => {
    const c = new AbortController();
    request<AIConfig>("ai/config", token, c.signal)
      .then((cfg) => {
        setConfig(cfg);
        setEnabled(cfg.enabled);
        setEndpoint(cfg.endpoint);
        setModel(cfg.model);
        setContextTokens(cfg.contextTokens || 4096);
      })
      .catch((e) => {
        if (!c.signal.aborted) setError((e as Error).message);
      });
    return () => c.abort();
  }, [token]);
  async function save() {
    setBusy(true);
    setError("");
    setMessage("");
    try {
      const cfg = await request<AIConfig>("ai/config", token, undefined, {
        enabled,
        provider: "ollama",
        endpoint,
        model,
        apiKey: key,
        contextTokens,
      });
      setConfig(cfg);
      setKey("");
      setMessage(
        "Configuration saved for this process. Use deployment configuration to preserve it across restarts.",
      );
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  async function loadModels() {
    setBusy(true);
    setError("");
    try {
      const result = await request<{ items: string[] }>("ai/models", token);
      setModels(result.items);
      setMessage(
        result.items.length
          ? "Installed models loaded from the saved endpoint."
          : "No installed models returned. Cluster Brain never downloads models automatically.",
      );
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  return (
    <article className="panel setting provider-settings">
      <div className="panel-title">
        <h2>AI provider</h2>
        <Badge color={config?.enabled ? "teal" : "gray"}>
          {config?.enabled ? "Configured" : "AI disabled"}
        </Badge>
      </div>
      <p className="muted">
        Ollama runs inference through your selected server. Cluster data is
        shared only after explicit consent for each investigation. The endpoint
        may route data elsewhere; choose a server you trust.
      </p>
      {error && (
        <p className="form-error" role="alert">
          {error}
        </p>
      )}
      {message && (
        <p className="form-message" role="status">
          {message}
        </p>
      )}
      {config && !config.available && (
        <p>AI is disabled by installation policy.</p>
      )}
      <form
        onSubmit={(e) => {
          e.preventDefault();
          void save();
        }}
      >
        <label className="check-label">
          <Checkbox
            checked={enabled}
            disabled={!config?.available || busy}
            onCheckedChange={(v) => setEnabled(v === true)}
          />{" "}
          Enable AI investigations
        </label>
        <label htmlFor="provider-endpoint">Approved API endpoint</label>
        <Select.Root
          value={endpoint}
          disabled={!config?.available || busy}
          onValueChange={(v) => {
            setEndpoint(v);
            setModels([]);
            setKey("");
          }}
        >
          <Select.Trigger
            id="provider-endpoint"
            aria-label="Approved API endpoint"
          />
          <Select.Content>
            {config?.allowedEndpoints.map((origin) => (
              <Select.Item key={origin} value={origin}>
                {origin}
              </Select.Item>
            ))}
          </Select.Content>
        </Select.Root>
        <small>
          Endpoints are set with CB_AI_ALLOWED_ENDPOINTS. Use the Ollama API,
          normally port 11434.
        </small>
        <label htmlFor="provider-model">Model</label>
        <TextField.Root
          id="provider-model"
          value={model}
          disabled={!config?.available || busy}
          placeholder="e.g. gemma3:1b"
          onChange={(e) => setModel(e.target.value)}
        />
        {models.length > 0 && (
          <Select.Root
            value={models.includes(model) ? model : undefined}
            onValueChange={setModel}
          >
            <Select.Trigger
              aria-label="Installed models"
              placeholder="Choose an installed model"
            />
            <Select.Content>
              {models.map((m) => (
                <Select.Item key={m} value={m}>
                  {m}
                </Select.Item>
              ))}
            </Select.Content>
          </Select.Root>
        )}
        <label htmlFor="provider-context">Model context window</label>
        <Select.Root
          value={String(contextTokens)}
          disabled={!config?.available || busy}
          onValueChange={(v) => setContextTokens(Number(v))}
        >
          <Select.Trigger
            id="provider-context"
            aria-label="Model context window"
          />
          <Select.Content>
            {[2048, 4096, 8192, 16384].map((n) => (
              <Select.Item key={n} value={String(n)}>
                {n} tokens
              </Select.Item>
            ))}
          </Select.Content>
        </Select.Root>
        <small>
          Larger windows use more memory and can increase model latency.
          Evidence/history are bounded to fit the selected budget.
        </small>
        <label htmlFor="provider-key">API credential (optional)</label>
        <TextField.Root
          id="provider-key"
          type="password"
          autoComplete="off"
          disabled={!config?.available || busy}
          value={key}
          onChange={(e) => setKey(e.target.value)}
          placeholder={
            config?.credentialConfigured
              ? "Credential stored; leave blank to preserve"
              : "Local Ollama normally requires no key"
          }
        />
        <small>
          Kept server-side and never returned by the API. Disabling AI erases
          the in-memory key.
        </small>
        <div className="form-actions">
          <Button type="submit" disabled={!config?.available || busy}>
            Save configuration
          </Button>
          <Button
            type="button"
            variant="soft"
            disabled={!config?.available || busy}
            onClick={() => void loadModels()}
          >
            Check saved connection / models
          </Button>
        </div>
      </form>
    </article>
  );
}
