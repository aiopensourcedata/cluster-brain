import { useState } from "react";
import { Badge, Button, Select } from "@radix-ui/themes";
import {
  ReactFlow,
  Background,
  Controls,
  Position,
  type Node,
  type Edge,
} from "@xyflow/react";
import { State } from "./Resources";
import type { Appearance } from "./Appearance";
import type { Graph, Resource } from "../api";
export function Topology({
  graph,
  select,
  appearance,
}: {
  graph?: Graph;
  select: (r: Resource) => void;
  appearance: Appearance;
}) {
  const [type, setType] = useState("all"),
    [focus, setFocus] = useState<string>();
  if (!graph) return <div className="empty">Loading topology…</div>;
  const resources = graph.nodes.filter(
    (n) => type === "all" || n.kind === type,
  );
  const ids = new Set(resources.map((n) => n.id));
  const ordered = [
    "Namespace",
    "Deployment",
    "StatefulSet",
    "DaemonSet",
    "CronJob",
    "ReplicaSet",
    "Job",
    "Ingress",
    "Service",
    "EndpointSlice",
    "Pod",
    "PersistentVolumeClaim",
    "PersistentVolume",
    "StorageClass",
    "VolumeAttachment",
    "NetworkPolicy",
    "ConfigMap",
    "Secret",
    "Node",
  ];
  const visibleKinds = ordered.filter((kind) =>
    resources.some((resource) => resource.kind === kind),
  );
  const counts: Record<string, number> = {};
  const nodes: Node[] = resources.map((r) => {
    const column = Math.max(0, visibleKinds.indexOf(r.kind));
    const row = counts[r.kind] ?? 0;
    counts[r.kind] = row + 1;
    return {
      id: r.id,
      position: { x: column * 245, y: row * 120 },
      sourcePosition: Position.Right,
      targetPosition: Position.Left,
      data: {
        label: (
          <div className="graph-label">
            <small>
              {r.kind} · {r.namespace || "cluster"}
            </small>
            <b title={r.name}>{r.name}</b>
            <State value={r.status} />
          </div>
        ),
      },
      style: {
        borderColor: focus === r.id ? "var(--accent)" : "var(--border-strong)",
        borderRadius: 9,
        width: 210,
        color: "var(--text)",
        background:
          r.status === "Reference only"
            ? "var(--surface-muted)"
            : "var(--surface)",
      },
    };
  });
  const edges: Edge[] = graph.edges
    .filter((e) => ids.has(e.source) && ids.has(e.target))
    .map((e) => ({
      id: `${e.source}->${e.target}:${e.evidence}`,
      source: e.source,
      target: e.target,
      label: e.confidence === "inferred" ? "selector match" : undefined,
      style: {
        stroke: e.confidence === "inferred" ? "#b89553" : "#56a99b",
        strokeDasharray: e.confidence === "inferred" ? "5 4" : undefined,
      },
      data: e,
    }));
  const related = focus
    ? graph.edges.filter((e) => e.source === focus || e.target === focus)
    : [];
  return (
    <article className="panel">
      <div className="toolbar">
        <Select.Root value={type} onValueChange={setType}>
          <Select.Trigger aria-label="Graph resource type" />
          <Select.Content>
            <Select.Item value="all">All resource types</Select.Item>
            {[...new Set(graph.nodes.map((n) => n.kind))].map((k) => (
              <Select.Item key={k} value={k}>
                {k}
              </Select.Item>
            ))}
          </Select.Content>
        </Select.Root>
        <span className="muted">
          {nodes.length} nodes · {edges.length} relationships
        </span>
        <Badge color="teal">Solid: confirmed</Badge>
        <Badge color="amber">Dashed: inferred</Badge>
      </div>
      <div className="graph">
        <ReactFlow
          key={type}
          nodes={nodes}
          edges={edges}
          fitView
          fitViewOptions={{ padding: 0.18, maxZoom: 1 }}
          style={{ background: "var(--surface-muted)" }}
          minZoom={0.08}
          onNodeClick={(_, n) => setFocus(n.id)}
          onNodeDoubleClick={(_, n) => {
            const r = graph.nodes.find((r) => r.id === n.id);
            if (r) select(r);
          }}
          nodesDraggable={false}
          colorMode={appearance}
          aria-label="Kubernetes resource topology"
        >
          <Background
            color="var(--border-strong)"
            bgColor="var(--surface-muted)"
            gap={20}
          />
          <Controls />
        </ReactFlow>
      </div>
      <div className="graph-notice">
        {graph.notice}
        {graph.truncated && (
          <strong> The graph is truncated. Narrow the namespace filter.</strong>
        )}
        {graph.partial && (
          <strong>
            {" "}
            Inventory synchronization is incomplete; missing relationships may
            be temporary.
          </strong>
        )}
      </div>
      {focus && (
        <div className="relationships">
          <h3>{focus}</h3>
          <Button
            size="1"
            onClick={() => {
              const r = graph.nodes.find((n) => n.id === focus);
              if (r) select(r);
            }}
          >
            Inspect resource
          </Button>
          {related.length ? (
            related.map((e) => (
              <p key={`${e.source}->${e.target}`}>
                <button
                  onClick={() =>
                    setFocus(e.source === focus ? e.target : e.source)
                  }
                >
                  {e.source === focus ? e.target : e.source}
                </button>
                <small>
                  {e.evidence} · {e.confidence}
                </small>
              </p>
            ))
          ) : (
            <p>No supported relationships in this snapshot.</p>
          )}
        </div>
      )}
    </article>
  );
}
