import { Badge } from "@radix-ui/themes";
import type { Status } from "../api";
import { NotificationSettings } from "./NotificationSettings";
import { ProviderSettings } from "./ProviderSettings";
export function SettingsPage({
  status,
  token,
}: {
  status?: Status;
  token: string;
}) {
  return (
    <div className="settings-grid">
      <article className="panel setting">
        <h2>Installation</h2>
        <dl>
          <dt>Version</dt>
          <dd>{status?.version ?? "Unavailable"}</dd>
          <dt>Access mode</dt>
          <dd>Read-only operator token</dd>
          <dt>AI provider</dt>
          <dd>
            {status?.ai.enabled
              ? status.ai.provider + " · " + status.ai.model
              : "Disabled"}
          </dd>
          <dt>Metrics integration</dt>
          <dd>
            {status?.metrics?.enabled
              ? "Enabled; check resource panels for sample availability"
              : "Disabled by installation"}
          </dd>
          <dt>Durable history</dt>
          <dd>Disabled</dd>
          <dt>Pod logs</dt>
          <dd>
            {status?.logsEnabled
              ? "Bounded read access enabled"
              : "Disabled by installation"}
          </dd>
        </dl>
        <p className="muted">
          Provider credentials remain server-side. Configuration changes do not
          grant Kubernetes write permissions.
        </p>
      </article>
      <article className="panel setting">
        <h2>Inventory synchronization</h2>
        {Object.entries(status?.resources ?? {}).map(([k, v]) => (
          <div className="sync-row" key={k}>
            {k}
            <Badge color={v ? "teal" : "amber"}>
              {v ? "Synced" : "Waiting"}
            </Badge>
          </div>
        ))}
        {Object.entries(status?.watchErrorAt ?? {}).map(([k, v]) => (
          <p className="muted" key={k}>
            {k}: last watch error {v}
          </p>
        ))}
      </article>
      <ProviderSettings token={token} />
      <NotificationSettings token={token} />
    </div>
  );
}
