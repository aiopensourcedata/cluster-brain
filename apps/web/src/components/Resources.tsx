import { Badge, Button } from "@radix-ui/themes";
import { Box, ChevronRight } from "lucide-react";
import type { Resource, Event, EventGroup } from "../api";
export function State({ value }: { value: string }) {
  const unhealthy = /Failed|Error|BackOff|NotReady|ImagePull/.test(value);
  const healthy =
    /^(Ready|Complete|Active|Observed|Scheduled)$|^([0-9]+)\/\2 ready$/.test(
      value,
    );
  const color = unhealthy ? "red" : healthy ? "teal" : "amber";
  return (
    <Badge color={color} variant="soft">
      <span className="state-dot" />
      {value || "Unknown"}
    </Badge>
  );
}
export function ResourceTable({
  rows,
  select,
}: {
  rows: Resource[];
  select: (r: Resource) => void;
}) {
  return (
    <div className="table-wrap">
      <table>
        <thead>
          <tr>
            <th>RESOURCE</th>
            <th>NAMESPACE</th>
            <th>STATUS</th>
            <th aria-label="Open details" />
          </tr>
        </thead>
        <tbody>
          {rows.map((r) => (
            <tr key={r.id}>
              <td>
                <button className="resource-name" onClick={() => select(r)}>
                  <Box size={17} />
                  <span>
                    {r.name}
                    <small>{r.kind}</small>
                  </span>
                </button>
              </td>
              <td>
                <span className="namespace-tag">
                  {r.namespace || "Cluster"}
                </span>
              </td>
              <td>
                <State value={r.status} />
              </td>
              <td>
                <Button
                  variant="ghost"
                  aria-label={"Inspect " + r.name}
                  onClick={() => select(r)}
                >
                  <ChevronRight size={16} />
                </Button>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {rows.length === 0 && (
        <div className="empty">No resources match this view.</div>
      )}
    </div>
  );
}
export function Events({ items }: { items: Event[] }) {
  return (
    <div className="events">
      {items.length ? (
        items.map((e, i) => (
          <div className="event" key={`${e.id || "event"}-${i}`}>
            <span
              className={
                "event-marker " + (e.type === "Warning" ? "warning" : "")
              }
            />
            <div>
              <b>{e.reason}</b>
              <small>
                {e.resourceId} · {new Date(e.time).toLocaleString()}
              </small>
              <p>{e.message}</p>
            </div>
          </div>
        ))
      ) : (
        <div className="empty">
          No recent events in the available inventory.
        </div>
      )}
    </div>
  );
}

export function CorrelatedEvents({ items }: { items: EventGroup[] }) {
  return (
    <div className="events">
      {items.length ? (
        items.map((group) => (
          <div className="event" key={group.id}>
            <span className="event-marker warning" />
            <div>
              <b>{group.reason || "Warning"}</b>
              <small>
                {group.resourceId} · {group.count} occurrence
                {group.count === 1 ? "" : "s"}
              </small>
              <small>
                {group.firstSeen === group.lastSeen
                  ? `Seen ${group.lastSeen}`
                  : `${group.firstSeen} – ${group.lastSeen}`}
                {group.truncated ? " · some event IDs omitted" : ""}
              </small>
              <p>{group.message}</p>
            </div>
          </div>
        ))
      ) : (
        <div className="empty">No recent Warning event groups.</div>
      )}
    </div>
  );
}
