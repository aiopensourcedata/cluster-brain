import { Badge } from "@radix-ui/themes";
import type { Status } from "../api";
export function SettingsPage({ status }: { status?: Status }) {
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
          <dd>Disabled · not implemented</dd>
          <dt>Metrics integration</dt>
          <dd>Unavailable</dd>
          <dt>Durable history</dt>
          <dd>Disabled</dd>
          <dt>Credential management</dt>
          <dd>Kubernetes Secret / server environment</dd>
        </dl>
        <p className="muted">
          Provider keys cannot be configured in this release. No credentials are
          returned by this API.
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
    </div>
  );
}
