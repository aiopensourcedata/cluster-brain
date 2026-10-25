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
                <Button
                  variant="ghost"
                  onClick={() => select(finding.resource)}
                >
                  {finding.resource.namespace
                    ? `${finding.resource.namespace}/`
                    : ""}
                  {finding.resource.name} · {finding.resource.kind}
                </Button>
                <p>
                  <code>{finding.evidence.field}</code>:{" "}
                  {finding.evidence.value}
                  {finding.evidence.container &&
                    ` (container: ${finding.evidence.container})`}
                </p>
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
