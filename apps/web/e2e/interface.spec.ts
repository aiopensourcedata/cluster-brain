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
    if (path.endsWith("/notifications/config"))
      json = {
        enabled: false,
        shareMetadata: false,
        telegramEnabled: false,
        teamsEnabled: false,
        chatId: "",
        minimumSeverity: "critical",
        namespaces: [],
        repeatMinutes: 60,
        telegramConfigured: false,
        teamsConfigured: false,
        telegramDelivery: { status: "" },
        teamsDelivery: { status: "" },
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
  await page
    .getByRole("button", { name: "Open navigation", exact: true })
    .click();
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
test("blocked storage still allows theme switching and sidebar navigation", async ({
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
  await fixture(page);
  await page.goto("/");
  await expect(page.locator("html")).toHaveAttribute("data-theme", "dark");
  await page.getByRole("button", { name: "Switch to light mode" }).click();
  await expect(page.locator("html")).toHaveAttribute("data-theme", "light");
  await signIn(page);
  await page
    .getByRole("button", { name: "Collapse sidebar", exact: true })
    .click();
  await expect(
    page.getByRole("button", { name: "Expand sidebar", exact: true }),
  ).toBeVisible();
  await page.getByRole("button", { name: "Settings", exact: true }).click();
  await expect(
    page.getByRole("tab", { name: "AI providers", exact: true }),
  ).toBeVisible();
});

test("sidebar collapses, preserves its preference and keeps navigation accessible", async ({
  page,
}) => {
  await fixture(page);
  await page.goto("/");
  await signIn(page);
  const sidebar = page.locator("#workspace-sidebar");
  await page
    .getByRole("button", { name: "Collapse sidebar", exact: true })
    .click();
  await expect(
    page.getByRole("button", { name: "Expand sidebar", exact: true }),
  ).toHaveAttribute("aria-expanded", "false");
  await expect.poll(async () => (await sidebar.boundingBox())?.width).toBe(76);
  await page.getByRole("button", { name: "Settings", exact: true }).click();
  await expect(
    page.getByRole("tab", { name: "AI providers", exact: true }),
  ).toHaveAttribute("aria-selected", "true");
  await page.screenshot({
    path: "/tmp/cb-settings-collapsed-light.png",
    fullPage: true,
    animations: "disabled",
  });
  await page.reload();
  await signIn(page);
  await expect.poll(async () => (await sidebar.boundingBox())?.width).toBe(76);
  await page
    .getByRole("button", { name: "Expand sidebar", exact: true })
    .click();
  await expect.poll(async () => (await sidebar.boundingBox())?.width).toBe(248);
  await noHorizontalOverflow(page);
});

test("notification setup is progressive and preserves unsaved input across settings tabs", async ({
  page,
}) => {
  await page.emulateMedia({ colorScheme: "light" });
  await fixture(page);
  await page.goto("/");
  await signIn(page);
  await page.getByRole("button", { name: "Settings", exact: true }).click();
  await page.getByRole("tab", { name: "Notifications", exact: true }).click();
  await expect(
    page.getByLabel("Telegram bot token", { exact: true }),
  ).toHaveCount(0);
  await expect(page.getByLabel("Namespace filters")).toBeHidden();
  await page.screenshot({
    path: "/tmp/cb-notifications-clean-light.png",
    fullPage: true,
    animations: "disabled",
  });
  await page
    .getByRole("switch", { name: "Send to Telegram", exact: true })
    .check();
  await page
    .getByLabel("Telegram bot token", { exact: true })
    .fill("private-draft-canary");
  await page.getByRole("tab", { name: "Installation", exact: true }).click();
  await expect(
    page.getByRole("heading", { name: "Inventory synchronization" }),
  ).toBeVisible();
  await page.getByRole("tab", { name: "Notifications", exact: true }).click();
  await expect(
    page.getByLabel("Telegram bot token", { exact: true }),
  ).toHaveValue("private-draft-canary");
  await expect(
    page.getByRole("button", { name: "Test Telegram", exact: true }),
  ).toBeDisabled();
  expect(await page.evaluate(() => JSON.stringify(localStorage))).not.toContain(
    "private-draft-canary",
  );
  await page.getByLabel("Telegram bot token", { exact: true }).fill("");
  await page.getByRole("button", { name: "Switch to dark mode" }).click();
  await page.screenshot({
    path: "/tmp/cb-notifications-expanded-dark.png",
    fullPage: true,
    animations: "disabled",
  });
  await noHorizontalOverflow(page);
});

test("mobile drawer traps focus, dismisses with Escape and closes on navigation", async ({
  page,
}) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await fixture(page);
  await page.goto("/");
  await signIn(page);
  await expect(
    page.getByRole("navigation", { name: "Main navigation" }),
  ).toHaveCount(0);
  await page
    .getByRole("button", { name: "Open navigation", exact: true })
    .click();
  await expect(
    page.getByRole("dialog", { name: "Workspace navigation" }),
  ).toBeVisible();
  await expect(
    page.getByRole("link", { name: "Cluster Brain home" }),
  ).toBeFocused();
  await page.keyboard.press("Shift+Tab");
  await expect(
    page.getByRole("button", { name: "Disconnect", exact: true }),
  ).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(
    page.getByRole("button", { name: "Open navigation", exact: true }),
  ).toBeFocused();
  await page
    .getByRole("button", { name: "Open navigation", exact: true })
    .click();
  await page.getByRole("button", { name: "Settings", exact: true }).click();
  await expect(
    page.getByRole("dialog", { name: "Workspace navigation" }),
  ).toHaveCount(0);
  await page.getByRole("tab", { name: "Notifications", exact: true }).click();
  await page
    .getByRole("switch", { name: "Send to Telegram", exact: true })
    .check();
  await noHorizontalOverflow(page);
  await page.screenshot({
    path: "/tmp/cb-notifications-mobile.png",
    fullPage: true,
    animations: "disabled",
  });
  await page.setViewportSize({ width: 320, height: 740 });
  await noHorizontalOverflow(page);
});

test("explorer tabs and sidebar control work on overview", async ({ page }) => {
  await fixture(page);
  await page.goto("/");
  await signIn(page);
  await page
    .getByRole("button", { name: "Collapse navigation", exact: true })
    .click();
  await expect(page.locator(".app-shell")).toHaveClass(/sidebar-collapsed/);
  await page
    .getByRole("button", { name: "Expand navigation", exact: true })
    .click();
  await expect(page.locator(".app-shell")).not.toHaveClass(/sidebar-collapsed/);
  await page
    .getByRole("button", { name: "Resource explorer", exact: true })
    .click();
  await expect(
    page.getByRole("heading", { name: "Cluster resources" }),
  ).toBeVisible();
  expect(
    (await page.locator(".resource-results").boundingBox())!.width,
  ).toBeGreaterThan(900);
  await noHorizontalOverflow(page);
  await page.screenshot({
    path: "/tmp/cluster-brain-explorer-tabs.png",
    fullPage: true,
  });
  await page
    .getByRole("tab", { name: "Custom resources", exact: true })
    .click();
  await expect(page.locator(".resource-results")).not.toBeVisible();
  await page
    .getByRole("tab", { name: "Selector preview", exact: true })
    .click();
  await expect(page.locator(".selector-panel")).toBeVisible();
  await page.setViewportSize({ width: 390, height: 844 });
  await expect
    .poll(() =>
      page.evaluate(
        () => document.documentElement.scrollWidth <= window.innerWidth + 1,
      ),
    )
    .toBe(true);
});
