import { test, expect } from "@playwright/test";

for (const state of ["available", "disabled"]) {
  test(`resource metrics ${state} without AI`, async ({ page }) => {
    await page.route("**/api/v1/**", async (route) => {
      const path = new URL(route.request().url()).pathname;
      let json: unknown = { items: [], total: 0 };
      if (path.endsWith("/status"))
        json = {
          version: "test",
          synced: true,
          resources: {},
          watchErrorAt: {},
          ai: { enabled: false },
          logsEnabled: false,
          metrics: { enabled: state === "available" },
        };
      if (path.endsWith("/overview"))
        json = {
          counts: {},
          podStates: {},
          nodeStates: {},
          workloads: [],
          warnings: [],
          workloadsTruncated: false,
          findings: {
            items: [],
            total: 0,
            partial: false,
            notice: "Cached observations.",
          },
        };
      if (path.endsWith("/metrics"))
        json =
          state === "disabled"
            ? {
                status: "disabled",
                reason: "Enable features.metrics / CB_METRICS_ENABLED",
                items: [],
                total: 0,
                kinds: {},
                notice: "No metrics are fabricated.",
              }
            : {
                status: "available",
                reason: "Current resource metrics",
                total: 1,
                kinds: { Pod: { status: "available", truncated: false } },
                notice:
                  "CPU is average usage over the sample window; memory is working set.",
                items: [
                  {
                    id: "Pod/team/app",
                    kind: "Pod",
                    namespace: "team",
                    name: "app",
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
      await route.fulfill({ json });
    });
    await page.goto("/");
    await page.getByLabel("Operator access token").fill("test-operator-token");
    await page.getByRole("button", { name: "Connect to cluster" }).click();
    const panel = page.locator(".resource-metrics");
    await expect(
      panel.getByRole("heading", { name: "Current resource metrics" }),
    ).toBeVisible();
    if (state === "available") {
      await expect(
        panel.getByRole("cell", { name: "125 mCPU", exact: true }),
      ).toBeVisible();
      await expect(
        panel.getByRole("cell", { name: "32.0 MiB", exact: true }),
      ).toBeVisible();
      await expect(panel).toContainText("100 mCPU / 500 mCPU");
      await expect(panel).toContainText("30s window");
    } else {
      await expect(panel).toContainText("Enable features.metrics");
      await expect(panel.getByRole("table")).toHaveCount(0);
    }
  });
}
