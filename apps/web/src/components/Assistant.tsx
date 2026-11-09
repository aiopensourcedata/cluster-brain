import { useEffect, useRef, useState } from "react";
import { Badge, Button, Checkbox, Select, TextArea } from "@radix-ui/themes";
import { BrainCircuit, Square, Send } from "lucide-react";
import {
  request,
  streamInvestigation,
  normalizeAIConfig,
  normalizeResourceList,
  normalizeScope,
  type AIConfig,
  type InvestigationScope,
  type ChatTurn,
  type ToolObservation,
  type Evidence,
  type Resource,
} from "../api";

export function Assistant({
  token,
  namespace,
  active,
  contextualTarget,
  onInspect,
  onSettings,
}: {
  token: string;
  namespace: string;
  active: boolean;
  contextualTarget?: Resource;
  onInspect: (r: Resource) => void;
  onSettings: () => void;
}) {
  const [config, setConfig] = useState<AIConfig>(),
    [resources, setResources] = useState<Resource[]>([]),
    [target, setTarget] = useState<Resource>(),
    [question, setQuestion] = useState(""),
    [consent, setConsent] = useState(false),
    [logs, setLogs] = useState(false),
    [related, setRelated] = useState(false),
    [structured, setStructured] = useState(false),
    [scope, setScope] = useState<InvestigationScope>(),
    [scopeError, setScopeError] = useState(""),
    [scopeLoading, setScopeLoading] = useState(false),
    [scopeRefresh, setScopeRefresh] = useState(0),
    [turns, setTurns] = useState<ChatTurn[]>([]),
    [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  const controller = useRef<AbortController | undefined>(undefined);
  const turnCounter = useRef(0);
  const previousNamespace = useRef(namespace);
  useEffect(() => {
    if (previousNamespace.current !== namespace) {
      controller.current?.abort();
      setTarget(undefined);
      setTurns([]);
      setConsent(false);
      previousNamespace.current = namespace;
    }
  }, [namespace]);
  useEffect(() => {
    if (!active) {
      controller.current?.abort();
      return;
    }
    const c = new AbortController();
    setError("");
    Promise.all([
      request<AIConfig>("ai/config", token, c.signal),
      request<{ items: Resource[] }>(
        "resources?" + new URLSearchParams({ namespace, limit: "200" }),
        token,
        c.signal,
      ),
    ])
      .then(([cfg, list]) => {
        setConfig(normalizeAIConfig(cfg));
        setResources(normalizeResourceList(list).items);
        setConsent(false);
        setLogs(false);
      })
      .catch((e) => {
        if (!c.signal.aborted) setError((e as Error).message);
      });
    return () => c.abort();
  }, [active, token, namespace]);
  useEffect(() => {
    if (contextualTarget) {
      controller.current?.abort();
      setTarget(contextualTarget);
      setConsent(false);
      setLogs(false);
      setTurns([]);
    }
  }, [contextualTarget]);
  useEffect(() => () => controller.current?.abort(), []);
  useEffect(() => {
    if (!active || !related || !target) {
      setScope(undefined);
      return;
    }
    const c = new AbortController();
    setScope(undefined);
    setScopeError("");
    setScopeLoading(true);
    setConsent(false);
    setLogs(false);
    request<InvestigationScope>(
      "ai/scope?" +
        new URLSearchParams({
          kind: target.kind,
          namespace: target.namespace,
          name: target.name,
        }),
      token,
      c.signal,
    )
      .then((value) => {
        if (!c.signal.aborted) {
          setScope(normalizeScope(value));
          setTurns([]);
        }
      })
      .catch((e) => {
        if (!c.signal.aborted) setScopeError((e as Error).message);
      })
      .finally(() => {
        if (!c.signal.aborted) setScopeLoading(false);
      });
    return () => c.abort();
  }, [active, related, target?.id, token, scopeRefresh]);
  const patch = (id: string, change: (turn: ChatTurn) => ChatTurn) =>
    setTurns((old) =>
      old.map((turn) => (turn.id === id ? change(turn) : turn)),
    );
  async function send() {
    if (
      !target ||
      !consent ||
      busy ||
      !config?.enabled ||
      turns.length >= 20 ||
      (related && (!scope || scopeLoading))
    )
      return;
    const c = new AbortController();
    controller.current = c;
    const prompt = question.trim();
    if (!prompt) return;
    const turnID = `turn-${++turnCounter.current}`;
    setTurns((old) => [
      ...old,
      {
        id: turnID,
        question: prompt,
        answer: "",
        evidence: [],
        observations: [],
        warnings: [],
        progress: "Starting investigation",
      },
    ]);
    setQuestion("");
    setBusy(true);
    setError("");
    const history = turns
      .filter((t) => !t.error && !t.cancelled && t.answer)
      .slice(-3)
      .flatMap((t) => [
        { role: "user", content: byteBound(t.question, 2000) },
        { role: "assistant", content: byteBound(t.answer, 2000) },
      ]);
    try {
      await streamInvestigation(
        token,
        {
          question: prompt,
          target: {
            kind: target.kind,
            namespace: target.namespace,
            name: target.name,
          },
          shareContext: consent,
          includeLogs: logs,
          includeRelated: related,
          ...(related ? { scopeVersion: scope?.version } : {}),
          history,
          responseFormat: structured ? "structured-v1" : "text",
        },
        c.signal,
        (event, data) => {
          const payload =
            data && typeof data === "object"
              ? (data as Record<string, unknown>)
              : {};
          if (
            event === "scope" &&
            typeof payload.version === "string" &&
            Array.isArray(payload.resources)
          )
            patch(turnID, (t) => ({
              ...t,
              scope: data as InvestigationScope,
            }));
          if (event === "progress")
            patch(turnID, (t) => ({
              ...t,
              progress:
                typeof payload.message === "string"
                  ? payload.message
                  : "Working",
            }));
          if (event === "evidence" && typeof payload.id === "string")
            patch(turnID, (t) => ({
              ...t,
              evidence: [...t.evidence, data as Evidence],
            }));
          if (
            event === "observation" &&
            typeof payload.text === "string" &&
            typeof payload.evidenceId === "string"
          )
            patch(turnID, (t) => ({
              ...t,
              observations: [...t.observations, data as ToolObservation],
            }));
          if (event === "diagnosis" && typeof payload.disposition === "string")
            patch(turnID, (t) => ({
              ...t,
              structuredDisposition: payload.disposition as string,
            }));
          if (event === "token" && typeof payload.text === "string") {
            const text = payload.text;
            patch(turnID, (t) => ({
              ...t,
              answer: t.answer + text,
            }));
          }
          if (event === "done") {
            const warnings = Array.isArray(payload.warnings)
              ? payload.warnings.filter(
                  (warning): warning is string => typeof warning === "string",
                )
              : [];
            patch(turnID, (t) => ({
              ...t,
              progress: undefined,
              warnings,
            }));
          }
          if (event === "error")
            patch(turnID, (t) => ({
              ...t,
              error:
                typeof payload.message === "string"
                  ? payload.message
                  : "Investigation failed",
              progress: undefined,
            }));
        },
      );
    } catch (e) {
      patch(turnID, (t) => ({
        ...t,
        progress: undefined,
        ...(c.signal.aborted
          ? { cancelled: true }
          : { error: (e as Error).message }),
      }));
    } finally {
      setBusy(false);
      setConsent(false);
      setLogs(false);
    }
  }
  const choices =
    contextualTarget && !resources.some((r) => r.id === contextualTarget.id)
      ? [contextualTarget, ...resources]
      : resources;
  return (
    <div className="assistant">
      <article className="panel assistant-header">
        <BrainCircuit size={28} />
        <div>
          <h2>Investigate with evidence</h2>
          <p className="muted">
            A selected resource, explicit tools, and inspectable evidence.
            Kubernetes access remains read-only.
          </p>
        </div>
        <Badge color={config?.enabled ? "teal" : "gray"}>
          {config?.enabled ? config.model : "AI disabled"}
        </Badge>
        <Button variant="soft" onClick={onSettings}>
          Provider settings
        </Button>
      </article>
      {error && (
        <p className="alert" role="alert">
          {error}
        </p>
      )}
      {!config?.enabled && (
        <div className="notice">
          Configure an AI provider and a model in Settings. The dashboard
          remains available without AI.
        </div>
      )}
      <article className="panel assistant-compose">
        {turns.length >= 20 && (
          <p className="notice">
            Conversation limit reached. Clear the conversation to start another
            investigation.
          </p>
        )}
        <label>Investigation target</label>
        <Select.Root
          value={target?.id}
          disabled={busy}
          onValueChange={(id) => {
            setTarget(choices.find((r) => r.id === id));
            setConsent(false);
            setLogs(false);
            setTurns([]);
          }}
        >
          <Select.Trigger
            aria-label="Investigation target"
            placeholder="Choose a resource"
          />
          <Select.Content>
            {choices.map((r) => (
              <Select.Item key={r.id} value={r.id}>
                {r.kind} · {r.namespace || "cluster"} / {r.name}
              </Select.Item>
            ))}
          </Select.Content>
        </Select.Root>
        <small>
          Showing up to 200 resources. Use the namespace filter or open
          “Investigate” from resource details.
        </small>
        <label className="check-label">
          <Checkbox
            checked={related}
            disabled={!config?.enabled || busy}
            onCheckedChange={(v) => {
              setRelated(v === true);
              setConsent(false);
              setLogs(false);
              setTurns([]);
              setScope(undefined);
            }}
          />{" "}
          Include confirmed related resources (review scope below)
        </label>
        {related && (
          <div className="investigation-scope">
            <h3>Investigation scope</h3>
            {scopeLoading && <p>Loading confirmed relationships…</p>}
            {scopeError && (
              <p className="form-error" role="alert">
                {scopeError}
              </p>
            )}
            {scope && (
              <>
                <p>
                  Up to eight resources, within three confirmed relationship
                  hops:
                </p>
                <ul>
                  {scope.resources.map((resource) => (
                    <li key={resource.id}>
                      {resource.kind}/
                      {resource.namespace && `${resource.namespace}/`}
                      {resource.name}
                    </li>
                  ))}
                </ul>
                <p className="muted">{scope.notice}</p>
                {(scope.partial || scope.truncated) && (
                  <p className="notice">
                    Scope or inventory is incomplete. Other resources may have
                    relevant evidence.
                  </p>
                )}
              </>
            )}
            <Button
              type="button"
              variant="soft"
              disabled={busy || scopeLoading || !target}
              onClick={() => {
                setConsent(false);
                setLogs(false);
                setTurns([]);
                setScopeRefresh((v) => v + 1);
              }}
            >
              Refresh scope
            </Button>
          </div>
        )}
        <label htmlFor="investigation-question">Your question</label>
        <TextArea
          id="investigation-question"
          aria-label="Cluster question"
          value={question}
          onChange={(e) => setQuestion(e.target.value)}
          maxLength={2000}
          placeholder="Why is this Pod pending? What evidence supports the likely cause?"
          disabled={busy}
          rows={3}
        />
        <label className="check-label">
          <Checkbox
            checked={consent}
            disabled={
              !config?.enabled || busy || (related && (!scope || scopeLoading))
            }
            onCheckedChange={(v) => setConsent(v === true)}
          />{" "}
          Send sanitized resource evidence and recent chat context to{" "}
          {config?.endpoint || "the configured model endpoint"} for this
          investigation.
        </label>
        <label className="check-label">
          <Checkbox
            checked={logs}
            disabled={
              !config?.logsEnabled ||
              busy ||
              (related
                ? !scope?.resources.some((resource) => resource.kind === "Pod")
                : target?.kind !== "Pod")
            }
            onCheckedChange={(v) => setLogs(v === true)}
          />{" "}
          {related
            ? "Also share recent sanitized logs from Pods in this scope (separate opt-in)."
            : "Also share recent sanitized logs (Pod target; separate opt-in)."}
        </label>
        <p className="muted">
          {config?.provider === "openrouter"
            ? "Evidence is sent to OpenRouter and its upstream model provider. "
            : config?.provider && config.provider !== "ollama"
              ? "Evidence is sent to the selected external AI provider. "
              : "The endpoint may forward requests externally. "}
          Redaction cannot guarantee that all sensitive prose is removed.
          Conversations stay in this tab’s memory.
        </p>
        <label className="check-label">
          <Checkbox
            checked={structured}
            disabled={busy || !config?.enabled}
            onCheckedChange={(v) => setStructured(v === true)}
          />{" "}
          Structured answer with observations, possible causes, and uncertainty.
        </label>
        <div className="form-actions">
          <Button
            disabled={
              !config?.enabled ||
              !target ||
              !consent ||
              (related && (!scope || scopeLoading)) ||
              !question.trim() ||
              turns.length >= 20 ||
              busy
            }
            onClick={() => void send()}
          >
            <Send size={15} /> Investigate
          </Button>
          {busy && (
            <Button
              color="red"
              variant="soft"
              onClick={() => controller.current?.abort()}
            >
              <Square size={14} /> Cancel
            </Button>
          )}
          <Button
            variant="ghost"
            disabled={busy || !turns.length}
            onClick={() => setTurns([])}
          >
            Clear conversation
          </Button>
        </div>
      </article>
      <div
        className="conversation"
        role="region"
        aria-label="Investigation conversation"
      >
        {turns.map((turn) => (
          <article className="panel chat-turn" key={turn.id}>
            <h3>{turn.question}</h3>
            {turn.observations.length > 0 && (
              <div className="tool-observations">
                <h4>Tool observations</h4>
                {turn.observations.map((o, n) => (
                  <p key={`${o.evidenceId}-${n}`}>
                    <Badge color="teal">[{o.evidenceId}]</Badge> {o.text}
                  </p>
                ))}
              </div>
            )}
            {turn.scope && (
              <details>
                <summary>
                  Approved investigation scope ({turn.scope.resources.length}{" "}
                  resources)
                </summary>
                <ul>
                  {turn.scope.resources.map((resource) => (
                    <li key={resource.id}>
                      {resource.kind}/
                      {resource.namespace && `${resource.namespace}/`}
                      {resource.name}
                    </li>
                  ))}
                </ul>
                <p className="muted">
                  Approved resources may have missing or truncated evidence;
                  inspect the tool outputs below.
                </p>
              </details>
            )}
            <h4>Model interpretation</h4>
            {turn.structuredDisposition && (
              <Badge
                color={
                  turn.structuredDisposition === "abstained" ? "amber" : "blue"
                }
              >
                {turn.structuredDisposition === "abstained"
                  ? "Diagnosis withheld"
                  : "Structured answer"}
              </Badge>
            )}
            <div className="model-answer">
              {turn.answer ||
                (!turn.progress && !turn.error && !turn.cancelled
                  ? "No model answer returned."
                  : "")}
            </div>
            {turn.progress && (
              <p className="muted" role="status">
                {turn.progress}…
              </p>
            )}
            {turn.cancelled && (
              <p className="notice">
                Investigation cancelled. Partial text is incomplete.
              </p>
            )}
            {turn.error && (
              <p className="form-error" role="alert">
                {turn.error}
              </p>
            )}
            {turn.warnings.map((w, n) => (
              <p className="notice" key={`${turn.id}-warning-${n}`}>
                {w}
              </p>
            ))}
            {turn.evidence.length > 0 && (
              <>
                <h4>Evidence examined</h4>
                <div className="evidence-list">
                  {turn.evidence.map((e) => (
                    <details key={e.id} id={`${turn.id}-${e.id}`}>
                      <summary>
                        <Badge color="teal">{e.id}</Badge> {e.tool} ·{" "}
                        {e.target.kind}/{e.target.name}
                      </summary>
                      <small>
                        Collected {new Date(e.collectedAt).toLocaleString()} ·
                        resource version {e.version || "unavailable"}
                      </small>
                      {e.notice && <p className="muted">{e.notice}</p>}
                      <pre>{JSON.stringify(e.data, null, 2)}</pre>
                      <Button
                        size="1"
                        variant="soft"
                        onClick={() => {
                          const r = [
                            ...(turn.scope?.resources ?? []),
                            ...resources,
                          ].find(
                            (r) =>
                              r.kind === e.target.kind &&
                              r.namespace === e.target.namespace &&
                              r.name === e.target.name,
                          );
                          if (r) onInspect(r);
                        }}
                      >
                        Inspect target
                      </Button>
                    </details>
                  ))}
                </div>
              </>
            )}
            <small className="muted">
              Generated analysis may be wrong. Verify claims against the
              evidence; no cluster actions were executed.
            </small>
          </article>
        ))}
      </div>
    </div>
  );
}

function byteBound(value: string, maxBytes: number): string {
  const encoded = new TextEncoder().encode(value);
  if (encoded.length <= maxBytes) return value;
  return new TextDecoder().decode(encoded.slice(0, maxBytes)).replace(/�$/, "");
}
