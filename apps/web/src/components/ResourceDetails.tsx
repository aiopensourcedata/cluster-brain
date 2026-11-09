import { useEffect, useState } from "react";
import { Badge, Button, Dialog } from "@radix-ui/themes";
import {
  request,
  normalizeResourceDetails,
  type Resource,
  type Event,
} from "../api";
import { State, Events } from "./Resources";
import { ResourceMetrics } from "./ResourceMetrics";
import { LogViewer } from "./LogViewer";
import { DrainPreview } from "./DrainPreview";
export function ResourceDetails({
  selected,
  token,
  onClose,
  onTopology,
  onInspect,
  onInvestigate,
  logsEnabled,
}: {
  selected?: Resource;
  token: string;
  onClose: () => void;
  onTopology: () => void;
  onInspect: (r: Resource) => void;
  onInvestigate: (r: Resource) => void;
  logsEnabled: boolean;
}) {
  const [detailEvents, setDetailEvents] = useState<Event[]>([]);
  const [detailError, setDetailError] = useState("");
  const [current, setCurrent] = useState<Resource>();
  useEffect(() => {
    setCurrent(selected);
    setDetailError("");
    if (!selected || selected.status === "Reference only") {
      setDetailEvents([]);
      return;
    }
    const c = new AbortController();
    setDetailError("");
    setDetailEvents([]);
    request<{ resource: Resource; events: Event[] }>(
      "resource?" +
        new URLSearchParams({
          kind: selected.kind,
          namespace: selected.namespace,
          name: selected.name,
        }),
      token,
      c.signal,
    )
      .then((value) => {
        if (c.signal.aborted) return;
        const details = normalizeResourceDetails(value);
        setCurrent(details.resource);
        setDetailEvents(details.events);
      })
      .catch((e) => {
        if (!c.signal.aborted) setDetailError((e as Error).message);
      });
    return () => c.abort();
  }, [selected, token]);
  const resource = current?.id === selected?.id ? current : selected;
  return (
    <Dialog.Root
      open={!!resource}
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
    >
      <Dialog.Content maxWidth="760px">
        <Dialog.Title>{resource?.name}</Dialog.Title>
        <Dialog.Description>
          {resource?.kind} · {resource?.namespace || "Cluster scoped"}
        </Dialog.Description>
        {resource && (
          <>
            <div className="detail-state">
              <State value={resource.status} />
              {resource.revision && <Badge>Revision {resource.revision}</Badge>}
            </div>
            <p className="muted">
              Sanitized operational summary. Environment values, annotations,
              Secret data, and raw specifications are excluded.
            </p>
            <h3>Conditions</h3>
            {resource.conditions?.length ? (
              resource.conditions.map((c, i) => (
                <p key={`${c.type}-${i}`}>
                  <Badge color="gray">{c.type}</Badge> {c.status}{" "}
                  {c.reason && "· " + c.reason}
                </p>
              ))
            ) : (
              <p className="muted">No conditions reported.</p>
            )}
            <h3>Containers</h3>
            {resource.containers?.length ? (
              resource.containers.map((c) => (
                <p className="container-image" key={c.name}>
                  <b>{c.name}</b> {c.image}
                </p>
              ))
            ) : (
              <p className="muted">
                No container information for this resource.
              </p>
            )}
            {(resource.kind === "Pod" || resource.kind === "Node") && (
              <ResourceMetrics
                key={resource.id}
                token={token}
                namespace={resource.namespace}
                resource={resource}
              />
            )}
            {resource.kind === "Node" && (
              <DrainPreview
                nodeName={resource.name}
                token={token}
                inspect={onInspect}
              />
            )}
            <h3>Recent events</h3>
            {detailError ? (
              <p role="alert">{detailError}</p>
            ) : (
              <Events items={detailEvents} />
            )}
            {resource.kind === "Pod" && (
              <>
                <h3>Container logs</h3>
                <LogViewer
                  key={resource.id}
                  resource={resource}
                  token={token}
                  enabled={logsEnabled}
                />
              </>
            )}
            <details>
              <summary>Sanitized JSON</summary>
              <pre>{JSON.stringify(resource, null, 2)}</pre>
            </details>
            <div className="dialog-actions">
              <Button
                variant="soft"
                onClick={() => {
                  onClose();
                  onTopology();
                }}
              >
                Open topology
              </Button>
              <Dialog.Close>
                <Button>Close</Button>
              </Dialog.Close>
              <Button
                variant="soft"
                disabled={resource.status === "Reference only"}
                onClick={() => {
                  onClose();
                  onInvestigate(resource);
                }}
              >
                Investigate
              </Button>
            </div>
          </>
        )}
      </Dialog.Content>
    </Dialog.Root>
  );
}
