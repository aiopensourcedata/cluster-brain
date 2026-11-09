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
  firstSeen?: string;
  count?: number;
};
export type EventGroup = {
  id: string;
  namespace: string;
  resourceId: string;
  type: string;
  reason: string;
  message: string;
  firstSeen: string;
  lastSeen: string;
  count: number;
  eventIds: string[];
  truncated: boolean;
};
export type Status = {
  version: string;
  synced: boolean;
  resources: Record<string, boolean>;
  watchErrorAt: Record<string, string>;
  ai: { enabled: boolean; reason?: string; provider?: string; model?: string };
  logsEnabled: boolean;
  metrics?: { enabled: boolean };
  access: string;
};
export type Finding = {
  id: string;
  code: string;
  severity: "critical" | "warning";
  title: string;
  resource: Resource;
  evidence: { field: string; value: string; container?: string };
  pendingBlockers?: {
    code: string;
    title: string;
    summary: string;
    evidence: {
      eventId: string;
      reason: string;
      lastSeen?: string;
      count?: number;
      message?: string;
    }[];
  }[];
  details?: { field: string; value: string; note?: string }[];
  nextSteps: string[];
};
export type FindingResult = {
  items: Finding[];
  total: number;
  partial: boolean;
  notice: string;
};
export type Overview = {
  findings?: FindingResult;
  counts: Record<string, number>;
  podStates: Record<string, number>;
  nodeStates: Record<string, number>;
  workloads: Resource[];
  warnings: Event[];
  warningGroups?: EventGroup[];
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
export class APIError extends Error {
  constructor(
    public status: number,
    message: string,
  ) {
    super(message);
    this.name = "APIError";
  }
}
const requestTimeoutMs = 15_000;
const streamTimeoutMs = 130_000;

export async function request<T>(
  path: string,
  token: string,
  signal?: AbortSignal,
  body?: unknown,
  method?: "POST" | "PUT",
): Promise<T> {
  const controller = new AbortController();
  const timer = setTimeout(
    () =>
      controller.abort(new DOMException("Request timed out", "TimeoutError")),
    requestTimeoutMs,
  );
  const forwardAbort = () => controller.abort(signal?.reason);
  if (signal) {
    if (signal.aborted) controller.abort(signal.reason);
    else signal.addEventListener("abort", forwardAbort, { once: true });
  }
  try {
    const response = await fetch("/api/v1/" + path, {
      headers: {
        Authorization: "Bearer " + token,
        ...(body ? { "Content-Type": "application/json" } : {}),
      },
      method: method ?? (body ? "PUT" : "GET"),
      body: body ? JSON.stringify(body) : undefined,
      signal: controller.signal,
    });
    const result = await response.json().catch(() => undefined);
    if (!response.ok)
      throw new APIError(
        response.status,
        result?.error?.message ?? "Request failed",
      );
    if (result === undefined)
      throw new Error("The server returned an invalid response");
    return result as T;
  } finally {
    clearTimeout(timer);
    signal?.removeEventListener("abort", forwardAbort);
  }
}

export type AIModel = {
  id: string;
  name: string;
  free: boolean;
  contextLength?: number;
};

export type AIConfig = {
  allowPaidModels: boolean;
  contextTokens: number;
  available: boolean;
  enabled: boolean;
  provider: string;
  model: string;
  endpoint: string;
  credentialConfigured: boolean;
  allowedEndpoints: string[];
  logsEnabled: boolean;
  notice: string;
};
export type Evidence = {
  id: string;
  tool: string;
  target: { kind: string; namespace: string; name: string };
  collectedAt: string;
  version: string;
  data: unknown;
  notice?: string;
};
export type LogResult = { text: string; truncated: boolean; notice: string };
export type ToolObservation = { text: string; evidenceId: string };
export type InvestigationScope = {
  root: { kind: string; namespace: string; name: string };
  resources: Resource[];
  relationships: {
    source: string;
    target: string;
    evidence: string;
    confidence: string;
  }[];
  version: string;
  truncated: boolean;
  partial: boolean;
  notice: string;
};
export type ChatTurn = {
  structuredDisposition?: string;
  scope?: InvestigationScope;
  observations: ToolObservation[];
  question: string;
  answer: string;
  evidence: Evidence[];
  warnings: string[];
  error?: string;
  progress?: string;
  cancelled?: boolean;
};
function parseSSEFrame(
  frame: string,
): { event: string; data: string } | undefined {
  let event = "message";
  const data: string[] = [];
  for (const line of frame.split(/\r?\n/)) {
    if (line === "" || line.startsWith(":")) continue;
    const separator = line.indexOf(":");
    const field = separator === -1 ? line : line.slice(0, separator);
    let value = separator === -1 ? "" : line.slice(separator + 1);
    if (value.startsWith(" ")) value = value.slice(1);
    if (field === "event") event = value;
    else if (field === "data") data.push(value);
  }
  return data.length ? { event, data: data.join("\n") } : undefined;
}

export async function streamInvestigation(
  token: string,
  body: unknown,
  signal: AbortSignal,
  onEvent: (event: string, data: unknown) => void,
): Promise<void> {
  const controller = new AbortController();
  const timer = setTimeout(
    () =>
      controller.abort(new DOMException("Stream timed out", "TimeoutError")),
    streamTimeoutMs,
  );
  const forwardAbort = () => controller.abort(signal.reason);
  if (signal.aborted) controller.abort(signal.reason);
  else signal.addEventListener("abort", forwardAbort, { once: true });
  try {
    const response = await fetch("/api/v1/ai/chat", {
      method: "POST",
      headers: {
        Authorization: "Bearer " + token,
        "Content-Type": "application/json",
      },
      body: JSON.stringify(body),
      signal: controller.signal,
    });
    if (!response.ok) {
      const text = await response.text().catch(() => "");
      let message = `Investigation failed (HTTP ${response.status})`;
      try {
        message = JSON.parse(text)?.error?.message ?? message;
      } catch {
        // Keep the status-based message for a non-JSON proxy response.
      }
      throw new Error(message);
    }
    if (!response.body) throw new Error("Streaming is unavailable");
    const reader = response.body.getReader(),
      decoder = new TextDecoder();
    let pending = "",
      complete = false;
    const dispatch = (frame: string) => {
      const parsed = parseSSEFrame(frame);
      if (!parsed || !parsed.data) return;
      let data: unknown;
      try {
        data = JSON.parse(parsed.data);
      } catch {
        throw new Error("The server sent an invalid stream event");
      }
      onEvent(parsed.event, data);
      if (parsed.event === "done" || parsed.event === "error") complete = true;
    };
    try {
      while (true) {
        const { done, value } = await reader.read();
        if (done) break;
        pending += decoder.decode(value, { stream: true });
        // Normalize line endings, including CRLF split across chunks, so the
        // frame delimiter is always \n\n.
        pending = pending.replace(/\r\n/g, "\n").replace(/\r/g, "\n");
        if (pending.length > 256 * 1024)
          throw new Error("Stream event exceeded its limit");
        let end;
        while ((end = pending.indexOf("\n\n")) >= 0) {
          const frame = pending.slice(0, end);
          pending = pending.slice(end + 2);
          dispatch(frame);
        }
      }
      pending += decoder.decode();
      pending = pending.replace(/\r\n/g, "\n").replace(/\r/g, "\n");
      if (pending.trim()) dispatch(pending);
      if (!complete)
        throw new Error("The stream ended before the investigation completed");
    } finally {
      await reader.cancel().catch(() => {});
      reader.releaseLock();
    }
  } finally {
    clearTimeout(timer);
    signal.removeEventListener("abort", forwardAbort);
  }
}

export type MetricResources = {
  cpuMilliCores: number | null;
  memoryBytes: number | null;
};
export type MetricSample = {
  id: string;
  kind: string;
  namespace: string;
  name: string;
  timestamp: string;
  windowSeconds: number;
  stale: boolean;
  usage: MetricResources;
  requests?: MetricResources;
  limits?: MetricResources;
  allocatable?: MetricResources;
  containers: {
    name: string;
    usage: MetricResources;
    requests: MetricResources;
    limits: MetricResources;
  }[];
};
export type MetricsResult = {
  status: string;
  reason: string;
  items: MetricSample[];
  total: number;
  kinds: Record<
    string,
    {
      status: string;
      reason?: string;
      collectedAt?: string;
      truncated: boolean;
    }
  >;
  notice: string;
};
