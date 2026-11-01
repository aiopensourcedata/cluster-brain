import { test, expect } from "@playwright/test";
import { readFileSync } from "node:fs";

test("installed dashboard displays real evidence without AI", async ({
  page,
}) => {
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.goto("/");
  await expect(
    page.getByRole("heading", { name: "Cluster Brain" }),
  ).toBeVisible();
  await page
    .getByLabel("Operator access token")
    .fill(readFileSync(process.env.CB_TEST_TOKEN_FILE!, "utf8").trim());
  await page.getByRole("button", { name: "Connect to cluster" }).click();
  await expect(
    page.getByRole("heading", { name: "Cluster overview" }),
  ).toBeVisible();
  await expect(
    page.getByRole("button", { name: "evidence-test Deployment", exact: true }),
  ).toBeVisible();
  await page
    .getByRole("button", { name: "evidence-test Deployment", exact: true })
    .click();
  await expect(page.getByRole("dialog")).toBeVisible();
  await expect(
    page.getByRole("heading", { name: "Conditions", exact: true }),
  ).toBeVisible();
  await expect(page.getByRole("dialog")).not.toContainText(
    "TEST-SENSITIVE-SENTINEL",
  );
  await page.getByRole("button", { name: "Close", exact: true }).click();
  await page
    .getByRole("button", { name: "Services & topology", exact: true })
    .click();
  await expect(page.getByText("Solid: confirmed")).toBeVisible();
  await expect(page.locator(".react-flow__node").first()).toBeVisible();
  await page
    .getByRole("button", { name: "AI assistant", exact: false })
    .click();
  await expect(page.getByText("AI disabled", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Settings", exact: true }).click();
  await page.getByRole("tab", { name: "Installation", exact: true }).click();
  await expect(
    page.getByRole("heading", { name: "Inventory synchronization" }),
  ).toBeVisible();
  await page.screenshot({
    path: "/tmp/cluster-brain-settings.png",
    fullPage: true,
  });
  await page.getByRole("button", { name: "Overview", exact: true }).click();
  await page.screenshot({
    path: "/tmp/cluster-brain-overview.png",
    fullPage: true,
  });
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(
    page.getByRole("heading", { name: "Cluster overview" }),
  ).toBeVisible();
  await page.screenshot({
    path: "/tmp/cluster-brain-mobile.png",
    fullPage: true,
  });
  expect(errors).toEqual([]);
  await page
    .getByRole("button", { name: "Open navigation", exact: true })
    .click();
  await page.getByRole("button", { name: "Disconnect" }).click();
  await expect(
    page.getByRole("heading", { name: "Cluster Brain" }),
  ).toBeVisible();
});

test("rejects invalid credentials and keeps credentials out of reloads", async ({
  page,
}) => {
  await page.goto("/");
  await page
    .getByLabel("Operator access token")
    .fill("incorrect-operator-token");
  await page.getByRole("button", { name: "Connect to cluster" }).click();
  await expect(page.getByRole("alert")).toContainText(
    "A valid operator token is required",
  );
  await page.reload();
  await expect(
    page.getByRole("heading", { name: "Cluster Brain" }),
  ).toBeVisible();
});
