import { test, expect, type Page } from "@playwright/test";

async function reviewScope(
  page: Page,
  structured: boolean,
  newline = "\n",
  failure = "",
  malformed = false,
) {
  const root = {
    id: "Deployment/team/web",
    kind: "Deployment",
    namespace: "team",
    name: "web",
    version: "1",
    created: "2026-01-01T00:00:00Z",
    status: "0/1 ready",
    conditions: [],
    containers: [],
  };
  const pod = {
    ...root,
    id: "Pod/team/web-pod",
    kind: "Pod",
    name: "web-pod",
    status: "CrashLoopBackOff",
    containers: [{ name: "app", image: "app:v1" }],
  };
  const scope = {
    root: { kind: root.kind, namespace: root.namespace, name: root.name },
    resources: [root, pod],
    relationships: [],
    version: "a".repeat(64),
    partial: false,
    truncated: false,
    notice: "Confirmed relationships; no selector inference.",
  };
  let chats = 0;
  await page.route("**/api/v1/**", async (route) => {
    const path = new URL(route.request().url()).pathname;
    if (path.endsWith("/ai/chat")) {
      const input = route.request().postDataJSON();
      chats++;
      expect(input).toMatchObject({
        target: scope.root,
        includeRelated: true,
        scopeVersion: scope.version,
        shareContext: true,
        includeLogs: false,
        responseFormat: structured ? "structured-v1" : "text",
      });
      if (malformed) {
        await route.fulfill({
          contentType: "text/event-stream",
          body: `event: done${newline}data: not-json${newline}${newline}`,
        });
        return;
      }
      if (failure) {
        await route.fulfill({
          contentType: "text/event-stream",
          body: `event: error${newline}data: ${JSON.stringify({ message: failure })}${newline}${newline}`,
        });
        return;
      }
      const evidence = {
        id: "E2",
        tool: "resource_status",
        target: { kind: "Pod", namespace: "team", name: "web-pod" },
        collectedAt: new Date().toISOString(),
        version: "1",
        data: { resource: pod },
      };
      const entryBytes = JSON.stringify(evidence).length;
      const diagnosis = {
        schemaVersion: "cluster-brain/diagnosis/v1",
        disposition: "assessment",
        observations: [
          {
            id: "O1",
            text: "The related Pod is crashing",
            evidenceIds: ["E2"],
          },
        ],
        possibleCauses: [],
        uncertainty: ["Cause unknown"],
        nextChecks: [],
      };
      const events = [
        [
          "run",
          {
            schemaVersion: "cluster-brain/evidence/v1",
            id: "fixture-run",
            startedAt: evidence.collectedAt,
            target: scope.root,
            provider: "ollama",
            modelRequested: "test",
            contextTokens: 4096,
            includeLogs: false,
            includeRelated: true,
            scopeVersion: scope.version,
            retrievalStrategy: "status-first-v1",
            responseFormat: structured ? "structured-v1" : "text",
          },
        ],
        ["scope", scope],
        ["evidence", evidence],
        [
          "retrieval",
          {
            strategy: "status-first-v1",
            byteBudget: 4096,
            maxToolCalls: 23,
            plannedCalls: 1,
            attemptedCalls: 1,
            evidenceBytes: JSON.stringify([evidence]).length,
            returnedBytes: entryBytes,
            elapsedMillis: 1,
            stopReason: "completed",
            records: [
              {
                attempted: true,
                tool: evidence.tool,
                target: evidence.target,
                selectionReason: "approved_status",
                outcome: "included",
                evidenceId: evidence.id,
                returnedBytes: entryBytes,
                includedBytes: entryBytes,
                elapsedMillis: 1,
              },
            ],
          },
        ],
        [
          "observation",
          {
            text: "Pod/team/web-pod is reported as CrashLoopBackOff",
            evidenceId: "E2",
          },
        ],
        ...(structured ? [["diagnosis", diagnosis]] : []),
        [
          "token",
          {
            text: structured
              ? "Observations\n- The related Pod is crashing [E2]\n\nUncertainty\n- Cause unknown\n"
              : "The related Pod is crashing [E2].",
          },
        ],
        [
          "done",
          {
            warnings: structured
              ? ["Claim accuracy has not been independently verified."]
              : [],
          },
        ],
      ];
      await route.fulfill({
        contentType: "text/event-stream",
        body: events
          .map(
            ([event, data]) =>
              `event: ${event}${newline}data: ${JSON.stringify(data)}${newline}${newline}`,
          )
          .join(""),
      });
      return;
    }
    let json: unknown = { items: [], total: 0 };
    if (path.endsWith("/status"))
      json = {
        version: "test",
        synced: true,
        resources: {},
        watchErrorAt: {},
        ai: { enabled: true },
        logsEnabled: true,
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
    if (path.endsWith("/resources")) json = { items: [root, pod], total: 2 };
    if (path.endsWith("/ai/config"))
      json = {
        enabled: true,
        available: true,
        provider: "ollama",
        model: "test",
        endpoint: "http://127.0.0.1:11434",
        contextTokens: 4096,
        logsEnabled: true,
        credentialConfigured: false,
        allowPaidModels: false,
        allowedEndpoints: [],
        notice: "",
      };
    if (path.endsWith("/ai/scope")) json = scope;
    if (path.endsWith("/resource")) json = { resource: pod, events: [] };
    if (path.endsWith("/metrics"))
      json = {
        status: "disabled",
        reason: "Metrics disabled",
        items: [],
        total: 0,
        kinds: {},
        notice: "No metrics are fabricated.",
      };
    await route.fulfill({ json });
  });
  await page.goto("/");
  await page.getByLabel("Operator access token").fill("test-operator-token");
  await page.getByRole("button", { name: "Connect to cluster" }).click();
  await page
    .getByRole("button", { name: "AI assistant", exact: false })
    .click();
  await page.getByRole("combobox", { name: "Investigation target" }).click();
  await page
    .getByRole("option", { name: "Deployment · team / web", exact: true })
    .click();
  await page
    .getByRole("checkbox", {
      name: "Include confirmed related resources",
      exact: false,
    })
    .check();
  await expect(
    page.getByRole("heading", { name: "Investigation scope", exact: true }),
  ).toBeVisible();
  await expect(page.locator(".investigation-scope")).toContainText(
    "Pod/team/web-pod",
  );
  await page
    .getByLabel("Cluster question")
    .fill("Why is this Deployment unhealthy?");
  const investigate = page.getByRole("button", {
    name: "Investigate",
    exact: true,
  });
  await expect(investigate).toBeDisabled();
  const logs = page.getByRole("checkbox", {
    name: "Also share recent sanitized logs from Pods",
    exact: false,
  });
  await expect(logs).toBeEnabled();
  await expect(logs).not.toBeChecked();
  if (structured)
    await page
      .getByRole("checkbox", {
        name: "Structured answer with observations",
        exact: false,
      })
      .check();
  await page
    .getByRole("checkbox", {
      name: "Send sanitized resource evidence",
      exact: false,
    })
    .check();
  await investigate.click();
  if (malformed) {
    await expect(
      page.getByText("The server sent an invalid stream event"),
    ).toBeVisible();
    expect(chats).toBe(1);
    return;
  }
  if (failure) {
    await expect(page.getByText(failure)).toBeVisible();
    expect(chats).toBe(1);
    return;
  }
  await expect(page.locator(".model-answer")).toContainText(
    "The related Pod is crashing [E2]",
  );
  if (structured) {
    await expect(
      page.getByText("Structured answer", { exact: true }),
    ).toBeVisible();
    await expect(page.locator(".model-answer")).toContainText("Uncertainty");
    await expect(
      page.getByText("Claim accuracy has not been independently verified."),
    ).toBeVisible();
  }
  await expect(
    page.getByText("Approved investigation scope (2 resources)", {
      exact: true,
    }),
  ).toBeVisible();
  expect(chats).toBe(1);
  const child = page
    .locator(".evidence-list details")
    .filter({ hasText: "Pod/web-pod" });
  await child.locator("summary").click();
  await child.getByRole("button", { name: "Inspect target" }).click();
  await expect(page.getByRole("dialog")).toContainText("web-pod");
  await page.getByRole("button", { name: "Close", exact: true }).click();
  await page
    .getByRole("checkbox", {
      name: "Include confirmed related resources",
      exact: false,
    })
    .uncheck();
  await expect(page.locator(".model-answer")).toHaveCount(0);
}

test("review related scope, consent, stream evidence and inspect a child", async ({
  page,
}) => {
  await reviewScope(page, false);
});
test("structured interpretation preserves scope, evidence and uncertainty", async ({
  page,
}) => {
  await reviewScope(page, true);
});
test("CRLF stream frames are parsed without losing events", async ({
  page,
}) => {
  await reviewScope(page, false, "\r\n");
});
test("stream error events surface safely", async ({ page }) => {
  await reviewScope(page, false, "\n", "Provider failed");
});
test("malformed stream frames surface an error", async ({ page }) => {
  await reviewScope(page, false, "\n", "", true);
});
