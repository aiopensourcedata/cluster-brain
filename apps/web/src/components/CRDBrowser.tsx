import { useEffect, useState } from "react";
import { Badge, Button, TextField } from "@radix-ui/themes";
import { request } from "../api";

type SchemaField = {
  path: string;
  type: string;
  required: boolean;
  depth: number;
};
type CRDVersion = {
  name: string;
  served: boolean;
  storage: boolean;
  schema: SchemaField[];
  schemaTruncated: boolean;
};
type CRD = {
  name: string;
  group: string;
  plural: string;
  kind: string;
  scope: string;
  status: string;
  versions: CRDVersion[];
  truncated: boolean;
};
type Result = {
  items: CRD[];
  total: number;
  truncated: boolean;
  partial: boolean;
  notice: string;
};

export function CRDBrowser({ token }: { token: string }) {
  const [result, setResult] = useState<Result>();
  const [selected, setSelected] = useState("");
  const [search, setSearch] = useState("");
  const [error, setError] = useState("");
  const [refresh, setRefresh] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    setError("");
    request<Result>("crds", token, controller.signal)
      .then((value) => {
        if (!controller.signal.aborted) {
          setResult(value);
          setSelected((current) =>
            value.items.some((crd) => crd.name === current)
              ? current
              : (value.items[0]?.name ?? ""),
          );
        }
      })
      .catch((reason) => {
        if (!controller.signal.aborted)
          setError(
            reason instanceof Error
              ? reason.message
              : "CRD inventory unavailable",
          );
      });
    return () => controller.abort();
  }, [refresh, token]);

  const visible = (result?.items ?? []).filter((crd) =>
    `${crd.name} ${crd.group} ${crd.kind}`
      .toLowerCase()
      .includes(search.toLowerCase()),
  );
  const current = visible.find((crd) => crd.name === selected);

  return (
    <article className="panel">
      <div className="panel-heading">
        <div>
          <h2>Custom Resource Definitions</h2>
          <p>
            Installed CRD names, scope, served versions, and structural schema.
          </p>
        </div>
        <Button variant="soft" onClick={() => setRefresh((value) => value + 1)}>
          Refresh
        </Button>
      </div>
      <p className={result?.partial ? "notice" : "muted"}>
        {result?.notice ?? "Loading installed CRDs…"}
        {result?.truncated ? " The list is capped at 100 definitions." : ""}
      </p>
      {error && (
        <p className="alert" role="alert">
          {error}
        </p>
      )}
      {result && result.items.length > 0 && (
        <div className="toolbar">
          <TextField.Root
            value={search}
            onChange={(event) => setSearch(event.target.value)}
            placeholder="Filter CRDs…"
            aria-label="Filter CRDs"
          />
          <span className="muted">
            {visible.length} shown · {result.total} installed
          </span>
        </div>
      )}
      {result && result.items.length === 0 && (
        <div className="empty">
          No installed CRDs were found in the available inventory.
        </div>
      )}
      {result && result.items.length > 0 && (
        <div className="crd-browser">
          <nav className="crd-list" aria-label="Installed CRDs">
            {visible.map((crd) => (
              <button
                className={selected === crd.name ? "crd-selected" : ""}
                key={crd.name}
                onClick={() => setSelected(crd.name)}
              >
                <b>{crd.name}</b>
                <small>
                  {crd.group} · {crd.scope}
                </small>
              </button>
            ))}
            {visible.length === 0 && (
              <p className="muted">No CRDs match this filter.</p>
            )}
          </nav>
          {current && (
            <div className="crd-detail">
              <div className="detail-state">
                <Badge color="gray">{current.kind}</Badge>
                <Badge color="gray">{current.scope}</Badge>
                <Badge
                  color={current.status === "Established" ? "teal" : "amber"}
                >
                  {current.status}
                </Badge>
              </div>
              <p className="muted">
                Resource endpoint: {current.plural}.{current.group}
              </p>
              {current.versions.map((version) => (
                <section key={version.name}>
                  <div className="panel-heading">
                    <h3>{version.name}</h3>
                    {version.served && <Badge color="teal">Served</Badge>}
                    {version.storage && <Badge color="blue">Storage</Badge>}
                  </div>
                  {version.schemaTruncated && (
                    <p className="notice">
                      Schema paths were truncated to keep the response bounded.
                    </p>
                  )}
                  <div className="table-wrap">
                    <table>
                      <thead>
                        <tr>
                          <th>FIELD PATH</th>
                          <th>TYPE</th>
                          <th>REQUIRED</th>
                        </tr>
                      </thead>
                      <tbody>
                        {version.schema.map((field) => (
                          <tr key={field.path}>
                            <td>
                              <code>{field.path}</code>
                            </td>
                            <td>{field.type}</td>
                            <td>{field.required ? "Yes" : "No"}</td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                    {version.schema.length === 0 && (
                      <div className="empty">
                        No OpenAPI v3 schema is published for this version.
                      </div>
                    )}
                  </div>
                </section>
              ))}
              {current.truncated && (
                <p className="notice">
                  Some versions were omitted by the response limit.
                </p>
              )}
            </div>
          )}
        </div>
      )}
    </article>
  );
}
