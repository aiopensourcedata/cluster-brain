import { Badge, Button } from "@radix-ui/themes";
import {
  Activity,
  ArrowUpRight,
  Box,
  Boxes,
  BrainCircuit,
  GitBranch,
  Layers,
  Server,
  TriangleAlert,
} from "lucide-react";
import type { Overview, Resource } from "../api";
import { ResourceTable, Events } from "./Resources";
const kinds = ["Deployment", "StatefulSet", "DaemonSet", "Job", "CronJob"];
export function OverviewPage({
  overview,
  select,
  onWorkloads,
}: {
  overview: Overview;
  select: (r: Resource) => void;
  onWorkloads: () => void;
}) {
  return (
    <>
      <div className="stats">
        {[
          {
            label: "Nodes",
            value: overview.counts.Node ?? 0,
            sub: `${overview.nodeStates.Ready ?? 0} ready`,
            icon: Server,
          },
          {
            label: "Namespaces",
            value: overview.counts.Namespace ?? 0,
            sub: "Observed in inventory",
            icon: Layers,
          },
          {
            label: "Workloads",
            value: kinds
              .filter((k) => k !== "Pod")
              .reduce((n, k) => n + (overview.counts[k] ?? 0), 0),
            sub: "Controllers and jobs",
            icon: Boxes,
          },
          {
            label: "Pods",
            value: overview.counts.Pod ?? 0,
            sub: `${overview.podStates.Ready ?? 0} ready · ${overview.podStates.Pending ?? 0} pending · ${overview.podStates.Failed ?? 0} failed`,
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
          <ResourceTable rows={overview.workloads} select={select} />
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
              <TriangleAlert size={18} /> Warning events
            </h2>
            <Badge color={overview.warnings.length ? "amber" : "gray"}>
              {overview.warnings.length}
            </Badge>
          </div>
          <Events items={overview.warnings} />
        </article>
      </div>
      <div className="availability">
        <div>
          <Activity size={22} />
          <h3>Resource utilization</h3>
          <p>Unavailable — no metrics integration configured.</p>
        </div>
        <div>
          <GitBranch size={22} />
          <h3>Change history</h3>
          <p>History is not enabled in this release.</p>
        </div>
        <div>
          <BrainCircuit size={22} />
          <h3>Intelligence, on your terms</h3>
          <p>Core visibility works without an AI provider.</p>
        </div>
      </div>
    </>
  );
}
