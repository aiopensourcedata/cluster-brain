export type Resource = {
  id: string;
  kind: string;
  namespace: string;
  name: string;
  version: string;
  status: string;
  created: string;
  conditions: { type: string; status: string; reason?: string }[];
  containers: { name: string; image: string }[];
  revision?: string;
};
export type Event = {
  id: string;
  namespace: string;
  resourceId: string;
  type: string;
  reason: string;
  message: string;
  time: string;
};
export type Status = {
  version: string;
  synced: boolean;
  resources: Record<string, boolean>;
  watchErrorAt: Record<string, string>;
  ai: { enabled: boolean; reason: string };
  access: string;
};
export type Overview = {
  counts: Record<string, number>;
  podStates: Record<string, number>;
  nodeStates: Record<string, number>;
  workloads: Resource[];
  warnings: Event[];
  workloadsTruncated: boolean;
};
export type Graph = {
  nodes: Resource[];
  edges: {
    source: string;
    target: string;
    evidence: string;
    confidence: string;
  }[];
  truncated: boolean;
  notice: string;
};
export async function request<T>(
  path: string,
  token: string,
  signal?: AbortSignal,
): Promise<T> {
  const response = await fetch("/api/v1/" + path, {
    headers: { Authorization: "Bearer " + token },
    signal,
  });
  const body = await response.json();
  if (!response.ok) throw new Error(body.error?.message ?? "Request failed");
  return body as T;
}
