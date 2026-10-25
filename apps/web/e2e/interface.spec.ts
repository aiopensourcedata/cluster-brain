import { test, expect, type Page } from "@playwright/test";
import type { Resource } from "../src/api";

// Explicit browser fixtures keep visual checks independent of a running cluster.
async function fixture(page: Page) {
  const resource = (
    kind: string,
    name: string,
    status: string,
    namespace = "apps",
  ): Resource => ({
    id: `${kind}/${namespace}/${name}`,
    kind,
    namespace,
    name,
    status,
    version: "42",
    created: "2026-10-01T00:00:00Z",
    conditions: [],
    containers:
      kind === "Deployment" || kind === "Pod"
        ? [{ name: "app", image: "registry.example/app:1.0" }]
        : [],
  });
  const gateway = resource("Deployment", "gateway", "1/1 ready"),
    processor = resource("Deployment", "processor", "0/1 ready"),
    pod = resource("Pod", "processor-6bd9c", "CrashLoopBackOff");
  const inventory = [
    resource("Namespace", "apps", "Active", ""),
    resource("Node", "worker-1", "Ready", ""),
    gateway,
    processor,
    pod,
    resource("Pod", "gateway-6df7d", "Ready"),
    resource("Service", "gateway", "Observed"),
  ];
  const warning = {
    id: "warning-1",
    namespace: "apps",
    resourceId: pod.id,
    type: "Warning",
    reason: "BackOff",
    message: "Back-off restarting failed container app",
    time: "2026-10-25T10:00:00Z",
  };
  await page.route("**/api/v1/**", async (route) => {
    const url = new URL(route.request().url()),
      path = url.pathname;
    let json: unknown = { items: [], total: 0 };
    if (path.endsWith("/status"))
      json = {
        version: "0.3.1",
        synced: true,
        resources: {
          Node: true,
          Pod: true,
          Deployment: true,
          Service: true,
          EndpointSlice: true,
        },
        watchErrorAt: {},
        ai: { enabled: false },
        logsEnabled: false,
        metrics: { enabled: true },
      };
    else if (path.endsWith("/overview"))
      json = {
        counts: { Node: 1, Namespace: 1, Deployment: 2, Pod: 2 },
        nodeStates: { Ready: 1 },
        podStates: { Ready: 1, CrashLoopBackOff: 1 },
        workloads: [gateway, processor],
        warnings: [warning],
        workloadsTruncated: false,
        findings: {
          items: [
            {
              id: "crash",
              code: "container_crash_loop",
              severity: "critical",
              title: "Container is repeatedly failing",
              resource: pod,
              evidence: {
                field: "status.containerStatuses.state.waiting.reason",
                value: "CrashLoopBackOff",
                container: "app",
              },
              nextSteps: [
                "Inspect recent and previous container logs.",
                "Check startup configuration and probe failures.",
              ],
            },
          ],
          total: 1,
          partial: false,
          notice:
            "Observed cached states, not root-cause diagnoses. Check resource evidence before drawing conclusions.",
        },
      };
    else if (path.endsWith("/resources")) {
      const kind = url.searchParams.get("kind");
      const items = inventory.filter((r) => !kind || r.kind === kind);
      json = { items, total: items.length };
    } else if (path.endsWith("/resource"))
      json = {
        resource:
          inventory.find(
            (r) =>
              r.kind === url.searchParams.get("kind") &&
              r.name === url.searchParams.get("name"),
          ) || pod,
        events: [warning],
      };
    else if (path.endsWith("/metrics"))
      json = {
        status: "available",
        reason: "Current resource metrics",
        total: 1,
        kinds: { Pod: { status: "available", truncated: false } },
        notice:
          "CPU is average usage over the sample window; memory is working set. No historical charts are stored.",
        items: [
          {
            id: pod.id,
            kind: "Pod",
            namespace: "apps",
            name: pod.name,
            timestamp: new Date().toISOString(),
            windowSeconds: 30,
            stale: false,
            usage: { cpuMilliCores: 125, memoryBytes: 33554432 },
            requests: { cpuMilliCores: 100, memoryBytes: 67108864 },
            limits: { cpuMilliCores: 500, memoryBytes: 134217728 },
            containers: [],
          },
        ],
      };
    else if (path.endsWith("/topology"))
      json = {
        nodes: inventory,
        edges: [
          {
            source: gateway.id,
            target: "Pod/apps/gateway-6df7d",
            evidence: "metadata.ownerReferences.uid",
            confidence: "confirmed",
          },
          {
            source: processor.id,
            target: pod.id,
            evidence: "metadata.ownerReferences.uid",
            confidence: "confirmed",
          },
          {
            source: "Service/apps/gateway",
            target: "Pod/apps/gateway-6df7d",
            evidence: "EndpointSlice targetRef.uid",
            confidence: "confirmed",
          },
        ],
        truncated: false,
        notice:
          "Owner and endpoint evidence describes Kubernetes relationships, not application traffic.",
      };
    else if (path.endsWith("/ai/config"))
      json = {
        available: true,
        enabled: false,
        provider: "openrouter",
        model: "openrouter/free",
        endpoint: "https://openrouter.ai",
        contextTokens: 4096,
        credentialConfigured: false,
        allowedEndpoints: ["https://openrouter.ai", "http://127.0.0.1:11434"],
        logsEnabled: false,
        allowPaidModels: false,
        notice: "",
      };
    await route.fulfill({ json });
  });
}
async function signIn(page: Page) {
  await page.getByLabel("Operator access token").fill("test-ui-token");
  await page.getByRole("button", { name: "Connect to cluster" }).click();
  await expect(
    page.getByRole("heading", { name: "Cluster overview" }),
  ).toBeVisible();
}
async function noHorizontalOverflow(page: Page) {
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= window.innerWidth + 1,
    ),
  ).toBe(true);
}

test("light and dark themes persist across login and style panels, settings and topology", async ({
  page,
}) => {
  await page.emulateMedia({ colorScheme: "light" });
  await fixture(page);
  await page.goto("/");
  await expect(page.locator("html")).toHaveAttribute("data-theme", "light");
  await page.screenshot({
    animations: "disabled",
    path: "/tmp/cluster-brain-login-light.png",
    fullPage: true,
  });
  await page.getByRole("button", { name: "Switch to dark mode" }).click();
  await page.reload();
  await expect(page.locator("html")).toHaveAttribute("data-theme", "dark");
  await page.screenshot({
    animations: "disabled",
    path: "/tmp/cluster-brain-login-dark.png",
    fullPage: true,
  });
  await signIn(page);
  await expect(
    page.getByRole("heading", { name: "Current resource metrics" }),
  ).toBeVisible();
  const panel = await page.locator(".health-findings").boundingBox(),
    text = await page
      .locator(".health-findings .panel-body > p")
      .first()
      .boundingBox();
  expect(text!.x - panel!.x).toBeGreaterThanOrEqual(16);
  await noHorizontalOverflow(page);
  await page.screenshot({
    animations: "disabled",
    path: "/tmp/cluster-brain-overview-dark.png",
    fullPage: true,
  });
  await page.getByRole("button", { name: "Switch to light mode" }).click();
  await page.screenshot({
    animations: "disabled",
    path: "/tmp/cluster-brain-overview-light.png",
    fullPage: true,
  });
  await page.getByRole("button", { name: "Settings", exact: true }).click();
  await expect(
    page.getByLabel("OpenRouter API key", { exact: true }),
  ).toBeVisible();
  await page.screenshot({
    animations: "disabled",
    path: "/tmp/cluster-brain-settings-light.png",
    fullPage: true,
  });
  await page.getByRole("button", { name: "Switch to dark mode" }).click();
  await page.screenshot({
    animations: "disabled",
    path: "/tmp/cluster-brain-settings-dark.png",
    fullPage: true,
  });
  await page.getByRole("combobox", { name: "Provider", exact: true }).click();
  await expect(
    page.getByRole("option", { name: "OpenRouter", exact: true }),
  ).toBeVisible();
  await page.keyboard.press("Escape");
  await page
    .getByRole("button", { name: "Services & topology", exact: true })
    .click();
  await expect(page.locator(".react-flow.dark")).toBeVisible();
  await expect
    .poll(
      async () =>
        (await page.locator(".react-flow__node").first().boundingBox())
          ?.width ?? 0,
    )
    .toBeGreaterThan(100);
  await page.screenshot({
    animations: "disabled",
    path: "/tmp/cluster-brain-topology-dark.png",
    fullPage: true,
  });
  await page
    .locator(".react-flow__node")
    .filter({ hasText: "Deployment" })
    .first()
    .click();
  await page
    .getByRole("button", { name: "Inspect resource", exact: true })
    .click();
  await expect(page.getByRole("dialog")).toBeVisible();
  await page.screenshot({
    animations: "disabled",
    path: "/tmp/cluster-brain-dialog-dark.png",
  });
});
test("mobile layouts contain long content and keep theme controls reachable", async ({
  page,
}) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await fixture(page);
  await page.goto("/");
  await noHorizontalOverflow(page);
  await page.screenshot({
    animations: "disabled",
    path: "/tmp/cluster-brain-login-mobile.png",
    fullPage: true,
  });
  await signIn(page);
  await noHorizontalOverflow(page);
  await page.screenshot({
    animations: "disabled",
    path: "/tmp/cluster-brain-overview-mobile.png",
    fullPage: true,
  });
  await page.getByRole("button", { name: "Settings", exact: true }).click();
  await expect(
    page.getByLabel("OpenRouter API key", { exact: true }),
  ).toBeVisible();
  await noHorizontalOverflow(page);
  await page.screenshot({
    animations: "disabled",
    path: "/tmp/cluster-brain-settings-mobile.png",
    fullPage: true,
  });
  await expect(
    page.getByRole("button", { name: /Switch to (light|dark) mode/ }),
  ).toBeVisible();
  await page.setViewportSize({ width: 320, height: 740 });
  await noHorizontalOverflow(page);
});
test("system dark preference and blocked storage still allow switching themes", async ({
  page,
}) => {
  await page.emulateMedia({ colorScheme: "dark" });
  await page.addInitScript(() => {
    Object.defineProperty(window, "localStorage", {
      get() {
        throw new DOMException("Blocked", "SecurityError");
      },
    });
  });
  await page.goto("/");
  await expect(page.locator("html")).toHaveAttribute("data-theme", "dark");
  await page.getByRole("button", { name: "Switch to light mode" }).click();
  await expect(page.locator("html")).toHaveAttribute("data-theme", "light");
});
