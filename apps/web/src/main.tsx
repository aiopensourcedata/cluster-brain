import React, { useEffect, useState, lazy, Suspense } from "react";
import { createRoot } from "react-dom/client";
import {
  Theme,
  Button,
  Badge,
  TextField,
  Select,
  Spinner,
} from "@radix-ui/themes";
import {
  Box,
  Boxes,
  BrainCircuit,
  ChevronRight,
  GitBranch,
  LayoutDashboard,
  LogOut,
  Search,
  Settings,
  ShieldCheck,
  TriangleAlert,
  Radio,
} from "lucide-react";
import {
  request,
  type Resource,
  type Status,
  type Overview,
  type Graph,
} from "./api";
import "@radix-ui/themes/styles.css";
import "@xyflow/react/dist/style.css";
import "./style.css";
import { ResourceTable } from "./components/Resources";
const Topology = lazy(() =>
  import("./components/Topology").then((m) => ({ default: m.Topology })),
);
import { OverviewPage } from "./components/Overview";
import { ResourceDetails } from "./components/ResourceDetails";
import { SettingsPage } from "./components/Settings";
import { Login } from "./components/Login";

const pages = [
  "Overview",
  "Workloads",
  "Services & topology",
  "Resource explorer",
  "AI assistant",
  "Settings",
] as const;
type Page = (typeof pages)[number];
const icons = [LayoutDashboard, Boxes, GitBranch, Box, BrainCircuit, Settings];
const kinds = [
  "Deployment",
  "StatefulSet",
  "DaemonSet",
  "Pod",
  "Job",
  "CronJob",
];
function App() {
  const [token, setToken] = useState(""),
    [page, setPage] = useState<Page>("Overview"),
    [namespace, setNamespace] = useState(""),
    [namespaces, setNamespaces] = useState<string[]>([]),
    [status, setStatus] = useState<Status>(),
    [overview, setOverview] = useState<Overview>(),
    [resources, setResources] = useState<Resource[]>([]),
    [total, setTotal] = useState(0),
    [offset, setOffset] = useState(0),
    [search, setSearch] = useState(""),
    [kind, setKind] = useState(""),
    [statusFilter, setStatusFilter] = useState(""),
    [graph, setGraph] = useState<Graph>(),
    [error, setError] = useState(""),
    [loading, setLoading] = useState(false),
    [selected, setSelected] = useState<Resource>(),
    [lastUpdate, setLastUpdate] = useState("");
  useEffect(() => {
    if (!token) return;
    const controller = new AbortController();
    let active = true;
    const load = async () => {
      setLoading(true);
      try {
        const q = new URLSearchParams({ namespace });
        const [s, o, n] = await Promise.all([
          request<Status>("status", token, controller.signal),
          request<Overview>("overview?" + q, token, controller.signal),
          request<{ items: Resource[] }>(
            "resources?kind=Namespace&limit=200",
            token,
            controller.signal,
          ),
        ]);
        if (!active) return;
        setStatus(s);
        setOverview(o);
        setNamespaces(n.items.map((x) => x.name));
        if (page === "Services & topology") {
          const g = await request<Graph>(
            "topology?" + q,
            token,
            controller.signal,
          );
          if (active) setGraph(g);
        }
        if (page === "Workloads" || page === "Resource explorer") {
          q.set("limit", "50");
          q.set("offset", String(offset));
          if (kind) q.set("kind", kind);
          q.set("search", search);
          q.set("status", statusFilter);
          const r = await request<{ items: Resource[]; total: number }>(
            "resources?" + q,
            token,
            controller.signal,
          );
          if (active) {
            setResources(r.items);
            setTotal(r.total);
          }
        }
        if (active) {
          setError("");
          setLastUpdate(new Date().toLocaleTimeString());
        }
      } catch (e) {
        if (active && !(e instanceof DOMException && e.name === "AbortError"))
          setError((e as Error).message);
      } finally {
        if (active) setLoading(false);
      }
    };
    void load();
    const timer = setInterval(() => void load(), 10000);
    return () => {
      active = false;
      controller.abort();
      clearInterval(timer);
    };
  }, [token, page, namespace, kind, search, statusFilter, offset]);
  function navigate(p: Page) {
    setPage(p);
    setOffset(0);
    setSearch("");
    setKind(p === "Workloads" ? "Deployment" : "");
    setStatusFilter("");
  }
  if (!token) return <Login onConnect={setToken} />;
  return (
    <div className="app-shell">
      <aside>
        <a href="#" className="brand" onClick={(e) => e.preventDefault()}>
          <span className="brand-mark">
            <BrainCircuit size={23} />
          </span>
          cluster<span>brain</span>
        </a>
        <div className="cluster-label">
          <span className="state-dot" />{" "}
          {error
            ? "Connection issue"
            : status?.synced
              ? "Inventory synchronized"
              : "Connecting inventory"}{" "}
          <Badge color="gray">LOCAL</Badge>
        </div>
        <div className="nav-label">WORKSPACE</div>
        <nav>
          {pages.map((p, i) => {
            const Icon = icons[i];
            return (
              <button
                key={p}
                className={page === p ? "active" : ""}
                onClick={() => navigate(p)}
              >
                <Icon size={19} />
                {p}
                {p === "AI assistant" && <span className="soon">soon</span>}
              </button>
            );
          })}
        </nav>
        <div className="sidebar-bottom">
          <ShieldCheck size={19} />
          <div>
            <b>Observe with confidence</b>
            <small>Read-only cluster access</small>
          </div>
        </div>
        <button
          className="signout"
          onClick={() => {
            setToken("");
            setStatus(undefined);
            setError("");
            setOverview(undefined);
            setResources([]);
            setGraph(undefined);
            setSelected(undefined);
          }}
        >
          <LogOut size={16} /> Disconnect
        </button>
      </aside>
      <main>
        <header>
          <span>
            Workspace <ChevronRight size={14} /> <b>{page}</b>
          </span>
          <div>
            <span className="live-dot" />{" "}
            {loading
              ? "Refreshing"
              : lastUpdate
                ? "Updated " + lastUpdate
                : "Connecting"}{" "}
            <Badge color="gray">v{status?.version ?? "0.1.0"}</Badge>
          </div>
        </header>
        <section className="content">
          <div className="page-heading">
            <div>
              <div className="eyebrow">YOUR CLUSTER, IN CONTEXT</div>
              <h1>{page === "Overview" ? "Cluster overview" : page}</h1>
              <p>
                {page === "Overview"
                  ? "A clear picture of your infrastructure. Built from live Kubernetes evidence."
                  : page === "Workloads"
                    ? "Explore workload health, conditions, and the resources behind each application."
                    : page === "Services & topology"
                      ? "Follow the relationships declared by your cluster."
                      : page === "Resource explorer"
                        ? "Browse a deliberately sanitized view of your Kubernetes resources."
                        : page === "AI assistant"
                          ? "Investigations grounded in evidence. Coming after the read-only foundation."
                          : "Installation capabilities and security boundaries."}
              </p>
            </div>
            <Select.Root
              value={namespace || "__all"}
              onValueChange={(v) => {
                setNamespace(v === "__all" ? "" : v);
                setOffset(0);
              }}
            >
              <Select.Trigger
                aria-label="Namespace"
                placeholder="All namespaces"
              />
              <Select.Content>
                <Select.Item value="__all">All namespaces</Select.Item>
                {namespaces.map((n) => (
                  <Select.Item key={n} value={n}>
                    {n}
                  </Select.Item>
                ))}
              </Select.Content>
            </Select.Root>
          </div>
          {error && (
            <div className="alert" role="alert">
              <TriangleAlert size={18} />
              {error}{" "}
              <Button variant="ghost" onClick={() => setToken("")}>
                Reconnect
              </Button>
            </div>
          )}
          {status && !status.synced && (
            <div className="notice">
              <Radio size={17} /> Initial inventory synchronization is
              incomplete. Data may be missing; check Kubernetes permissions.
            </div>
          )}
          {status && Object.keys(status.watchErrorAt).length > 0 && (
            <div className="notice">
              Watch interruptions have occurred for{" "}
              {Object.keys(status.watchErrorAt).join(", ")}. The cache may be
              stale; client-go retries automatically. See Settings for
              timestamps.
            </div>
          )}
          {!overview && !error && (
            <div className="empty">
              <Spinner size="3" /> Connecting to Kubernetes inventory…
            </div>
          )}
          {page === "Overview" && overview && (
            <OverviewPage
              overview={overview}
              select={setSelected}
              onWorkloads={() => navigate("Workloads")}
            />
          )}
          {(page === "Workloads" || page === "Resource explorer") && (
            <article className="panel">
              <div className="toolbar">
                <TextField.Root
                  placeholder="Search resources…"
                  aria-label="Search resources"
                  value={search}
                  onChange={(e) => {
                    setSearch(e.target.value);
                    setOffset(0);
                  }}
                >
                  <TextField.Slot>
                    <Search size={16} />
                  </TextField.Slot>
                </TextField.Root>
                <Select.Root
                  value={kind || "__all"}
                  onValueChange={(v) => {
                    setKind(v === "__all" ? "" : v);
                    setOffset(0);
                  }}
                >
                  <Select.Trigger aria-label="Resource type" />
                  <Select.Content>
                    {page === "Resource explorer" && (
                      <Select.Item value="__all">
                        All resource types
                      </Select.Item>
                    )}
                    {(page === "Workloads"
                      ? kinds
                      : [
                          "Node",
                          "Namespace",
                          ...kinds,
                          "ReplicaSet",
                          "Service",
                          "Ingress",
                          "EndpointSlice",
                        ]
                    ).map((k) => (
                      <Select.Item key={k} value={k}>
                        {k}
                      </Select.Item>
                    ))}
                  </Select.Content>
                </Select.Root>
                <TextField.Root
                  placeholder="Exact status filter"
                  aria-label="Status filter"
                  value={statusFilter}
                  onChange={(e) => {
                    setStatusFilter(e.target.value);
                    setOffset(0);
                  }}
                />
              </div>
              <ResourceTable rows={resources} select={setSelected} />
              <div className="pagination">
                <span>
                  {total} resources · page {Math.floor(offset / 50) + 1}
                </span>
                <Button
                  variant="soft"
                  disabled={offset === 0}
                  onClick={() => setOffset(Math.max(0, offset - 50))}
                >
                  Previous
                </Button>
                <Button
                  variant="soft"
                  disabled={offset + 50 >= total}
                  onClick={() => setOffset(offset + 50)}
                >
                  Next
                </Button>
              </div>
            </article>
          )}
          {page === "Services & topology" && (
            <Suspense fallback={<div className="empty">Loading topology…</div>}>
              <Topology graph={graph} select={setSelected} />
            </Suspense>
          )}
          {page === "AI assistant" && (
            <article className="panel empty-feature">
              <span className="feature-icon">
                <BrainCircuit size={38} />
              </span>
              <Badge color="gray">AI disabled</Badge>
              <h2>Evidence before answers.</h2>
              <p>
                The cluster explorer and topology are available now. Provider
                configuration, bounded investigation tools, citations, and
                data-sharing controls are planned together for the next
                milestone.
              </p>
              <p>No cluster information is being sent to a model provider.</p>
              <Button onClick={() => navigate("Workloads")}>
                Explore cluster evidence <ChevronRight size={16} />
              </Button>
            </article>
          )}
          {page === "Settings" && <SettingsPage status={status} />}
          <footer>
            <ShieldCheck size={14} /> Read-only. Evidence from the Kubernetes
            API. <span>CLUSTER BRAIN · OPEN SOURCE</span>
          </footer>
        </section>
      </main>
      <ResourceDetails
        selected={selected}
        token={token}
        onClose={() => setSelected(undefined)}
        onTopology={() => navigate("Services & topology")}
      />
    </div>
  );
}
createRoot(document.getElementById("root")!).render(
  <React.StrictMode>
    <Theme accentColor="teal" grayColor="slate" radius="medium">
      <App />
    </Theme>
  </React.StrictMode>,
);
