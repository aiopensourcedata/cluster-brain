import { useEffect, useState } from "react";
import { Badge, Button, Checkbox, Select, TextField } from "@radix-ui/themes";
import { request } from "../api";

type Settings = {
  enabled: boolean;
  shareMetadata: boolean;
  telegramEnabled: boolean;
  teamsEnabled: boolean;
  chatId: string;
  minimumSeverity: string;
  namespaces: string[];
  repeatMinutes: number;
};
type Delivery = { status: string; lastAttempt?: string; lastSuccess?: string };
type Config = Settings & {
  telegramConfigured: boolean;
  teamsConfigured: boolean;
  telegramDelivery: Delivery;
  teamsDelivery: Delivery;
  notice: string;
};
const defaults: Settings = {
  enabled: false,
  shareMetadata: false,
  telegramEnabled: false,
  teamsEnabled: false,
  chatId: "",
  minimumSeverity: "critical",
  namespaces: [],
  repeatMinutes: 60,
};
export function NotificationSettings({ token }: { token: string }) {
  const [config, setConfig] = useState<Config>();
  const [draft, setDraft] = useState<Settings>(defaults);
  const [namespaces, setNamespaces] = useState("");
  const [botToken, setBotToken] = useState("");
  const [webhook, setWebhook] = useState("");
  const [clearTelegram, setClearTelegram] = useState(false);
  const [clearTeams, setClearTeams] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [message, setMessage] = useState("");
  useEffect(() => {
    const controller = new AbortController();
    request<Config>("notifications/config", token, controller.signal)
      .then((cfg) => {
        setConfig(cfg);
        setDraft({
          enabled: cfg.enabled,
          shareMetadata: cfg.shareMetadata,
          telegramEnabled: cfg.telegramEnabled,
          teamsEnabled: cfg.teamsEnabled,
          chatId: cfg.chatId,
          minimumSeverity: cfg.minimumSeverity,
          namespaces: cfg.namespaces ?? [],
          repeatMinutes: cfg.repeatMinutes,
        });
        setNamespaces((cfg.namespaces ?? []).join(", "));
      })
      .catch((e) => {
        if (!controller.signal.aborted) setError((e as Error).message);
      });
    return () => controller.abort();
  }, [token]);
  function update<K extends keyof Settings>(key: K, value: Settings[K]) {
    setDraft((current) => ({ ...current, [key]: value }));
  }
  async function action(channel?: "telegram" | "teams", refresh = false) {
    setBusy(true);
    setError("");
    setMessage("");
    try {
      let cfg: Config;
      if (refresh) cfg = await request<Config>("notifications/config", token);
      else if (channel)
        cfg = await request<Config>(
          "notifications/test",
          token,
          undefined,
          { channel },
          "POST",
        );
      else {
        cfg = await request<Config>("notifications/config", token, undefined, {
          ...draft,
          namespaces: namespaces
            .split(",")
            .map((v) => v.trim())
            .filter(Boolean),
          telegramToken: botToken,
          teamsWebhook: webhook,
          clearTelegram,
          clearTeams,
        });
        setBotToken("");
        setWebhook("");
        setClearTelegram(false);
        setClearTeams(false);
      }
      setConfig(cfg);
      setMessage(
        refresh
          ? "Delivery status refreshed."
          : channel
            ? "Test accepted by the destination. Check your chat or channel."
            : "Notification settings saved for this process. Use deployment settings and a Secret to preserve them across restarts.",
      );
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  const editable = !!config && !busy;
  return (
    <article className="panel setting provider-settings">
      <div className="panel-title">
        <h2>Notifications</h2>
        <Badge color={config?.enabled ? "teal" : "gray"}>
          {config?.enabled ? "Enabled" : "Disabled"}
        </Badge>
      </div>
      <p className="muted">
        Receive deterministic health findings through Telegram or Microsoft
        Teams Workflows, independently of AI. Enabling delivery shares finding
        codes and resource names, kinds and namespaces with those services.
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
      <form
        onSubmit={(e) => {
          e.preventDefault();
          void action();
        }}
      >
        <div className="feature-toggle">
          <label className="check-label">
            <Checkbox
              checked={draft.enabled}
              disabled={!editable}
              onCheckedChange={(v) => update("enabled", v === true)}
            />{" "}
            Enable health notifications
          </label>
        </div>
        <div className="provider-form-grid">
          <div className="form-field">
            <label htmlFor="notification-severity">Minimum severity</label>
            <Select.Root
              value={draft.minimumSeverity}
              disabled={!editable}
              onValueChange={(v) => update("minimumSeverity", v)}
            >
              <Select.Trigger id="notification-severity" />
              <Select.Content>
                <Select.Item value="critical">Critical only</Select.Item>
                <Select.Item value="warning">Warning and critical</Select.Item>
              </Select.Content>
            </Select.Root>
          </div>
          <div className="form-field">
            <label htmlFor="notification-repeat">
              Repeat interval (minutes)
            </label>
            <TextField.Root
              id="notification-repeat"
              type="number"
              min={5}
              max={1440}
              value={String(draft.repeatMinutes)}
              disabled={!editable}
              onChange={(e) => update("repeatMinutes", Number(e.target.value))}
            />
          </div>
          <div className="form-field">
            <label htmlFor="notification-namespaces">Namespace filters</label>
            <TextField.Root
              id="notification-namespaces"
              placeholder="All namespaces; or app, monitoring"
              value={namespaces}
              disabled={!editable}
              onChange={(e) => setNamespaces(e.target.value)}
            />
            <small>
              Comma-separated, up to 20. An empty filter includes all
              namespaces.
            </small>
          </div>
        </div>
        <h3>Telegram</h3>
        <label className="check-label">
          <Checkbox
            checked={draft.telegramEnabled}
            disabled={!editable}
            onCheckedChange={(v) => update("telegramEnabled", v === true)}
          />{" "}
          Send to Telegram
        </label>
        <div className="provider-form-grid">
          <div className="form-field">
            <label htmlFor="telegram-token">Telegram bot token</label>
            <TextField.Root
              id="telegram-token"
              type="password"
              autoComplete="new-password"
              value={botToken}
              disabled={!editable || clearTelegram}
              placeholder={
                config?.telegramConfigured
                  ? "Stored server-side; leave blank to keep"
                  : "Token from BotFather"
              }
              onChange={(e) => setBotToken(e.target.value)}
            />
          </div>
          <div className="form-field">
            <label htmlFor="telegram-chat">Telegram chat ID</label>
            <TextField.Root
              id="telegram-chat"
              value={draft.chatId}
              disabled={!editable}
              placeholder="Numeric chat ID or @channel"
              onChange={(e) => update("chatId", e.target.value)}
            />
          </div>
        </div>
        <label className="check-label">
          <Checkbox
            checked={clearTelegram}
            disabled={!editable}
            onCheckedChange={(v) => {
              setClearTelegram(v === true);
              setBotToken("");
            }}
          />{" "}
          Remove stored Telegram token on save
        </label>
        <p className="muted">
          Create a bot with BotFather. Start a conversation with it, or add it
          to your group/channel with permission to post. Supply that
          destination’s chat ID.
        </p>
        <h3>Microsoft Teams</h3>
        <label className="check-label">
          <Checkbox
            checked={draft.teamsEnabled}
            disabled={!editable}
            onCheckedChange={(v) => update("teamsEnabled", v === true)}
          />{" "}
          Send to Teams
        </label>
        <div className="form-field">
          <label htmlFor="teams-webhook">Teams Workflows webhook URL</label>
          <TextField.Root
            id="teams-webhook"
            type="password"
            autoComplete="new-password"
            value={webhook}
            disabled={!editable || clearTeams}
            placeholder={
              config?.teamsConfigured
                ? "Stored server-side; leave blank to keep"
                : "Signed HTTPS Workflows URL"
            }
            onChange={(e) => setWebhook(e.target.value)}
          />
        </div>
        <label className="check-label">
          <Checkbox
            checked={clearTeams}
            disabled={!editable}
            onCheckedChange={(v) => {
              setClearTeams(v === true);
              setWebhook("");
            }}
          />{" "}
          Remove stored Teams webhook on save
        </label>
        <p className="muted">
          Create a “When a Teams webhook request is received” workflow that
          accepts requests from Anyone and posts the Adaptive Card to your
          chosen chat/channel. The signed URL is a credential. Tenant policies
          may disallow this authentication mode. Legacy connector URLs and
          OAuth-protected workflows are unsupported.
        </p>
        <div className="feature-toggle">
          <label className="check-label">
            <Checkbox
              checked={draft.shareMetadata}
              disabled={!editable}
              onCheckedChange={(v) => update("shareMetadata", v === true)}
            />{" "}
            I approve sending resource identities and finding codes to the
            enabled services
          </label>
        </div>
        <div className="notification-actions">
          <Button type="submit" disabled={!editable}>
            Save notifications
          </Button>
          <Button
            type="button"
            variant="soft"
            disabled={!editable || !config?.enabled || !config.telegramEnabled}
            onClick={() => void action("telegram")}
          >
            Test Telegram
          </Button>
          <Button
            type="button"
            variant="soft"
            disabled={!editable || !config?.enabled || !config.teamsEnabled}
            onClick={() => void action("teams")}
          >
            Test Teams
          </Button>
          <Button
            type="button"
            variant="ghost"
            disabled={!editable}
            onClick={() => void action(undefined, true)}
          >
            Refresh delivery status
          </Button>
        </div>
      </form>
      <dl className="notification-status">
        {(["telegram", "teams"] as const).map((name) => {
          const delivery =
            name === "telegram"
              ? config?.telegramDelivery
              : config?.teamsDelivery;
          return (
            <div key={name}>
              <dt>{name === "telegram" ? "Telegram" : "Teams"} delivery</dt>
              <dd>
                {delivery?.status || "No attempt"}
                {delivery?.lastAttempt
                  ? ` · ${new Date(delivery.lastAttempt).toLocaleString()}`
                  : ""}
              </dd>
            </div>
          );
        })}
      </dl>
      <p className="muted">
        Checks run every 30 seconds after inventory synchronization. Tests use
        saved settings and share the delivery rate limit. No recovery messages
        or durable queue; restarts may repeat alerts. Credentials never appear
        in API responses. Save disabling a channel before removing its
        credential.
      </p>
    </article>
  );
}
