import { useEffect, useState } from "react";
import { Badge, Button, Checkbox, Select, TextField } from "@radix-ui/themes";
import { request, type AIModel, type AIConfig } from "../api";

export function ProviderSettings({ token }: { token: string }) {
  const [config, setConfig] = useState<AIConfig>(),
    [provider, setProvider] = useState("ollama"),
    [allowPaidModels, setAllowPaidModels] = useState(false),
    [enabled, setEnabled] = useState(false),
    [endpoint, setEndpoint] = useState(""),
    [model, setModel] = useState(""),
    [contextTokens, setContextTokens] = useState(4096),
    [key, setKey] = useState(""),
    [models, setModels] = useState<AIModel[]>([]),
    [error, setError] = useState(""),
    [message, setMessage] = useState(""),
    [busy, setBusy] = useState(false);
  useEffect(() => {
    const c = new AbortController();
    request<AIConfig>("ai/config", token, c.signal)
      .then((cfg) => {
        setConfig(cfg);
        setEnabled(cfg.enabled);
        setProvider(cfg.provider);
        setAllowPaidModels(cfg.allowPaidModels || false);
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
        provider,
        allowPaidModels,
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
      const result = await request<{ items: string[]; models: AIModel[] }>(
        `ai/models?provider=${provider}`,
        token,
      );
      setModels(result.models);
      setMessage(
        provider === "openrouter"
          ? "OpenRouter catalog loaded. Free models are shown first; availability and quotas depend on your account."
          : result.items.length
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
        {provider === "openrouter"
          ? "OpenRouter sends cluster evidence to OpenRouter and an upstream model provider. Free models have usage limits and may be unavailable. Requests exclude providers that collect data for training; account privacy settings also apply."
          : "Ollama runs inference through your selected server. Choose an endpoint you trust; it may route data elsewhere."}{" "}
        Cluster data is shared only with consent for each investigation.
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
        <label htmlFor="provider-name">Provider</label>
        <Select.Root
          value={provider}
          disabled={!config?.available || busy}
          onValueChange={(value) => {
            setProvider(value);
            setKey("");
            setModels([]);
            setMessage("");
            setError("");
            setAllowPaidModels(false);
            setModel(value === "openrouter" ? "openrouter/free" : "");
            setEndpoint(
              value === "openrouter"
                ? "https://openrouter.ai"
                : config?.allowedEndpoints.find(
                    (origin) => origin !== "https://openrouter.ai",
                  ) || "",
            );
          }}
        >
          <Select.Trigger id="provider-name" aria-label="Provider" />
          <Select.Content>
            <Select.Item value="ollama">Ollama (local)</Select.Item>
            <Select.Item value="openrouter">OpenRouter</Select.Item>
          </Select.Content>
        </Select.Root>
        {provider === "openrouter" &&
          !config?.allowedEndpoints.includes("https://openrouter.ai") && (
            <p role="alert" className="form-error">
              The administrator must add https://openrouter.ai to
              CB_AI_ALLOWED_ENDPOINTS.
            </p>
          )}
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
            {config?.allowedEndpoints
              .filter((origin) =>
                provider === "openrouter"
                  ? origin === "https://openrouter.ai"
                  : origin !== "https://openrouter.ai",
              )
              .map((origin) => (
                <Select.Item key={origin} value={origin}>
                  {origin}
                </Select.Item>
              ))}
          </Select.Content>
        </Select.Root>
        <small>
          {provider === "openrouter"
            ? "OpenRouter uses its HTTPS API at this fixed origin."
            : "Use the Ollama API, normally port 11434. Approved endpoints are configured by the administrator."}
        </small>
        <label htmlFor="provider-model">Model</label>
        <TextField.Root
          id="provider-model"
          value={model}
          disabled={!config?.available || busy}
          placeholder={
            provider === "openrouter" ? "openrouter/free" : "e.g. gemma3:1b"
          }
          onChange={(e) => setModel(e.target.value)}
        />
        {provider === "openrouter" && (
          <>
            <label className="check-label">
              <Checkbox
                checked={allowPaidModels}
                disabled={!config?.available || busy}
                onCheckedChange={(v) => {
                  setAllowPaidModels(v === true);
                  if (
                    v !== true &&
                    model !== "openrouter/free" &&
                    !model.endsWith(":free")
                  )
                    setModel("openrouter/free");
                }}
              />{" "}
              Allow paid models and paid routing
            </label>
            <small>
              Off by default. Free mode permits only the free router and :free
              variants, with a zero-price routing cap. OpenRouter account limits
              still apply.
            </small>
          </>
        )}
        {models.length > 0 && (
          <Select.Root
            value={models.some((m) => m.id === model) ? model : undefined}
            onValueChange={setModel}
            disabled={busy || !config?.available}
          >
            <Select.Trigger
              aria-label={
                provider === "openrouter"
                  ? "Available models"
                  : "Installed models"
              }
              placeholder="Choose a model"
            />
            <Select.Content>
              {models
                .filter(
                  (m) => provider !== "openrouter" || allowPaidModels || m.free,
                )
                .map((m) => (
                  <Select.Item key={m.id} value={m.id}>
                    {m.id}
                    {provider === "openrouter"
                      ? m.free
                        ? " · Free"
                        : " · Paid"
                      : ""}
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
        <label htmlFor="provider-key">
          {provider === "openrouter"
            ? "OpenRouter API key"
            : "API credential (optional)"}
        </label>
        <TextField.Root
          id="provider-key"
          type="password"
          autoComplete="off"
          disabled={!config?.available || busy}
          value={key}
          onChange={(e) => setKey(e.target.value)}
          placeholder={
            config?.credentialConfigured &&
            config.provider === provider &&
            config.endpoint === endpoint
              ? "Credential stored; leave blank to preserve"
              : provider === "openrouter"
                ? "Enter your OpenRouter API key"
                : "Local Ollama normally requires no key"
          }
        />
        {provider === "openrouter" && (
          <small>
            Create a key at{" "}
            <a
              href="https://openrouter.ai/settings/keys"
              target="_blank"
              rel="noreferrer"
            >
              OpenRouter API keys
            </a>
            . Keys are never placed in browser storage.
          </small>
        )}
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
            {provider === "openrouter"
              ? "Load OpenRouter models"
              : "Check saved connection / models"}
          </Button>
        </div>
      </form>
    </article>
  );
}
