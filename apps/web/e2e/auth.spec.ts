import { test, expect } from "@playwright/test";

async function mockCluster(
  page: import("@playwright/test").Page,
  accepted: () => boolean = () => true,
) {
  let dataRequests = 0;
  await page.route("**/api/v1/**", async (route) => {
    const path = new URL(route.request().url()).pathname;
    const authorized =
      route.request().headers().authorization === "Bearer correct-token" &&
      accepted();
    if (!authorized) {
      await route.fulfill({
        status: 401,
        json: {
          error: {
            code: "unauthorized",
            message: "A valid operator token is required",
          },
        },
      });
      return;
    }
    if (!path.endsWith("/status")) dataRequests++;
    let json: unknown = { items: [], total: 0 };
    if (path.endsWith("/status"))
      json = {
        version: "test",
        synced: true,
        resources: {},
        watchErrorAt: {},
        ai: { enabled: false },
        logsEnabled: false,
      };
    if (path.endsWith("/overview"))
      json = {
        counts: {},
        podStates: {},
        nodeStates: {},
        workloads: [],
        warnings: [],
        workloadsTruncated: false,
      };
    if (path.endsWith("/metrics"))
      json = {
        status: "disabled",
        reason: "Metrics disabled",
        items: [],
        total: 0,
        kinds: {},
        notice: "",
      };
    await route.fulfill({ json });
  });
  return () => dataRequests;
}
test("invalid tokens never open the dashboard and a valid token can retry", async ({
  page,
}) => {
  const dataRequests = await mockCluster(page);
  await page.goto("/");
  await page.getByLabel("Operator access token").fill("wrong-token");
  await page.getByRole("button", { name: "Connect to cluster" }).click();
  await expect(page.getByRole("alert")).toContainText("Invalid access token");
  await expect(page.getByRole("navigation")).toHaveCount(0);
  await expect(
    page.getByRole("heading", { name: "Cluster overview" }),
  ).toHaveCount(0);
  expect(dataRequests()).toBe(0);
  await expect(page.getByLabel("Operator access token")).toHaveValue("");
  await page.getByLabel("Operator access token").fill("correct-token");
  await page.getByRole("button", { name: "Connect to cluster" }).click();
  await expect(
    page.getByRole("heading", { name: "Cluster overview" }),
  ).toBeVisible();
  expect(
    await page.evaluate(() => JSON.stringify([localStorage, sessionStorage])),
  ).not.toContain("correct-token");
});
test("a rejected active session returns to sign in and clears protected content", async ({
  page,
}) => {
  await page.clock.install();
  let accepted = true;
  await mockCluster(page, () => accepted);
  await page.goto("/");
  await page.getByLabel("Operator access token").fill("correct-token");
  await page.getByRole("button", { name: "Connect to cluster" }).click();
  await expect(
    page.getByRole("heading", { name: "Cluster overview" }),
  ).toBeVisible();
  accepted = false;
  await page.clock.fastForward(11000);
  await expect(page.getByLabel("Operator access token")).toBeVisible();
  await expect(page.getByRole("alert")).toContainText("no longer valid");
  await expect(page.getByRole("navigation")).toHaveCount(0);
});
test("a server connection failure does not grant access", async ({ page }) => {
  await page.route("**/api/v1/status", (route) =>
    route.fulfill({ status: 503, json: { error: { message: "Unavailable" } } }),
  );
  await page.goto("/");
  await page.getByLabel("Operator access token").fill("correct-token");
  await page.getByRole("button", { name: "Connect to cluster" }).click();
  await expect(page.getByRole("alert")).toContainText(
    "Could not verify access",
  );
  await expect(page.getByRole("navigation")).toHaveCount(0);
  await expect(
    page.getByRole("button", { name: "Connect to cluster" }),
  ).toBeEnabled();
});
