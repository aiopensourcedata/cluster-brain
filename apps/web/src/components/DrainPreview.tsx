import { useEffect, useState } from "react";
import { Badge, Button } from "@radix-ui/themes";
import { request, type Resource } from "../api";
import { State } from "./Resources";

type PreviewPod = {
  resource: Resource;
  disposition: string;
  warnings?: string[];
  pdbs?: string[];
};
type Preview = {
  node: Resource;
  pods: PreviewPod[];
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

export function DrainPreview({
  nodeName,
  token,
  inspect,
}: {
  nodeName: string;
  token: string;
  inspect: (resource: Resource) => void;
}) {
  const [open, setOpen] = useState(false);
  const [preview, setPreview] = useState<Preview>();
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);

  useEffect(() => {
    if (!open) return;
    const controller = new AbortController();
    setLoading(true);
    setError("");
    request<Preview>(
      "drain-preview?" + new URLSearchParams({ node: nodeName }),
      token,
      controller.signal,
    )
      .then((result) => setPreview(result))
      .catch((reason) => {
        if (!controller.signal.aborted)
          setError(reason instanceof Error ? reason.message : "Preview failed");
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false);
      });
    return () => controller.abort();
  }, [nodeName, open, token]);

  return (
    <section className="drain-preview">
      <Button variant="soft" onClick={() => setOpen((value) => !value)}>
        {open ? "Hide drain preview" : "Preview node drain"}
      </Button>
      {open && (
        <div className="panel-body">
          {loading && (
            <p className="muted">Calculating from cached inventory…</p>
          )}
          {error && (
            <p className="alert" role="alert">
              {error}
            </p>
          )}
          {preview && (
            <>
              <div className="detail-state">
                <Badge color="gray">{preview.totalPods} active Pods</Badge>
                <Badge color="teal">
                  {preview.evictable} eviction candidates
                </Badge>
                <Badge color="amber">{preview.skipped} skipped</Badge>
                {preview.unmanaged > 0 && (
                  <Badge color="amber">{preview.unmanaged} unmanaged</Badge>
                )}
              </div>
              <p className={preview.partial ? "notice" : "muted"}>
                {preview.notice}
              </p>
              {preview.truncated && (
                <p className="notice">
                  Showing the first 200 Pods; counts include all Pods assigned
                  to this Node.
                </p>
              )}
              {preview.budgets.length > 0 && (
                <>
                  <h4>PodDisruptionBudgets</h4>
                  {preview.budgets.map((budget) => (
                    <p key={budget.namespace + "/" + budget.name}>
                      <b>
                        {budget.namespace}/{budget.name}
                      </b>
                      : {budget.matchingPods} matching drain candidates ·{" "}
                      {budget.allowanceKnown
                        ? `${budget.disruptionsAllowed} disruptions currently allowed`
                        : "allowance not yet reported"}
                      {budget.allowanceKnown &&
                        budget.disruptionsAllowed < budget.matchingPods && (
                          <Badge color="amber">may block some evictions</Badge>
                        )}
                    </p>
                  ))}
                </>
              )}
              <div className="table-wrap">
                <table>
                  <thead>
                    <tr>
                      <th>POD</th>
                      <th>STATUS</th>
                      <th>PREVIEW</th>
                      <th>NOTES</th>
                    </tr>
                  </thead>
                  <tbody>
                    {preview.pods.map((pod) => (
                      <tr key={pod.resource.id}>
                        <td>
                          <button
                            className="resource-name"
                            onClick={() => inspect(pod.resource)}
                          >
                            {pod.resource.namespace}/{pod.resource.name}
                          </button>
                        </td>
                        <td>
                          <State value={pod.resource.status} />
                        </td>
                        <td>{pod.disposition}</td>
                        <td>
                          {[
                            ...(pod.warnings ?? []),
                            ...(pod.pdbs ?? []).map((name) => `PDB: ${name}`),
                          ].join(" · ") || "—"}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
                {preview.pods.length === 0 && (
                  <div className="empty">
                    No active Pods are assigned to this Node.
                  </div>
                )}
              </div>
            </>
          )}
        </div>
      )}
    </section>
  );
}
