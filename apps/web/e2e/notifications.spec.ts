import { test, expect } from "@playwright/test";
test("notification credentials, filters, consent, tests and removal", async ({
  page,
}) => {
  let config: Record<string, unknown> = {
    enabled: false,
    shareMetadata: false,
    telegramEnabled: false,
    teamsEnabled: false,
    slackEnabled: false,
    discordEnabled: false,
    customEnabled: false,
    signalEnabled: false,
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
  const saved: Record<string, unknown>[] = [],
    deliveries: Record<string, unknown>[] = [],
    errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/api/v1/**", async (route) => {
    const path = new URL(route.request().url()).pathname;
    if (path.endsWith("/notifications/config")) {
      if (route.request().method() === "PUT") {
        const input = route.request().postDataJSON();
        saved.push(input);
        const {
          telegramToken,
          teamsWebhook,
          clearTelegram,
          clearTeams,
          slackWebhook,
          discordWebhook,
          clearSlack,
          clearDiscord,
          customWebhook,
          customToken,
          clearCustom,
          signalWebhook,
          signalToken,
          signalNumber,
          signalRecipients,
          clearSignal,
          ...settings
        } = input;
        config = {
          ...config,
          ...settings,
          customConfigured:
            !clearCustom && (!!customWebhook || !!config.customConfigured),
          signalConfigured:
            !clearSignal && (!!signalWebhook || !!config.signalConfigured),
          slackConfigured:
            !clearSlack && (!!slackWebhook || !!config.slackConfigured),
          discordConfigured:
            !clearDiscord && (!!discordWebhook || !!config.discordConfigured),
          telegramConfigured: clearTelegram
            ? false
            : !!telegramToken || config.telegramConfigured,
          teamsConfigured: clearTeams
            ? false
            : !!teamsWebhook || config.teamsConfigured,
        };
      }
      return route.fulfill({ json: config });
    }
    if (path.endsWith("/notifications/test")) {
      expect(route.request().method()).toBe("POST");
      const input = route.request().postDataJSON();
      deliveries.push(input);
      if (input.channel === "teams")
        return route.fulfill({
          status: 400,
          json: {
            error: {
              code: "notification_failed",
              message: "Delivery is rate limited",
            },
          },
        });
      config.telegramDelivery = {
        status: "accepted",
        lastAttempt: "2026-11-01T10:00:00Z",
      };
      return route.fulfill({ json: config });
    }
    if (path.endsWith("/ai/config"))
      return route.fulfill({
        json: {
          enabled: false,
          available: true,
          provider: "ollama",
          endpoint: "http://127.0.0.1:11434",
          model: "",
          contextTokens: 4096,
          allowedEndpoints: ["http://127.0.0.1:11434"],
        },
      });
    if (path.endsWith("/status"))
      return route.fulfill({
        json: {
          version: "test",
          synced: true,
          resources: {},
          watchErrorAt: {},
          ai: { enabled: false },
          logsEnabled: false,
        },
      });
    if (path.endsWith("/overview"))
      return route.fulfill({
        json: {
          counts: {},
          podStates: {},
          nodeStates: {},
          workloads: [],
          warnings: [],
          workloadsTruncated: false,
        },
      });
    return route.fulfill({ json: { items: [], total: 0 } });
  });
  await page.goto("/");
  await page.getByLabel("Operator access token").fill("test-operator-token");
  await page.getByRole("button", { name: "Connect to cluster" }).click();
  await page.getByRole("button", { name: "Settings", exact: true }).click();
  await page.getByRole("tab", { name: "Notifications", exact: true }).click();
  const panel = page.locator(".notification-settings");
  await expect(
    panel.getByRole("button", { name: "Test Telegram" }),
  ).toBeDisabled();
  await panel.getByLabel("Enable health notifications").check();
  await panel.getByLabel("Send to Telegram").check();
  await panel.getByLabel("Send to Teams").check();
  await panel.getByLabel("Send to Slack").check();
  await panel.getByLabel("Send to Discord").check();
  await panel.getByLabel("Send to Custom webhook", { exact: true }).check();
  await panel.getByLabel("Send to Signal", { exact: true }).check();
  await panel
    .getByLabel("Custom webhook URL", { exact: true })
    .fill("https://receiver.example/alerts");
  await panel
    .getByLabel("Custom webhook bearer token (optional)", { exact: true })
    .fill("custom-secret");
  await panel
    .getByLabel("Signal bridge send endpoint", { exact: true })
    .fill("https://signal.example/v2/send");
  await panel
    .getByLabel("Signal sender number", { exact: true })
    .fill("+441234567890");
  await panel
    .getByLabel("Signal recipients", { exact: true })
    .fill("+441234567891, group.test123");
  await panel
    .getByLabel("Slack webhook URL", { exact: true })
    .fill("https://hooks.slack.com/services/T123/B456/private");
  await panel
    .getByLabel("Discord webhook URL", { exact: true })
    .fill("https://discord.com/api/webhooks/123/private");
  await panel
    .getByLabel("Telegram bot token", { exact: true })
    .fill("123456:abcdefghijklmnopqrstuvwxyz012345");
  await panel.getByLabel("Telegram chat ID").fill("-10012345");
  await panel
    .getByLabel("Teams Workflows webhook URL")
    .fill(
      "https://example.environment.api.powerplatform.com/workflows/id/invoke?sig=private-test",
    );
  await panel.getByText("Delivery preferences", { exact: true }).click();
  await panel.getByLabel("Namespace filters").fill("app, monitoring");
  await panel.getByLabel("Repeat interval (minutes)").fill("30");
  await panel
    .getByLabel("I approve sending resource identities", { exact: false })
    .check();
  await panel.getByRole("button", { name: "Save notifications" }).click();
  await expect(panel.getByRole("status")).toContainText(
    "saved for this process",
  );
  expect(saved[0]).toMatchObject({
    enabled: true,
    shareMetadata: true,
    namespaces: ["app", "monitoring"],
    repeatMinutes: 30,
    telegramEnabled: true,
    teamsEnabled: true,
    slackEnabled: true,
    discordEnabled: true,
    customEnabled: true,
    signalEnabled: true,
    signalNumber: "+441234567890",
    signalRecipients: ["+441234567891", "group.test123"],
  });
  await expect(
    panel.getByLabel("Telegram bot token", { exact: true }),
  ).toHaveValue("");
  await expect(panel.getByLabel("Teams Workflows webhook URL")).toHaveValue("");
  await panel.getByRole("button", { name: "Test Telegram" }).click();
  await expect(panel.getByRole("status")).toContainText("Test accepted");
  expect(deliveries).toEqual([{ channel: "telegram" }]);
  await panel.getByRole("button", { name: "Test Teams" }).click();
  await expect(panel.getByRole("alert")).toHaveText("Delivery is rate limited");
  await panel.getByRole("button", { name: "Test Slack", exact: true }).click();
  await expect(panel.getByRole("status")).toContainText("Test accepted");
  await panel
    .getByRole("button", { name: "Test Discord", exact: true })
    .click();
  await expect(panel.getByRole("status")).toContainText("Test accepted");
  expect(deliveries.slice(-2)).toEqual([
    { channel: "slack" },
    { channel: "discord" },
  ]);
  await expect(
    panel.getByLabel("Slack webhook URL", { exact: true }),
  ).toHaveValue("");
  await expect(
    panel.getByLabel("Discord webhook URL", { exact: true }),
  ).toHaveValue("");
  await panel
    .getByRole("button", { name: "Test Custom webhook", exact: true })
    .click();
  await expect(panel.getByRole("status")).toContainText("Test accepted");
  await panel.getByRole("button", { name: "Test Signal", exact: true }).click();
  await expect(panel.getByRole("status")).toContainText("Test accepted");
  expect(deliveries.slice(-2)).toEqual([
    { channel: "custom" },
    { channel: "signal" },
  ]);
  await expect(
    panel.getByLabel("Custom webhook URL", { exact: true }),
  ).toHaveValue("");
  await expect(
    panel.getByLabel("Custom webhook bearer token (optional)", { exact: true }),
  ).toHaveValue("");
  await expect(
    panel.getByLabel("Signal sender number", { exact: true }),
  ).toHaveValue("");
  await expect(
    panel.getByLabel("Signal recipients", { exact: true }),
  ).toHaveValue("");
  await panel.getByLabel("Send to Teams").uncheck();
  await panel
    .locator(".channel-card")
    .filter({
      has: page.getByRole("heading", { name: "Microsoft Teams", exact: true }),
    })
    .getByText("Manage saved connection")
    .click();
  await panel.getByLabel("Remove stored Teams webhook on save").check();
  await panel.getByRole("button", { name: "Save notifications" }).click();
  await expect(panel.getByRole("status")).toContainText(
    "saved for this process",
  );
  expect(saved[1]).toMatchObject({
    clearTeams: true,
    teamsWebhook: "",
    teamsEnabled: false,
    telegramToken: "",
  });
  expect(config.teamsConfigured).toBe(false);
  expect(errors).toEqual([]);
});
