import { useEffect, useState, type FormEvent } from "react";
import { Button, TextField } from "@radix-ui/themes";
import {
  request,
  normalizeSelectorResult,
  type Resource,
  type SelectorResult,
} from "../api";
import { ResourceTable } from "./Resources";

export function SelectorSimulator({
  token,
  namespace,
  select,
}: {
  token: string;
  namespace: string;
  select: (resource: Resource) => void;
}) {
  const [selector, setSelector] = useState("");
  const [result, setResult] = useState<SelectorResult>();
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);

  useEffect(() => setResult(undefined), [namespace]);

  async function run(event: FormEvent) {
    event.preventDefault();
    const query = new URLSearchParams({ selector, namespace });
    setLoading(true);
    setError("");
    try {
      setResult(
        normalizeSelectorResult(
          await request<SelectorResult>("selectors?" + query, token),
        ),
      );
    } catch (e) {
      setError(e instanceof Error ? e.message : "Selector query failed");
      setResult(undefined);
    } finally {
      setLoading(false);
    }
  }

  return (
    <article className="panel selector-panel">
      <div className="panel-heading">
        <div>
          <h2>Selector simulator</h2>
          <p>Preview which cached Pods match a Kubernetes label selector.</p>
        </div>
      </div>
      <form className="toolbar" onSubmit={run}>
        <TextField.Root
          value={selector}
          onChange={(event) => {
            setSelector(event.target.value);
            setResult(undefined);
          }}
          placeholder="app=checkout,tier in (frontend,api)"
          aria-label="Kubernetes label selector"
          maxLength={512}
        />
        <Button type="submit" disabled={loading || !selector.trim()}>
          {loading ? "Matching…" : "Preview matches"}
        </Button>
      </form>
      {error && (
        <p className="alert" role="alert">
          {error}
        </p>
      )}
      {result && (
        <>
          <p className="muted selector-summary">
            {result.total} matching Pods
            {result.truncated ? " · showing first 100" : ""}
          </p>
          <p className={result.partial ? "notice" : "muted"}>{result.notice}</p>
          <ResourceTable rows={result.items} select={select} />
        </>
      )}
    </article>
  );
}
