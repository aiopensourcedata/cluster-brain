import React, { useEffect, useState, lazy, Suspense } from "react";
import { createRoot } from "react-dom/client";
import {
  Theme,
  Tabs,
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
  PanelLeftClose,
  PanelLeftOpen,
  Menu,
  X,
} from "lucide-react";
import {
  request,
  APIError,
  normalizeStatus,
  normalizeOverview,
  normalizeResourceList,
  normalizeGraph,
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
import { useSidebar } from "./components/useSidebar";
import { SettingsPage } from "./components/Settings";
import {
  ThemeToggle,
  useAppearance,
  type Appearance,
} from "./components/Appearance";
import { Login } from "./components/Login";
import { Assistant } from "./components/Assistant";
import { SelectorSimulator } from "./components/SelectorSimulator";
import { JobHistory } from "./components/JobHistory";
import { CRDBrowser } from "./components/CRDBrowser";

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
function isAbort(error: unknown): boolean {
  return error instanceof DOMException && error.name === "AbortError";
}
function isUnauthorized(error: unknown): boolean {
  return error instanceof APIError && error.status === 401;
}
function errorMessage(error: unknown): string {
  return error instanceof Error && error.message
    ? error.message
    : "Request failed";
}
function App({
  appearance,
  onToggle,
}: {
  appearance: Appearance;
  onToggle: () => void;
}) {
  const {
    sidebarCollapsed,
    isMobile,
    mobileNavOpen,
    setMobileNavOpen,
    toggleSidebar,
  } = useSidebar();
  const [token, setToken] = useState(""),
    [loginMessage, setLoginMessage] = useState(""),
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
    [investigationTarget, setInvestigationTarget] = useState<Resource>(),
    [lastUpdate, setLastUpdate] = useState("");
  useEffect(() => {
    if (!token) return;
    const controller = new AbortController();
    let active = true;
    let inFlight = false;
    const load = async () => {
      if (!active || inFlight || document.hidden) return;
      inFlight = true;
      setLoading(true);
      const failures: unknown[] = [];
      try {
        const q = new URLSearchParams({ namespace });
        const results = await Promise.allSettled([
          request<Status>("status", token, controller.signal),
          request<Overview>("overview?" + q, token, controller.signal),
          request<{ items: Resource[] }>(
            "resources?kind=Namespace&limit=200",
            token,
            controller.signal,
          ),
        ]);
        if (!active) return;
        const [statusResult, overviewResult, namespaceResult] = results;
        if (statusResult.status === "fulfilled")
          setStatus(normalizeStatus(statusResult.value));
        else failures.push(statusResult.reason);
        if (overviewResult.status === "fulfilled")
          setOverview(normalizeOverview(overviewResult.value));
        else failures.push(overviewResult.reason);
        if (namespaceResult.status === "fulfilled")
          setNamespaces(
            normalizeResourceList(namespaceResult.value).items.map(
              (x) => x.name,
            ),
          );
        else failures.push(namespaceResult.reason);
        if (failures.some(isUnauthorized)) {
          disconnect("Your access token is no longer valid. Sign in again.");
          return;
        }
        if (page === "Services & topology") {
          try {
            const g = await request<Graph>(
              "topology?" + q,
              token,
              controller.signal,
            );
            if (active) setGraph(normalizeGraph(g));
          } catch (e) {
            failures.push(e);
          }
        }
        if (page === "Workloads" || page === "Resource explorer") {
          q.set("limit", "50");
          q.set("offset", String(offset));
          if (kind) q.set("kind", kind);
          q.set("search", search);
          q.set("status", statusFilter);
          try {
            const r = normalizeResourceList(
              await request<{ items: Resource[]; total: number }>(
                "resources?" + q,
                token,
                controller.signal,
              ),
            );
            if (active) {
              setResources(r.items);
              setTotal(r.total);
            }
          } catch (e) {
            failures.push(e);
          }
        }
        if (active) {
          if (failures.length) setError(errorMessage(failures[0]));
          else {
            setError("");
            setLastUpdate(new Date().toLocaleTimeString());
          }
        }
      } catch (e) {
        if (active && isUnauthorized(e)) {
          disconnect("Your access token is no longer valid. Sign in again.");
          return;
        }
        if (active && !isAbort(e)) setError(errorMessage(e));
      } finally {
        inFlight = false;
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
    setMobileNavOpen(false);
    setPage(p);
    setOffset(0);
    setSearch("");
    setKind(p === "Workloads" ? "Deployment" : "");
    setStatusFilter("");
  }
  function disconnect(message = "") {
    setMobileNavOpen(false);
    setToken("");
    setStatus(undefined);
    setOverview(undefined);
    setResources([]);
    setGraph(undefined);
    setSelected(undefined);
    setInvestigationTarget(undefined);
    setNamespaces([]);
    setNamespace("");
    setLastUpdate("");
    setPage("Overview");
    setError("");
    setLoginMessage(message);
  }
  if (!token)
    return (
      <Login
        appearance={appearance}
        onToggle={onToggle}
        message={loginMessage}
        onConnect={(verified, status) => {
          setStatus(status);
          setLoginMessage("");
          setToken(verified);
        }}
      />
    );
  return (
    <div
      className={`app-shell ${sidebarCollapsed ? "sidebar-collapsed" : ""} ${mobileNavOpen ? "mobile-nav-open" : ""}`}
    >
      {isMobile && mobileNavOpen && (
        <button
          type="button"
          className="sidebar-backdrop"
          aria-label="Close navigation backdrop"
          tabIndex={-1}
          onClick={() => setMobileNavOpen(false)}
        />
      )}
      <aside
        id="workspace-sidebar"
        aria-label="Workspace navigation"
        role={isMobile ? "dialog" : undefined}
        aria-modal={isMobile && mobileNavOpen ? true : undefined}
        aria-hidden={isMobile && !mobileNavOpen ? true : undefined}
        inert={isMobile && !mobileNavOpen}
      >
        <div className="sidebar-brand-row">
          <a
            href="#"
            className="brand"
            aria-label="Cluster Brain home"
            onClick={(e) => {
              e.preventDefault();
              navigate("Overview");
            }}
          >
            <span className="brand-mark">
              <BrainCircuit size={23} />
            </span>
            <span className="brand-name">
              cluster<span>brain</span>
            </span>
          </a>
          <button
            type="button"
            className="sidebar-mobile-close"
            aria-label="Close navigation"
            onClick={() => setMobileNavOpen(false)}
          >
            <X size={19} />
          </button>
        </div>
        <div
          className="cluster-label"
          title={
            error
              ? "Connection issue"
              : status?.synced
                ? "Inventory synchronized"
                : "Connecting inventory"
          }
        >
          <span
            className={`state-dot ${error || !status?.synced ? "state-pending" : "state-ready"}`}
          />{" "}
          <span className="sidebar-label">
            {error
              ? "Connection issue"
              : status?.synced
                ? "Inventory synchronized"
                : "Connecting inventory"}
          </span>
        </div>
        <div className="nav-label">WORKSPACE</div>
        <nav id="workspace-navigation" aria-label="Main navigation">
          {pages.map((p, i) => {
            const Icon = icons[i];
            return (
              <button
                key={p}
                aria-label={p}
                title={sidebarCollapsed && !isMobile ? p : undefined}
                className={page === p ? "active" : ""}
                aria-current={page === p ? "page" : undefined}
                onClick={() => navigate(p)}
              >
                <Icon size={19} />
                <span className="sidebar-label">{p}</span>
              </button>
            );
          })}
        </nav>
        {!isMobile && (
          <button
            type="button"
            className="sidebar-collapse-control"
            aria-label={
              sidebarCollapsed ? "Expand navigation" : "Collapse navigation"
            }
            aria-expanded={!sidebarCollapsed}
            aria-controls="workspace-sidebar"
            title={
              sidebarCollapsed ? "Expand navigation" : "Collapse navigation"
            }
            onClick={toggleSidebar}
          >
            {sidebarCollapsed ? (
              <PanelLeftOpen size={19} />
            ) : (
              <PanelLeftClose size={19} />
            )}
            <span className="sidebar-label">Collapse sidebar</span>
          </button>
        )}
        <div className="sidebar-bottom" title="Read-only access">
          <ShieldCheck size={19} />
          <div>
            <b>Read-only access</b>
            <small>Kubernetes inventory and diagnostics</small>
          </div>
        </div>
        <button
          className="signout"
          aria-label="Disconnect"
          title={sidebarCollapsed ? "Disconnect" : undefined}
          onClick={() => disconnect()}
        >
          <LogOut size={16} /> <span className="sidebar-label">Disconnect</span>
        </button>
      </aside>
      <main inert={isMobile && mobileNavOpen}>
        <header>
          <div className="workspace-breadcrumb">
            <button
              type="button"
              id="sidebar-toggle"
              className="sidebar-toggle"
              aria-label={
                isMobile
                  ? "Open navigation"
                  : sidebarCollapsed
                    ? "Expand sidebar"
                    : "Collapse sidebar"
              }
              aria-expanded={isMobile ? mobileNavOpen : !sidebarCollapsed}
              aria-controls="workspace-sidebar"
              onClick={toggleSidebar}
            >
              {isMobile ? (
                <Menu size={19} />
              ) : sidebarCollapsed ? (
                <PanelLeftOpen size={19} />
              ) : (
                <PanelLeftClose size={19} />
              )}
            </button>
            <span>
              <span className="workspace-parent">
                Workspace <ChevronRight size={14} />
              </span>{" "}
              <b>{page}</b>
            </span>
          </div>
          <div>
            <span className="updated-at">
              <span className={`live-dot ${error ? "state-pending" : ""}`} />
              {loading
                ? "Refreshing"
                : lastUpdate
                  ? "Updated " + lastUpdate
                  : "Connecting"}
            </span>
            <Badge color="gray">v{status?.version ?? "…"}</Badge>
            <ThemeToggle appearance={appearance} onToggle={onToggle} />
          </div>
        </header>
        <section
          className={`content ${page === "Settings" ? "settings-content" : ""}`}
        >
          <div className="page-heading">
            <div>
              <h1>{page === "Overview" ? "Cluster overview" : page}</h1>
              <p>
                {page === "Overview"
                  ? "Nodes, workloads, and recent events."
                  : page === "Workloads"
                    ? "Workload status, conditions, and containers."
                    : page === "Services & topology"
                      ? "Resource relationships from Kubernetes metadata."
                      : page === "Resource explorer"
                        ? "Resource summaries with sensitive fields excluded."
                        : page === "AI assistant"
                          ? "Investigate a selected resource with bounded tools and inspectable evidence."
                          : "Your connections, notification channels, and workspace configuration."}
              </p>
            </div>
            {page !== "Settings" && (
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
            )}
          </div>
          {error && (
            <div className="alert" role="alert">
              <TriangleAlert size={18} />
              {error}{" "}
              <Button variant="ghost" onClick={() => disconnect()}>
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
          {status && Object.keys(status.watchErrorAt ?? {}).length > 0 && (
            <div className="notice">
              Watch interruptions have occurred for{" "}
              {Object.keys(status.watchErrorAt ?? {}).join(", ")}. The cache may
              be stale; client-go retries automatically. See Settings for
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
              token={token}
              namespace={namespace}
              select={setSelected}
              onWorkloads={() => navigate("Workloads")}
            />
          )}
          {page === "Resource explorer" && (
            <section
              className="resource-explorer-layout"
              aria-label="Cluster resource explorer"
            >
              <Tabs.Root defaultValue="resources" className="explorer-tabs">
                <Tabs.List aria-label="Resource explorer views">
                  <Tabs.Trigger value="resources">Resources</Tabs.Trigger>
                  <Tabs.Trigger value="custom">Custom resources</Tabs.Trigger>
                  <Tabs.Trigger value="selectors">
                    Selector preview
                  </Tabs.Trigger>
                </Tabs.List>
                <Tabs.Content value="resources">
                  <article className="panel resource-results">
                    <div className="panel-heading">
                      <div>
                        <h2>Cluster resources</h2>
                        <p>
                          Search and inspect the synchronized Kubernetes
                          inventory.
                        </p>
                      </div>
                      <Badge color="gray">{total} resources</Badge>
                    </div>
                    <div className="toolbar resource-toolbar">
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
                          <Select.Item value="__all">
                            All resource types
                          </Select.Item>
                          {[
                            "Node",
                            "Namespace",
                            ...kinds,
                            "ReplicaSet",
                            "Service",
                            "Ingress",
                            "EndpointSlice",
                            "PodDisruptionBudget",
                            "ResourceQuota",
                            "LimitRange",
                            "PersistentVolumeClaim",
                            "PersistentVolume",
                            "StorageClass",
                            "VolumeAttachment",
                            "NetworkPolicy",
                            "CustomResourceDefinition",
                          ].map((resourceKind) => (
                            <Select.Item
                              key={resourceKind}
                              value={resourceKind}
                            >
                              {resourceKind}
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
                </Tabs.Content>
                <Tabs.Content value="custom">
                  <CRDBrowser token={token} />
                </Tabs.Content>
                <Tabs.Content value="selectors">
                  <SelectorSimulator
                    token={token}
                    namespace={namespace}
                    select={setSelected}
                  />
                </Tabs.Content>
              </Tabs.Root>
            </section>
          )}
          {page === "Workloads" && (
            <JobHistory
              token={token}
              namespace={namespace}
              refreshKey={lastUpdate}
              select={setSelected}
            />
          )}
          {page === "Workloads" && (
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
                    {kinds.map((k) => (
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
              <Topology
                graph={graph}
                select={setSelected}
                appearance={appearance}
              />
            </Suspense>
          )}
          <div hidden={page !== "AI assistant"}>
            <Assistant
              token={token}
              namespace={namespace}
              active={page === "AI assistant"}
              contextualTarget={investigationTarget}
              onInspect={setSelected}
              onSettings={() => navigate("Settings")}
            />
          </div>
          {page === "Settings" && (
            <SettingsPage status={status} token={token} />
          )}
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
        onInspect={setSelected}
        logsEnabled={!!status?.logsEnabled}
        onInvestigate={(r) => {
          setInvestigationTarget(r);
          navigate("AI assistant");
        }}
      />
    </div>
  );
}
function ThemedApp() {
  const { appearance, toggleAppearance } = useAppearance();
  return (
    <Theme
      appearance={appearance}
      accentColor="teal"
      grayColor="slate"
      radius="large"
      scaling="100%"
    >
      <App appearance={appearance} onToggle={toggleAppearance} />
    </Theme>
  );
}
createRoot(document.getElementById("root")!).render(
  <React.StrictMode>
    <ThemedApp />
  </React.StrictMode>,
);
