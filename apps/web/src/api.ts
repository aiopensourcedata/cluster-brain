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
  partial?: boolean;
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
    if (result === undefined || result === null || typeof result !== "object")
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
  id: string;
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

function record(value: unknown): Record<string, unknown> | undefined {
  return typeof value === "object" && value !== null && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : undefined;
}
function text(value: unknown, fallback = ""): string {
  return typeof value === "string" ? value : fallback;
}
function count(value: unknown, fallback = 0): number {
  return typeof value === "number" && Number.isFinite(value) ? value : fallback;
}
function flag(value: unknown): boolean {
  return value === true;
}
function numberMap(value: unknown): Record<string, number> {
  const source = record(value);
  const out: Record<string, number> = {};
  if (!source) return out;
  for (const [key, item] of Object.entries(source))
    if (typeof item === "number" && Number.isFinite(item)) out[key] = item;
  return out;
}
function stringMap(value: unknown): Record<string, string> {
  const source = record(value);
  const out: Record<string, string> = {};
  if (!source) return out;
  for (const [key, item] of Object.entries(source))
    if (typeof item === "string") out[key] = item;
  return out;
}
function conditionList(value: unknown): Resource["conditions"] {
  if (!Array.isArray(value)) return [];
  return value.flatMap((item) => {
    const source = record(item);
    if (!source || typeof source.type !== "string") return [];
    return [
      {
        type: source.type,
        status: text(source.status),
        reason: typeof source.reason === "string" ? source.reason : undefined,
      },
    ];
  });
}
function containerList(value: unknown): Resource["containers"] {
  if (!Array.isArray(value)) return [];
  return value.flatMap((item) => {
    const source = record(item);
    if (!source || typeof source.name !== "string") return [];
    return [{ name: source.name, image: text(source.image) }];
  });
}
function asResource(value: unknown): Resource | undefined {
  const source = record(value);
  if (
    !source ||
    typeof source.id !== "string" ||
    typeof source.kind !== "string" ||
    typeof source.name !== "string"
  )
    return undefined;
  return {
    id: source.id,
    kind: source.kind,
    namespace: text(source.namespace),
    name: source.name,
    version: text(source.version),
    status: text(source.status),
    created: text(source.created),
    conditions: conditionList(source.conditions),
    containers: containerList(source.containers),
    revision: typeof source.revision === "string" ? source.revision : undefined,
  };
}
export function normalizeResources(value: unknown): Resource[] {
  return Array.isArray(value)
    ? value.flatMap((item) => {
        const resource = asResource(item);
        return resource ? [resource] : [];
      })
    : [];
}
export function normalizeStatus(value: unknown): Status {
  const source = record(value) ?? {};
  const ai = record(source.ai) ?? {};
  const metrics = record(source.metrics);
  return {
    version: text(source.version),
    synced: flag(source.synced),
    resources: Object.fromEntries(
      Object.entries(record(source.resources) ?? {}).map(([key, item]) => [
        key,
        flag(item),
      ]),
    ),
    watchErrorAt: stringMap(source.watchErrorAt),
    ai: {
      enabled: flag(ai.enabled),
      reason: typeof ai.reason === "string" ? ai.reason : undefined,
      provider: typeof ai.provider === "string" ? ai.provider : undefined,
      model: typeof ai.model === "string" ? ai.model : undefined,
    },
    logsEnabled: flag(source.logsEnabled),
    metrics: metrics ? { enabled: flag(metrics.enabled) } : undefined,
    access: text(source.access),
  };
}
export function normalizeAIConfig(value: unknown): AIConfig {
  const source = record(value) ?? {};
  return {
    allowPaidModels: flag(source.allowPaidModels),
    contextTokens: count(source.contextTokens),
    available: flag(source.available),
    enabled: flag(source.enabled),
    provider: text(source.provider),
    model: text(source.model),
    endpoint: text(source.endpoint),
    credentialConfigured: flag(source.credentialConfigured),
    allowedEndpoints: Array.isArray(source.allowedEndpoints)
      ? source.allowedEndpoints.filter(
          (item): item is string => typeof item === "string",
        )
      : [],
    logsEnabled: flag(source.logsEnabled),
    notice: text(source.notice),
  };
}
export function normalizeOverview(value: unknown): Overview {
  const source = record(value) ?? {};
  const findings = record(source.findings);
  return {
    findings: findings ? normalizeFindingResult(findings) : undefined,
    counts: numberMap(source.counts),
    podStates: numberMap(source.podStates),
    nodeStates: numberMap(source.nodeStates),
    workloads: normalizeResources(source.workloads),
    warnings: Array.isArray(source.warnings)
      ? (source.warnings as Event[])
      : [],
    warningGroups: Array.isArray(source.warningGroups)
      ? (source.warningGroups as EventGroup[])
      : [],
    workloadsTruncated: flag(source.workloadsTruncated),
  };
}
export function normalizeFindingResult(value: unknown): FindingResult {
  const source = record(value) ?? {};
  const items = Array.isArray(source.items)
    ? source.items.flatMap((item) => {
        const finding = record(item);
        const resource = asResource(finding?.resource);
        if (
          !finding ||
          typeof finding.id !== "string" ||
          typeof finding.code !== "string" ||
          typeof finding.title !== "string" ||
          !resource
        )
          return [];
        const evidence = record(finding.evidence);
        const severity: Finding["severity"] =
          finding.severity === "critical" ? "critical" : "warning";
        return [
          {
            id: finding.id,
            code: finding.code,
            severity,
            title: finding.title,
            resource,
            evidence: {
              field: text(evidence?.field),
              value: text(evidence?.value),
              container:
                typeof evidence?.container === "string"
                  ? evidence.container
                  : undefined,
            },
            pendingBlockers: Array.isArray(finding.pendingBlockers)
              ? (finding.pendingBlockers as Finding["pendingBlockers"])
              : [],
            details: Array.isArray(finding.details)
              ? (finding.details as Finding["details"])
              : [],
            nextSteps: Array.isArray(finding.nextSteps)
              ? finding.nextSteps.filter(
                  (step): step is string => typeof step === "string",
                )
              : [],
          },
        ];
      })
    : [];
  return {
    items,
    total: count(source.total, items.length),
    partial: flag(source.partial),
    notice: text(source.notice),
  };
}
export function normalizeScope(value: unknown): InvestigationScope {
  const source = record(value) ?? {};
  const root = record(source.root) ?? {};
  return {
    root: {
      kind: text(root.kind),
      namespace: text(root.namespace),
      name: text(root.name),
    },
    resources: normalizeResources(source.resources),
    relationships: Array.isArray(source.relationships)
      ? (source.relationships as InvestigationScope["relationships"])
      : [],
    version: text(source.version),
    truncated: flag(source.truncated),
    partial: flag(source.partial),
    notice: text(source.notice),
  };
}
export function normalizeLogResult(value: unknown): LogResult {
  const source = record(value) ?? {};
  return {
    text: text(source.text),
    truncated: flag(source.truncated),
    notice: text(source.notice),
  };
}
export function normalizeGraph(value: unknown): Graph {
  const source = record(value) ?? {};
  return {
    nodes: normalizeResources(source.nodes),
    edges: Array.isArray(source.edges) ? (source.edges as Graph["edges"]) : [],
    truncated: flag(source.truncated),
    partial: flag(source.partial),
    notice: text(source.notice),
  };
}
export function normalizeResourceList(value: unknown): {
  items: Resource[];
  total: number;
} {
  const source = record(value) ?? {};
  const items = normalizeResources(source.items);
  return { items, total: count(source.total, items.length) };
}
export type CRDSchemaField = {
  path: string;
  type: string;
  required: boolean;
  depth: number;
};
export type CRDVersion = {
  name: string;
  served: boolean;
  storage: boolean;
  schema: CRDSchemaField[];
  schemaTruncated: boolean;
};
export type CRD = {
  name: string;
  group: string;
  plural: string;
  kind: string;
  scope: string;
  status: string;
  versions: CRDVersion[];
  truncated: boolean;
};
export type CRDResult = {
  items: CRD[];
  total: number;
  truncated: boolean;
  partial: boolean;
  notice: string;
};
export function normalizeCRDResult(value: unknown): CRDResult {
  const source = record(value) ?? {};
  const items = Array.isArray(source.items)
    ? source.items.flatMap((item) => {
        const crd = record(item);
        if (!crd || typeof crd.name !== "string") return [];
        const versions = Array.isArray(crd.versions)
          ? crd.versions.flatMap((rawVersion) => {
              const version = record(rawVersion);
              if (!version || typeof version.name !== "string") return [];
              const schema = Array.isArray(version.schema)
                ? version.schema.flatMap((rawField) => {
                    const field = record(rawField);
                    if (!field || typeof field.path !== "string") return [];
                    return [
                      {
                        path: field.path,
                        type: text(field.type),
                        required: flag(field.required),
                        depth: count(field.depth),
                      },
                    ];
                  })
                : [];
              return [
                {
                  name: version.name,
                  served: flag(version.served),
                  storage: flag(version.storage),
                  schema,
                  schemaTruncated: flag(version.schemaTruncated),
                },
              ];
            })
          : [];
        return [
          {
            name: crd.name,
            group: text(crd.group),
            plural: text(crd.plural),
            kind: text(crd.kind),
            scope: text(crd.scope),
            status: text(crd.status),
            versions,
            truncated: flag(crd.truncated),
          },
        ];
      })
    : [];
  return {
    items,
    total: count(source.total, items.length),
    truncated: flag(source.truncated),
    partial: flag(source.partial),
    notice: text(source.notice),
  };
}

export type JobEntry = {
  resource: Resource;
  cronJob?: string;
  active: number;
  succeeded: number;
  failed: number;
  backoffLimit: number;
  backoffLimitDefault: boolean;
  backoffLimitReached: boolean;
  startedAt?: string;
  completedAt?: string;
};
export type JobHistoryResult = {
  items: JobEntry[];
  total: number;
  truncated: boolean;
  partial: boolean;
  notice: string;
};
export function normalizeJobHistory(value: unknown): JobHistoryResult {
  const source = record(value) ?? {};
  const items = Array.isArray(source.items)
    ? source.items.flatMap((item) => {
        const entry = record(item);
        const resource = asResource(entry?.resource);
        if (!entry || !resource) return [];
        return [
          {
            resource,
            cronJob:
              typeof entry.cronJob === "string" ? entry.cronJob : undefined,
            active: count(entry.active),
            succeeded: count(entry.succeeded),
            failed: count(entry.failed),
            backoffLimit: count(entry.backoffLimit),
            backoffLimitDefault: flag(entry.backoffLimitDefault),
            backoffLimitReached: flag(entry.backoffLimitReached),
            startedAt:
              typeof entry.startedAt === "string" ? entry.startedAt : undefined,
            completedAt:
              typeof entry.completedAt === "string"
                ? entry.completedAt
                : undefined,
          },
        ];
      })
    : [];
  return {
    items,
    total: count(source.total, items.length),
    truncated: flag(source.truncated),
    partial: flag(source.partial),
    notice: text(source.notice),
  };
}

export type SelectorResult = {
  items: Resource[];
  total: number;
  truncated: boolean;
  partial: boolean;
  notice: string;
};
export function normalizeSelectorResult(value: unknown): SelectorResult {
  const source = record(value) ?? {};
  const items = normalizeResources(source.items);
  return {
    items,
    total: count(source.total, items.length),
    truncated: flag(source.truncated),
    partial: flag(source.partial),
    notice: text(source.notice),
  };
}

export type DrainPreviewPod = {
  resource: Resource;
  disposition: string;
  warnings?: string[];
  pdbs?: string[];
};
export type DrainPreviewResult = {
  node: Resource;
  pods: DrainPreviewPod[];
  totalPods: number;
  evictable: number;
  skipped: number;
  unmanaged: number;
  budgets: {
    namespace: string;
    name: string;
    matchingPods: number;
    disruptionsAllowed: number;
    allowanceKnown: boolean;
  }[];
  partial: boolean;
  truncated: boolean;
  notice: string;
};
function emptyResource(): Resource {
  return {
    id: "",
    kind: "",
    namespace: "",
    name: "",
    version: "",
    status: "",
    created: "",
    conditions: [],
    containers: [],
  };
}
export function normalizeDrainPreview(value: unknown): DrainPreviewResult {
  const source = record(value) ?? {};
  const pods = Array.isArray(source.pods)
    ? source.pods.flatMap((item) => {
        const pod = record(item);
        const resource = asResource(pod?.resource);
        if (!pod || !resource) return [];
        return [
          {
            resource,
            disposition: text(pod.disposition),
            warnings: Array.isArray(pod.warnings)
              ? pod.warnings.filter(
                  (warning): warning is string => typeof warning === "string",
                )
              : [],
            pdbs: Array.isArray(pod.pdbs)
              ? pod.pdbs.filter((pdb): pdb is string => typeof pdb === "string")
              : [],
          },
        ];
      })
    : [];
  const budgets = Array.isArray(source.budgets)
    ? source.budgets.flatMap((item) => {
        const budget = record(item);
        if (!budget || typeof budget.name !== "string") return [];
        return [
          {
            namespace: text(budget.namespace),
            name: budget.name,
            matchingPods: count(budget.matchingPods),
            disruptionsAllowed: count(budget.disruptionsAllowed),
            allowanceKnown: flag(budget.allowanceKnown),
          },
        ];
      })
    : [];
  return {
    node: asResource(source.node) ?? emptyResource(),
    pods,
    totalPods: count(source.totalPods, pods.length),
    evictable: count(source.evictable),
    skipped: count(source.skipped),
    unmanaged: count(source.unmanaged),
    budgets,
    partial: flag(source.partial),
    truncated: flag(source.truncated),
    notice: text(source.notice),
  };
}

export type MetricResourcesResult = {
  cpuMilliCores: number | null;
  memoryBytes: number | null;
};
export type MetricContainerResult = {
  name: string;
  usage: MetricResourcesResult;
  requests: MetricResourcesResult;
  limits: MetricResourcesResult;
};
export function normalizeMetricsResult(value: unknown): MetricsResult {
  const source = record(value) ?? {};
  const metricResources = (raw: unknown): MetricResourcesResult => {
    const resource = record(raw) ?? {};
    return {
      cpuMilliCores:
        typeof resource.cpuMilliCores === "number"
          ? resource.cpuMilliCores
          : null,
      memoryBytes:
        typeof resource.memoryBytes === "number" ? resource.memoryBytes : null,
    };
  };
  const items = Array.isArray(source.items)
    ? source.items.flatMap((item) => {
        const sample = record(item);
        if (
          !sample ||
          typeof sample.id !== "string" ||
          typeof sample.kind !== "string" ||
          typeof sample.name !== "string"
        )
          return [];
        const containers = Array.isArray(sample.containers)
          ? sample.containers.flatMap((rawContainer) => {
              const container = record(rawContainer);
              if (!container || typeof container.name !== "string") return [];
              return [
                {
                  name: container.name,
                  usage: metricResources(container.usage),
                  requests: metricResources(container.requests),
                  limits: metricResources(container.limits),
                },
              ];
            })
          : [];
        return [
          {
            id: sample.id,
            kind: sample.kind,
            namespace: text(sample.namespace),
            name: sample.name,
            timestamp: text(sample.timestamp),
            windowSeconds: count(sample.windowSeconds),
            stale: flag(sample.stale),
            usage: metricResources(sample.usage),
            requests: record(sample.requests)
              ? metricResources(sample.requests)
              : undefined,
            limits: record(sample.limits)
              ? metricResources(sample.limits)
              : undefined,
            allocatable: record(sample.allocatable)
              ? metricResources(sample.allocatable)
              : undefined,
            containers,
          },
        ];
      })
    : [];
  const kinds: MetricsResult["kinds"] = {};
  for (const [kind, raw] of Object.entries(record(source.kinds) ?? {})) {
    const availability = record(raw) ?? {};
    kinds[kind] = {
      status: text(availability.status),
      reason:
        typeof availability.reason === "string"
          ? availability.reason
          : undefined,
      collectedAt:
        typeof availability.collectedAt === "string"
          ? availability.collectedAt
          : undefined,
      truncated: flag(availability.truncated),
    };
  }
  return {
    status: text(source.status),
    reason: text(source.reason),
    items,
    total: count(source.total, items.length),
    kinds,
    notice: text(source.notice),
  };
}

export type NotificationDelivery = {
  status: string;
  lastAttempt?: string;
  lastSuccess?: string;
};
export type NotificationConfig = {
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
  telegramConfigured: boolean;
  teamsConfigured: boolean;
  slackConfigured: boolean;
  discordConfigured: boolean;
  customConfigured: boolean;
  signalConfigured: boolean;
  customDelivery: NotificationDelivery;
  signalDelivery: NotificationDelivery;
  slackDelivery: NotificationDelivery;
  discordDelivery: NotificationDelivery;
  telegramDelivery: NotificationDelivery;
  teamsDelivery: NotificationDelivery;
  notice: string;
};
export function normalizeNotificationConfig(
  value: unknown,
): NotificationConfig {
  const source = record(value) ?? {};
  const delivery = (raw: unknown): NotificationDelivery => {
    const item = record(raw) ?? {};
    return {
      status: text(item.status),
      lastAttempt:
        typeof item.lastAttempt === "string" ? item.lastAttempt : undefined,
      lastSuccess:
        typeof item.lastSuccess === "string" ? item.lastSuccess : undefined,
    };
  };
  return {
    enabled: flag(source.enabled),
    shareMetadata: flag(source.shareMetadata),
    telegramEnabled: flag(source.telegramEnabled),
    teamsEnabled: flag(source.teamsEnabled),
    slackEnabled: flag(source.slackEnabled),
    discordEnabled: flag(source.discordEnabled),
    customEnabled: flag(source.customEnabled),
    signalEnabled: flag(source.signalEnabled),
    chatId: text(source.chatId),
    minimumSeverity: text(source.minimumSeverity, "critical"),
    namespaces: Array.isArray(source.namespaces)
      ? source.namespaces.filter(
          (namespace): namespace is string => typeof namespace === "string",
        )
      : [],
    repeatMinutes: count(source.repeatMinutes, 60),
    telegramConfigured: flag(source.telegramConfigured),
    teamsConfigured: flag(source.teamsConfigured),
    slackConfigured: flag(source.slackConfigured),
    discordConfigured: flag(source.discordConfigured),
    customConfigured: flag(source.customConfigured),
    signalConfigured: flag(source.signalConfigured),
    customDelivery: delivery(source.customDelivery),
    signalDelivery: delivery(source.signalDelivery),
    slackDelivery: delivery(source.slackDelivery),
    discordDelivery: delivery(source.discordDelivery),
    telegramDelivery: delivery(source.telegramDelivery),
    teamsDelivery: delivery(source.teamsDelivery),
    notice: text(source.notice),
  };
}

export type ResourceDetailsResult = {
  resource: Resource;
  events: Event[];
};
export function normalizeResourceDetails(
  value: unknown,
): ResourceDetailsResult {
  const source = record(value) ?? {};
  return {
    resource: asResource(source.resource) ?? emptyResource(),
    events: Array.isArray(source.events) ? (source.events as Event[]) : [],
  };
}

export function normalizeModels(value: unknown): AIModel[] {
  const source = record(value) ?? {};
  return Array.isArray(source.models)
    ? source.models.flatMap((item) => {
        const model = record(item);
        if (!model || typeof model.id !== "string") return [];
        return [
          {
            id: model.id,
            name: text(model.name, model.id),
            free: flag(model.free),
            contextLength:
              typeof model.contextLength === "number"
                ? model.contextLength
                : undefined,
          },
        ];
      })
    : [];
}
