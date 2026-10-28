import { useEffect, useState } from "react";
import { Badge } from "@radix-ui/themes";
import { request, type Resource } from "../api";
import { State } from "./Resources";

type JobEntry = {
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
type JobHistoryResult = {
  items: JobEntry[];
  total: number;
  truncated: boolean;
  partial: boolean;
  notice: string;
};

export function JobHistory({
  token,
  namespace,
  refreshKey,
  select,
}: {
  token: string;
  namespace: string;
  refreshKey: string;
  select: (resource: Resource) => void;
}) {
  const [result, setResult] = useState<JobHistoryResult>();
  const [error, setError] = useState("");

  useEffect(() => {
    const controller = new AbortController();
    setResult(undefined);
    setError("");
    request<JobHistoryResult>(
      "job-history?" + new URLSearchParams({ namespace }),
      token,
      controller.signal,
    )
      .then((value) => {
        if (!controller.signal.aborted) setResult(value);
      })
      .catch((reason) => {
        if (!controller.signal.aborted)
          setError(
            reason instanceof Error
              ? reason.message
              : "Job history unavailable",
          );
      });
    return () => controller.abort();
  }, [namespace, refreshKey, token]);

  return (
    <article className="panel">
      <div className="panel-heading">
        <div>
          <h2>Recent Job runs</h2>
          <p>Job outcomes, retry status, and owning CronJobs.</p>
        </div>
        {result && <Badge color="gray">{result.total} Jobs</Badge>}
      </div>
      {error && (
        <p className="alert" role="alert">
          {error}
        </p>
      )}
      {result && (
        <>
          <p className={result.partial ? "notice" : "muted"}>
            {result.notice}
            {result.truncated ? " Showing the 50 most recent Jobs." : ""}
          </p>
          <div className="table-wrap">
            <table>
              <thead>
                <tr>
                  <th>JOB</th>
                  <th>CRONJOB</th>
                  <th>STATE</th>
                  <th>ACTIVE / SUCCEEDED / FAILED</th>
                  <th>BACKOFF</th>
                  <th>STARTED / COMPLETED</th>
                </tr>
              </thead>
              <tbody>
                {result.items.map((job) => (
                  <tr key={job.resource.id}>
                    <td>
                      <button
                        className="resource-name"
                        onClick={() => select(job.resource)}
                      >
                        {job.resource.namespace}/{job.resource.name}
                      </button>
                    </td>
                    <td>{job.cronJob ?? "—"}</td>
                    <td>
                      <State value={job.resource.status} />
                    </td>
                    <td>
                      {job.active} / {job.succeeded} / {job.failed}
                    </td>
                    <td>
                      {job.backoffLimitReached ? (
                        <Badge color="red">Backoff limit reached</Badge>
                      ) : (
                        `${job.backoffLimitDefault ? "default " : ""}${job.backoffLimit}`
                      )}
                    </td>
                    <td>
                      <small>
                        {job.startedAt ?? "Not started"}
                        {job.completedAt ? ` / ${job.completedAt}` : ""}
                      </small>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
            {result.items.length === 0 && (
              <div className="empty">No Jobs in the available inventory.</div>
            )}
          </div>
        </>
      )}
      {!result && !error && <p className="muted">Loading recent Jobs…</p>}
    </article>
  );
}
