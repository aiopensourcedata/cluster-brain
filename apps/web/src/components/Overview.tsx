import { Badge, Button } from "@radix-ui/themes";
import {
  Activity,
  ArrowUpRight,
  Box,
  Boxes,
  GitBranch,
  Layers,
  Server,
  TriangleAlert,
} from "lucide-react";
import type { Overview, Resource } from "../api";
import { ResourceTable, CorrelatedEvents } from "./Resources";
import { ResourceMetrics } from "./ResourceMetrics";
import { HealthFindings } from "./Findings";
const kinds = ["Deployment", "StatefulSet", "DaemonSet", "Job", "CronJob"];
export function OverviewPage({
  overview,
  select,
  onWorkloads,
  token,
  namespace,
}: {
  overview: Overview;
  select: (r: Resource) => void;
  onWorkloads: () => void;
  token: string;
  namespace: string;
}) {
  const warningGroups = overview.warningGroups ?? [];
  const counts = overview.counts ?? {};
  const podStates = overview.podStates ?? {};
  const nodeStates = overview.nodeStates ?? {};
  const workloads = Array.isArray(overview.workloads) ? overview.workloads : [];
  const findings =
    overview.findings && Array.isArray(overview.findings.items)
      ? overview.findings
      : { items: [], total: 0, partial: false, notice: "" };
  return (
    <>
      <div className="stats">
        {[
          {
            label: "Nodes",
            value: counts.Node ?? 0,
            sub: `${nodeStates.Ready ?? 0} ready`,
            icon: Server,
          },
          {
            label: "Namespaces",
            value: counts.Namespace ?? 0,
            sub: "Observed in inventory",
            icon: Layers,
          },
          {
            label: "Workloads",
            value: kinds
              .filter((k) => k !== "Pod")
              .reduce((n, k) => n + (counts[k] ?? 0), 0),
            sub: "Controllers and jobs",
            icon: Boxes,
          },
          {
            label: "Pods",
            value: counts.Pod ?? 0,
            sub: `${podStates.Ready ?? 0} ready · ${podStates.Pending ?? 0} pending · ${podStates.Failed ?? 0} failed`,
            icon: Box,
          },
        ].map((s) => (
          <article className="stat" key={s.label}>
            <div>
              {s.label}
              <s.icon size={19} />
            </div>
            <strong>{s.value}</strong>
            <small>{s.sub}</small>
          </article>
        ))}
      </div>
      <HealthFindings result={findings} select={select} />
      <div className="overview-grid">
        <article className="panel">
          <div className="panel-heading">
            <h2>
              <Activity size={18} /> Workload health
            </h2>
            <Button variant="ghost" onClick={() => onWorkloads()}>
              View workloads <ArrowUpRight size={15} />
            </Button>
          </div>
          <ResourceTable rows={workloads} select={select} />
          {overview.workloadsTruncated && (
            <p className="muted">
              Showing the first 100 workloads. Use Workloads to browse all
              resources.
            </p>
          )}
        </article>
        <article className="panel">
          <div className="panel-heading">
            <h2>
              <TriangleAlert size={18} /> Correlated warning events
            </h2>
            <Badge color={warningGroups.length ? "amber" : "gray"}>
              {warningGroups.length} groups
            </Badge>
          </div>
          <p className="muted event-correlation-note">
            Events for the same object and reason are grouped within 10 minutes.
            Occurrence counts include Kubernetes event series.
          </p>
          <CorrelatedEvents items={warningGroups} />
        </article>
      </div>
      <ResourceMetrics token={token} namespace={namespace} />
      <div className="availability">
        <div>
          <GitBranch size={22} />
          <h3>Change history</h3>
          <p>History is not enabled in this release.</p>
        </div>
      </div>
    </>
  );
}
