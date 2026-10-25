import { test, expect } from "@playwright/test";

test("health findings work without AI and link to resource evidence", async ({
  page,
}) => {
  const resource = {
    id: "Pod/team/app",
    kind: "Pod",
    namespace: "team",
    name: "app",
    version: "17",
    created: "2026-01-01T00:00:00Z",
    status: "CrashLoopBackOff",
    conditions: [],
    containers: [{ name: "app", image: "app:v1" }],
  };
  await page.route("**/api/v1/**", async (route) => {
    const path = new URL(route.request().url()).pathname;
    let json: unknown;
    if (path.endsWith("/status"))
      json = {
        version: "test",
        synced: true,
        resources: { Pod: true },
        watchErrorAt: {},
        ai: { enabled: false },
        logsEnabled: false,
      };
    else if (path.endsWith("/overview"))
      json = {
        counts: { Pod: 1 },
        podStates: { CrashLoopBackOff: 1 },
        nodeStates: {},
        workloads: [],
        warnings: [],
        workloadsTruncated: false,
        findings: {
          total: 1,
          partial: true,
          notice: "Observed cached states, not root-cause diagnoses.",
          items: [
            {
              id: "crash",
              code: "container_crash_loop",
              severity: "critical",
              title: "Container is repeatedly failing",
              resource,
              evidence: {
                field: "status.containerStatuses.state.waiting.reason",
                value: "CrashLoopBackOff",
                container: "app",
              },
              nextSteps: ["Inspect recent and previous container logs."],
            },
          ],
        },
      };
    else if (path.endsWith("/resource")) json = { resource, events: [] };
    else json = { items: [], total: 0 };
    await route.fulfill({ json });
  });
  await page.goto("/");
  await page.getByLabel("Operator access token").fill("test-operator-token");
  await page.getByRole("button", { name: "Connect to cluster" }).click();
  await expect(
    page.getByRole("heading", { name: "Health findings", exact: true }),
  ).toBeVisible();
  await expect(
    page.getByText("Container is repeatedly failing", { exact: true }),
  ).toBeVisible();
  await expect(
    page.getByText("Inventory may be incomplete or stale.", { exact: false }),
  ).toBeVisible();
  await expect(
    page.getByText("Resource version 17", { exact: true }),
  ).toBeVisible();
  await page
    .getByRole("button", { name: "team/app · Pod", exact: true })
    .click();
  await expect(page.getByRole("dialog")).toBeVisible();
  await expect(page.getByRole("dialog")).toContainText("CrashLoopBackOff");
});
