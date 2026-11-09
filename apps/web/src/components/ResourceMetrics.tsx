import { useEffect, useState } from "react";
import { Badge, Select } from "@radix-ui/themes";
import { Activity } from "lucide-react";
import {
  request,
  normalizeMetricsResult,
  type MetricsResult,
  type Resource,
} from "../api";

function cpu(value?: number | null) {
  return value == null ? "Not set" : `${Number(value.toFixed(3))} mCPU`;
}
function memory(value?: number | null) {
  return value == null ? "Not set" : `${(value / 1024 / 1024).toFixed(1)} MiB`;
}
export function ResourceMetrics({
  token,
  namespace,
  resource,
}: {
  token: string;
  namespace: string;
  resource?: Resource;
}) {
  const [selectedKind, setSelectedKind] = useState("Pod"),
    [result, setResult] = useState<MetricsResult>(),
    [error, setError] = useState("");
  const kind = resource?.kind || (namespace ? "Pod" : selectedKind);
  const name = resource?.name || "";
  useEffect(() => {
    const controller = new AbortController();
    setResult(undefined);
    setError("");
    async function load() {
      try {
        const data = await request<MetricsResult>(
          "metrics?" +
            new URLSearchParams({ kind, namespace, name, limit: "50" }),
          token,
          controller.signal,
        );
        if (!controller.signal.aborted) {
          setResult(normalizeMetricsResult(data));
          setError("");
        }
      } catch (e) {
        if (!controller.signal.aborted) {
          setResult(undefined);
          setError((e as Error).message);
        }
      }
    }
    void load();
    const timer = setInterval(() => void load(), 30000);
    return () => {
      controller.abort();
      clearInterval(timer);
    };
  }, [token, namespace, kind, name]);
  return (
    <article className="panel resource-metrics">
      <div className="panel-heading">
        <h2>
          <Activity size={18} /> Current resource metrics
        </h2>
        {!resource && (
          <Select.Root value={kind} onValueChange={setSelectedKind}>
            <Select.Trigger aria-label="Metrics resource type" />
            <Select.Content>
              <Select.Item value="Pod">Pods</Select.Item>
              <Select.Item value="Node" disabled={!!namespace}>
                Nodes (all namespaces)
              </Select.Item>
            </Select.Content>
          </Select.Root>
        )}
        <Badge color={result?.status === "available" ? "teal" : "gray"}>
          {error ? "Unavailable" : result?.status || "Loading"}
        </Badge>
      </div>
      <div className="panel-body">
        {error && <p role="alert">Metrics unavailable: {error}</p>}
        {result && (
          <>
            <p className="muted">{result.reason || "Metrics unavailable."}</p>
            {Object.entries(result.kinds ?? {})
              .filter(([, availability]) => availability.reason)
              .map(([type, availability]) => (
                <p className="muted" key={type}>
                  {type}: {availability.reason}
                </p>
              ))}
            {(result.items?.length ?? 0) > 0 && (
              <div className="table-scroll">
                <table>
                  <thead>
                    <tr>
                      <th>Resource</th>
                      <th>CPU usage</th>
                      <th>Memory usage</th>
                      <th>
                        {kind === "Node" ? "Allocatable" : "Requests / limits"}
                      </th>
                      <th>Sample</th>
                    </tr>
                  </thead>
                  <tbody>
                    {result.items.map((sample) => (
                      <tr key={sample.id}>
                        <td>
                          {sample.namespace && `${sample.namespace}/`}
                          {sample.name}
                        </td>
                        <td>{cpu(sample.usage.cpuMilliCores)}</td>
                        <td>{memory(sample.usage.memoryBytes)}</td>
                        <td>
                          {sample.kind === "Node" ? (
                            <>
                              {cpu(sample.allocatable?.cpuMilliCores)}
                              <br />
                              {memory(sample.allocatable?.memoryBytes)}
                            </>
                          ) : (
                            <>
                              CPU: {cpu(sample.requests?.cpuMilliCores)} /{" "}
                              {cpu(sample.limits?.cpuMilliCores)}
                              <br />
                              Memory: {memory(
                                sample.requests?.memoryBytes,
                              )} / {memory(sample.limits?.memoryBytes)}
                            </>
                          )}
                        </td>
                        <td>
                          {new Date(sample.timestamp).toLocaleTimeString()}
                          <br />
                          {sample.windowSeconds}s window{" "}
                          {sample.stale && <Badge color="amber">Stale</Badge>}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
            {result.total > (result.items?.length ?? 0) && (
              <p className="muted">
                Showing {result.items.length} of {result.total} samples. Filter
                by namespace or inspect an individual resource.
              </p>
            )}
            {resource && result.items?.[0]?.containers.length > 0 && (
              <details>
                <summary>Container usage and configuration</summary>
                <ul>
                  {result.items[0].containers.map((container) => (
                    <li key={container.name}>
                      <b>{container.name}</b>: usage{" "}
                      {cpu(container.usage.cpuMilliCores)},{" "}
                      {memory(container.usage.memoryBytes)}; requests{" "}
                      {cpu(container.requests.cpuMilliCores)},{" "}
                      {memory(container.requests.memoryBytes)}; limits{" "}
                      {cpu(container.limits.cpuMilliCores)},{" "}
                      {memory(container.limits.memoryBytes)}.
                    </li>
                  ))}
                </ul>
              </details>
            )}
            <p className="muted">{result.notice}</p>
          </>
        )}
      </div>
    </article>
  );
}
