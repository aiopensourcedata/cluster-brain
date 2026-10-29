import { test, expect } from "@playwright/test";
import type { AIConfig } from "../src/api";

test("OpenRouter free models, key entry and provider switching", async ({
  page,
}) => {
  let config: AIConfig = {
    available: true,
    enabled: false,
    provider: "ollama",
    endpoint: "http://127.0.0.1:11434",
    model: "",
    contextTokens: 4096,
    credentialConfigured: false,
    allowPaidModels: false,
    allowedEndpoints: ["http://127.0.0.1:11434", "https://openrouter.ai"],
    logsEnabled: false,
    notice: "",
  };
  const saved: Record<string, unknown>[] = [];
  const errors: string[] = [];
  page.on("pageerror", (error) => errors.push(error.message));
  await page.route("**/api/v1/**", async (route) => {
    const url = new URL(route.request().url());
    let body: unknown;
    if (url.pathname.endsWith("/ai/config")) {
      if (route.request().method() === "PUT") {
        const input = route.request().postDataJSON();
        saved.push(input);
        const { apiKey, ...settings } = input;
        config = {
          ...config,
          ...settings,
          credentialConfigured: settings.enabled && !!apiKey,
        };
      }
      body = config;
    } else if (url.pathname.endsWith("/ai/models")) {
      expect(url.searchParams.get("provider")).toBe("openrouter");
      body = {
        items: ["openrouter/free", "vendor/small:free", "vendor/paid"],
        models: [
          { id: "openrouter/free", name: "Free router", free: true },
          { id: "vendor/small:free", name: "Free model", free: true },
          { id: "vendor/paid", name: "Paid model", free: false },
        ],
      };
    } else if (url.pathname.endsWith("/status")) {
      body = {
        version: "test",
        synced: true,
        resources: {},
        watchErrorAt: {},
        ai: {
          enabled: config.enabled,
          provider: config.provider,
          model: config.model,
        },
        logsEnabled: false,
      };
    } else if (url.pathname.endsWith("/overview")) {
      body = {
        counts: {},
        podStates: {},
        nodeStates: {},
        workloads: [],
        warnings: [],
        workloadsTruncated: false,
      };
    } else {
      body = { items: [], total: 0 };
    }
    await route.fulfill({ json: body });
  });
  await page.goto("/");
  await page.getByLabel("Operator access token").fill("test-operator-token");
  await page.getByRole("button", { name: "Connect to cluster" }).click();
  await page.getByRole("button", { name: "Settings", exact: true }).click();
  await page.getByRole("combobox", { name: "Provider", exact: true }).click();
  await page.getByRole("option", { name: "OpenRouter", exact: true }).click();
  await expect(page.getByLabel("Model", { exact: true })).toHaveValue(
    "openrouter/free",
  );
  await expect(
    page.getByText("OpenRouter sends cluster evidence", { exact: false }),
  ).toBeVisible();
  await page.getByRole("button", { name: "Load OpenRouter models" }).click();
  await expect(page.getByRole("status")).toContainText(
    "OpenRouter catalog loaded",
  );
  await page.getByRole("combobox", { name: "Available models" }).click();
  await expect(
    page.getByRole("option", { name: "vendor/small:free · Free" }),
  ).toBeVisible();
  await expect(
    page.getByRole("option", { name: "vendor/paid · Paid" }),
  ).toHaveCount(0);
  await page.keyboard.press("Escape");
  await page
    .getByRole("checkbox", { name: "Allow paid models and paid routing" })
    .check();
  await page.getByRole("combobox", { name: "Available models" }).click();
  await page.getByRole("option", { name: "vendor/paid · Paid" }).click();
  await page
    .getByRole("checkbox", { name: "Allow paid models and paid routing" })
    .uncheck();
  await expect(page.getByLabel("Model", { exact: true })).toHaveValue(
    "openrouter/free",
  );
  await page
    .getByLabel("OpenRouter API key", { exact: true })
    .fill("test-openrouter-key");
  await page
    .getByRole("checkbox", { name: "Enable AI investigations" })
    .check();
  await page.getByRole("button", { name: "Save configuration" }).click();
  await expect(page.getByRole("status")).toContainText("Configuration saved");
  expect(saved[0]).toMatchObject({
    provider: "openrouter",
    model: "openrouter/free",
    apiKey: "test-openrouter-key",
    allowPaidModels: false,
  });
  await expect(
    page.getByLabel("OpenRouter API key", { exact: true }),
  ).toHaveValue("");
  const storage = await page.evaluate(() =>
    JSON.stringify([localStorage, sessionStorage]),
  );
  expect(storage).not.toContain("test-openrouter-key");
  await page.getByRole("combobox", { name: "Provider", exact: true }).click();
  await page
    .getByRole("option", { name: "Ollama (local)", exact: true })
    .click();
  await expect(page.getByLabel("API credential (optional)")).toHaveValue("");
  await expect(page.getByLabel("API credential (optional)")).toHaveAttribute(
    "placeholder",
    "Local Ollama normally requires no key",
  );
  expect(errors).toEqual([]);
});

for (const provider of [
  {
    id: "glm",
    label: "Z.ai (GLM)",
    key: "Z.ai",
    endpoint: "https://api.z.ai",
    model: "glm-5.3",
  },
  {
    id: "anthropic",
    label: "Anthropic (Claude)",
    key: "Anthropic",
    endpoint: "https://api.anthropic.com",
    model: "claude-haiku-5-5",
  },
  {
    id: "gemini",
    label: "Google Gemini",
    key: "Google Gemini",
    endpoint: "https://generativelanguage.googleapis.com",
    model: "gemini-3.8-flash",
  },
  {
    id: "openai",
    label: "OpenAI (GPT)",
    key: "OpenAI",
    endpoint: "https://api.openai.com",
    model: "gpt-5.4-mini",
  },
  {
    id: "deepseek",
    label: "DeepSeek",
    key: "DeepSeek",
    endpoint: "https://api.deepseek.com",
    model: "deepseek-flash",
  },
]) {
  test(`${provider.key} settings, paid consent, model selection and credential clearing`, async ({
    page,
  }) => {
    let config: AIConfig = {
      available: true,
      enabled: false,
      provider: "ollama",
      endpoint: "http://127.0.0.1:11434",
      model: "",
      contextTokens: 4096,
      credentialConfigured: false,
      allowPaidModels: false,
      allowedEndpoints: [
        "http://127.0.0.1:11434",
        "https://openrouter.ai",
        "https://api.openai.com",
        "https://api.deepseek.com",
        "https://generativelanguage.googleapis.com",
        "https://api.anthropic.com",
        "https://api.z.ai",
      ],
      logsEnabled: false,
      notice: "",
    };
    const saved: Record<string, unknown>[] = [];
    const errors: string[] = [];
    page.on("pageerror", (e) => errors.push(e.message));
    await page.route("**/api/v1/**", async (route) => {
      const url = new URL(route.request().url());
      let body: unknown = { items: [], total: 0 };
      if (url.pathname.endsWith("/ai/config")) {
        if (route.request().method() === "PUT") {
          const input = route.request().postDataJSON();
          saved.push(input);
          const { apiKey, ...settings } = input;
          config = {
            ...config,
            ...settings,
            credentialConfigured: settings.enabled && !!apiKey,
          };
        }
        body = config;
      } else if (url.pathname.endsWith("/ai/models")) {
        expect(url.searchParams.get("provider")).toBe(provider.id);
        body = {
          items: [provider.model],
          models: [{ id: provider.model, name: provider.model, free: false }],
        };
      } else if (url.pathname.endsWith("/status")) {
        body = {
          version: "test",
          synced: true,
          resources: {},
          watchErrorAt: {},
          ai: {
            enabled: config.enabled,
            provider: config.provider,
            model: config.model,
          },
          logsEnabled: false,
        };
      } else if (url.pathname.endsWith("/overview")) {
        body = {
          counts: {},
          podStates: {},
          nodeStates: {},
          workloads: [],
          warnings: [],
          workloadsTruncated: false,
        };
      }
      await route.fulfill({ json: body });
    });
    await page.goto("/");
    await page.getByLabel("Operator access token").fill("test-operator-token");
    await page.getByRole("button", { name: "Connect to cluster" }).click();
    await page.getByRole("button", { name: "Settings", exact: true }).click();
    await page.getByRole("combobox", { name: "Provider", exact: true }).click();
    await page
      .getByRole("option", { name: provider.label, exact: true })
      .click();
    await expect(page.getByLabel("Model", { exact: true })).toHaveValue(
      provider.model,
    );
    await expect(
      page.getByRole("combobox", { name: "Approved API endpoint" }),
    ).toContainText(provider.endpoint);
    await expect(
      page.getByRole("checkbox", { name: "Allow paid inference", exact: true }),
    ).not.toBeChecked();
    await expect(
      page.getByText("Direct inference may incur provider charges", {
        exact: false,
      }),
    ).toBeVisible();
    await page
      .getByLabel(`${provider.key} API key`, { exact: true })
      .fill("private-browser-key");
    await page
      .getByRole("checkbox", { name: "Allow paid inference", exact: true })
      .check();
    await page
      .getByRole("checkbox", { name: "Enable AI investigations" })
      .check();
    await page.getByRole("button", { name: "Save configuration" }).click();
    await expect(page.getByRole("status")).toContainText("Configuration saved");
    expect(saved[0]).toMatchObject({
      provider: provider.id,
      endpoint: provider.endpoint,
      model: provider.model,
      apiKey: "private-browser-key",
      allowPaidModels: true,
    });
    await expect(
      page.getByLabel(`${provider.key} API key`, { exact: true }),
    ).toHaveValue("");
    if (provider.id === "glm") {
      await expect(
        page.getByRole("button", { name: "Check saved connection / models" }),
      ).toBeDisabled();
      await expect(
        page.getByText("Enter a GLM text model ID manually.", { exact: false }),
      ).toBeVisible();
    } else {
      await page
        .getByRole("button", { name: "Check saved connection / models" })
        .click();
      await expect(page.getByRole("status")).toContainText(
        "Available models loaded",
      );
      await page.getByRole("combobox", { name: "Available models" }).click();
      await expect(
        page.getByRole("option", { name: provider.model, exact: true }),
      ).toBeVisible();
      await page.keyboard.press("Escape");
    }
    expect(
      await page.evaluate(() => JSON.stringify([localStorage, sessionStorage])),
    ).not.toContain("private-browser-key");
    await page.getByRole("combobox", { name: "Provider", exact: true }).click();
    const other = provider.id === "openai" ? "DeepSeek" : "OpenAI (GPT)";
    await page.getByRole("option", { name: other, exact: true }).click();
    await expect(
      page.getByRole("checkbox", { name: "Allow paid inference", exact: true }),
    ).not.toBeChecked();
    await expect(page.locator("#provider-key")).toHaveValue("");
    await expect(page.locator("#provider-key")).not.toHaveAttribute(
      "placeholder",
      "Credential stored; leave blank to preserve",
    );
    expect(errors).toEqual([]);
  });
}
