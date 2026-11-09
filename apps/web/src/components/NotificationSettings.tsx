import { useEffect, useState } from "react";
import { Button, Checkbox, Select, Switch, TextField } from "@radix-ui/themes";
import {
  Bell,
  ChevronDown,
  ShieldCheck,
  SlidersHorizontal,
} from "lucide-react";
import { NotificationChannelCard } from "./NotificationChannelCard";
import { request, normalizeNotificationConfig } from "../api";

type Settings = {
  enabled: boolean;
  shareMetadata: boolean;
  telegramEnabled: boolean;
  teamsEnabled: boolean;
  slackEnabled: boolean;
  discordEnabled: boolean;
  customEnabled: boolean;
  signalEnabled: boolean;
  chatId: string;
  minimumSeverity: string;
  namespaces: string[];
  repeatMinutes: number;
};
type Delivery = { status: string; lastAttempt?: string; lastSuccess?: string };
type Config = Settings & {
  telegramConfigured: boolean;
  teamsConfigured: boolean;
  slackConfigured: boolean;
  discordConfigured: boolean;
  customConfigured: boolean;
  signalConfigured: boolean;
  customDelivery: Delivery;
  signalDelivery: Delivery;
  slackDelivery: Delivery;
  discordDelivery: Delivery;
  telegramDelivery: Delivery;
  teamsDelivery: Delivery;
  notice: string;
};
const defaults: Settings = {
  enabled: false,
  shareMetadata: false,
  telegramEnabled: false,
  teamsEnabled: false,
  slackEnabled: false,
  discordEnabled: false,
  customEnabled: false,
  signalEnabled: false,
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
  const [extraWebhooks, setExtraWebhooks] = useState({
    slack: "",
    discord: "",
    custom: "",
    signal: "",
  });
  const [clearExtra, setClearExtra] = useState({
    slack: false,
    discord: false,
    custom: false,
    signal: false,
  });
  const [extraTokens, setExtraTokens] = useState({ custom: "", signal: "" });
  const [signalNumber, setSignalNumber] = useState("");
  const [signalRecipients, setSignalRecipients] = useState("");
  const [clearTelegram, setClearTelegram] = useState(false);
  const [clearTeams, setClearTeams] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [message, setMessage] = useState("");
  useEffect(() => {
    const controller = new AbortController();
    request<Config>("notifications/config", token, controller.signal)
      .then((value) => {
        const cfg = normalizeNotificationConfig(value);
        setConfig({ ...defaults, ...cfg });
        setDraft({
          enabled: cfg.enabled ?? false,
          shareMetadata: cfg.shareMetadata ?? false,
          telegramEnabled: cfg.telegramEnabled ?? false,
          teamsEnabled: cfg.teamsEnabled ?? false,
          slackEnabled: cfg.slackEnabled ?? false,
          discordEnabled: cfg.discordEnabled ?? false,
          customEnabled: cfg.customEnabled ?? false,
          signalEnabled: cfg.signalEnabled ?? false,
          chatId: cfg.chatId ?? "",
          minimumSeverity: cfg.minimumSeverity ?? "critical",
          namespaces: cfg.namespaces ?? [],
          repeatMinutes: cfg.repeatMinutes ?? 60,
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
  async function action(
    channel?: "telegram" | "teams" | "slack" | "discord" | "custom" | "signal",
    refresh = false,
  ) {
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
          slackWebhook: extraWebhooks.slack,
          discordWebhook: extraWebhooks.discord,
          customWebhook: extraWebhooks.custom,
          customToken: extraTokens.custom,
          clearCustom: clearExtra.custom,
          signalWebhook: extraWebhooks.signal,
          signalToken: extraTokens.signal,
          clearSignal: clearExtra.signal,
          signalNumber,
          signalRecipients: signalRecipients
            .split(",")
            .map((v) => v.trim())
            .filter(Boolean),
          clearSlack: clearExtra.slack,
          clearDiscord: clearExtra.discord,
          clearTelegram,
          clearTeams,
        });
        setExtraWebhooks({ slack: "", discord: "", custom: "", signal: "" });
        setClearExtra({
          slack: false,
          discord: false,
          custom: false,
          signal: false,
        });
        setExtraTokens({ custom: "", signal: "" });
        setSignalNumber("");
        setSignalRecipients("");
        setBotToken("");
        setWebhook("");
        setClearTelegram(false);
        setClearTeams(false);
      }
      setConfig({ ...defaults, ...normalizeNotificationConfig(cfg) });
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
  const chosenNamespaces = namespaces
    .split(",")
    .map((v) => v.trim())
    .filter(Boolean);
  const dirty =
    !!config &&
    (signalNumber !== "" ||
      signalRecipients !== "" ||
      Object.values(extraTokens).some(Boolean) ||
      Object.values(extraWebhooks).some(Boolean) ||
      Object.values(clearExtra).some(Boolean) ||
      botToken !== "" ||
      webhook !== "" ||
      clearTelegram ||
      clearTeams ||
      Object.entries(draft).some(
        ([key, value]) =>
          key !== "namespaces" && value !== config[key as keyof Config],
      ) ||
      JSON.stringify(chosenNamespaces) !==
        JSON.stringify(config.namespaces ?? []));
  function deliveryLabel(delivery?: Delivery) {
    if (delivery?.status === "accepted") return "Last request accepted";
    if (delivery?.status === "failed") return "Delivery failed";
    if (delivery?.status === "sending") return "Sending…";
    if (delivery?.status === "cancelled") return "Delivery cancelled";
    return "No delivery yet";
  }
  return (
    <article className="notification-settings">
      <div className="settings-intro notification-intro">
        <span className="section-eyebrow">STAY INFORMED</span>
        <h2>Keep your team in the loop</h2>
        <p>
          Send cluster health findings where your team already works. No AI
          provider needed.
        </p>
      </div>
      {error && (
        <p className="form-error notification-feedback" role="alert">
          {error}
        </p>
      )}
      {message && (
        <p className="form-message notification-feedback" role="status">
          {message}
        </p>
      )}
      <form
        onSubmit={(e) => {
          e.preventDefault();
          void action();
        }}
      >
        <div className="notification-enable panel">
          <span className="settings-icon">
            <Bell size={21} />
          </span>
          <div>
            <h3>Health notifications</h3>
            <p>Automatically send findings to your selected channels.</p>
          </div>
          <Switch
            aria-label="Enable health notifications"
            checked={draft.enabled}
            disabled={!editable}
            onCheckedChange={(v) => update("enabled", v)}
          />
        </div>
        <div className="settings-section-label">
          <h3>Notification channels</h3>
          <span>Choose one or both</span>
        </div>
        <div className="notification-channels">
          <NotificationChannelCard
            channel="telegram"
            enabled={draft.telegramEnabled}
            configured={!!config?.telegramConfigured}
            editable={editable}
            clearing={clearTelegram}
            testEnabled={
              editable &&
              !dirty &&
              !!config?.enabled &&
              !!config?.telegramEnabled
            }
            deliveryStatus={deliveryLabel(config?.telegramDelivery)}
            onEnabledChange={(v) => update("telegramEnabled", v)}
            onClearChange={(v) => {
              setClearTelegram(v);
              setExtraWebhooks({
                slack: "",
                discord: "",
                custom: "",
                signal: "",
              });
              setClearExtra({
                slack: false,
                discord: false,
                custom: false,
                signal: false,
              });
              setBotToken("");
              if (v)
                setDraft((current) => ({
                  ...current,
                  telegramEnabled: false,
                  enabled:
                    current.enabled &&
                    (current.teamsEnabled ||
                      current.slackEnabled ||
                      current.discordEnabled ||
                      current.customEnabled ||
                      current.signalEnabled),
                }));
            }}
            onTest={() => void action("telegram")}
          >
            {draft.telegramEnabled && (
              <div className="channel-fields">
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
                        ? "Saved securely · leave blank to keep"
                        : "Paste your bot token"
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
                    placeholder="e.g. -1001234567890 or @channel"
                    onChange={(e) => update("chatId", e.target.value)}
                  />
                </div>
                <details className="channel-help">
                  <summary>
                    How do I connect Telegram?
                    <ChevronDown size={14} />
                  </summary>
                  <p>
                    Create a bot with BotFather, then start a chat with it or
                    add it to your group/channel with permission to post. Enter
                    its bot token and your destination’s chat ID.
                  </p>
                </details>
              </div>
            )}
          </NotificationChannelCard>
          <NotificationChannelCard
            channel="teams"
            enabled={draft.teamsEnabled}
            configured={!!config?.teamsConfigured}
            editable={editable}
            clearing={clearTeams}
            testEnabled={
              editable && !dirty && !!config?.enabled && !!config?.teamsEnabled
            }
            deliveryStatus={deliveryLabel(config?.teamsDelivery)}
            onEnabledChange={(v) => update("teamsEnabled", v)}
            onClearChange={(v) => {
              setClearTeams(v);
              setWebhook("");
              if (v)
                setDraft((current) => ({
                  ...current,
                  teamsEnabled: false,
                  enabled:
                    current.enabled &&
                    (current.telegramEnabled ||
                      current.slackEnabled ||
                      current.discordEnabled ||
                      current.customEnabled ||
                      current.signalEnabled),
                }));
            }}
            onTest={() => void action("teams")}
          >
            {draft.teamsEnabled && (
              <div className="channel-fields">
                <div className="form-field">
                  <label htmlFor="teams-webhook">
                    Teams Workflows webhook URL
                  </label>
                  <TextField.Root
                    id="teams-webhook"
                    type="password"
                    autoComplete="new-password"
                    value={webhook}
                    disabled={!editable || clearTeams}
                    placeholder={
                      config?.teamsConfigured
                        ? "Saved securely · leave blank to keep"
                        : "Paste your signed Workflows URL"
                    }
                    onChange={(e) => setWebhook(e.target.value)}
                  />
                </div>
                <details className="channel-help">
                  <summary>
                    How do I connect Teams?
                    <ChevronDown size={14} />
                  </summary>
                  <p>
                    Create a “When a Teams webhook request is received” workflow
                    with requests allowed from Anyone, and an action that posts
                    the received Adaptive Card to your chat/channel. Paste its
                    signed URL here. Tenant policies may restrict this mode;
                    legacy connectors and OAuth-protected workflows are
                    unsupported.
                  </p>
                </details>
              </div>
            )}
          </NotificationChannelCard>
          {(["slack", "discord", "custom", "signal"] as const).map(
            (channel) => {
              const label = {
                slack: "Slack",
                discord: "Discord",
                custom: "Custom webhook",
                signal: "Signal",
              }[channel];
              return (
                <NotificationChannelCard
                  key={channel}
                  channel={channel}
                  enabled={draft[`${channel}Enabled`]}
                  configured={!!config?.[`${channel}Configured`]}
                  editable={editable}
                  clearing={clearExtra[channel]}
                  testEnabled={
                    editable &&
                    !dirty &&
                    !!config?.enabled &&
                    !!config?.[`${channel}Enabled`]
                  }
                  deliveryStatus={deliveryLabel(config?.[`${channel}Delivery`])}
                  onEnabledChange={(v) => update(`${channel}Enabled`, v)}
                  onClearChange={(v) => {
                    setClearExtra((old) => ({ ...old, [channel]: v }));
                    setExtraWebhooks((old) => ({ ...old, [channel]: "" }));
                    if (v && (channel === "custom" || channel === "signal"))
                      setExtraTokens((old) => ({ ...old, [channel]: "" }));
                    if (v && channel === "signal") {
                      setSignalNumber("");
                      setSignalRecipients("");
                    }
                    if (v)
                      setDraft((old) => {
                        const next = { ...old, [`${channel}Enabled`]: false };
                        return {
                          ...next,
                          enabled:
                            next.enabled &&
                            (next.telegramEnabled ||
                              next.teamsEnabled ||
                              next.slackEnabled ||
                              next.discordEnabled ||
                              next.customEnabled ||
                              next.signalEnabled),
                        };
                      });
                  }}
                  onTest={() => void action(channel)}
                >
                  {draft[`${channel}Enabled`] && (
                    <div className="channel-fields">
                      <div className="form-field">
                        <label htmlFor={`${channel}-webhook`}>
                          {channel === "signal"
                            ? "Signal bridge send endpoint"
                            : channel === "custom"
                              ? "Custom webhook URL"
                              : `${label} webhook URL`}
                        </label>
                        <TextField.Root
                          id={`${channel}-webhook`}
                          type="password"
                          autoComplete="new-password"
                          value={extraWebhooks[channel]}
                          disabled={!editable || clearExtra[channel]}
                          placeholder={
                            config?.[`${channel}Configured`]
                              ? "Saved securely · leave blank to keep"
                              : "Paste your incoming webhook URL"
                          }
                          onChange={(e) =>
                            setExtraWebhooks((old) => ({
                              ...old,
                              [channel]: e.target.value,
                            }))
                          }
                        />
                      </div>
                      {(channel === "custom" || channel === "signal") && (
                        <>
                          <div className="form-field">
                            <label htmlFor={`${channel}-token`}>
                              {label} bearer token (optional)
                            </label>
                            <TextField.Root
                              id={`${channel}-token`}
                              type="password"
                              autoComplete="new-password"
                              value={extraTokens[channel]}
                              disabled={!editable || clearExtra[channel]}
                              placeholder="Leave blank to keep saved token"
                              onChange={(e) =>
                                setExtraTokens((old) => ({
                                  ...old,
                                  [channel]: e.target.value,
                                }))
                              }
                            />
                          </div>
                          {channel === "signal" && (
                            <>
                              <div className="form-field">
                                <label htmlFor="signal-number">
                                  Signal sender number
                                </label>
                                <TextField.Root
                                  id="signal-number"
                                  value={signalNumber}
                                  disabled={!editable || clearExtra.signal}
                                  placeholder="+441234567890 · blank keeps saved number"
                                  onChange={(e) =>
                                    setSignalNumber(e.target.value)
                                  }
                                />
                              </div>
                              <div className="form-field">
                                <label htmlFor="signal-recipients">
                                  Signal recipients
                                </label>
                                <TextField.Root
                                  id="signal-recipients"
                                  value={signalRecipients}
                                  disabled={!editable || clearExtra.signal}
                                  placeholder="Phone numbers or group IDs, comma separated"
                                  onChange={(e) =>
                                    setSignalRecipients(e.target.value)
                                  }
                                />
                              </div>
                            </>
                          )}
                        </>
                      )}
                      <details className="channel-help">
                        <summary>
                          How do I connect {label}? <ChevronDown size={14} />
                        </summary>
                        <p>
                          {channel === "custom"
                            ? "Receives POST JSON with schemaVersion, source, and message. Use HTTPS; private destinations require deployment allowances. Clear the saved connection to remove an existing bearer token."
                            : channel === "signal"
                              ? "Connect a separately managed signal-cli-rest-api bridge. Enter its full /v2/send endpoint, registered or linked sender number, and up to ten recipients. Private bridge origins and network ranges must be allowed in deployment settings. Blank fields preserve saved values."
                              : channel === "slack"
                                ? "Create a Slack app, enable Incoming Webhooks, and add a webhook to your workspace channel. Paste its hooks.slack.com URL here."
                                : "In your Discord server's channel settings, open Integrations → Webhooks. Create a webhook and copy its discord.com URL here."}
                        </p>
                      </details>
                    </div>
                  )}
                </NotificationChannelCard>
              );
            },
          )}
        </div>
        <details className="panel delivery-preferences">
          <summary>
            <span className="settings-icon">
              <SlidersHorizontal size={19} />
            </span>
            <span>
              <strong>Delivery preferences</strong>
              <small>
                {draft.minimumSeverity === "critical"
                  ? "Critical only"
                  : "Warning and critical"}{" "}
                · Repeat every {draft.repeatMinutes} min ·{" "}
                {chosenNamespaces.length
                  ? `${chosenNamespaces.length} namespace${chosenNamespaces.length === 1 ? "" : "s"}`
                  : "All namespaces"}
              </small>
            </span>
            <ChevronDown size={18} />
          </summary>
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
                  <Select.Item value="warning">
                    Warning and critical
                  </Select.Item>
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
                onChange={(e) =>
                  update("repeatMinutes", Number(e.target.value))
                }
              />
            </div>
            <div className="form-field form-field-full">
              <label htmlFor="notification-namespaces">Namespace filters</label>
              <TextField.Root
                id="notification-namespaces"
                placeholder="All namespaces, or app, monitoring"
                value={namespaces}
                disabled={!editable}
                onChange={(e) => setNamespaces(e.target.value)}
              />
              <small>
                Comma-separated, up to 20. Leave empty to include all
                namespaces.
              </small>
            </div>
          </div>
        </details>
        <div className="notification-consent">
          <ShieldCheck size={18} />
          <div>
            <label className="check-label">
              <Checkbox
                checked={draft.shareMetadata}
                disabled={!editable}
                onCheckedChange={(v) => update("shareMetadata", v === true)}
              />{" "}
              I approve sending resource identities and finding codes to the
              enabled services
            </label>
            <p>
              Only resource names, kinds, namespaces and finding codes. No logs,
              Secret contents or AI output.
            </p>
          </div>
        </div>
        <div className="settings-save-bar">
          <span className="save-hint">
            {dirty ? (
              <>
                <span className="unsaved-dot" /> Unsaved changes
              </>
            ) : (
              "Credentials stay on your server"
            )}
          </span>
          <Button type="submit" size="3" disabled={!editable || !dirty}>
            {busy ? "Saving…" : "Save notifications"}
          </Button>
        </div>
      </form>
      <details className="notification-details">
        <summary>
          Delivery status & limits
          <ChevronDown size={14} />
        </summary>
        <dl>
          {(
            [
              "telegram",
              "teams",
              "slack",
              "discord",
              "custom",
              "signal",
            ] as const
          ).map((name) => {
            const delivery = config?.[`${name}Delivery`];
            return (
              <div key={name}>
                <dt>
                  {
                    {
                      telegram: "Telegram",
                      teams: "Teams",
                      slack: "Slack",
                      discord: "Discord",
                      custom: "Custom webhook",
                      signal: "Signal",
                    }[name]
                  }
                </dt>
                <dd>
                  {deliveryLabel(delivery)}
                  {delivery?.lastAttempt
                    ? ` · ${new Date(delivery.lastAttempt).toLocaleString()}`
                    : ""}
                </dd>
              </div>
            );
          })}
        </dl>
        <Button
          type="button"
          size="2"
          variant="soft"
          disabled={!editable}
          onClick={() => void action(undefined, true)}
        >
          Refresh delivery status
        </Button>
        <p>
          Checks run every 30 seconds after synchronization. Test messages use
          saved settings and share the rate limit. HTTP acceptance does not
          confirm delivery to a person. Settings and delivery history live in
          memory; restarts can repeat alerts. No recovery messages or durable
          queue. Use deployment settings and a Secret for persistent
          configuration.
        </p>
      </details>
    </article>
  );
}
