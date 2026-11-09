import { Badge, Tabs } from "@radix-ui/themes";
import {
  Bell,
  BrainCircuit,
  Server,
  ShieldCheck,
  Activity,
} from "lucide-react";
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
  const resources = Object.entries(status?.resources ?? {});
  const synchronized = resources.filter(([, ready]) => ready).length;
  return (
    <Tabs.Root defaultValue="providers" className="settings-workspace">
      <Tabs.List aria-label="Settings sections" className="settings-tabs">
        <Tabs.Trigger value="providers">
          <BrainCircuit size={17} /> AI providers
        </Tabs.Trigger>
        <Tabs.Trigger value="notifications">
          <Bell size={17} /> Notifications
        </Tabs.Trigger>
        <Tabs.Trigger value="installation">
          <Server size={17} /> Installation
        </Tabs.Trigger>
      </Tabs.List>
      <Tabs.Content value="providers" forceMount className="settings-pane">
        <div className="settings-intro">
          <span className="section-eyebrow">INTELLIGENCE</span>
          <h2>Bring your own model</h2>
          <p>
            Connect a local or cloud provider for investigations grounded in
            cluster evidence.
          </p>
        </div>
        <ProviderSettings token={token} />
      </Tabs.Content>
      <Tabs.Content value="notifications" forceMount className="settings-pane">
        <NotificationSettings token={token} />
      </Tabs.Content>
      <Tabs.Content value="installation" forceMount className="settings-pane">
        <div className="settings-intro">
          <span className="section-eyebrow">WORKSPACE</span>
          <h2>Your cluster connection</h2>
          <p>
            Installation capabilities and the current inventory synchronization
            state.
          </p>
        </div>
        <div className="installation-grid">
          <article className="panel setting">
            <div className="settings-card-heading">
              <span className="settings-icon">
                <ShieldCheck size={20} />
              </span>
              <div>
                <h2>Installation</h2>
                <p>Capabilities supplied by your deployment</p>
              </div>
              <Badge color="gray">v{status?.version ?? "…"}</Badge>
            </div>
            <dl>
              <dt>Access mode</dt>
              <dd>Read-only operator token</dd>
              <dt>AI provider</dt>
              <dd>
                {status?.ai?.enabled
                  ? `${status.ai.provider} · ${status.ai.model}`
                  : "Disabled"}
              </dd>
              <dt>Resource metrics</dt>
              <dd>
                {status?.metrics?.enabled
                  ? "Enabled"
                  : "Disabled by installation"}
              </dd>
              <dt>Pod logs</dt>
              <dd>
                {status?.logsEnabled
                  ? "Bounded read access enabled"
                  : "Disabled by installation"}
              </dd>
              <dt>Durable history</dt>
              <dd>Unavailable</dd>
            </dl>
            <p className="settings-footnote">
              <ShieldCheck size={15} /> Configuration changes never grant
              Kubernetes write permissions.
            </p>
          </article>
          <article className="panel setting">
            <div className="settings-card-heading">
              <span className="settings-icon">
                <Activity size={20} />
              </span>
              <div>
                <h2>Inventory synchronization</h2>
                <p>
                  {resources.length
                    ? `${synchronized} of ${resources.length} resource watches synchronized`
                    : "Waiting for inventory status"}
                </p>
              </div>
            </div>
            <div className="sync-grid">
              {resources.map(([kind, ready]) => (
                <div className="sync-row" key={kind}>
                  <span>{kind}</span>
                  <Badge color={ready ? "teal" : "amber"}>
                    {ready ? "Synced" : "Waiting"}
                  </Badge>
                </div>
              ))}
            </div>
            {Object.entries(status?.watchErrorAt ?? {}).map(([kind, time]) => (
              <p className="muted" key={kind}>
                {kind}: last watch error {time}
              </p>
            ))}
          </article>
        </div>
      </Tabs.Content>
    </Tabs.Root>
  );
}
