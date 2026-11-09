import { useEffect, useRef, useState } from "react";
import { Button, Checkbox, Select } from "@radix-ui/themes";
import {
  request,
  normalizeLogResult,
  type Resource,
  type LogResult,
} from "../api";
export function LogViewer({
  resource,
  token,
  enabled,
}: {
  resource: Resource;
  token: string;
  enabled: boolean;
}) {
  const [container, setContainer] = useState(
      resource.containers[0]?.name ?? "",
    ),
    [previous, setPrevious] = useState(false),
    [result, setResult] = useState<LogResult>(),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false);
  const active = useRef<AbortController | undefined>(undefined);
  useEffect(() => () => active.current?.abort(), [resource.id]);
  async function load() {
    active.current?.abort();
    const c = new AbortController();
    active.current = c;
    setBusy(true);
    setError("");
    try {
      const q = new URLSearchParams({
        namespace: resource.namespace,
        name: resource.name,
        container,
        lines: "100",
        previous: String(previous),
      });
      const data = await request<LogResult>("logs?" + q, token, c.signal);
      if (!c.signal.aborted) setResult(normalizeLogResult(data));
    } catch (e) {
      if (!c.signal.aborted) setError((e as Error).message);
    } finally {
      if (!c.signal.aborted) setBusy(false);
    }
  }
  if (!enabled)
    return (
      <p className="muted">
        Pod logs are disabled. Enable features.logs in Helm to grant bounded,
        read-only log access.
      </p>
    );
  return (
    <div className="log-viewer">
      <p className="muted">
        Last hour, at most 100 lines / 32 KiB. Redaction is best effort; output
        may contain sensitive prose.
      </p>
      <div className="form-actions">
        <Select.Root
          value={container}
          onValueChange={(v) => {
            setContainer(v);
            setResult(undefined);
          }}
        >
          <Select.Trigger aria-label="Log container" />
          <Select.Content>
            {resource.containers.map((c) => (
              <Select.Item key={c.name} value={c.name}>
                {c.name}
              </Select.Item>
            ))}
          </Select.Content>
        </Select.Root>
        <label className="check-label">
          <Checkbox
            checked={previous}
            onCheckedChange={(v) => setPrevious(v === true)}
          />{" "}
          Previous container
        </label>
        <Button disabled={busy || !container} onClick={() => void load()}>
          {busy ? "Loading…" : "Load recent logs"}
        </Button>
      </div>
      {error && (
        <p role="alert" className="form-error">
          {error}
        </p>
      )}
      {result && (
        <>
          <pre aria-label="Recent container logs" className="logs-output">
            {result.text || "No logs in the available window."}
          </pre>
          <small>
            {result.truncated ? "Output truncated. " : ""}
            {result.notice}
          </small>
        </>
      )}
    </div>
  );
}
