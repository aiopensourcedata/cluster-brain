import { test, expect } from "@playwright/test";
import { readFileSync } from "node:fs";

test("real Ollama settings, consent, evidence, logs and cancellation", async ({
  page,
  request,
}) => {
  test.skip(
    process.env.CB_TEST_AI !== "1",
    "Requires the isolated backend with real Ollama and Pod logs enabled",
  );
  test.setTimeout(180000);
  const token = readFileSync(process.env.CB_TEST_TOKEN_FILE!, "utf8").trim();
  const headers = { Authorization: "Bearer " + token };
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));
  const podsResponse = await request.get(
    "/api/v1/resources?kind=Pod&namespace=cluster-brain",
    { headers },
  );
  const pods = await podsResponse.json();
  const pod = pods.items.find((r: { name: string }) =>
    r.name.startsWith("evidence-test-"),
  );
  expect(pod).toBeTruthy();
  try {
    await page.goto("/");
    await page.getByLabel("Operator access token").fill(token);
    await page.getByRole("button", { name: "Connect to cluster" }).click();
    await page.getByRole("button", { name: "Settings", exact: true }).click();
    await page
      .getByLabel("Model", { exact: true })
      .fill(process.env.CB_TEST_MODEL ?? "gemma3:1b");
    await page
      .getByRole("checkbox", { name: "Enable AI investigations" })
      .check();
    await page.getByRole("button", { name: "Save configuration" }).click();
    await expect(page.getByRole("status")).toContainText("Configuration saved");
    await page
      .getByRole("button", { name: "Check saved connection / models" })
      .click();
    await expect(page.getByRole("status")).toContainText(
      "Installed models loaded",
    );
    await page.screenshot({
      path: "/tmp/cluster-brain-provider-settings.png",
      fullPage: true,
    });
    await page.getByRole("button", { name: "Workloads", exact: true }).click();
    await page.getByRole("combobox", { name: "Resource type" }).click();
    await page.getByRole("option", { name: "Pod", exact: true }).click();
    await page
      .getByRole("button", { name: pod.name + " Pod", exact: true })
      .click();
    await page.getByRole("button", { name: "Load recent logs" }).click();
    await expect(page.getByLabel("Recent container logs")).toBeVisible();
    await expect(page.getByRole("dialog")).not.toContainText(
      "TEST-SENSITIVE-SENTINEL",
    );
    await page.screenshot({
      path: "/tmp/cluster-brain-logs.png",
      fullPage: true,
    });
    await page
      .getByRole("button", { name: "Investigate", exact: true })
      .click();
    const investigate = page.getByRole("button", {
      name: "Investigate",
      exact: true,
    });
    await page
      .getByLabel("Cluster question")
      .fill(
        "Describe the observed Pod status, cite evidence IDs, and state any missing evidence. Be concise.",
      );
    await expect(investigate).toBeDisabled();
    await page
      .getByRole("checkbox", { name: /Send sanitized resource evidence/ })
      .check();
    await page
      .getByRole("checkbox", { name: /Also share recent sanitized logs/ })
      .check();
    await investigate.click();
    await expect(
      page.locator(".chat-turn .model-answer").first(),
    ).not.toBeEmpty({ timeout: 130000 });
    await expect(
      page.getByRole("button", { name: "Cancel", exact: true }),
    ).not.toBeVisible({ timeout: 130000 });
    await expect(page.locator(".chat-turn .form-error")).toHaveCount(0);
    await expect(
      page.getByRole("heading", { name: "Tool observations", exact: true }),
    ).toBeVisible();
    await expect(
      page
        .locator(".evidence-list summary")
        .filter({ hasText: "resource_status" }),
    ).toBeVisible();
    await expect(
      page.locator(".evidence-list summary").filter({ hasText: "logs" }),
    ).toBeVisible();
    await expect(page.locator(".conversation")).not.toContainText(
      "TEST-SENSITIVE-SENTINEL",
    );
    await page.screenshot({
      path: "/tmp/cluster-brain-ai-assistant.png",
      fullPage: true,
    });
    await page
      .getByLabel("Cluster question")
      .fill("Investigate this resource again with evidence.");
    await page
      .getByRole("checkbox", { name: /Send sanitized resource evidence/ })
      .check();
    await investigate.click();
    await page.getByRole("button", { name: "Cancel", exact: true }).click();
    await expect(
      page.getByText("Investigation cancelled. Partial text is incomplete."),
    ).toBeVisible();
    expect(errors).toEqual([]);
  } finally {
    await request.put("/api/v1/ai/config", {
      headers,
      data: {
        enabled: false,
        provider: "ollama",
        model: process.env.CB_TEST_MODEL ?? "gemma3:1b",
        endpoint: process.env.CB_TEST_OLLAMA ?? "http://127.0.0.1:11434",
      },
    });
  }
});
