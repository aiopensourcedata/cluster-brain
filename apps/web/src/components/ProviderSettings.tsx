import { useEffect, useState } from "react";
import { Badge, Button, Checkbox, Select, TextField } from "@radix-ui/themes";
import {
  request,
  normalizeAIConfig,
  normalizeModels,
  type AIModel,
  type AIConfig,
} from "../api";
import { aiProviders, providerEndpoints } from "../aiProviders";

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
      .then((value) => {
        const cfg = normalizeAIConfig(value);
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
      setConfig(normalizeAIConfig(cfg));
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
      const items = Array.isArray(result.items) ? result.items : [];
      setModels(normalizeModels(result));
      setMessage(
        provider === "openrouter"
          ? "OpenRouter catalog loaded. Free models are shown first; availability and quotas depend on your account."
          : provider === "local"
            ? "Models loaded from the local OpenAI-compatible endpoint."
            : provider !== "ollama"
              ? "Available models loaded from the saved provider. Access depends on your account."
              : items.length
                ? "Installed models loaded from the saved endpoint."
                : "No installed models returned. Cluster Brain never downloads models automatically.",
      );
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  const router = provider === "openrouter";
  const cloud = provider !== "ollama" && provider !== "local";
  const info = aiProviders[provider] || aiProviders.ollama;
  const editable = !!config?.available && !busy;
  const visibleModels = models.filter(
    (entry) => !router || allowPaidModels || entry.free,
  );
  return (
    <article className="panel setting provider-settings">
      <div className="panel-title">
        <h2>AI provider</h2>
        <Badge color={config?.enabled ? "teal" : "gray"}>
          {config?.enabled ? "Configured" : "AI disabled"}
        </Badge>
      </div>
      <p className="muted">
        {router
          ? "OpenRouter sends cluster evidence to an external model provider only after approval. Free models have usage limits; account privacy settings apply."
          : provider === "local"
            ? "Connect to a local OpenAI-compatible server you trust. The server may route requests elsewhere, and local inference can be slow."
            : cloud
              ? `${info.keyLabel} receives cluster evidence only after approval. Direct inference may incur provider charges; account privacy and retention settings apply.`
              : "Connect to an Ollama server you trust. The server may route requests elsewhere."}{" "}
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
        <p className="notice">AI is disabled by installation policy.</p>
      )}
      <form
        onSubmit={(event) => {
          event.preventDefault();
          void save();
        }}
      >
        <div className="feature-toggle">
          <label className="check-label">
            <Checkbox
              checked={enabled}
              disabled={!editable}
              onCheckedChange={(value) => setEnabled(value === true)}
            />{" "}
            Enable AI investigations
          </label>
        </div>
        <div className="provider-form-grid">
          <div className="form-field">
            <label htmlFor="provider-name">Provider</label>
            <Select.Root
              value={provider}
              disabled={!editable}
              onValueChange={(value) => {
                setProvider(value);
                setKey("");
                setModels([]);
                setMessage("");
                setError("");
                setAllowPaidModels(false);
                setModel(aiProviders[value].model);
                setEndpoint(
                  providerEndpoints(value, config?.allowedEndpoints || [])[0] ||
                    aiProviders[value].endpoint,
                );
              }}
            >
              <Select.Trigger id="provider-name" aria-label="Provider" />
              <Select.Content>
                {Object.entries(aiProviders).map(([name, entry]) => (
                  <Select.Item key={name} value={name}>
                    {entry.label}
                  </Select.Item>
                ))}
              </Select.Content>
            </Select.Root>
            <small>
              {router
                ? "Cloud inference with free models available."
                : cloud
                  ? "Direct cloud inference with your own API key."
                  : "Use an existing server and installed models."}
            </small>
          </div>
          <div className="form-field">
            <label htmlFor="provider-endpoint">Approved API endpoint</label>
            <Select.Root
              value={endpoint}
              disabled={!editable}
              onValueChange={(value) => {
                setEndpoint(value);
                setModels([]);
                setKey("");
              }}
            >
              <Select.Trigger
                id="provider-endpoint"
                aria-label="Approved API endpoint"
              />
              <Select.Content>
                {providerEndpoints(
                  provider,
                  config?.allowedEndpoints || [],
                ).map((origin) => (
                  <Select.Item key={origin} value={origin}>
                    {origin}
                  </Select.Item>
                ))}
              </Select.Content>
            </Select.Root>
            <small>
              {cloud
                ? `${info.keyLabel} uses its fixed HTTPS API origin.`
                : "Use the Ollama API, normally port 11434."}
            </small>
            {cloud && !config?.allowedEndpoints.includes(info.endpoint) && (
              <p role="alert" className="form-error">
                The administrator must allow {info.endpoint}.
              </p>
            )}
          </div>
          <div className="form-field">
            <label htmlFor="provider-model">Model</label>
            <TextField.Root
              id="provider-model"
              value={model}
              disabled={!editable}
              placeholder={cloud ? info.model : "e.g. gemma3:1b"}
              onChange={(event) => setModel(event.target.value)}
            />
            {visibleModels.length > 0 && (
              <Select.Root
                value={
                  visibleModels.some((entry) => entry.id === model)
                    ? model
                    : undefined
                }
                onValueChange={setModel}
                disabled={!editable}
              >
                <Select.Trigger
                  aria-label={cloud ? "Available models" : "Installed models"}
                  placeholder="Choose a model"
                />
                <Select.Content>
                  {visibleModels.map((entry) => (
                    <Select.Item key={entry.id} value={entry.id}>
                      {entry.id}
                      {router ? (entry.free ? " · Free" : " · Paid") : ""}
                    </Select.Item>
                  ))}
                </Select.Content>
              </Select.Root>
            )}
            <small>
              {provider === "glm"
                ? "Enter a GLM text model ID manually. Model discovery is unavailable; use a standard Z.ai API key and balance, not a Coding Plan key."
                : router
                  ? "Load the catalog to browse available free models."
                  : cloud
                    ? "Enable and save the provider with a key before loading available models. Use a text chat model."
                    : "The model must already be installed on your server."}
            </small>
          </div>
          <div className="form-field">
            <label htmlFor="provider-context">Model context window</label>
            <Select.Root
              value={String(contextTokens)}
              disabled={!editable}
              onValueChange={(value) => setContextTokens(Number(value))}
            >
              <Select.Trigger
                id="provider-context"
                aria-label="Model context window"
              />
              <Select.Content>
                {[2048, 4096, 8192, 16384].map((value) => (
                  <Select.Item key={value} value={String(value)}>
                    {value} tokens
                  </Select.Item>
                ))}
              </Select.Content>
            </Select.Root>
            <small>
              A larger evidence budget can increase memory use and latency.
            </small>
          </div>
          <div className="form-field form-field-full">
            <label htmlFor="provider-key">
              {cloud ? `${info.keyLabel} API key` : "API credential (optional)"}
            </label>
            <TextField.Root
              id="provider-key"
              type="password"
              autoComplete="off"
              disabled={!editable}
              value={key}
              onChange={(event) => setKey(event.target.value)}
              placeholder={
                config?.credentialConfigured &&
                config.provider === provider &&
                config.endpoint === endpoint
                  ? "Credential stored; leave blank to preserve"
                  : cloud
                    ? `Enter your ${info.keyLabel} API key`
                    : provider === "local"
                      ? "Local OpenAI-compatible servers usually need no key"
                      : "Local Ollama normally requires no key"
              }
            />
            <small>
              Kept server-side and never returned by the API. Disabling AI
              erases the in-memory key.
              {cloud && (
                <>
                  {" "}
                  Create a key at{" "}
                  <a href={info.keysURL} target="_blank" rel="noreferrer">
                    {info.keyLabel} API keys
                  </a>
                  .
                </>
              )}
            </small>
          </div>
          {cloud && (
            <div className="form-field form-field-full">
              <label className="check-label">
                <Checkbox
                  checked={allowPaidModels}
                  disabled={!editable}
                  onCheckedChange={(value) => {
                    setAllowPaidModels(value === true);
                    if (
                      router &&
                      value !== true &&
                      model !== "openrouter/free" &&
                      !model.endsWith(":free")
                    )
                      setModel("openrouter/free");
                  }}
                />{" "}
                {router
                  ? "Allow paid models and paid routing"
                  : "Allow paid inference"}
              </label>
              <small>
                {router ? (
                  <>
                    Off by default. Free mode permits only the free router and
                    :free variants, with a zero-price routing cap. OpenRouter
                    account limits still apply.
                  </>
                ) : (
                  "Required for direct inference. Your provider bills requests; Cluster Brain does not provide a free tier or enforce a monetary spending limit."
                )}
              </small>
            </div>
          )}
        </div>
        <div className="form-actions">
          <Button type="submit" disabled={!editable}>
            Save configuration
          </Button>
          <Button
            type="button"
            variant="soft"
            disabled={!editable || provider === "glm"}
            onClick={() => void loadModels()}
          >
            {router
              ? "Load OpenRouter models"
              : "Check saved connection / models"}
          </Button>
        </div>
      </form>
    </article>
  );
}
