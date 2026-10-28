import { Badge, Button } from "@radix-ui/themes";
import { TriangleAlert } from "lucide-react";
import type { FindingResult, Resource } from "../api";

export function HealthFindings({
  result,
  select,
}: {
  result?: FindingResult;
  select: (resource: Resource) => void;
}) {
  return (
    <article className="panel health-findings">
      <div className="panel-heading">
        <h2>
          <TriangleAlert size={18} /> Health findings
        </h2>
        <Badge color={result?.total ? "amber" : "gray"}>
          {result?.total ?? "Unavailable"}
        </Badge>
      </div>
      <div className="panel-body">
        {!result ? (
          <p className="muted">Health findings are unavailable.</p>
        ) : (
          <>
            <p className="muted">{result.notice}</p>
            {result.partial && (
              <p className="notice">
                Inventory may be incomplete or stale. No findings does not
                establish cluster health.
              </p>
            )}
            {result.items.length === 0 && (
              <p>No matching health findings in the current inventory.</p>
            )}
            {result.items.map((finding) => (
              <section className="finding" key={finding.id}>
                <div className="finding-heading">
                  <Badge
                    color={finding.severity === "critical" ? "red" : "amber"}
                  >
                    {finding.severity}
                  </Badge>
                  <strong>{finding.title}</strong>
                </div>
                {finding.resource.kind === "Secret" ||
                finding.resource.kind === "Certificate" ? (
                  <p className="muted">
                    {finding.resource.namespace
                      ? `${finding.resource.namespace}/`
                      : ""}
                    {finding.resource.name} · certificate status metadata only
                  </p>
                ) : (
                  <Button
                    variant="ghost"
                    onClick={() => select(finding.resource)}
                  >
                    {finding.resource.namespace
                      ? `${finding.resource.namespace}/`
                      : ""}
                    {finding.resource.name} · {finding.resource.kind}
                  </Button>
                )}
                <p>
                  <code>{finding.evidence.field}</code>:{" "}
                  {finding.evidence.value}
                  {finding.evidence.container &&
                    ` (container: ${finding.evidence.container})`}
                </p>
                {finding.pendingBlockers?.length ? (
                  <div className="pending-blockers">
                    <strong>Scheduling evidence</strong>
                    {finding.pendingBlockers.map((blocker) => (
                      <div className="pending-blocker" key={blocker.code}>
                        <Badge color="amber">{blocker.title}</Badge>
                        <p>{blocker.summary}</p>
                        {blocker.evidence.map((event) => (
                          <div className="pending-event" key={event.eventId}>
                            <small className="muted">
                              {event.reason}
                              {event.count && event.count > 1
                                ? ` · ${event.count} occurrences`
                                : ""}
                              {event.lastSeen
                                ? ` · last seen ${event.lastSeen}`
                                : ""}
                            </small>
                            {event.message && <p>{event.message}</p>}
                          </div>
                        ))}
                      </div>
                    ))}
                  </div>
                ) : null}
                {finding.details?.length ? (
                  <div className="finding-details">
                    <strong>Observed constraints</strong>
                    {finding.details.map((detail, index) => (
                      <div
                        className="finding-detail"
                        key={`${detail.field}-${index}`}
                      >
                        <code>{detail.field}</code>
                        <span>{detail.value}</span>
                        {detail.note && (
                          <small className="muted">{detail.note}</small>
                        )}
                      </div>
                    ))}
                  </div>
                ) : null}
                <ul>
                  {finding.nextSteps.map((step) => (
                    <li key={step}>{step}</li>
                  ))}
                </ul>
                <small className="muted">
                  Resource version {finding.resource.version || "unknown"}
                </small>
              </section>
            ))}
            {result.total > result.items.length && (
              <p className="muted">
                Showing the first {result.items.length} of {result.total}{" "}
                findings. Narrow the namespace filter; the findings API supports
                pagination.
              </p>
            )}
          </>
        )}
      </div>
    </article>
  );
}
